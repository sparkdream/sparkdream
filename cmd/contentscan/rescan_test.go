package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sparkdream/tools/contentscan"
)

func TestRescanHandler(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	q := newRescanQueue(func() time.Time { return now })
	token := strings.Repeat("k", 32)
	h := rescanHandler(q, token)
	call := func(method, auth, body string) (int, rescanResult) {
		req := httptest.NewRequest(method, rescanPath, strings.NewReader(body))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var res rescanResult
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return rec.Code, res
	}
	ok := `{"uri":"https://aurora.example/a.png"}`
	if code, _ := call(http.MethodGet, "Bearer "+token, ok); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", code)
	}
	if code, _ := call(http.MethodPost, "Bearer wrong", ok); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", code)
	}
	for _, bad := range []string{`{"uri":"ipfs://bafyphoenix"}`, `{"uri":"ar://zenith"}`, `{"uri":"file:///etc/passwd"}`, `{}`, `not json`,
		`{"uri":"https://aurora.example/` + strings.Repeat("a", rescanMaxURI) + `"}`} {
		if code, _ := call(http.MethodPost, "Bearer "+token, bad); code != http.StatusBadRequest {
			t.Fatalf("%.40s: %d", bad, code)
		}
	}
	if code, res := call(http.MethodPost, "Bearer "+token, ok); code != http.StatusAccepted || !res.Accepted {
		t.Fatalf("first request: %d %+v", code, res)
	}
	// Asked again while it waits: still accepted, queued once.
	if code, _ := call(http.MethodPost, "Bearer "+token, ok); code != http.StatusAccepted {
		t.Fatalf("repeat while pending: %d", code)
	}
	if got := q.drain(); len(got) != 1 || got[0] != "https://aurora.example/a.png" {
		t.Fatalf("drain: %v", got)
	}
	// Asked again soon after it was taken: refused, with when to come back.
	if code, res := call(http.MethodPost, "Bearer "+token, ok); code != http.StatusTooManyRequests || res.RetryAfter <= 0 {
		t.Fatalf("too soon: %d %+v", code, res)
	}
	now = now.Add(rescanMinInterval)
	if code, _ := call(http.MethodPost, "Bearer "+token, ok); code != http.StatusAccepted {
		t.Fatalf("after the interval: %d", code)
	}
	// A full queue refuses new addresses.
	q.drain()
	for i := 0; i < rescanMaxPending; i++ {
		if a, _ := q.request(fmt.Sprintf("https://aurora.example/%d.png", i)); !a {
			t.Fatalf("request %d refused", i)
		}
	}
	if a, _ := q.request("https://aurora.example/one-more.png"); a {
		t.Fatal("accepted past the queue cap")
	}
}

// A rescan request makes the worker judge an address again, and only an
// address the chain still shows.
func TestRescanRejudges(t *testing.T) {
	first := []byte("\x89PNG\r\n\x1a\nphoenix")
	second := []byte("\x89PNG\r\n\x1a\naurora")
	const uri = "https://aurora.example/cover.png"
	chain := &fakeChain{routes: map[string]string{
		"/cosmos/base/tendermint/v1beta1/blocks/latest":    `{"block":{"header":{"height":"700"}}}`,
		"/sparkdream/blog/v1/list_post":                    `{"post":[]}`,
		"/sparkdream/forum/v1/post":                        `{"post":[]}`,
		"/sparkdream/federation/v1/list_federated_content": `{"content":[]}`,
		"/sparkdream/collect/v1/public_collections":        `{"collections":[{"id":"4","cover_uri":"` + uri + `"}]}`,
		"/sparkdream/collect/v1/items/4":                   `{"items":[]}`,
	}}
	served := first
	var fetches []string
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))
	dir := t.TempDir()
	feed, err := contentscan.OpenFeed(filepath.Join(dir, "feed"), "sprkdrm1zenith", b64(key.Public().(ed25519.PublicKey)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	w := &Worker{
		cfg:   Config{ChainID: "sparkdream-1", URITTL: 720 * time.Hour, MaxFetchBytes: 1 << 20},
		chain: chain, feed: feed, key: key, operator: "sprkdrm1zenith",
		now:     func() time.Time { return now },
		done:    map[string]time.Time{},
		rescans: newRescanQueue(func() time.Time { return now }),
		detector: contentscan.Detector{
			Classifier: classifierFunc(func(contentscan.Blob) map[string]float64 { return map[string]float64{"sexual": 0.1} }),
			Ruleset:    contentscan.Ruleset{Version: "test", Thresholds: map[string]float64{"sexual": 0.8, "minor": 0.6}},
		},
		fetch: func(_ context.Context, u string) ([]byte, error) {
			fetches = append(fetches, u)
			if u != uri {
				return nil, fmt.Errorf("unexpected fetch %s", u)
			}
			return served, nil
		},
	}
	verdicts := func() []contentscan.Attestation {
		atts, err := contentscan.ReadSegments(filepath.Join(dir, "feed", "segments"))
		if err != nil {
			t.Fatal(err)
		}
		return atts
	}
	poll := func() {
		if err := w.poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	poll()
	served = second // the host swaps the file
	now = now.Add(time.Minute)
	poll()
	if atts := verdicts(); len(atts) != 1 || atts[0].Subject.SHA256 != contentscan.SHA256Hex(first) {
		t.Fatalf("without a request the address is judged once: %+v", atts)
	}

	// An address the chain does not show is forgotten, never fetched.
	w.rescans.request("https://zenith.example/elsewhere.png")
	w.rescans.request(uri)
	now = now.Add(time.Minute)
	poll()
	atts := verdicts()
	if len(atts) != 2 || atts[1].Subject.URI != uri || atts[1].Subject.SHA256 != contentscan.SHA256Hex(second) {
		t.Fatalf("want a second verdict for the new file: %+v", atts)
	}
	if !atts[1].IssuedAt.After(atts[0].IssuedAt) {
		t.Fatal("the new verdict must be later, so that it replaces the old one for clients")
	}
	if len(fetches) != 2 {
		t.Fatalf("fetches: %v", fetches)
	}
	now = now.Add(time.Minute)
	poll()
	if len(verdicts()) != 2 {
		t.Fatal("judged again without a new request")
	}
}
