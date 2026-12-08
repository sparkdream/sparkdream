package main

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// rescanPath is where the operator's own site asks for an address to be
// checked again before its verdict would lapse (CS_PRECHECK_TOKEN). The file
// at an https:// address can change; its verdict lasts CS_URI_TTL, and until
// the next scan clients go on showing the file that was cleared.
const rescanPath = "/rescan"

const (
	// One address is rescanned on request at most this often.
	rescanMinInterval = 30 * time.Minute
	// Requests waiting for the next poll; more are refused.
	rescanMaxPending = 200
	rescanMaxURI     = 2048
)

// rescanQueue holds the addresses asked for since the last poll. A request
// only makes the worker forget that it has judged the address: the address is
// fetched again only if a record on chain still shows it, so the endpoint
// can never make the worker fetch something the chain does not name.
type rescanQueue struct {
	mu      sync.Mutex
	pending map[string]bool
	last    map[string]time.Time
	now     func() time.Time
}

func newRescanQueue(now func() time.Time) *rescanQueue {
	return &rescanQueue{pending: map[string]bool{}, last: map[string]time.Time{}, now: now}
}

// request queues one address. wait is how long until it may be asked for
// again when it was refused for being asked too soon.
func (q *rescanQueue) request(uri string) (accepted bool, wait time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	if q.pending[uri] {
		return true, 0
	}
	if at, ok := q.last[uri]; ok && now.Sub(at) < rescanMinInterval {
		return false, rescanMinInterval - now.Sub(at)
	}
	if len(q.pending) >= rescanMaxPending {
		return false, time.Minute
	}
	for u, at := range q.last {
		if now.Sub(at) >= rescanMinInterval {
			delete(q.last, u)
		}
	}
	q.pending[uri] = true
	q.last[uri] = now
	return true, 0
}

// drain returns and clears the waiting addresses.
func (q *rescanQueue) drain() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]string, 0, len(q.pending))
	for u := range q.pending {
		out = append(out, u)
	}
	q.pending = map[string]bool{}
	return out
}

type rescanResult struct {
	Accepted   bool   `json:"accepted"`
	RetryAfter int    `json:"retry_after,omitempty"` // seconds
	Error      string `json:"error,omitempty"`
}

// rescanHandler takes {"uri":"https://..."} with the shared token. Only
// http(s) addresses are taken: an ipfs:// or ar:// address names its bytes,
// so there is nothing new to find at one.
func rescanHandler(q *rescanQueue, token string) http.Handler {
	reply := func(w http.ResponseWriter, status int, res rescanResult) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if res.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(res.RetryAfter))
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(res)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			reply(w, http.StatusMethodNotAllowed, rescanResult{Error: "method not allowed"})
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			reply(w, http.StatusUnauthorized, rescanResult{Error: "unauthorized"})
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2*rescanMaxURI))
		var req struct {
			URI string `json:"uri"`
		}
		if err != nil || json.Unmarshal(raw, &req) != nil {
			reply(w, http.StatusBadRequest, rescanResult{Error: "body must be {\"uri\": \"https://...\"}"})
			return
		}
		if len(req.URI) > rescanMaxURI || !(strings.HasPrefix(req.URI, "https://") || strings.HasPrefix(req.URI, "http://")) {
			reply(w, http.StatusBadRequest, rescanResult{Error: "only http(s) addresses are checked again"})
			return
		}
		ok, wait := q.request(req.URI)
		if !ok {
			reply(w, http.StatusTooManyRequests, rescanResult{RetryAfter: int(wait/time.Second) + 1, Error: "asked too recently"})
			return
		}
		reply(w, http.StatusAccepted, rescanResult{Accepted: true})
	})
}
