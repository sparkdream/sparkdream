package arweave

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestAgainstRealTransactions checks this package's hashing and signature
// rules against transactions that Arweave nodes accepted: for each id in
// ARWEAVE_LIVE_TX_IDS (comma separated) it fetches the transaction and its
// data from ARWEAVE_GATEWAY (default https://arweave.net), recomputes the
// data root from the data, and verifies the signature and id. It needs the
// network, so it is skipped unless the variable is set. The offline fixture
// in tx_test.go was produced by running it.
func TestAgainstRealTransactions(t *testing.T) {
	ids := os.Getenv("ARWEAVE_LIVE_TX_IDS")
	if ids == "" {
		t.Skip("set ARWEAVE_LIVE_TX_IDS to run against the network")
	}
	gateway := os.Getenv("ARWEAVE_GATEWAY")
	if gateway == "" {
		gateway = "https://arweave.net"
	}
	client := &http.Client{Timeout: 120 * time.Second}
	get := func(path string) []byte {
		resp, err := client.Get(gateway + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d, %v", path, resp.StatusCode, err)
		}
		return body
	}
	for _, id := range strings.Split(ids, ",") {
		id = strings.TrimSpace(id)
		t.Run(id, func(t *testing.T) {
			var tx Transaction
			if err := json.Unmarshal(get("/tx/"+id), &tx); err != nil {
				t.Fatal(err)
			}
			if err := tx.Verify(); err != nil {
				t.Fatalf("signature: %v", err)
			}
			data := get("/" + id)
			if strconv.Itoa(len(data)) != tx.DataSize {
				t.Fatalf("gateway served %d bytes, data_size is %s", len(data), tx.DataSize)
			}
			root := DataRoot(data)
			if got := b64.EncodeToString(root[:]); got != tx.DataRoot {
				t.Fatalf("data root %s, transaction has %s", got, tx.DataRoot)
			}
			t.Logf("verified: %s bytes, %d chunk(s), %d tags", tx.DataSize, len(chunkEnds(len(data))), len(tx.Tags))
		})
	}
}

// chunkFixture is what TestChunkPathsAgainstNetwork records for the offline
// test: a real transaction's root and size and the paths the network serves
// for its chunks (no data).
type chunkFixture struct {
	ID       string   `json:"id"`
	DataRoot string   `json:"data_root"`
	DataSize int      `json:"data_size"`
	Ends     []int    `json:"ends"`
	Paths    []string `json:"paths"`
}

// TestChunkPathsAgainstNetwork checks the chunk upload's cut and paths
// against transactions that were uploaded chunk by chunk and mined: for each
// id in ARWEAVE_LIVE_CHUNKED_TX_IDS it fetches the data, cuts it with
// UploadChunks, and compares the root with the transaction's and every path
// with the one the network serves for that chunk (GET /chunk/<offset>). With
// ARWEAVE_WRITE_FIXTURE set it writes testdata/real_chunk_paths.json, which
// TestRealChunkPaths reads.
func TestChunkPathsAgainstNetwork(t *testing.T) {
	ids := os.Getenv("ARWEAVE_LIVE_CHUNKED_TX_IDS")
	if ids == "" {
		t.Skip("set ARWEAVE_LIVE_CHUNKED_TX_IDS to run against the network")
	}
	gateway := os.Getenv("ARWEAVE_GATEWAY")
	if gateway == "" {
		gateway = "https://arweave.net"
	}
	client := &http.Client{Timeout: 180 * time.Second}
	get := func(path string) []byte {
		resp, err := client.Get(gateway + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status %d, %v", path, resp.StatusCode, err)
		}
		return body
	}
	var fixtures []chunkFixture
	for _, id := range strings.Split(ids, ",") {
		id = strings.TrimSpace(id)
		var tx Transaction
		if err := json.Unmarshal(get("/tx/"+id), &tx); err != nil {
			t.Fatal(err)
		}
		data := get("/" + id)
		if strconv.Itoa(len(data)) != tx.DataSize {
			t.Fatalf("%s: gateway served %d bytes, data_size is %s", id, len(data), tx.DataSize)
		}
		root, chunks := UploadChunks(data)
		if got := b64.EncodeToString(root[:]); got != tx.DataRoot {
			t.Fatalf("%s: data root %s, transaction has %s", id, got, tx.DataRoot)
		}
		var off struct {
			Offset string `json:"offset"`
		}
		if err := json.Unmarshal(get("/tx/"+id+"/offset"), &off); err != nil {
			t.Fatal(err)
		}
		last, err := strconv.ParseInt(off.Offset, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		first := last - int64(len(data)) + 1
		fx := chunkFixture{ID: id, DataRoot: tx.DataRoot, DataSize: len(data)}
		for _, ch := range chunks {
			var served struct {
				DataPath string `json:"data_path"`
			}
			if err := json.Unmarshal(get("/chunk/"+strconv.FormatInt(first+int64(ch.Start), 10)), &served); err != nil {
				t.Fatal(err)
			}
			if mine := b64.EncodeToString(ch.Path); mine != served.DataPath {
				t.Fatalf("%s: path of chunk [%d,%d) differs from the network's", id, ch.Start, ch.End)
			}
			fx.Ends = append(fx.Ends, ch.End)
			fx.Paths = append(fx.Paths, served.DataPath)
		}
		t.Logf("%s: %d bytes, %d chunks, root and every path match", id, len(data), len(chunks))
		fixtures = append(fixtures, fx)
	}
	if os.Getenv("ARWEAVE_WRITE_FIXTURE") != "" {
		raw, err := json.MarshalIndent(fixtures, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("testdata/real_chunk_paths.json", append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPostChunksAgainstNetwork checks the request PostChunks sends against a
// real node without spending anything: it fetches the data of a transaction
// that is already mined (ARWEAVE_LIVE_RESEED_TX_ID, one uploaded chunk by
// chunk) and sends its chunks again. A node takes a chunk of a data root it
// knows from anyone, so every request must come back accepted; a malformed
// body or a wrong path would be refused.
func TestPostChunksAgainstNetwork(t *testing.T) {
	id := os.Getenv("ARWEAVE_LIVE_RESEED_TX_ID")
	if id == "" {
		t.Skip("set ARWEAVE_LIVE_RESEED_TX_ID to run against the network")
	}
	gateway := os.Getenv("ARWEAVE_GATEWAY")
	if gateway == "" {
		gateway = "https://arweave.net"
	}
	c := NewClient(gateway)
	c.HTTP.Timeout = 180 * time.Second
	ctx := context.Background()
	tx, err := c.Header(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	size, err := strconv.ParseInt(tx.DataSize, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.DataTo(ctx, id, &buf, size); err != nil {
		t.Fatal(err)
	}
	if err := c.PostChunks(ctx, tx, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	// The same request with a chunk that is not the transaction's is refused.
	bad := append([]byte(nil), buf.Bytes()...)
	bad[0] ^= 1
	_, chunks := UploadChunks(bad)
	raw, err := json.Marshal(chunkBody{DataRoot: tx.DataRoot, DataSize: tx.DataSize,
		DataPath: b64.EncodeToString(chunks[0].Path), Offset: strconv.Itoa(chunks[0].End - 1),
		Chunk: b64.EncodeToString(bad[chunks[0].Start:chunks[0].End])})
	if err != nil {
		t.Fatal(err)
	}
	status, body, err := c.do(ctx, http.MethodPost, "/chunk", raw)
	if err != nil {
		t.Fatal(err)
	}
	if status == http.StatusOK {
		t.Fatalf("a chunk with a path of other data was accepted: %s", body)
	}
	t.Logf("%d bytes sent again in chunks, all accepted; a wrong chunk was refused with status %d: %s", buf.Len(), status, strings.TrimSpace(string(body)))
}
