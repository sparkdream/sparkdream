package arweave

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strconv"
	"strings"
)

// Chunk upload: data too large to send inside a transaction is sent after
// it, one chunk at a time, each with the merkle path that proves the chunk
// belongs to the transaction's data root. The node checks every path against
// the root in the signed header; it never recomputes the root itself, so the
// cut used here (uploadChunkEnds) need not be the one of inline data.

// minChunkSize is the smallest tail a chunk upload leaves on its own. A
// smaller one is evened out with the chunk before it: nodes refuse a chunk
// that is small next to its proof.
const minChunkSize = 32 * 1024

// uploadChunkEnds returns the end offset of each chunk of n bytes of data as
// a chunk upload cuts it: 256 KiB chunks, except that a tail under 32 KiB is
// evened out with the chunk before it (the two share what is left, the first
// taking the odd byte). As in chunkEnds, a final chunk is always appended,
// even an empty one: the root includes it, the upload does not send it.
func uploadChunkEnds(n int) []int {
	var ends []int
	cursor, rest := 0, n
	for rest >= maxChunkSize {
		size := maxChunkSize
		if next := rest - maxChunkSize; next > 0 && next < minChunkSize {
			size = (rest + 1) / 2
		}
		cursor += size
		rest -= size
		ends = append(ends, cursor)
	}
	return append(ends, cursor+rest)
}

// Chunk is one piece of a chunk upload: the bytes [Start, End) of the data
// and the path proving them against the data root.
type Chunk struct {
	Start, End int
	Path       []byte
}

type proofNode struct {
	id          [32]byte
	max         int
	dataHash    [32]byte // leaves
	left, right *proofNode
}

// UploadChunks cuts data for a chunk upload and returns its data root and
// the chunks to send, in order. An empty final chunk is part of the root but
// not of the result.
func UploadChunks(data []byte) ([32]byte, []Chunk) {
	var layer []*proofNode
	start := 0
	var bounds [][2]int
	for _, end := range uploadChunkEnds(len(data)) {
		dataHash := sha256.Sum256(data[start:end])
		a := sha256.Sum256(dataHash[:])
		b := sha256.Sum256(note32(end))
		layer = append(layer, &proofNode{id: hashAll(a[:], b[:]), max: end, dataHash: dataHash})
		bounds = append(bounds, [2]int{start, end})
		start = end
	}
	for len(layer) > 1 {
		var next []*proofNode
		for i := 0; i < len(layer); i += 2 {
			if i+1 == len(layer) {
				next = append(next, layer[i])
				break
			}
			l, r := layer[i], layer[i+1]
			a := sha256.Sum256(l.id[:])
			b := sha256.Sum256(r.id[:])
			c := sha256.Sum256(note32(l.max))
			next = append(next, &proofNode{id: hashAll(a[:], b[:], c[:]), max: r.max, left: l, right: r})
		}
		layer = next
	}
	root := layer[0]

	// Leaves are reached left to right, so the paths come out in data order.
	var paths [][]byte
	var walk func(n *proofNode, prefix []byte)
	walk = func(n *proofNode, prefix []byte) {
		if n.left == nil {
			p := append(append([]byte(nil), prefix...), n.dataHash[:]...)
			paths = append(paths, append(p, note32(n.max)...))
			return
		}
		p := append(append([]byte(nil), prefix...), n.left.id[:]...)
		p = append(p, n.right.id[:]...)
		p = append(p, note32(n.left.max)...)
		walk(n.left, p)
		walk(n.right, p)
	}
	walk(root, nil)

	chunks := make([]Chunk, 0, len(bounds))
	for i, b := range bounds {
		if b[0] == b[1] && len(data) > 0 {
			continue // the empty final chunk
		}
		chunks = append(chunks, Chunk{Start: b[0], End: b[1], Path: paths[i]})
	}
	return root.id, chunks
}

func noteInt(b []byte) (int, bool) {
	n := new(big.Int).SetBytes(b)
	if !n.IsInt64() || n.Int64() > int64(^uint(0)>>1) {
		return 0, false
	}
	return int(n.Int64()), true
}

// ValidatePath checks a chunk's path against a data root, the way a node
// does. size is the transaction's data size and offset any byte offset
// inside the chunk. It returns the chunk's bounds [start, end) and the hash
// its bytes must have.
func ValidatePath(root [32]byte, size, offset int, path []byte) (start, end int, dataHash [32]byte, err error) {
	bad := errors.New("arweave: the path does not prove the chunk")
	if size <= 0 || offset < 0 {
		return 0, 0, dataHash, bad
	}
	if offset >= size {
		offset = size - 1
	}
	id, left, right := root, 0, size
	for len(path) > 64 {
		if len(path) < 96 {
			return 0, 0, dataHash, bad
		}
		l, r, note := path[:32], path[32:64], path[64:96]
		a := sha256.Sum256(l)
		b := sha256.Sum256(r)
		c := sha256.Sum256(note)
		if hashAll(a[:], b[:], c[:]) != id {
			return 0, 0, dataHash, bad
		}
		split, ok := noteInt(note)
		if !ok {
			return 0, 0, dataHash, bad
		}
		if offset < split {
			copy(id[:], l)
			right = min(right, split)
		} else {
			copy(id[:], r)
			left = max(left, split)
		}
		path = path[96:]
	}
	if len(path) != 64 {
		return 0, 0, dataHash, bad
	}
	a := sha256.Sum256(path[:32])
	b := sha256.Sum256(path[32:])
	if hashAll(a[:], b[:]) != id {
		return 0, 0, dataHash, bad
	}
	if leafEnd, ok := noteInt(path[32:]); !ok || leafEnd != right || left >= right {
		return 0, 0, dataHash, bad
	}
	copy(dataHash[:], path[:32])
	return left, right, dataHash, nil
}

// NewChunkedTx builds an unsigned transaction whose data is sent after it
// with Client.PostChunks. There is no size limit. anchor and reward are as
// in NewDataTx. The chunks returned are the ones to send for data.
func NewChunkedTx(data []byte, tags []Tag, anchor, reward string) (*Transaction, []Chunk, error) {
	if len(data) == 0 {
		return nil, nil, errors.New("arweave: no data")
	}
	if tags == nil {
		tags = []Tag{}
	}
	root, chunks := UploadChunks(data)
	return &Transaction{
		Format:   2,
		LastTx:   anchor,
		Tags:     tags,
		Target:   "",
		Quantity: "0",
		Data:     "",
		DataSize: strconv.Itoa(len(data)),
		DataRoot: b64.EncodeToString(root[:]),
		Reward:   reward,
	}, chunks, nil
}

// chunkBody is the JSON a node takes at POST /chunk.
type chunkBody struct {
	DataRoot string `json:"data_root"`
	DataSize string `json:"data_size"`
	DataPath string `json:"data_path"`
	Offset   string `json:"offset"`
	Chunk    string `json:"chunk"`
}

// PostChunks sends the data of a transaction built with NewChunkedTx, after
// its header was accepted (Submit). It checks first that data is the data
// the header commits to. Sending a chunk the node already has is not an
// error, so the whole call is safe to repeat.
func (c *Client) PostChunks(ctx context.Context, tx *Transaction, data []byte) error {
	root, chunks := UploadChunks(data)
	if b64.EncodeToString(root[:]) != tx.DataRoot || strconv.Itoa(len(data)) != tx.DataSize {
		return fmt.Errorf("arweave: the data is not the data of transaction %s", tx.ID)
	}
	for _, ch := range chunks {
		raw, err := json.Marshal(chunkBody{
			DataRoot: tx.DataRoot,
			DataSize: tx.DataSize,
			DataPath: b64.EncodeToString(ch.Path),
			Offset:   strconv.Itoa(ch.End - 1),
			Chunk:    b64.EncodeToString(data[ch.Start:ch.End]),
		})
		if err != nil {
			return err
		}
		status, body, err := c.do(ctx, http.MethodPost, "/chunk", raw)
		if err != nil {
			return fmt.Errorf("arweave: chunk ending at %d of %s: %w", ch.End, tx.ID, err)
		}
		if status != http.StatusOK {
			msg := strings.TrimSpace(string(body))
			if len(msg) > 200 {
				msg = msg[:200]
			}
			return fmt.Errorf("arweave: chunk ending at %d of %s: status %d: %s", ch.End, tx.ID, status, msg)
		}
	}
	return nil
}
