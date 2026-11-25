package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"sparkdream/tools/arweave"
	servicetypes "sparkdream/x/service/types"
)

const testChainID = "phoenix-1"

var (
	rigWalletOnce sync.Once
	rigWallet     *arweave.Wallet
)

func testWallet(t *testing.T) *arweave.Wallet {
	t.Helper()
	rigWalletOnce.Do(func() {
		w, err := arweave.GenerateWallet(2048)
		if err != nil {
			t.Fatal(err)
		}
		rigWallet = w
	})
	return rigWallet
}

// fakeGateway is a stand-in Arweave node. It checks what a node checks: the
// signature of every transaction, the root of inline data, the path of
// every chunk.
type fakeGateway struct {
	t       *testing.T
	headers map[string]*arweave.Transaction
	data    map[string][]byte         // whole data, by id
	parts   map[string]map[int][]byte // chunks, by data root and start
	confs   map[string]int64
	balance string
	refuse  bool // refuse new submissions as a node refuses a stale anchor
	// partial: serve only the first half of these, as a gateway does while
	// chunks are still arriving.
	partial map[string]bool
	// refuseKnown: refuse these on a resend although the node has them.
	refuseKnown map[string]bool
	submits     int
	anchor      int
}

func newFakeGateway(t *testing.T) *fakeGateway {
	return &fakeGateway{t: t, headers: map[string]*arweave.Transaction{}, data: map[string][]byte{},
		parts: map[string]map[int][]byte{}, confs: map[string]int64{}, balance: "1000000000000"}
}

func (g *fakeGateway) Anchor(context.Context) (string, error) {
	g.anchor++
	a := make([]byte, 48)
	a[0] = byte(g.anchor)
	return base64.RawURLEncoding.EncodeToString(a), nil
}
func (g *fakeGateway) Price(_ context.Context, size int) (string, error) {
	return strconv.Itoa(1000 + size), nil
}
func (g *fakeGateway) Balance(context.Context, string) (string, error) { return g.balance, nil }

func (g *fakeGateway) Submit(_ context.Context, tx *arweave.Transaction) error {
	if err := tx.Verify(); err != nil {
		return fmt.Errorf("fake gateway: %w", err)
	}
	if _, known := g.headers[tx.ID]; known {
		return nil
	}
	if g.refuseKnown[tx.ID] {
		// As a node whose mempool holds the transaction while the status
		// endpoint lagged: a refusal for a transaction that is on its way.
		header := *tx
		header.Data = ""
		g.headers[tx.ID] = &header
		return fmt.Errorf("fake gateway: %w: Transaction verification failed.", arweave.ErrRefused)
	}
	if g.refuse {
		return fmt.Errorf("fake gateway: %w: Invalid anchor (last_tx).", arweave.ErrRefused)
	}
	if len(tx.Data) > inlineLimit*4/3+4 {
		return fmt.Errorf("fake gateway: %w: 413 Request Entity Too Large", arweave.ErrRefused)
	}
	g.submits++
	header := *tx
	header.Data = ""
	g.headers[tx.ID] = &header
	if tx.Data != "" {
		data, err := base64.RawURLEncoding.DecodeString(tx.Data)
		if err != nil {
			return err
		}
		root := arweave.DataRoot(data)
		if base64.RawURLEncoding.EncodeToString(root[:]) != tx.DataRoot || strconv.Itoa(len(data)) != tx.DataSize {
			return errors.New("fake gateway: inline data does not match the root")
		}
		g.data[tx.ID] = data
	}
	return nil
}

func (g *fakeGateway) PostChunks(_ context.Context, tx *arweave.Transaction, data []byte) error {
	if g.headers[tx.ID] == nil {
		return errors.New("fake gateway: chunks before the header")
	}
	root, chunks := arweave.UploadChunks(data)
	if base64.RawURLEncoding.EncodeToString(root[:]) != tx.DataRoot {
		return errors.New("fake gateway: the data is not the transaction's")
	}
	for _, ch := range chunks {
		s, e, hash, err := arweave.ValidatePath(root, len(data), ch.End-1, ch.Path)
		if err != nil || s != ch.Start || e != ch.End || hash != sha256.Sum256(data[s:e]) {
			return fmt.Errorf("fake gateway: invalid proof for [%d,%d): %v", ch.Start, ch.End, err)
		}
	}
	g.data[tx.ID] = append([]byte(nil), data...)
	return nil
}

func (g *fakeGateway) Confirmations(_ context.Context, id string) (int64, error) {
	if g.headers[id] == nil {
		return 0, arweave.ErrNotFound
	}
	return g.confs[id], nil
}

func (g *fakeGateway) Header(_ context.Context, id string) (*arweave.Transaction, error) {
	tx := g.headers[id]
	if tx == nil {
		return nil, arweave.ErrNotFound
	}
	if err := tx.Verify(); err != nil {
		return nil, err
	}
	return tx, nil
}

func (g *fakeGateway) DataTo(_ context.Context, id string, w io.Writer, limit int64) (int64, error) {
	data, ok := g.data[id]
	if !ok {
		return 0, arweave.ErrNotFound
	}
	if g.partial[id] {
		data = data[:len(data)/2]
	}
	if int64(len(data)) > limit {
		return 0, errors.New("fake gateway: larger than the limit")
	}
	n, err := w.Write(data)
	return int64(n), err
}

// mine gives every transaction the gateway holds n more confirmations.
func (g *fakeGateway) mine(n int64) {
	for id := range g.headers {
		g.confs[id] += n
	}
}

// lose forgets a transaction, as a gateway does with one that was dropped
// before it was mined.
func (g *fakeGateway) lose(id string) {
	delete(g.headers, id)
	delete(g.data, id)
	delete(g.confs, id)
}

// fakeChain answers the worker's queries and takes its checkpoints.
type fakeChain struct {
	height     int64
	lag        int64
	registered bool
	status     string
	wallets    []string
	checkpoint *servicetypes.MsgSubmitCheckpoint
	sent       []*servicetypes.MsgSubmitCheckpoint
	hashes     map[int64]string // hex, for block queries
}

func (c *fakeChain) GetJSON(_ context.Context, path string, out any) error {
	answer := func(v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, out)
	}
	switch {
	case strings.HasSuffix(path, "/blocks/latest"):
		return answer(map[string]any{"block": map[string]any{"header": map[string]any{"height": strconv.FormatInt(c.height, 10)}}})
	case strings.Contains(path, "/v1beta1/blocks/"):
		h, _ := strconv.ParseInt(path[strings.LastIndex(path, "/")+1:], 10, 64)
		raw, _ := hex.DecodeString(c.hashes[h])
		return answer(map[string]any{"block_id": map[string]any{"hash": base64.StdEncoding.EncodeToString(raw)}})
	case strings.Contains(path, "/service/v1/checkpoint/"):
		if c.checkpoint == nil {
			return errors.New("get: status 404: not found")
		}
		return answer(map[string]any{"checkpoint": map[string]any{
			"height": strconv.FormatInt(c.checkpoint.Height, 10), "root": base64.StdEncoding.EncodeToString(c.checkpoint.Root)}})
	case strings.Contains(path, "/service/v1/operator/"):
		if !c.registered {
			return errors.New("get: status 404: not found")
		}
		meta, _ := json.Marshal(operatorMetadata{V: 1, Backend: "arweave", Wallets: c.wallets})
		return answer(map[string]any{"operator": map[string]any{"status": c.status, "metadata": base64.StdEncoding.EncodeToString(meta)}})
	case strings.Contains(path, "/service/v1/service_type/"):
		return answer(map[string]any{"config": map[string]any{"checkpoint_max_lag_blocks": strconv.FormatInt(c.lag, 10)}})
	}
	return fmt.Errorf("fake chain: unexpected query %s", path)
}

func (c *fakeChain) send(_ context.Context, msg sdk.Msg) error {
	cp, ok := msg.(*servicetypes.MsgSubmitCheckpoint)
	if !ok {
		return fmt.Errorf("fake chain: unexpected message %T", msg)
	}
	if c.checkpoint != nil && cp.Height <= c.checkpoint.Height {
		return errors.New("fake chain: checkpoint height does not rise")
	}
	if cp.Height > c.height || len(cp.Root) != 32 {
		return errors.New("fake chain: invalid checkpoint")
	}
	c.checkpoint = cp
	c.sent = append(c.sent, cp)
	return nil
}

func blockHash(height int64) string {
	sum := sha256.Sum256([]byte("block " + strconv.FormatInt(height, 10)))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// writeRange writes a range file as block-archiver does and returns its hash.
func writeRange(t *testing.T, dir string, from, to int64, mutate func(height int64, rec map[string]any)) string {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	enc := json.NewEncoder(zw)
	for h := from; h <= to; h++ {
		last := ""
		if h > 1 {
			last = blockHash(h - 1)
		}
		rec := map[string]any{
			"block_id": map[string]any{"hash": blockHash(h)},
			"block": map[string]any{"header": map[string]any{
				"height": strconv.FormatInt(h, 10), "chain_id": testChainID,
				"last_block_id": map[string]any{"hash": last},
			}},
			"block_results": map[string]any{"height": strconv.FormatInt(h, 10)},
		}
		if mutate != nil {
			mutate(h, rec)
		}
		if err := enc.Encode(rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rangeName(from, to)), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

// rig is a vault, a stand-in gateway and chain, and a worker over them.
type rig struct {
	t     *testing.T
	vault string
	gw    *fakeGateway
	chain *fakeChain
	w     *Worker
	clock time.Time
}

// newRig builds a vault holding genesis and `ranges` ranges of `size` blocks.
func newRig(t *testing.T, ranges int, size int64) *rig {
	t.Helper()
	r := &rig{t: t, vault: t.TempDir(), gw: newFakeGateway(t), clock: time.Unix(1_800_000_000, 0)}
	if err := os.WriteFile(filepath.Join(r.vault, "genesis.json"), []byte(`{"chain_id":"`+testChainID+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.vault, "VERSIONS"), []byte("v1.0.0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < ranges; i++ {
		r.addRange(int64(i)*size+1, int64(i+1)*size)
	}
	r.chain = &fakeChain{height: int64(ranges)*size + 5, lag: 1000, registered: true, status: "OPERATOR_STATUS_ACTIVE",
		wallets: []string{testWallet(t).Address()}, hashes: map[int64]string{}}
	for h := int64(1); h <= int64(ranges+5)*size; h++ {
		r.chain.hashes[h] = blockHash(h)
	}
	r.w = r.worker()
	return r
}

func (r *rig) addRange(from, to int64) {
	sum := writeRange(r.t, r.vault, from, to, nil)
	f, err := os.OpenFile(filepath.Join(r.vault, "SHA256SUMS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s  %s\n", sum, rangeName(from, to)); err != nil {
		r.t.Fatal(err)
	}
}

// worker builds a worker over the rig, reading the state file as a restart
// would.
func (r *rig) worker() *Worker {
	w := &Worker{
		cfg: Config{Vault: r.vault, ChainID: testChainID, StateFile: filepath.Join(r.vault, "state.json"),
			MinConfirmations: 10, MaxInFlight: 3, ResendAfter: 20 * time.Minute},
		gateway: r.gw, wallet: testWallet(r.t), now: func() time.Time { return r.clock },
		chain: r.chain, send: r.chain.send, operator: "sprkdrm1archiver",
	}
	if err := w.loadState(); err != nil {
		r.t.Fatal(err)
	}
	return w
}

func (r *rig) pass() {
	r.t.Helper()
	if err := r.w.pass(context.Background()); err != nil {
		r.t.Fatal(err)
	}
}

// settle passes and mines until nothing more happens.
func (r *rig) settle() {
	r.t.Helper()
	for i := 0; i < 20; i++ {
		r.pass()
		r.gw.mine(10)
	}
	r.pass()
}

func idOf(t *testing.T, root []byte) string {
	t.Helper()
	id, err := arweaveIDString(root)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestUploadLinkAndCheckpoint(t *testing.T) {
	r := newRig(t, 3, 4)
	ctx := context.Background()

	// First pass: only the genesis. No range is signed before the
	// transaction it names is mined.
	r.pass()
	if r.gw.submits != 1 || r.w.state.Genesis == nil || len(r.w.state.Ranges) != 0 {
		t.Fatalf("after one pass: %d submits, %d ranges", r.gw.submits, len(r.w.state.Ranges))
	}
	r.gw.mine(1)
	r.pass() // genesis mined: the first range goes out, and only that one
	if len(r.w.state.Ranges) != 1 {
		t.Fatalf("%d ranges posted behind an unmined one", len(r.w.state.Ranges))
	}
	if len(r.chain.sent) != 0 {
		t.Fatal("checkpoint before anything was confirmed")
	}
	r.settle()
	if r.gw.submits != 4 {
		t.Fatalf("%d transactions for a genesis and three ranges", r.gw.submits)
	}

	// One checkpoint per confirmed range reached, the last at block 12 with
	// the newest range's id.
	if len(r.chain.sent) == 0 {
		t.Fatal("no checkpoint")
	}
	last := r.chain.sent[len(r.chain.sent)-1]
	newest := r.w.state.Ranges[2].Tx.ID
	if last.Height != 12 || idOf(t, last.Root) != newest || last.ServiceType != "chain-archiver" || last.Operator != "sprkdrm1archiver" {
		t.Fatalf("checkpoint %+v, newest range %s", last, newest)
	}
	n := len(r.chain.sent)
	r.pass()
	if len(r.chain.sent) != n {
		t.Fatal("the same checkpoint was sent twice")
	}

	// From the checkpoint alone the whole archive is reached and checks out.
	wallets := map[string]bool{testWallet(t).Address(): true}
	links, err := walk(ctx, r.gw, idOf(t, last.Root), testChainID, wallets)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 3 || links[0].From != 1 || links[2].To != 12 || links[0].Prev != "" || links[1].Prev != links[0].ID {
		t.Fatalf("links %+v", links)
	}
	if got := archiveVersions(links); len(got) != 1 || got[0].Name != "v1.0.0" {
		t.Fatalf("versions %+v", got)
	}
	out := t.TempDir()
	res := &resolved{chain: r.chain, newest: newest, wallets: wallets, checkpoint: &chainCheckpoint{Height: 12, TxID: newest}}
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, out); err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	// What was fetched is a vault archive-mirror can read.
	fetched, err := vaultRanges(out)
	if err != nil || len(fetched) != 3 {
		t.Fatalf("fetched vault: %d ranges, %v", len(fetched), err)
	}
	a, _, _ := fileSHA256(filepath.Join(out, "genesis.json"))
	b, _, _ := fileSHA256(filepath.Join(r.vault, "genesis.json"))
	if a != b || a == "" {
		t.Fatal("fetched genesis differs")
	}

	// A new range in the vault is posted, linked and checkpointed.
	r.addRange(13, 16)
	r.chain.height = 20
	r.settle()
	last = r.chain.sent[len(r.chain.sent)-1]
	if last.Height != 16 || len(r.w.state.Ranges) != 4 || r.w.state.Ranges[3].Tx.ID != idOf(t, last.Root) {
		t.Fatalf("after a new range: checkpoint at %d", last.Height)
	}
	// A checkpoint whose height is not its transaction's range is caught.
	res = &resolved{newest: newest, wallets: wallets, checkpoint: &chainCheckpoint{Height: 16, TxID: newest}}
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, t.TempDir()); err == nil {
		t.Fatal("a checkpoint height that is not the range's end passed")
	}
}

// A worker that has not caught up does not checkpoint: a checkpoint further
// behind than the type allows only gets it reported.
func TestNoCheckpointWhileBehind(t *testing.T) {
	r := newRig(t, 2, 4)
	r.chain.height, r.chain.lag = 5000, 100
	r.settle()
	if len(r.chain.sent) != 0 {
		t.Fatalf("checkpoint at %d while %d blocks behind", r.chain.sent[0].Height, r.chain.height-8)
	}
	if top := r.w.confirmedThrough(); top == nil || top.To != 8 {
		t.Fatal("the ranges were not confirmed")
	}
	r.chain.height = 100
	r.pass()
	if len(r.chain.sent) != 1 || r.chain.sent[0].Height != 8 {
		t.Fatal("no checkpoint once within the lag")
	}
}

func TestNoCheckpointWithoutStanding(t *testing.T) {
	for name, setup := range map[string]func(c *fakeChain){
		"not registered":    func(c *fakeChain) { c.registered = false },
		"unbonding":         func(c *fakeChain) { c.status = "OPERATOR_STATUS_UNBONDING" },
		"wallet not listed": func(c *fakeChain) { c.wallets = []string{strings.Repeat("A", 43)} },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, 1, 4)
			setup(r.chain)
			r.settle()
			if len(r.chain.sent) != 0 {
				t.Fatal("checkpoint sent")
			}
			if top := r.w.confirmedThrough(); top == nil {
				t.Fatal("the upload itself must go on")
			}
		})
	}
}

// Upload only: no chain, no checkpoint, same archive.
func TestUploadOnly(t *testing.T) {
	r := newRig(t, 2, 4)
	r.w.chain, r.w.send = nil, nil
	r.settle()
	if top := r.w.confirmedThrough(); top == nil || top.To != 8 {
		t.Fatal("not uploaded")
	}
}

// A restart, and a gateway that lost a transaction, send the same signed
// bytes again: nothing is signed, and so paid for, twice.
func TestRestartAndResend(t *testing.T) {
	r := newRig(t, 2, 4)
	r.pass()
	genesis := r.w.state.Genesis.Tx.ID
	r.w = r.worker() // restart
	r.pass()
	if r.w.state.Genesis.Tx.ID != genesis || r.gw.submits != 1 {
		t.Fatal("a restart signed the genesis again")
	}
	r.gw.mine(1)
	r.pass()
	first := r.w.state.Ranges[0].Tx.ID

	// The gateway loses the first range. Too early to resend: left alone.
	r.gw.lose(first)
	r.pass()
	if r.gw.headers[first] != nil {
		t.Fatal("resent before the wait was over")
	}
	r.clock = r.clock.Add(21 * time.Minute)
	r.pass()
	if r.gw.headers[first] == nil || r.w.state.Ranges[0].Tx.ID != first {
		t.Fatal("the lost transaction was not sent again under its id")
	}
	r.settle()
	if got := r.chain.sent[len(r.chain.sent)-1]; got.Height != 8 {
		t.Fatalf("checkpoint at %d", got.Height)
	}
	if r.w.state.Ranges[1].Tx == nil || r.gw.submits != 4 { // genesis, range 1 twice (lost once), range 2
		t.Fatalf("%d submissions", r.gw.submits)
	}
}

// A transaction the node will no longer take is signed again, and so is
// every range after it: their links name the id that died.
func TestResignAfterRefusal(t *testing.T) {
	r := newRig(t, 3, 4)
	r.pass()
	r.gw.mine(1)
	r.pass()
	r.gw.mine(1)
	r.pass() // range 2 posted behind a mined range 1
	if len(r.w.state.Ranges) != 2 {
		t.Fatalf("%d ranges in flight", len(r.w.state.Ranges))
	}
	first, second := r.w.state.Ranges[0].Tx.ID, r.w.state.Ranges[1].Tx.ID

	r.gw.lose(first)
	r.gw.refuse = true
	r.clock = r.clock.Add(21 * time.Minute)
	r.pass()
	if len(r.w.state.Ranges) != 0 {
		t.Fatal("the dead transaction and the range after it were kept")
	}
	r.gw.refuse = false
	r.settle()
	if len(r.w.state.Ranges) != 3 {
		t.Fatalf("%d ranges after signing again", len(r.w.state.Ranges))
	}
	if r.w.state.Ranges[0].Tx.ID == first || r.w.state.Ranges[1].Tx.ID == second {
		t.Fatal("the old ids were reused")
	}
	last := r.chain.sent[len(r.chain.sent)-1]
	links, err := walk(context.Background(), r.gw, idOf(t, last.Root), testChainID, nil)
	if err != nil || len(links) != 3 {
		t.Fatalf("walk after signing again: %d links, %v", len(links), err)
	}
	for _, l := range links {
		if l.ID == first || l.ID == second || l.Prev == first || l.Prev == second {
			t.Fatal("a link still names a dead transaction")
		}
	}
}

// A refusal on a resend is not taken for a dead transaction when the
// gateway turns out to know it: signing again would pay twice.
func TestRefusedResendOfAKnownTransaction(t *testing.T) {
	r := newRig(t, 2, 4)
	r.pass()
	r.gw.mine(1)
	r.pass()
	first := r.w.state.Ranges[0].Tx.ID
	data := r.gw.data[first]
	r.gw.lose(first)
	r.gw.refuseKnown = map[string]bool{first: true}
	r.clock = r.clock.Add(21 * time.Minute)
	if err := r.w.pass(context.Background()); !errors.Is(err, arweave.ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if len(r.w.state.Ranges) != 1 || r.w.state.Ranges[0].Tx.ID != first {
		t.Fatal("a transaction the gateway knows was dropped to be signed again")
	}
	r.gw.data[first] = data
	r.gw.refuseKnown = nil
	r.settle()
	if r.w.state.Ranges[0].Tx.ID != first || !r.w.state.Ranges[1].Confirmed {
		t.Fatal("the upload did not go on under the same id")
	}
}

// A gateway serving only part of the data so far is waited for; it is not
// an error and the range does not count yet.
func TestPartlyServedData(t *testing.T) {
	r := newRig(t, 1, 4)
	r.pass()
	r.gw.mine(10)
	r.pass()
	first := r.w.state.Ranges[0]
	r.gw.partial = map[string]bool{first.Tx.ID: true}
	r.gw.mine(10)
	r.pass() // no error
	if first.Confirmed || len(r.chain.sent) != 0 {
		t.Fatal("a range the gateway serves half of was counted")
	}
	r.gw.partial = nil
	r.pass()
	if !first.Confirmed || len(r.chain.sent) != 1 {
		t.Fatal("not confirmed once the data is whole")
	}
}

// What is confirmed is checkpointed even when the next range cannot be
// posted.
func TestCheckpointDespiteAFailedPost(t *testing.T) {
	r := newRig(t, 2, 4)
	r.pass()
	r.gw.mine(10)
	r.pass() // genesis confirmed, range 1 posted
	r.gw.mine(10)
	r.gw.balance = "10" // range 2 cannot be paid for
	err := r.w.pass(context.Background())
	if !errors.Is(err, errFunds) {
		t.Fatalf("err = %v", err)
	}
	if len(r.chain.sent) != 1 || r.chain.sent[0].Height != 4 {
		t.Fatalf("checkpoints sent: %d", len(r.chain.sent))
	}
}

func TestWalletNeedsFunds(t *testing.T) {
	r := newRig(t, 1, 4)
	r.gw.balance = "10"
	err := r.w.pass(context.Background())
	if !errors.Is(err, errFunds) {
		t.Fatalf("err = %v", err)
	}
	if r.gw.submits != 0 || r.w.state.Genesis != nil {
		t.Fatal("signed a transaction the wallet cannot pay for")
	}
}

// A vault whose files changed after they were posted is not continued.
func TestVaultChangedUnderTheArchive(t *testing.T) {
	r := newRig(t, 2, 4)
	r.settle()
	if err := os.Remove(filepath.Join(r.vault, "SHA256SUMS")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.vault, rangeName(1, 4))); err != nil {
		t.Fatal(err)
	}
	sum := writeRange(t, r.vault, 1, 4, func(_ int64, rec map[string]any) { rec["extra"] = true })
	if err := os.WriteFile(filepath.Join(r.vault, "SHA256SUMS"), []byte(sum+"  "+rangeName(1, 4)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.w.pass(context.Background()); err == nil || !strings.Contains(err.Error(), "no longer holds") {
		t.Fatalf("err = %v", err)
	}
}

func TestStateOfAnotherWalletOrChain(t *testing.T) {
	r := newRig(t, 1, 4)
	r.pass()
	w := r.worker()
	w.cfg.ChainID = "aurora-1"
	if err := w.loadState(); err == nil {
		t.Fatal("loaded another chain's notes")
	}
	other, err := arweave.GenerateWallet(2048)
	if err != nil {
		t.Fatal(err)
	}
	w = r.worker()
	w.wallet = other
	if err := w.loadState(); err == nil {
		t.Fatal("loaded another wallet's notes")
	}
}

// A transaction refused when it is first sent leaves no note: the next pass
// signs a new one.
func TestRefusedOnFirstPost(t *testing.T) {
	r := newRig(t, 1, 4)
	r.gw.refuse = true
	if err := r.w.pass(context.Background()); !errors.Is(err, arweave.ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if r.w.state.Genesis != nil {
		t.Fatal("a refused genesis was noted")
	}
	r.gw.refuse = false
	r.pass()
	r.gw.mine(1)
	r.gw.refuse = true
	if err := r.w.pass(context.Background()); !errors.Is(err, arweave.ErrRefused) {
		t.Fatalf("err = %v", err)
	}
	if len(r.w.state.Ranges) != 0 {
		t.Fatal("a refused range was noted")
	}
	r.gw.refuse = false
	r.settle()
	if top := r.w.confirmedThrough(); top == nil || top.To != 4 {
		t.Fatal("not uploaded after the refusals")
	}
}

// Data over the inline limit goes out in chunks and comes back intact.
func TestChunkedFile(t *testing.T) {
	r := newRig(t, 1, 4)
	big := make([]byte, 5*inlineLimit+9_000)
	for i := range big {
		big[i] = byte(i * 31)
	}
	if err := os.WriteFile(filepath.Join(r.vault, "genesis.json"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	r.settle()
	g := r.w.state.Genesis
	if !g.Chunked || !g.Confirmed || g.Tx.Data != "" {
		t.Fatalf("genesis: chunked %v confirmed %v", g.Chunked, g.Confirmed)
	}
	if !bytes.Equal(r.gw.data[g.Tx.ID], big) {
		t.Fatal("the gateway does not hold the data")
	}
	if len(r.chain.sent) != 1 {
		t.Fatal("no checkpoint behind a chunked genesis")
	}
}

func TestVaultRanges(t *testing.T) {
	dir := t.TempDir()
	if _, err := vaultRanges(dir); err == nil {
		t.Fatal("a vault without SHA256SUMS was read")
	}
	var sums strings.Builder
	for _, r := range [][2]int64{{1, 4}, {5, 8}, {13, 16}} {
		fmt.Fprintf(&sums, "%s  %s\n", writeRange(t, dir, r[0], r[1], nil), rangeName(r[0], r[1]))
	}
	writeRange(t, dir, 9, 12, nil) // in the vault, not pinned
	sums.WriteString("deadbeef  notes.txt\n")
	sums.WriteString(strings.Repeat("0", 64) + "  blocks_17_to_19.partial.jsonl.gz\n")
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := vaultRanges(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Stops at the unpinned range: 13..16 is behind a gap.
	if len(got) != 2 || got[0].From != 1 || got[1].To != 8 {
		t.Fatalf("ranges %+v", got)
	}
}

func TestVersionsFor(t *testing.T) {
	all := []version{{"v1", 0}, {"v2", 25_300}, {"v3", 61_000}}
	cases := []struct {
		from, to int64
		want     string
	}{
		{1, 10_000, "v1"},
		{10_001, 20_000, "v1,v2"}, // v2 was seen within a range of the end: the switch may be in here
		{20_001, 30_000, "v1,v2"},
		{30_001, 40_000, "v2"},
		{50_001, 60_000, "v2,v3"},
		{60_001, 70_000, "v2,v3"},
		{70_001, 80_000, "v3"},
	}
	for _, c := range cases {
		if got := strings.Join(versionsFor(all, c.from, c.to), ","); got != c.want {
			t.Errorf("versionsFor(%d,%d) = %s, want %s", c.from, c.to, got, c.want)
		}
	}
	if got := versionsFor(nil, 1, 10); len(got) != 0 {
		t.Fatalf("no VERSIONS file: %v", got)
	}
	// A vault started late first saw its first version far into the chain:
	// that version still produced the first blocks. A height of 0 on a
	// later line (added by hand) is unknown and leaves nothing out.
	late := []version{{"v1", 300_000}, {"v2", 500_000}}
	if got := strings.Join(versionsFor(late, 1, 10_000), ","); got != "v1" {
		t.Fatalf("first range of a vault started late: %s", got)
	}
	byHand := []version{{"v1", 0}, {"v2", 0}, {"v3", 70_000}}
	if got := strings.Join(versionsFor(byHand, 20_001, 30_000), ","); got != "v1,v2" {
		t.Fatalf("lines added by hand: %s", got)
	}
}

func TestCheckRangeFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, rangeName(5, 8))
	writeRange(t, dir, 5, 8, nil)
	last, err := checkRangeFile(path, testChainID, 5, 8, blockHash(4))
	if err != nil || last != blockHash(8) {
		t.Fatalf("good file: %s %v", last, err)
	}
	if _, err := checkRangeFile(path, testChainID, 5, 8, blockHash(3)); err == nil {
		t.Fatal("a range that does not follow the one before it passed")
	}
	if _, err := checkRangeFile(path, testChainID, 5, 9, ""); err == nil {
		t.Fatal("a short range passed")
	}
	if _, err := checkRangeFile(path, testChainID, 5, 7, ""); err == nil {
		t.Fatal("a long range passed")
	}
	if _, err := checkRangeFile(path, "aurora-1", 5, 8, ""); err == nil {
		t.Fatal("another chain's blocks passed")
	}
	for name, mutate := range map[string]func(h int64, rec map[string]any){
		"a block out of place": func(h int64, rec map[string]any) {
			if h == 6 {
				rec["block"].(map[string]any)["header"].(map[string]any)["height"] = "7"
			}
		},
		"a broken hash chain": func(h int64, rec map[string]any) {
			if h == 7 {
				rec["block"].(map[string]any)["header"].(map[string]any)["last_block_id"] = map[string]any{"hash": blockHash(99)}
			}
		},
		"a block without a hash": func(h int64, rec map[string]any) {
			if h == 8 {
				rec["block_id"] = map[string]any{"hash": ""}
			}
		},
	} {
		writeRange(t, dir, 5, 8, mutate)
		if _, err := checkRangeFile(path, testChainID, 5, 8, ""); err == nil {
			t.Fatalf("%s passed", name)
		}
	}
	if err := os.WriteFile(path, []byte("not gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := checkRangeFile(path, testChainID, 5, 8, ""); err == nil {
		t.Fatal("a file that is not gzip passed")
	}
}

// What a reader refuses: ranges signed by someone else, ranges of another
// chain, a chain of links that does not reach block 1, bytes that are not
// the ones the owner tagged, blocks the chain does not have.
func TestReaderRefuses(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 3, 4)
	r.settle()
	newest := r.w.state.Ranges[2].Tx.ID
	mine := map[string]bool{testWallet(t).Address(): true}

	if _, err := walk(ctx, r.gw, newest, testChainID, map[string]bool{strings.Repeat("B", 43): true}); err == nil {
		t.Fatal("ranges signed by another wallet passed")
	}
	if _, err := walk(ctx, r.gw, newest, "aurora-1", mine); err == nil {
		t.Fatal("another chain's ranges passed")
	}
	if _, err := walk(ctx, r.gw, r.w.state.Genesis.Tx.ID, testChainID, mine); err == nil {
		t.Fatal("the genesis transaction passed as a range")
	}

	// A forged middle range, signed by the right wallet but not following
	// the first: the walk sees the gap.
	forge := func(from, to int64, prev string) string {
		tags := rangeTags(testChainID, rangeFile{From: from, To: to, SHA256: strings.Repeat("a", 64)}, prev, r.w.state.Genesis.Tx.ID, nil)
		tx, err := arweave.NewDataTx([]byte("x"), tags, base64.RawURLEncoding.EncodeToString(make([]byte, 48)), "1")
		if err != nil {
			t.Fatal(err)
		}
		if err := testWallet(t).Sign(tx); err != nil {
			t.Fatal(err)
		}
		if err := r.gw.Submit(ctx, tx); err != nil {
			t.Fatal(err)
		}
		return tx.ID
	}
	gap := forge(9, 12, forge(6, 8, r.w.state.Ranges[0].Tx.ID))
	if _, err := walk(ctx, r.gw, gap, testChainID, mine); err == nil || !strings.Contains(err.Error(), "ends at block") {
		t.Fatalf("a gap in the links: %v", err)
	}
	if _, err := walk(ctx, r.gw, forge(5, 8, ""), testChainID, mine); err == nil {
		t.Fatal("a range past block 1 with no link passed")
	}

	res := &resolved{chain: r.chain, newest: newest, wallets: mine}
	// The gateway serves other bytes for a range.
	second := r.w.state.Ranges[1].Tx.ID
	good := r.gw.data[second]
	r.gw.data[second] = append([]byte("junk"), good...)
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, t.TempDir()); err == nil {
		t.Fatal("bytes with another hash passed")
	}
	r.gw.data[second] = good
	// A range that is not mined.
	r.gw.confs[second] = 0
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not mined") {
		t.Fatalf("an unmined range: %v", err)
	}
	r.gw.confs[second] = 10
	// The chain has another block at a range's end.
	r.chain.hashes[8] = blockHash(800)
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, t.TempDir()); err == nil || !strings.Contains(err.Error(), "the chain has") {
		t.Fatalf("a block the chain does not have: %v", err)
	}
	r.chain.hashes[8] = blockHash(8)
	if _, err := retrieveWith(ctx, r.gw, res, testChainID, t.TempDir()); err != nil {
		t.Fatalf("the intact archive: %v", err)
	}
}

type fakeGraph struct {
	answer string
	vars   map[string]any
	confs  map[string]int64
}

func (g *fakeGraph) Confirmations(_ context.Context, id string) (int64, error) {
	return g.confs[id], nil
}

func (g *fakeGraph) GraphQL(_ context.Context, _ string, variables map[string]any, out any) error {
	g.vars = variables
	return json.Unmarshal([]byte(g.answer), out)
}

func TestLatestByOwner(t *testing.T) {
	a, b, fresh := strings.Repeat("a", 43), strings.Repeat("b", 43), strings.Repeat("f", 43)
	g := &fakeGraph{answer: `{"transactions":{"edges":[
	  {"node":{"id":"` + a + `","block":{"height":5},"tags":[{"name":"Block-Range-To","value":"20000"}]}},
	  {"node":{"id":"` + b + `","block":{"height":6},"tags":[{"name":"Block-Range-To","value":"30000"}]}},
	  {"node":{"id":"` + strings.Repeat("p", 43) + `","block":null,"tags":[{"name":"Block-Range-To","value":"40000"}]}},
	  {"node":{"id":"` + fresh + `","block":{"height":8},"tags":[{"name":"Block-Range-To","value":"50000"}]}},
	  {"node":{"id":"short","block":{"height":7},"tags":[{"name":"Block-Range-To","value":"90000"}]}}]}}`,
		confs: map[string]int64{a: 40, b: 12, fresh: 2}}
	owner := strings.Repeat("o", 43)
	// The newest range that has its confirmations: not the one mined a
	// moment ago, whose data may not be served yet.
	id, err := latestByOwner(context.Background(), g, owner, testChainID, 10)
	if err != nil || id != b {
		t.Fatalf("latest %q %v", id, err)
	}
	if id, err := latestByOwner(context.Background(), g, owner, testChainID, 1); err != nil || id != fresh {
		t.Fatalf("latest with one confirmation %q %v", id, err)
	}
	if _, err := latestByOwner(context.Background(), g, owner, testChainID, 100); err == nil {
		t.Fatal("a range without the confirmations asked for was returned")
	}
	if owners, _ := g.vars["owners"].([]string); len(owners) != 1 || owners[0] != owner {
		t.Fatalf("the query does not filter by owner: %v", g.vars)
	}
	g.answer = `{"transactions":{"edges":[]}}`
	if _, err := latestByOwner(context.Background(), g, owner, testChainID, 10); err == nil {
		t.Fatal("an empty index gave a transaction")
	}
}

func TestLoadConfig(t *testing.T) {
	set := func(kv ...string) {
		for _, k := range []string{"ARW_VAULT", "ARW_CHAIN_ID", "ARW_ARWEAVE_WALLET", "ARW_LCD", "ARW_MNEMONIC", "ARW_SESSION_KEY_FILE", "ARW_GRANTER", "ARW_STATE_FILE"} {
			t.Setenv(k, "")
		}
		for i := 0; i < len(kv); i += 2 {
			t.Setenv(kv[i], kv[i+1])
		}
	}
	base := []string{"ARW_VAULT", "/v", "ARW_CHAIN_ID", testChainID, "ARW_ARWEAVE_WALLET", "/w.json"}
	set(base...)
	cfg, err := loadConfig()
	if err != nil || cfg.LCD != "" || cfg.StateFile != "/v/archiveworker-state.json" {
		t.Fatalf("upload only: %+v %v", cfg, err)
	}
	set(append(base, "ARW_LCD", "http://x")...)
	if _, err := loadConfig(); err == nil {
		t.Fatal("a chain endpoint without a key was accepted")
	}
	set(append(base, "ARW_MNEMONIC", "words")...)
	if _, err := loadConfig(); err == nil {
		t.Fatal("a key without a chain endpoint was accepted")
	}
	set(append(base, "ARW_LCD", "http://x", "ARW_SESSION_KEY_FILE", "/k")...)
	if _, err := loadConfig(); err == nil {
		t.Fatal("a session key without a granter was accepted")
	}
	set(append(base, "ARW_LCD", "http://x", "ARW_SESSION_KEY_FILE", "/k", "ARW_GRANTER", "sprkdrm1x")...)
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
	set("ARW_CHAIN_ID", testChainID, "ARW_ARWEAVE_WALLET", "/w.json")
	if _, err := loadConfig(); err == nil {
		t.Fatal("no vault was accepted")
	}
}

// serve puts the stand-in gateway behind HTTP, as a real gateway answers.
func (g *fakeGateway) serve(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/tx/", func(rw http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/tx/")
		status := strings.HasSuffix(id, "/status")
		id = strings.TrimSuffix(id, "/status")
		tx := g.headers[id]
		if tx == nil {
			http.NotFound(rw, r)
			return
		}
		if status {
			if g.confs[id] == 0 {
				rw.WriteHeader(http.StatusAccepted)
				return
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"number_of_confirmations": g.confs[id]})
			return
		}
		_ = json.NewEncoder(rw).Encode(tx)
	})
	mux.HandleFunc("/graphql", func(rw http.ResponseWriter, r *http.Request) {
		var req struct {
			Variables struct {
				Owners []string `json:"owners"`
				Tags   []struct {
					Name   string   `json:"name"`
					Values []string `json:"values"`
				} `json:"tags"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Variables.Owners) == 0 {
			http.Error(rw, "bad query", http.StatusBadRequest)
			return
		}
		type tag struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		type block struct {
			Height int64 `json:"height"`
		}
		type node struct {
			ID    string `json:"id"`
			Block *block `json:"block"`
			Tags  []tag  `json:"tags"`
		}
		var edges []map[string]node
	next:
		for id, tx := range g.headers {
			owned := false
			for _, o := range req.Variables.Owners {
				owned = owned || o == tx.OwnerAddress()
			}
			if !owned {
				continue
			}
			for _, f := range req.Variables.Tags {
				got, _ := tx.TagValue(f.Name)
				match := false
				for _, v := range f.Values {
					match = match || v == got
				}
				if !match {
					continue next
				}
			}
			to, _ := tx.TagValue(tagTo)
			n := node{ID: id, Tags: []tag{{tagTo, to}}}
			if g.confs[id] > 0 {
				n.Block = &block{Height: 1}
			}
			edges = append(edges, map[string]node{"node": n})
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"data": map[string]any{"transactions": map[string]any{"edges": edges}}})
	})
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		data, ok := g.data[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(data)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// The commands a reader runs, through the real gateway client over HTTP:
// found by the wallet's address alone (the chain is gone), by transaction
// id, listed, verified against a vault and fetched as a vault.
func TestReadCommandsOverHTTP(t *testing.T) {
	r := newRig(t, 3, 4)
	r.settle()
	url := r.gw.serve(t)
	owner := testWallet(t).Address()
	newest := r.w.state.Ranges[2].Tx.ID

	out := t.TempDir()
	if err := fetchCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", owner, "-dir", out}); err != nil {
		t.Fatalf("fetch by owner: %v", err)
	}
	fetched, err := vaultRanges(out)
	if err != nil || len(fetched) != 3 || fetched[2].To != 12 {
		t.Fatalf("fetched %d ranges: %v", len(fetched), err)
	}
	versions, err := vaultVersions(out)
	if err != nil || len(versions) != 1 || versions[0].Name != "v1.0.0" {
		t.Fatalf("fetched versions %+v %v", versions, err)
	}
	// A second fetch keeps the files it has.
	before, err := os.Stat(filepath.Join(out, rangeName(1, 4)))
	if err != nil {
		t.Fatal(err)
	}
	if err := fetchCmd([]string{"-gateway", url, "-chain-id", testChainID, "-tx", newest, "-wallets", owner, "-dir", out}); err != nil {
		t.Fatalf("fetch by id: %v", err)
	}
	after, err := os.Stat(filepath.Join(out, rangeName(1, 4)))
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("a file with the right hash was downloaded again")
	}

	if err := verifyCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", owner, "-vault", r.vault}); err != nil {
		t.Fatalf("verify against the vault: %v", err)
	}
	if err := listCmd([]string{"-gateway", url, "-chain-id", testChainID, "-tx", newest, "-wallets", owner}); err != nil {
		t.Fatalf("list: %v", err)
	}

	// Refusals.
	stranger := strings.Repeat("C", 43)
	if err := listCmd([]string{"-gateway", url, "-chain-id", testChainID, "-tx", newest, "-wallets", stranger}); err == nil {
		t.Fatal("listed ranges signed by another wallet")
	}
	if err := fetchCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", stranger, "-dir", t.TempDir()}); err == nil {
		t.Fatal("found an archive for a wallet that posted none")
	}
	if err := listCmd([]string{"-gateway", url, "-chain-id", testChainID}); err == nil {
		t.Fatal("listed without a starting point")
	}
	if err := listCmd([]string{"-gateway", url, "-tx", newest}); err == nil {
		t.Fatal("listed without a chain id")
	}
	// A vault that is not the archive's.
	other := newRig(t, 3, 4)
	if err := os.WriteFile(filepath.Join(other.vault, "genesis.json"), []byte(`{"other":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyCmd([]string{"-gateway", url, "-chain-id", testChainID, "-owner", owner, "-vault", other.vault}); err == nil {
		t.Fatal("verified against a vault with another genesis")
	}
}
