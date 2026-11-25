package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveWallet writes a wallet file and its address (path + ".address")
// for the script that registers the operator.
func TestLiveWallet(t *testing.T) {
	out := os.Getenv("ARW_LIVE_WALLET_OUT")
	if out == "" {
		t.Skip("ARW_LIVE_WALLET_OUT is not set")
	}
	w := testWallet(t)
	raw, err := w.JWK()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out+".address", []byte(w.Address()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestLiveChain runs the real worker against a running chain: real queries,
// a real MsgSubmitCheckpoint signed through a session key, and a stand-in
// for Arweave. It is skipped unless ARW_LIVE_LCD is set;
// test/service/archiver_test.sh sets it up and runs it.
//
// ARW_LIVE_VAULT is a vault built from that chain's own blocks, and
// ARW_LIVE_GRANTER an ACTIVE chain-archiver operator whose metadata lists
// the wallet in ARW_LIVE_WALLET. The test passes until the chain holds the
// operator's checkpoint, then reads the archive back the way anyone would,
// starting from that checkpoint alone, and compares the last block of every
// range with the chain's. It writes the newest range's id to
// ARW_LIVE_OUT/newest.
func TestLiveChain(t *testing.T) {
	lcd := os.Getenv("ARW_LIVE_LCD")
	if lcd == "" {
		t.Skip("ARW_LIVE_LCD is not set")
	}
	out := os.Getenv("ARW_LIVE_OUT")
	t.Setenv("ARW_LCD", lcd)
	t.Setenv("ARW_CHAIN_ID", os.Getenv("ARW_LIVE_CHAIN_ID"))
	t.Setenv("ARW_VAULT", os.Getenv("ARW_LIVE_VAULT"))
	t.Setenv("ARW_ARWEAVE_WALLET", os.Getenv("ARW_LIVE_WALLET"))
	t.Setenv("ARW_SESSION_KEY_FILE", os.Getenv("ARW_LIVE_SESSION_KEY_FILE"))
	t.Setenv("ARW_GRANTER", os.Getenv("ARW_LIVE_GRANTER"))
	t.Setenv("ARW_MNEMONIC", "")
	t.Setenv("ARW_STATE_FILE", filepath.Join(t.TempDir(), "state.json"))
	if d := os.Getenv("ARW_LIVE_DENOM"); d != "" {
		t.Setenv("ARW_DENOM", d)
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	w, err := newWorker(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gw := newFakeGateway(t)
	w.gateway = gw
	ctx := context.Background()

	ranges, err := vaultRanges(cfg.Vault)
	if err != nil || len(ranges) < 2 {
		t.Fatalf("the vault holds %d complete ranges (%v); the test wants at least two", len(ranges), err)
	}
	top := ranges[len(ranges)-1].To

	deadline := time.Now().Add(3 * time.Minute)
	var cp chainCheckpoint
	for {
		if err := w.pass(ctx); err != nil {
			t.Fatal(err)
		}
		gw.mine(cfg.MinConfirmations)
		cp, err = readCheckpoint(ctx, w.chain, w.operator)
		if err == nil && cp.Height == top {
			break
		}
		if err != nil && !isNotFound(err) {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no checkpoint at block %d after 3 minutes (last: %+v, %v)", top, cp, err)
		}
		time.Sleep(time.Second)
	}
	if got := w.state.Ranges[len(w.state.Ranges)-1].Tx.ID; cp.TxID != got {
		t.Fatalf("the chain's checkpoint names %s, the newest range is %s", cp.TxID, got)
	}
	if gw.submits != len(ranges)+1 {
		t.Fatalf("%d transactions for a genesis and %d ranges", gw.submits, len(ranges))
	}

	// Read it back from the chain alone, without the worker's notes.
	chain := &lcdReader{base: strings.TrimRight(lcd, "/"), http: &http.Client{Timeout: 30 * time.Second}}
	op, err := readOperator(ctx, chain, w.operator)
	if err != nil || len(op.wallets) == 0 {
		t.Fatalf("operator metadata: %v, %d wallets", err, len(op.wallets))
	}
	dir := t.TempDir()
	if out != "" {
		dir = filepath.Join(out, "fetched")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	res := &resolved{chain: chain, newest: cp.TxID, wallets: op.wallets, checkpoint: &cp}
	links, err := retrieveWith(ctx, gw, res, cfg.ChainID, dir)
	if err != nil {
		t.Fatalf("reading the archive back from the checkpoint: %v", err)
	}
	if len(links) != len(ranges) || links[0].From != 1 || links[len(links)-1].To != top {
		t.Fatalf("read back %d ranges ending at %d", len(links), links[len(links)-1].To)
	}
	if out != "" {
		if err := os.WriteFile(filepath.Join(out, "newest"), []byte(cp.TxID), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
