package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/tools/arweave"
	servicetypes "sparkdream/x/service/types"
)

// gateway is what the worker needs from an Arweave gateway.
type gateway interface {
	reader
	Anchor(ctx context.Context) (string, error)
	Price(ctx context.Context, size int) (string, error)
	Balance(ctx context.Context, address string) (string, error)
	Submit(ctx context.Context, tx *arweave.Transaction) error
	PostChunks(ctx context.Context, tx *arweave.Transaction, data []byte) error
}

// chainReader is the read side of the chain client.
type chainReader interface {
	GetJSON(ctx context.Context, path string, out any) error
}

// posted is the worker's note of one transaction it signed: the genesis
// file or a range. The signed transaction is kept without its data, so that
// a restart, or a gateway that lost it, gets the same bytes again under the
// same id and nothing is paid for twice.
type posted struct {
	From     int64                `json:"from,omitempty"`
	To       int64                `json:"to,omitempty"`
	File     string               `json:"file"`
	SHA256   string               `json:"sha256"`
	Size     int64                `json:"size"`
	Tx       *arweave.Transaction `json:"tx"`
	Chunked  bool                 `json:"chunked,omitempty"`
	PostedAt time.Time            `json:"posted_at"`
	// Mined: the gateway reported at least one confirmation.
	Mined bool `json:"mined,omitempty"`
	// Confirmed: enough confirmations, and the gateway served the bytes
	// back with the right hash.
	Confirmed bool `json:"confirmed,omitempty"`
}

// state is the worker's notes, saved after every change.
type state struct {
	ChainID string    `json:"chain_id"`
	Wallet  string    `json:"wallet"`
	Genesis *posted   `json:"genesis,omitempty"`
	Ranges  []*posted `json:"ranges"` // from block 1, in order, without a gap
	// Sources are the source releases posted, by app version.
	Sources map[string]*posted `json:"sources,omitempty"`
}

// Worker is the reference chain archiver (deploy/docs/archival-strategy.md,
// "Chain archiver"). Each pass it looks at the vault archive-mirror keeps,
// posts the next complete range to Arweave with a link to the one before
// it, follows the transactions it posted until they are confirmed and
// served back intact, and then tells the chain how far the permanent copy
// reaches with MsgSubmitCheckpoint.
type Worker struct {
	cfg     Config
	gateway gateway
	wallet  *arweave.Wallet
	now     func() time.Time

	// chain is nil when the worker only uploads (no operator yet).
	chain    chainReader
	send     func(ctx context.Context, msg sdk.Msg) error
	operator string

	state  state
	waited map[string]string
}

// waits logs why something is left alone, once per reason.
func (w *Worker) waits(what, reason string) {
	if w.waited == nil {
		w.waited = map[string]string{}
	}
	if w.waited[what] == reason {
		return
	}
	w.waited[what] = reason
	log.Printf("archiveworker: %s: waiting: %s", what, reason)
}

func (w *Worker) loadState() error {
	w.state = state{}
	raw, err := os.ReadFile(w.cfg.StateFile)
	if errors.Is(err, os.ErrNotExist) {
		w.state.ChainID, w.state.Wallet = w.cfg.ChainID, w.wallet.Address()
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &w.state); err != nil {
		return fmt.Errorf("state file %s: %w", w.cfg.StateFile, err)
	}
	// The notes are a chain of links signed by one wallet for one chain.
	// Used with another, they would be continued with links nobody could
	// follow.
	if w.state.ChainID != w.cfg.ChainID {
		return fmt.Errorf("state file %s is of chain %q, not %q", w.cfg.StateFile, w.state.ChainID, w.cfg.ChainID)
	}
	if w.state.Wallet != w.wallet.Address() {
		return fmt.Errorf("state file %s is of wallet %s, not %s", w.cfg.StateFile, w.state.Wallet, w.wallet.Address())
	}
	return nil
}

func (w *Worker) saveState() error {
	raw, err := json.MarshalIndent(w.state, "", " ")
	if err != nil {
		return err
	}
	// Synced before the rename: the notes are what keeps a restart from
	// paying for a second upload, so a crash must not leave them empty.
	tmp := w.cfg.StateFile + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, w.cfg.StateFile)
}

// inlineLimit is the most data the worker sends inside a transaction; more
// goes out chunk by chunk. Nodes take far more inline, but a gateway in
// front of them may not: arweave.net answers 413 to a range of 5 MB sent in
// one request. A chunk request is never larger than one 256 KiB chunk.
const inlineLimit = 256 * 1024

// errFunds means the Arweave wallet cannot pay for the next transaction.
var errFunds = errors.New("the Arweave wallet needs funds")

// sign reads a file of the vault, checks it against the hash it was pinned
// with, and builds and signs the transaction that stores it.
func (w *Worker) sign(ctx context.Context, p *posted, tags []arweave.Tag) ([]byte, error) {
	data, err := w.read(p)
	if err != nil {
		return nil, err
	}
	anchor, err := w.gateway.Anchor(ctx)
	if err != nil {
		return nil, err
	}
	reward, err := w.gateway.Price(ctx, len(data))
	if err != nil {
		return nil, err
	}
	balance, err := w.gateway.Balance(ctx, w.wallet.Address())
	if err != nil {
		return nil, err
	}
	have, ok1 := new(big.Int).SetString(balance, 10)
	need, ok2 := new(big.Int).SetString(reward, 10)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("gateway answered balance %q and price %q", balance, reward)
	}
	if have.Cmp(need) < 0 {
		return nil, fmt.Errorf("%w: %s holds %s winston, %s costs %s", errFunds, w.wallet.Address(), balance, p.File, reward)
	}
	var tx *arweave.Transaction
	if len(data) > inlineLimit {
		p.Chunked = true
		tx, _, err = arweave.NewChunkedTx(data, tags, anchor, reward)
	} else {
		tx, err = arweave.NewDataTx(data, tags, anchor, reward)
	}
	if err != nil {
		return nil, err
	}
	if err := w.wallet.Sign(tx); err != nil {
		return nil, err
	}
	header := *tx
	header.Data = ""
	p.Tx = &header
	return data, nil
}

// read returns a noted file's bytes, refusing a file that changed since it
// was noted.
func (w *Worker) read(p *posted) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(w.cfg.Vault, p.File))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != p.SHA256 {
		return nil, fmt.Errorf("%s no longer has the hash %s", p.File, p.SHA256)
	}
	return data, nil
}

// post sends a signed transaction and its data. Safe to repeat.
func (w *Worker) post(ctx context.Context, p *posted, data []byte) error {
	tx := *p.Tx
	if !p.Chunked {
		tx.Data = arweave.EncodeData(data)
	}
	if err := w.gateway.Submit(ctx, &tx); err != nil {
		return err
	}
	if p.Chunked {
		return w.gateway.PostChunks(ctx, p.Tx, data)
	}
	return nil
}

// errResign means a transaction can no longer be mined and must be signed
// again, with every range after it: their links name its id.
var errResign = errors.New("the transaction must be signed again")

// settle moves one posted transaction toward confirmed.
func (w *Worker) settle(ctx context.Context, p *posted) error {
	if p.Confirmed {
		return nil
	}
	n, err := w.gateway.Confirmations(ctx, p.Tx.ID)
	switch {
	case errors.Is(err, arweave.ErrNotFound):
		// Never arrived, or dropped before it was mined. While it is in
		// the mempool the gateway may not know it yet, so give it a while,
		// then send the same signed transaction again.
		p.Mined = false
		if w.now().Sub(p.PostedAt) < w.cfg.ResendAfter {
			return nil
		}
		data, err := w.read(p)
		if err != nil {
			return err
		}
		if err := w.post(ctx, p, data); err != nil {
			if errors.Is(err, arweave.ErrRefused) {
				// Signing again pays again. Do it only if the gateway
				// still does not know the transaction: one that turned up
				// in the meantime is on its way.
				if _, cerr := w.gateway.Confirmations(ctx, p.Tx.ID); !errors.Is(cerr, arweave.ErrNotFound) {
					return fmt.Errorf("resend %s: %w", p.File, err)
				}
				return fmt.Errorf("%s (%s): %w: %v", p.File, p.Tx.ID, errResign, err)
			}
			return fmt.Errorf("resend %s: %w", p.File, err)
		}
		p.PostedAt = w.now().UTC()
		log.Printf("archiveworker: %s: sent transaction %s again", p.File, p.Tx.ID)
		return w.saveState()
	case err != nil:
		return fmt.Errorf("status of %s: %w", p.File, err)
	}
	if n >= 1 && !p.Mined {
		p.Mined = true
		if err := w.saveState(); err != nil {
			return err
		}
	}
	if n < w.cfg.MinConfirmations {
		return nil
	}
	// Confirmed. A transaction that was mined is not proof that the
	// gateway serves the file: read the bytes back.
	h := sha256.New()
	got, err := w.gateway.DataTo(ctx, p.Tx.ID, h, p.Size)
	// A gateway that has only some of the chunks answers with fewer bytes,
	// or none, and no error: that is data still on its way, not other data.
	if errors.Is(err, arweave.ErrNotFound) || (err == nil && got < p.Size) {
		w.waits(p.File, "confirmed, but the gateway does not serve all of the data yet")
		// Data sent in chunks can be missing while the header is mined:
		// send the chunks again after a while.
		if p.Chunked && w.now().Sub(p.PostedAt) >= w.cfg.ResendAfter {
			data, err := w.read(p)
			if err != nil {
				return err
			}
			if err := w.gateway.PostChunks(ctx, p.Tx, data); err != nil {
				return fmt.Errorf("resend the chunks of %s: %w", p.File, err)
			}
			p.PostedAt = w.now().UTC()
			return w.saveState()
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s back: %w", p.File, err)
	}
	if got != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return fmt.Errorf("the gateway serves other bytes for %s (%s)", p.File, p.Tx.ID)
	}
	p.Confirmed = true
	log.Printf("archiveworker: %s confirmed: %s", p.File, p.Tx.ID)
	return w.saveState()
}

// dropFrom forgets the notes of range i and every range after it.
func (w *Worker) dropFrom(i int) error {
	for _, p := range w.state.Ranges[i:] {
		log.Printf("archiveworker: %s: dropping transaction %s, it will be signed again", p.File, p.Tx.ID)
	}
	w.state.Ranges = w.state.Ranges[:i]
	return w.saveState()
}

// pass runs one round.
func (w *Worker) pass(ctx context.Context) error {
	ranges, err := vaultRanges(w.cfg.Vault)
	if err != nil {
		return err
	}
	versions, err := vaultVersions(w.cfg.Vault)
	if err != nil {
		return err
	}

	// The genesis file first: every range names its transaction.
	if w.state.Genesis == nil {
		sum, size, err := fileSHA256(filepath.Join(w.cfg.Vault, "genesis.json"))
		if err != nil {
			return fmt.Errorf("vault genesis: %w", err)
		}
		p := &posted{File: "genesis.json", SHA256: sum, Size: size}
		data, err := w.sign(ctx, p, genesisTags(w.cfg.ChainID, sum))
		if err != nil {
			return err
		}
		p.PostedAt = w.now().UTC()
		w.state.Genesis = p
		// Noted before it is sent: a crash in between sends the same
		// transaction again instead of signing a second one.
		if err := w.saveState(); err != nil {
			return err
		}
		if err := w.post(ctx, p, data); err != nil {
			if errors.Is(err, arweave.ErrRefused) {
				// It will never be taken as signed: forget it, so the
				// next pass signs a new one.
				w.state.Genesis = nil
				if serr := w.saveState(); serr != nil {
					return serr
				}
			}
			return fmt.Errorf("post genesis: %w", err)
		}
		log.Printf("archiveworker: posted genesis.json as %s", p.Tx.ID)
	}
	if err := w.settle(ctx, w.state.Genesis); err != nil {
		if errors.Is(err, errResign) {
			// Every range names the genesis transaction.
			log.Printf("archiveworker: %v", err)
			w.state.Genesis = nil
			return w.dropFrom(0)
		}
		return err
	}

	if err := w.sources(ctx, versions); err != nil {
		// The blocks do not wait for the code.
		log.Printf("archiveworker: source releases: %v", err)
	}

	// What is confirmed is reported to the chain whatever happens to the
	// ranges still on their way or not yet posted: a wallet out of funds or
	// a gateway error must not hold back a checkpoint the copy has earned.
	uploadErr := w.upload(ctx, ranges, versions)
	return errors.Join(uploadErr, w.checkpoint(ctx))
}

// upload follows the ranges already posted and posts what comes next.
func (w *Worker) upload(ctx context.Context, ranges []rangeFile, versions []version) error {
	// Ranges already posted, oldest first.
	inFlight := 0
	for i, p := range w.state.Ranges {
		if i >= len(ranges) || ranges[i].From != p.From || ranges[i].To != p.To || ranges[i].SHA256 != p.SHA256 {
			return fmt.Errorf("the vault no longer holds %s as it was posted (%s); the archive on Arweave cannot be continued from this vault", p.File, p.Tx.ID)
		}
		if err := w.settle(ctx, p); err != nil {
			if errors.Is(err, errResign) {
				log.Printf("archiveworker: %v", err)
				return w.dropFrom(i)
			}
			return err
		}
		if !p.Confirmed {
			inFlight++
		}
	}

	// Post what comes next. A range is signed only once the one it names
	// is mined, and a few at most are in flight: a range whose link points
	// at a transaction that is then lost was paid for nothing.
	for len(w.state.Ranges) < len(ranges) && inFlight < w.cfg.MaxInFlight {
		before := w.state.Genesis
		prevID := ""
		if n := len(w.state.Ranges); n > 0 {
			before = w.state.Ranges[n-1]
			prevID = before.Tx.ID
		}
		if !before.Mined && !before.Confirmed {
			break
		}
		r := ranges[len(w.state.Ranges)]
		sum, size, err := fileSHA256(r.Path)
		if err != nil {
			return err
		}
		if sum != r.SHA256 {
			return fmt.Errorf("%s does not match SHA256SUMS", filepath.Base(r.Path))
		}
		p := &posted{From: r.From, To: r.To, File: filepath.Base(r.Path), SHA256: sum, Size: size}
		tags := rangeTags(w.cfg.ChainID, r, prevID, w.state.Genesis.Tx.ID, versionsFor(versions, r.From, r.To))
		data, err := w.sign(ctx, p, tags)
		if err != nil {
			return err
		}
		p.PostedAt = w.now().UTC()
		w.state.Ranges = append(w.state.Ranges, p)
		if err := w.saveState(); err != nil {
			return err
		}
		if err := w.post(ctx, p, data); err != nil {
			if errors.Is(err, arweave.ErrRefused) {
				w.state.Ranges = w.state.Ranges[:len(w.state.Ranges)-1]
				if serr := w.saveState(); serr != nil {
					return serr
				}
			}
			return fmt.Errorf("post %s: %w", p.File, err)
		}
		log.Printf("archiveworker: posted %s as %s (%d bytes)", p.File, p.Tx.ID, p.Size)
		inFlight++
	}
	return nil
}

// git runs git in the source repository and returns its output.
func (w *Worker) git(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", w.cfg.SrcRepo}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// sources posts the source release of every app version the vault lists,
// from the release tags of the repository in ARW_SRC_REPO: without the
// code, the blocks cannot be replayed by anyone who has only the archive.
// A version whose tag the repository does not hold is left for later.
func (w *Worker) sources(ctx context.Context, versions []version) error {
	if w.cfg.SrcRepo == "" {
		return nil
	}
	if w.state.Sources == nil {
		w.state.Sources = map[string]*posted{}
	}
	for _, v := range versions {
		if !versionRe.MatchString(v.Name) {
			return fmt.Errorf("VERSIONS lists %q, which is not a version", v.Name)
		}
		p := w.state.Sources[v.Name]
		if p == nil {
			out, err := w.git(ctx, "rev-parse", "-q", "--verify", "refs/tags/"+v.Name+"^{commit}")
			if err != nil {
				w.waits("source "+v.Name, "the tag is not in "+w.cfg.SrcRepo)
				continue
			}
			commit := strings.TrimSpace(string(out))
			name := sourceName(v.Name)
			path := filepath.Join(w.cfg.Vault, name)
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				tarball, err := w.git(ctx, "archive", "--format=tar.gz", "--prefix="+sourcePrefix(v.Name)+"/", commit)
				if err != nil {
					return err
				}
				if err := os.WriteFile(path+".tmp", tarball, 0o644); err != nil {
					return err
				}
				if err := os.Rename(path+".tmp", path); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			sum, size, err := fileSHA256(path)
			if err != nil {
				return err
			}
			p = &posted{File: name, SHA256: sum, Size: size}
			data, err := w.sign(ctx, p, sourceTags(w.cfg.ChainID, v.Name, commit, w.cfg.BuildTags, sum))
			if err != nil {
				return err
			}
			p.PostedAt = w.now().UTC()
			w.state.Sources[v.Name] = p
			if err := w.saveState(); err != nil {
				return err
			}
			if err := w.post(ctx, p, data); err != nil {
				if errors.Is(err, arweave.ErrRefused) {
					delete(w.state.Sources, v.Name)
					if serr := w.saveState(); serr != nil {
						return serr
					}
				}
				return fmt.Errorf("post %s: %w", name, err)
			}
			log.Printf("archiveworker: posted %s (commit %s) as %s (%d bytes)", name, commit, p.Tx.ID, p.Size)
		}
		if err := w.settle(ctx, p); err != nil {
			if errors.Is(err, errResign) {
				log.Printf("archiveworker: %v", err)
				delete(w.state.Sources, v.Name)
				if serr := w.saveState(); serr != nil {
					return serr
				}
				continue
			}
			return err
		}
	}
	return nil
}

// confirmedThrough returns the newest range such that it and every range
// before it are confirmed, or nil.
func (w *Worker) confirmedThrough() *posted {
	var top *posted
	if w.state.Genesis == nil || !w.state.Genesis.Confirmed {
		return nil
	}
	for _, p := range w.state.Ranges {
		if !p.Confirmed {
			break
		}
		top = p
	}
	return top
}

// checkpoint tells the chain how far the permanent copy reaches.
func (w *Worker) checkpoint(ctx context.Context) error {
	if w.chain == nil {
		return nil
	}
	top := w.confirmedThrough()
	if top == nil {
		return nil
	}
	root, err := arweaveIDBytes(top.Tx.ID)
	if err != nil {
		return err
	}
	last, err := w.lastCheckpoint(ctx)
	if err != nil {
		return fmt.Errorf("read checkpoint: %w", err)
	}
	if top.To <= last {
		return nil
	}
	op, err := w.operatorRecord(ctx)
	if err != nil {
		if isNotFound(err) {
			w.waits("checkpoint", fmt.Sprintf("%s is not registered as a %s operator", w.operator, servicetypes.ChainArchiverServiceType))
			return nil
		}
		return fmt.Errorf("read operator: %w", err)
	}
	if op.Status != "OPERATOR_STATUS_ACTIVE" && op.Status != "OPERATOR_STATUS_UNDERFUNDED" {
		w.waits("checkpoint", "the operator is "+op.Status)
		return nil
	}
	if !op.wallets[w.wallet.Address()] {
		// A reader accepts only ranges signed by a wallet the operator
		// lists, so a checkpoint to this archive would be a false one.
		w.waits("checkpoint", fmt.Sprintf("the operator's metadata does not list the Arweave wallet %s", w.wallet.Address()))
		return nil
	}
	lag, err := w.maxLag(ctx)
	if err != nil {
		return fmt.Errorf("read service type: %w", err)
	}
	height, err := w.height(ctx)
	if err != nil {
		return fmt.Errorf("read height: %w", err)
	}
	// Only when the type sets a liveness limit (it sets none by default):
	// a checkpoint already further behind than the limit changes nothing,
	// the liveness report is filed all the same. A new archiver then
	// uploads the history first and makes its first checkpoint when it has
	// caught up.
	if lag > 0 && top.To+lag <= height {
		w.waits("checkpoint", fmt.Sprintf("the copy reaches block %d, more than %d blocks behind the chain (%d): catching up first", top.To, lag, height))
		return nil
	}
	msg := &servicetypes.MsgSubmitCheckpoint{
		Operator:    w.operator,
		ServiceType: servicetypes.ChainArchiverServiceType,
		Height:      top.To,
		Root:        root,
	}
	if err := w.send(ctx, msg); err != nil {
		return fmt.Errorf("submit checkpoint: %w", err)
	}
	log.Printf("archiveworker: checkpoint: blocks 1 to %d, newest range %s", top.To, top.Tx.ID)
	return nil
}

// arweaveIDBytes decodes a transaction id to the 32 bytes a checkpoint
// carries; arweaveIDString is the way back.
func arweaveIDBytes(id string) ([]byte, error) {
	if !arweave.ValidID(id) {
		return nil, fmt.Errorf("%q is not an Arweave transaction id", id)
	}
	return base64.RawURLEncoding.DecodeString(id)
}

func arweaveIDString(root []byte) (string, error) {
	if len(root) != 32 {
		return "", fmt.Errorf("a checkpoint root of %d bytes is not an Arweave transaction id", len(root))
	}
	return base64.RawURLEncoding.EncodeToString(root), nil
}

// num is an integer the LCD writes as a JSON string or a JSON number.
type num int64

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("not an integer: %s", string(b))
	}
	*n = num(v)
	return nil
}

func isNotFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "status 404")
}

// chainCheckpoint is an operator's latest checkpoint as the chain holds it.
type chainCheckpoint struct {
	Height int64
	TxID   string
}

func readCheckpoint(ctx context.Context, c chainReader, operator string) (chainCheckpoint, error) {
	var out struct {
		Checkpoint struct {
			Height num    `json:"height"`
			Root   string `json:"root"` // base64, as the LCD writes bytes
		} `json:"checkpoint"`
	}
	path := "/sparkdream/service/v1/checkpoint/" + url.PathEscape(operator) + "/" + servicetypes.ChainArchiverServiceType
	if err := c.GetJSON(ctx, path, &out); err != nil {
		return chainCheckpoint{}, err
	}
	root, err := base64.StdEncoding.DecodeString(out.Checkpoint.Root)
	if err != nil {
		return chainCheckpoint{}, fmt.Errorf("checkpoint root: %w", err)
	}
	id, err := arweaveIDString(root)
	if err != nil {
		return chainCheckpoint{}, err
	}
	return chainCheckpoint{Height: int64(out.Checkpoint.Height), TxID: id}, nil
}

// lastCheckpoint is the height of the operator's latest checkpoint, 0 when
// it has none.
func (w *Worker) lastCheckpoint(ctx context.Context) (int64, error) {
	cp, err := readCheckpoint(ctx, w.chain, w.operator)
	if isNotFound(err) {
		return 0, nil
	}
	return cp.Height, err
}

// operatorRecord is what the worker reads of an x/service operator.
type operatorRecord struct {
	Status  string
	wallets map[string]bool
}

// operatorMetadata is the JSON an archiver puts in its operator metadata,
// the shape storage operators use: the Arweave wallets it posts from.
type operatorMetadata struct {
	V       int      `json:"v"`
	Backend string   `json:"backend"`
	Wallets []string `json:"wallets"`
}

func readOperator(ctx context.Context, c chainReader, operator string) (operatorRecord, error) {
	var out struct {
		Operator struct {
			Status   string `json:"status"`
			Metadata string `json:"metadata"`
		} `json:"operator"`
	}
	path := "/sparkdream/service/v1/operator/" + url.PathEscape(operator) + "/" + servicetypes.ChainArchiverServiceType
	if err := c.GetJSON(ctx, path, &out); err != nil {
		return operatorRecord{}, err
	}
	rec := operatorRecord{Status: out.Operator.Status, wallets: map[string]bool{}}
	raw, err := base64.StdEncoding.DecodeString(out.Operator.Metadata)
	if err != nil {
		return rec, nil
	}
	var meta operatorMetadata
	if json.Unmarshal(raw, &meta) != nil {
		return rec, nil
	}
	for _, a := range meta.Wallets {
		if arweave.ValidID(a) {
			rec.wallets[a] = true
		}
	}
	return rec, nil
}

func (w *Worker) operatorRecord(ctx context.Context) (operatorRecord, error) {
	return readOperator(ctx, w.chain, w.operator)
}

func (w *Worker) maxLag(ctx context.Context) (int64, error) {
	var out struct {
		Config struct {
			Lag num `json:"checkpoint_max_lag_blocks"`
		} `json:"config"`
	}
	err := w.chain.GetJSON(ctx, "/sparkdream/service/v1/service_type/"+servicetypes.ChainArchiverServiceType, &out)
	return int64(out.Config.Lag), err
}

func chainHeight(ctx context.Context, c chainReader) (int64, error) {
	var out struct {
		Block struct {
			Header struct {
				Height num `json:"height"`
			} `json:"header"`
		} `json:"block"`
	}
	err := c.GetJSON(ctx, "/cosmos/base/tendermint/v1beta1/blocks/latest", &out)
	return int64(out.Block.Header.Height), err
}

func (w *Worker) height(ctx context.Context) (int64, error) { return chainHeight(ctx, w.chain) }

// chainBlockHash is the hash of a block as the chain reports it, in hex.
func chainBlockHash(ctx context.Context, c chainReader, height int64) (string, error) {
	var out struct {
		BlockID struct {
			Hash string `json:"hash"` // base64
		} `json:"block_id"`
	}
	if err := c.GetJSON(ctx, "/cosmos/base/tendermint/v1beta1/blocks/"+strconv.FormatInt(height, 10), &out); err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(out.BlockID.Hash)
	if err != nil || len(raw) == 0 {
		return "", fmt.Errorf("block %d: the chain answered with no hash", height)
	}
	return strings.ToUpper(hex.EncodeToString(raw)), nil
}
