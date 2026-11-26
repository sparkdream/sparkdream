// Command archiveworker is the reference chain archiver: it keeps the
// permanent copy of a chain's block history on Arweave and tells the chain
// how far that copy reaches (deploy/docs/archival-strategy.md, "Chain
// archiver").
//
// It runs beside archive-mirror, on the machine that holds the vault. Each
// complete range of blocks the mirror has checked is posted to Arweave as an
// ordinary transaction signed by the operator's own wallet, with a link to
// the range before it. Once a range is confirmed and the gateway serves it
// back intact, the worker submits MsgSubmitCheckpoint under the
// chain-archiver service type: the range's last height and its transaction
// id. From that one id every earlier range, the genesis file and the app
// versions are reached.
//
// Before running it: fund an Arweave wallet, let `archiveworker run` upload
// the history (with no ARW_LCD it only uploads), then register the operator
// account in x/service under chain-archiver with the wallet's address in
// its metadata, {"v":1,"backend":"arweave","wallets":["<address>"]}, and, to
// keep the operator's own key off this machine, grant a session key covering
// MsgSubmitCheckpoint. The chain-archiver type sets no liveness limit, so
// no clock starts at registration; should governance give it one, a new
// operator has one lag window from registration to make its first
// checkpoint, and a long history is then uploaded before registering.
//
// Commands:
//
//	archiveworker run                 post and checkpoint, until stopped
//	archiveworker wallet <file>       create a wallet file, or print its
//	                                  address and balance
//	archiveworker send <file> <to> <winston|all>
//	                                  move AR from a wallet file to an
//	                                  address ("all": the balance less the fee)
//	archiveworker list   [flags]      walk the links and print the ranges
//	archiveworker verify [flags]      walk, download and check every range
//	archiveworker fetch  [flags]      download the archive into a directory
//	                                  laid out as a vault, with the source
//	                                  release of every app version
//	archiveworker restore [flags]     fetch, build every version from its
//	                                  source release and replay the blocks
//	                                  into a node home: the whole rebuild,
//	                                  from the wallet address alone. Needs
//	                                  go; safe to run again after a stop.
//
// list, verify, fetch and restore need no key. They start from one of: -tx (the
// newest range's transaction id), -operator with -lcd (the operator's
// checkpoint on the chain), or -owner (an archiver's Arweave wallet address,
// through the gateway's index: the way in when the chain is gone).
//
// Environment of `run`:
//
//	ARW_VAULT             the archive-mirror vault (required)
//	ARW_CHAIN_ID          chain id (required)
//	ARW_ARWEAVE_WALLET    Arweave wallet file (JWK). Keep little in it.
//	ARW_ARWEAVE_GATEWAY   Arweave gateway (default https://arweave.net)
//	ARW_STATE_FILE        the worker's notes of what it posted (default
//	                      <vault>/archiveworker-state.json). Keep it: it
//	                      holds the signed transactions, so a restart sends
//	                      the same ones again instead of paying twice.
//	ARW_MIN_CONFIRMATIONS confirmations before a range counts (default 10)
//	ARW_MAX_IN_FLIGHT     most ranges posted and not yet confirmed (default 3)
//	ARW_RESEND_AFTER      how long a transaction the gateway does not know
//	                      is left alone before it is sent again (default 20m)
//	ARW_POLL              time between passes (default 5m)
//	ARW_SRC_REPO          a clone of the chain's repository with the release
//	                      tags. With it the worker also posts the source of
//	                      every app version in the vault's VERSIONS file
//	                      (git archive of the tag), so that the archive can
//	                      be replayed by someone who has nothing else.
//	ARW_BUILD_TAGS        Go build tag of this network's binary (testnet,
//	                      mainnet, devnet), recorded with each source
//	ARW_LCD               chain REST endpoint. Empty: upload only.
//	ARW_PREFIX            bech32 account prefix (default sprkdrm)
//	ARW_DENOM             fee denom (default: the chain's bond denom)
//	ARW_FEE / ARW_GAS     fee and gas per checkpoint (defaults 7500 and
//	                      300000)
//	ARW_SESSION_KEY_FILE  file holding the session key's mnemonic, with
//	ARW_GRANTER           the operator address it acts for; or
//	ARW_MNEMONIC          the operator's own mnemonic (not recommended)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/internal/sdaptx"
	"sparkdream/tools/arweave"
)

// Config is the worker's settings.
type Config struct {
	Vault, ChainID string

	ArweaveWallet    string
	ArweaveGateway   string
	StateFile        string
	MinConfirmations int64
	MaxInFlight      int
	ResendAfter      time.Duration
	Poll             time.Duration
	// SrcRepo is a clone of the chain's repository holding the release
	// tags; with it the worker also posts each version's source. BuildTags
	// is the Go build tag of the network's binary (testnet, mainnet, ...).
	SrcRepo, BuildTags string

	LCD, Prefix, Denom      string
	Fee                     int64
	Gas                     uint64
	Mnemonic                string
	SessionKeyFile, Granter string
	ConfirmTimeout          time.Duration
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int64) int64 {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
			return n
		}
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if v := os.Getenv(k); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}

func loadConfig() (Config, error) {
	cfg := Config{
		Vault:            os.Getenv("ARW_VAULT"),
		ChainID:          os.Getenv("ARW_CHAIN_ID"),
		ArweaveWallet:    os.Getenv("ARW_ARWEAVE_WALLET"),
		ArweaveGateway:   env("ARW_ARWEAVE_GATEWAY", "https://arweave.net"),
		StateFile:        os.Getenv("ARW_STATE_FILE"),
		MinConfirmations: envInt("ARW_MIN_CONFIRMATIONS", 10),
		MaxInFlight:      int(envInt("ARW_MAX_IN_FLIGHT", 3)),
		ResendAfter:      envDuration("ARW_RESEND_AFTER", 20*time.Minute),
		Poll:             envDuration("ARW_POLL", 5*time.Minute),
		SrcRepo:          os.Getenv("ARW_SRC_REPO"),
		BuildTags:        os.Getenv("ARW_BUILD_TAGS"),
		LCD:              os.Getenv("ARW_LCD"),
		Prefix:           env("ARW_PREFIX", "sprkdrm"),
		Denom:            os.Getenv("ARW_DENOM"),
		Fee:              envInt("ARW_FEE", 7500),
		Gas:              uint64(envInt("ARW_GAS", 300_000)), //nolint:gosec // envInt refuses negatives
		Mnemonic:         os.Getenv("ARW_MNEMONIC"),
		SessionKeyFile:   os.Getenv("ARW_SESSION_KEY_FILE"),
		Granter:          os.Getenv("ARW_GRANTER"),
		ConfirmTimeout:   envDuration("ARW_CONFIRM_TIMEOUT", 45*time.Second),
	}
	switch {
	case cfg.Vault == "":
		return cfg, errors.New("ARW_VAULT is required")
	case cfg.ChainID == "":
		return cfg, errors.New("ARW_CHAIN_ID is required")
	case cfg.ArweaveWallet == "":
		return cfg, errors.New("ARW_ARWEAVE_WALLET is required")
	}
	if cfg.StateFile == "" {
		cfg.StateFile = filepath.Join(cfg.Vault, "archiveworker-state.json")
	}
	if cfg.MaxInFlight < 1 {
		cfg.MaxInFlight = 1
	}
	if cfg.MinConfirmations < 1 {
		cfg.MinConfirmations = 1
	}
	session := cfg.SessionKeyFile != "" || cfg.Granter != ""
	keyed := session || cfg.Mnemonic != ""
	switch {
	case cfg.LCD == "" && keyed:
		return cfg, errors.New("a signing key is set but ARW_LCD is not")
	case cfg.LCD == "":
		return cfg, nil // upload only
	case session && cfg.Mnemonic != "":
		return cfg, errors.New("set ARW_MNEMONIC or ARW_SESSION_KEY_FILE + ARW_GRANTER, not both")
	case session && (cfg.SessionKeyFile == "" || cfg.Granter == ""):
		return cfg, errors.New("ARW_SESSION_KEY_FILE and ARW_GRANTER must be set together")
	case !keyed:
		return cfg, errors.New("ARW_LCD is set but no signing key: set ARW_SESSION_KEY_FILE + ARW_GRANTER (session key) or ARW_MNEMONIC, or unset ARW_LCD to upload only")
	}
	return cfg, nil
}

// walletCmd prints a wallet's address and balance, creating the wallet
// first when the file does not exist.
func walletCmd(path, gatewayURL string) error {
	w, err := arweave.LoadWallet(path)
	if errors.Is(err, os.ErrNotExist) {
		if w, err = arweave.GenerateWallet(4096); err != nil {
			return err
		}
		raw, jerr := w.JWK()
		if jerr != nil {
			return jerr
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return err
		}
		fmt.Printf("created %s\n", path)
	} else if err != nil {
		return err
	}
	fmt.Printf("address: %s\n", w.Address())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	bal, err := arweave.NewClient(gatewayURL).Balance(ctx, w.Address())
	if err != nil {
		fmt.Printf("balance: unknown (%v)\n", err)
		return nil
	}
	fmt.Printf("balance: %s winston at %s\n", bal, gatewayURL)
	return nil
}

// sendCmd moves AR from a wallet file to an address: an amount in winston,
// or "all" for the balance less the fee. It prints the transaction id; the
// transfer is final once mined.
func sendCmd(path, to, amount, gatewayURL string) error {
	w, err := arweave.LoadWallet(path)
	if err != nil {
		return err
	}
	if to == w.Address() {
		return errors.New("the target is the wallet itself")
	}
	gw := arweave.NewClient(gatewayURL)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	reward, err := gw.TransferPrice(ctx, to)
	if err != nil {
		return err
	}
	balance, err := gw.Balance(ctx, w.Address())
	if err != nil {
		return err
	}
	have, ok1 := new(big.Int).SetString(balance, 10)
	fee, ok2 := new(big.Int).SetString(reward, 10)
	if !ok1 || !ok2 {
		return fmt.Errorf("gateway answered balance %q and fee %q", balance, reward)
	}
	quantity := new(big.Int)
	if amount == "all" {
		quantity.Sub(have, fee)
	} else if _, ok := quantity.SetString(amount, 10); !ok {
		return fmt.Errorf("amount %q is not a number of winston", amount)
	}
	if quantity.Sign() <= 0 || new(big.Int).Add(quantity, fee).Cmp(have) > 0 {
		return fmt.Errorf("%s holds %s winston: not enough for %s plus the fee %s", w.Address(), balance, quantity, reward)
	}
	anchor, err := gw.Anchor(ctx)
	if err != nil {
		return err
	}
	tx, err := arweave.NewTransferTx(to, quantity.String(), anchor, reward)
	if err != nil {
		return err
	}
	if err := w.Sign(tx); err != nil {
		return err
	}
	if err := gw.Submit(ctx, tx); err != nil {
		return err
	}
	fmt.Printf("sent %s winston from %s to %s, fee %s winston\ntransaction: %s\n", quantity, w.Address(), to, reward, tx.ID)
	return nil
}

func newWorker(cfg Config) (*Worker, error) {
	wallet, err := arweave.LoadWallet(cfg.ArweaveWallet)
	if err != nil {
		return nil, fmt.Errorf("arweave wallet: %w", err)
	}
	w := &Worker{cfg: cfg, gateway: arweave.NewClient(cfg.ArweaveGateway), wallet: wallet, now: time.Now}
	if cfg.LCD != "" {
		chain, err := sdaptx.New(sdaptx.Config{
			LCD: cfg.LCD, ChainID: cfg.ChainID, Bech32Prefix: cfg.Prefix, Denom: cfg.Denom,
			FeeAmount: cfg.Fee, GasLimit: cfg.Gas, Mnemonic: cfg.Mnemonic,
			SessionKeyFile: cfg.SessionKeyFile, Granter: cfg.Granter,
		})
		if err != nil {
			return nil, fmt.Errorf("chain client: %w", err)
		}
		w.chain, w.operator = chain, chain.Address()
		w.send = func(ctx context.Context, msg sdk.Msg) error {
			return broadcast(ctx, chain, msg, cfg.ConfirmTimeout)
		}
	}
	if err := w.loadState(); err != nil {
		return nil, err
	}
	return w, nil
}

// broadcast signs and sends one message and waits for its result in a
// block: a message the chain refuses when it runs is an error here, not a
// success.
func broadcast(ctx context.Context, chain *sdaptx.Client, msg sdk.Msg, confirm time.Duration) error {
	for attempt := 0; attempt < 3; attempt++ {
		res, err := chain.SignAndBroadcast(ctx, msg)
		if err != nil {
			return err
		}
		if !res.OK() && res.SessionUnusable() {
			return fmt.Errorf("%w: %s", sdaptx.ErrNoSessionKey, res.RawLog)
		}
		if res.OK() {
			done, err := chain.Confirm(ctx, res.TxHash, confirm)
			if err != nil {
				return err
			}
			if !done.OK() {
				return fmt.Errorf("tx %s failed with code %d: %s", res.TxHash, done.Code, done.RawLog)
			}
			return nil
		}
		if !sdaptx.Retryable(res.Code) {
			return fmt.Errorf("tx rejected with code %d: %s", res.Code, res.RawLog)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 2 * time.Second):
		}
	}
	return errors.New("broadcast kept failing")
}

func runCmd() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	w, err := newWorker(cfg)
	if err != nil {
		return err
	}
	mode := "upload only (no ARW_LCD)"
	if w.chain != nil {
		mode = "operator " + w.operator
	}
	log.Printf("archiveworker: chain %s, vault %s, Arweave wallet %s via %s, %s",
		cfg.ChainID, cfg.Vault, w.wallet.Address(), cfg.ArweaveGateway, mode)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	once := os.Getenv("ARW_ONCE") == "true"
	for {
		err := w.pass(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("archiveworker: %v", err)
		}
		if once {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(cfg.Poll):
		}
	}
}

// source is where a read command starts from.
type source struct {
	gatewayURL, chainID      string
	tx, owner, operator, lcd string
	wallets                  string
	minConfirmations         int64
	fs                       *flag.FlagSet
}

func (s *source) register(fs *flag.FlagSet) {
	s.fs = fs
	fs.StringVar(&s.gatewayURL, "gateway", env("ARW_ARWEAVE_GATEWAY", "https://arweave.net"), "Arweave gateway")
	fs.StringVar(&s.chainID, "chain-id", os.Getenv("ARW_CHAIN_ID"), "chain id (required)")
	fs.StringVar(&s.tx, "tx", "", "start from this range transaction id")
	fs.StringVar(&s.owner, "owner", "", "start from the newest range this Arweave wallet address posted (gateway index)")
	fs.StringVar(&s.operator, "operator", "", "start from this operator's checkpoint on the chain (needs -lcd)")
	fs.StringVar(&s.lcd, "lcd", os.Getenv("ARW_LCD"), "chain REST endpoint")
	fs.Int64Var(&s.minConfirmations, "min-confirmations", 10, "with -owner: take the newest range with at least this many confirmations")
	fs.StringVar(&s.wallets, "wallets", "", "comma-separated Arweave wallet addresses the ranges must be signed by (default: the operator's metadata, or -owner)")
}

// resolved is a source worked out: the newest range's id, the wallets its
// ranges must be signed by, and the chain client when there is one.
type resolved struct {
	gw         *arweave.Client
	chain      chainReader
	newest     string
	wallets    map[string]bool
	checkpoint *chainCheckpoint
}

func (s *source) resolve(ctx context.Context) (*resolved, error) {
	if s.chainID == "" {
		return nil, errors.New("-chain-id is required")
	}
	r := &resolved{gw: arweave.NewClient(s.gatewayURL), wallets: map[string]bool{}}
	for _, a := range strings.Split(s.wallets, ",") {
		if a = strings.TrimSpace(a); a != "" {
			if !arweave.ValidID(a) {
				return nil, fmt.Errorf("-wallets: %q is not an Arweave address", a)
			}
			r.wallets[a] = true
		}
	}
	if s.lcd != "" {
		r.chain = &lcdReader{base: strings.TrimRight(s.lcd, "/"), http: &http.Client{Timeout: 30 * time.Second}}
	}
	switch {
	case s.tx != "":
		r.newest = s.tx
	case s.operator != "":
		if r.chain == nil {
			return nil, errors.New("-operator needs -lcd")
		}
		cp, err := readCheckpoint(ctx, r.chain, s.operator)
		if err != nil {
			return nil, fmt.Errorf("checkpoint of %s: %w", s.operator, err)
		}
		r.newest, r.checkpoint = cp.TxID, &cp
		if len(r.wallets) == 0 {
			op, err := readOperator(ctx, r.chain, s.operator)
			if err != nil {
				return nil, fmt.Errorf("operator %s: %w", s.operator, err)
			}
			if len(op.wallets) == 0 {
				return nil, fmt.Errorf("operator %s lists no Arweave wallet in its metadata: its archive could not be found without the chain", s.operator)
			}
			r.wallets = op.wallets
		}
	case s.owner != "":
		if !arweave.ValidID(s.owner) {
			return nil, fmt.Errorf("-owner: %q is not an Arweave address", s.owner)
		}
		if len(r.wallets) == 0 {
			r.wallets[s.owner] = true
		}
		id, err := latestByOwner(ctx, r.gw, s.owner, s.chainID, s.minConfirmations)
		if err != nil {
			return nil, err
		}
		r.newest = id
	default:
		return nil, errors.New("give -tx, -operator with -lcd, or -owner")
	}
	if len(r.wallets) == 0 {
		log.Printf("archiveworker: WARNING: no wallet given: anyone could have posted these ranges. Use -wallets, -owner or -operator.")
	}
	return r, nil
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if len(os.Args) < 2 {
		log.Fatal("usage: archiveworker run | wallet <file> | send | list | verify | fetch | restore (see the command's source header)")
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = runCmd()
	case "wallet":
		if len(os.Args) != 3 {
			log.Fatal("usage: archiveworker wallet <file>")
		}
		err = walletCmd(os.Args[2], env("ARW_ARWEAVE_GATEWAY", "https://arweave.net"))
	case "send":
		if len(os.Args) != 5 {
			log.Fatal("usage: archiveworker send <wallet file> <to address> <winston | all>")
		}
		err = sendCmd(os.Args[2], os.Args[3], os.Args[4], env("ARW_ARWEAVE_GATEWAY", "https://arweave.net"))
	case "list":
		err = listCmd(os.Args[2:])
	case "verify":
		err = verifyCmd(os.Args[2:])
	case "fetch":
		err = fetchCmd(os.Args[2:])
	case "restore":
		err = restoreCmd(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatalf("archiveworker: %v", err)
	}
}
