package arweave

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestUploadChunkEnds(t *testing.T) {
	const k = 1024
	cases := []struct {
		n    int
		want []int
	}{
		{1, []int{1}},
		{256*k - 1, []int{256*k - 1}},
		{256 * k, []int{256 * k, 256 * k}}, // exact multiple: an empty final chunk
		// A tail under 32 KiB is evened out with the chunk before it.
		{256*k + 1, []int{128*k + 1, 256*k + 1}},
		{256*k + 32*k - 1, []int{144 * k, 288*k - 1}},
		{256*k + 32*k, []int{256 * k, 288 * k}},
		{512 * k, []int{256 * k, 512 * k, 512 * k}},
		{512*k + 10, []int{256 * k, 384*k + 5, 512*k + 10}},
		// A real transaction (testdata/real_chunk_paths.json).
		{1844442, []int{262144, 524288, 786432, 1048576, 1310720, 1572864, 1708653, 1844442}},
	}
	for _, c := range cases {
		got := uploadChunkEnds(c.n)
		if len(got) != len(c.want) {
			t.Errorf("uploadChunkEnds(%d) = %v, want %v", c.n, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("uploadChunkEnds(%d) = %v, want %v", c.n, got, c.want)
				break
			}
		}
	}
}

// The paths the network serves for the chunks of real, mined transactions
// validate against their data roots, and the bounds they prove are the ones
// this package cuts. The fixture was written by TestChunkPathsAgainstNetwork,
// which also found this package's own paths identical to these.
func TestRealChunkPaths(t *testing.T) {
	raw, err := os.ReadFile("testdata/real_chunk_paths.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []chunkFixture
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatal("empty fixture")
	}
	for _, fx := range fixtures {
		rootBytes, err := b64.DecodeString(fx.DataRoot)
		if err != nil || len(rootBytes) != 32 {
			t.Fatalf("%s: bad root", fx.ID)
		}
		var root [32]byte
		copy(root[:], rootBytes)
		ends := uploadChunkEnds(fx.DataSize)
		if len(ends) != len(fx.Paths) {
			t.Fatalf("%s: %d chunks cut, the network has %d", fx.ID, len(ends), len(fx.Paths))
		}
		start := 0
		for i, p := range fx.Paths {
			path, err := b64.DecodeString(p)
			if err != nil {
				t.Fatal(err)
			}
			for _, offset := range []int{start, ends[i] - 1} {
				s, e, _, err := ValidatePath(root, fx.DataSize, offset, path)
				if err != nil || s != start || e != ends[i] {
					t.Fatalf("%s chunk %d at offset %d: [%d,%d) %v, want [%d,%d)", fx.ID, i, offset, s, e, err, start, ends[i])
				}
			}
			// The path of one chunk proves no other.
			if i > 0 {
				if _, _, _, err := ValidatePath(root, fx.DataSize, start-1, path); err == nil {
					t.Fatalf("%s: chunk %d's path validated for the chunk before it", fx.ID, i)
				}
			}
			tampered := append([]byte(nil), path...)
			tampered[len(tampered)-40] ^= 1
			if _, _, _, err := ValidatePath(root, fx.DataSize, start, tampered); err == nil {
				t.Fatalf("%s: a changed path validated", fx.ID)
			}
			start = ends[i]
		}
	}
}

func patterned(n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = byte(i*7 + i>>8)
	}
	return out
}

// Every chunk this package cuts validates against its own root, covers the
// data without a gap, and carries the hash of its bytes.
func TestUploadChunksProveThemselves(t *testing.T) {
	const k = 1024
	for _, n := range []int{1, 100, 256 * k, 256*k + 1, 300 * k, 512 * k, 3*256*k + 5, 5*256*k + 40*k, 9*256*k + 17} {
		data := patterned(n)
		root, chunks := UploadChunks(data)
		next := 0
		for _, ch := range chunks {
			if ch.Start != next || ch.End <= ch.Start {
				t.Fatalf("n=%d: chunk [%d,%d) after %d", n, ch.Start, ch.End, next)
			}
			s, e, hash, err := ValidatePath(root, n, ch.Start, ch.Path)
			if err != nil || s != ch.Start || e != ch.End {
				t.Fatalf("n=%d: chunk [%d,%d) validates as [%d,%d): %v", n, ch.Start, ch.End, s, e, err)
			}
			if hash != sha256.Sum256(data[ch.Start:ch.End]) {
				t.Fatalf("n=%d: wrong data hash in the path of [%d,%d)", n, ch.Start, ch.End)
			}
			next = ch.End
		}
		if next != n {
			t.Fatalf("n=%d: chunks end at %d", n, next)
		}
		// Where the two cuts agree, so do the roots.
		same := true
		a, b := chunkEnds(n), uploadChunkEnds(n)
		if len(a) != len(b) {
			same = false
		} else {
			for i := range a {
				same = same && a[i] == b[i]
			}
		}
		if same && root != DataRoot(data) {
			t.Fatalf("n=%d: the upload root differs from the inline root for the same cut", n)
		}
	}
}

// chunkGateway is a stand-in node for chunk uploads: it takes a header,
// checks every chunk's path against the header's root as a node does, and
// serves the data once it is whole.
func chunkGateway(t *testing.T) (*httptest.Server, map[string]*Transaction, func(id string) []byte) {
	t.Helper()
	headers := map[string]*Transaction{}
	parts := map[string]map[int][]byte{} // by data root, by chunk start
	assembled := func(id string) []byte {
		tx := headers[id]
		if tx == nil {
			return nil
		}
		size, _ := strconv.Atoi(tx.DataSize)
		var out []byte
		for len(out) < size {
			p, ok := parts[tx.DataRoot][len(out)]
			if !ok {
				return nil
			}
			out = append(out, p...)
		}
		return out
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/tx_anchor", func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, b64.EncodeToString(make([]byte, 48)))
	})
	mux.HandleFunc("/price/", func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "1234") })
	mux.HandleFunc("/tx", func(rw http.ResponseWriter, r *http.Request) {
		var tx Transaction
		if err := json.NewDecoder(r.Body).Decode(&tx); err != nil || tx.Verify() != nil || tx.Data != "" {
			http.Error(rw, "invalid transaction", http.StatusBadRequest)
			return
		}
		headers[tx.ID] = &tx
	})
	mux.HandleFunc("/tx/", func(rw http.ResponseWriter, r *http.Request) {
		tx := headers[strings.TrimPrefix(r.URL.Path, "/tx/")]
		if tx == nil {
			http.NotFound(rw, r)
			return
		}
		_ = json.NewEncoder(rw).Encode(tx)
	})
	mux.HandleFunc("/chunk", func(rw http.ResponseWriter, r *http.Request) {
		var body chunkBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(rw, "invalid_json", http.StatusBadRequest)
			return
		}
		rootBytes, _ := b64.DecodeString(body.DataRoot)
		path, _ := b64.DecodeString(body.DataPath)
		chunk, _ := b64.DecodeString(body.Chunk)
		size, _ := strconv.Atoi(body.DataSize)
		offset, _ := strconv.Atoi(body.Offset)
		var root [32]byte
		copy(root[:], rootBytes)
		s, e, hash, err := ValidatePath(root, size, offset, path)
		if err != nil || e-s != len(chunk) || hash != sha256.Sum256(chunk) {
			http.Error(rw, "invalid_proof", http.StatusBadRequest)
			return
		}
		if parts[body.DataRoot] == nil {
			parts[body.DataRoot] = map[int][]byte{}
		}
		parts[body.DataRoot][s] = chunk
	})
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		data := assembled(strings.TrimPrefix(r.URL.Path, "/"))
		if data == nil {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write(data)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, headers, assembled
}

func TestChunkedUpload(t *testing.T) {
	w := wallet(t)
	srv, headers, assembled := chunkGateway(t)
	c := NewClient(srv.URL)
	ctx := context.Background()

	data := patterned(4*256*1024 + 9000) // five chunks, the last two evened out
	tx, chunks, err := NewChunkedTx(data, []Tag{NewTag("Block-Range-To", "10000")}, b64.EncodeToString(make([]byte, 48)), "1234")
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 5 || tx.Data != "" || tx.DataSize != strconv.Itoa(len(data)) {
		t.Fatalf("%d chunks, data %q, size %s", len(chunks), tx.Data, tx.DataSize)
	}
	if err := w.Sign(tx); err != nil {
		t.Fatal(err)
	}
	if err := c.Submit(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if headers[tx.ID] == nil {
		t.Fatal("header not stored")
	}
	if err := c.PostChunks(ctx, tx, data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(assembled(tx.ID), data) {
		t.Fatal("the node did not end up with the data")
	}
	// Repeating the upload is harmless.
	if err := c.PostChunks(ctx, tx, data); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	// Other data is refused before anything is sent.
	other := append([]byte(nil), data...)
	other[5] ^= 1
	if err := c.PostChunks(ctx, tx, other); err == nil {
		t.Fatal("sent data the header does not commit to")
	}

	// Reading back: the header with its tags, and the data as a stream.
	got, err := c.Header(ctx, tx.ID)
	if err != nil || got.ID != tx.ID {
		t.Fatalf("header: %v", err)
	}
	if v, ok := got.TagValue("Block-Range-To"); !ok || v != "10000" {
		t.Fatalf("tag: %q %v", v, ok)
	}
	if _, ok := got.TagValue("Absent"); ok {
		t.Fatal("found a tag that is not there")
	}
	var buf bytes.Buffer
	n, err := c.DataTo(ctx, tx.ID, &buf, int64(len(data)))
	if err != nil || n != int64(len(data)) || !bytes.Equal(buf.Bytes(), data) {
		t.Fatalf("DataTo: %d %v", n, err)
	}
	buf.Reset()
	if _, err := c.DataTo(ctx, tx.ID, &buf, int64(len(data))-1); err == nil {
		t.Fatal("read more than the limit")
	}
	// A header whose id is not the one asked for is refused.
	headers[b64.EncodeToString(make([]byte, 32))] = tx
	if _, err := c.Header(ctx, b64.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("accepted another transaction's header")
	}
}
