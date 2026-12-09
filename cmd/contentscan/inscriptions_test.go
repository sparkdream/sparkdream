package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"sparkdream/tools/contentscan"
)

// The worker judges every inscription, by the bytes the body query returns:
// once, keyed by the record and its hash. It signs nothing for bytes that do
// not match the record or that its node does not serve, and carries on
// against a chain that has no inscriptions.
func TestWorkerInscriptions(t *testing.T) {
	good := profilePNG(t, 10, 255)
	bad := profilePNG(t, 20, 255) // on the takedown list
	tampered := profilePNG(t, 30, 255)
	withheld := profilePNG(t, 40, 255) // on the node's own takedown list
	hash := contentscan.SHA256Hex

	record := func(id string, data []byte) string {
		return fmt.Sprintf(`{"id":%q,"content_type":"image/png","hash":%q}`, id, hash(data))
	}
	body := func(data []byte) string {
		return `{"data":"` + base64.StdEncoding.EncodeToString(data) + `","content_type":"image/png"}`
	}
	routes := map[string]string{
		"/cosmos/base/tendermint/v1beta1/blocks/latest":    `{"block":{"header":{"height":"900"}}}`,
		"/sparkdream/blog/v1/list_post":                    `{"post":[]}`,
		"/sparkdream/forum/v1/post":                        `{"post":[]}`,
		"/sparkdream/federation/v1/list_federated_content": `{"content":[]}`,
		"/sparkdream/collect/v1/public_collections":        `{"collections":[]}`,
		"/sparkdream/artifact/v1/inscriptions": `{"inscriptions":[` +
			record("1", good) + "," +
			record("2", bad) + "," +
			record("3", tampered) + "," +
			record("4", withheld) + `]}`,
		"/sparkdream/artifact/v1/inscription_body/1": body(good),
		"/sparkdream/artifact/v1/inscription_body/2": body(bad),
		// The node serves other bytes than the record names.
		"/sparkdream/artifact/v1/inscription_body/3": body(good),
		"/sparkdream/artifact/v1/inscription_body/4": `{"content_type":"image/png","hash":"` + hash(withheld) + `","withheld":true}`,
	}
	chain := &fakeChain{routes: routes}

	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{9}, 32))
	dir := t.TempDir()
	feed, err := contentscan.OpenFeed(filepath.Join(dir, "feed"), "sprkdrm1aurora", b64(key.Public().(ed25519.PublicKey)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	w := &Worker{
		cfg: Config{ChainID: "sparkdream-1", URITTL: 720 * time.Hour, MaxFetchBytes: 1 << 20, Artifacts: true,
			StateFile: filepath.Join(dir, "state.json")},
		chain: chain, feed: feed, key: key, operator: "sprkdrm1aurora",
		now:  func() time.Time { return now },
		done: map[string]time.Time{},
		detector: contentscan.Detector{
			Takedown:   contentscan.NewHashList(map[string]string{hash(bad): contentscan.CategoryIllegal}),
			Classifier: classifierFunc(func(contentscan.Blob) map[string]float64 { return map[string]float64{"sexual": 0.1} }),
			Ruleset:    contentscan.Ruleset{Version: "test", Thresholds: map[string]float64{"sexual": 0.8, "minor": 0.6}},
		},
		fetch: func(_ context.Context, u string) ([]byte, error) { return nil, fmt.Errorf("unreachable %s", u) },
	}
	if err := w.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	atts, err := contentscan.ReadSegments(filepath.Join(dir, "feed", "segments"))
	if err != nil {
		t.Fatal(err)
	}
	if len(atts) != 2 {
		t.Fatalf("want verdicts for inscriptions 1 and 2 only, got %d: %+v", len(atts), atts)
	}
	byRecord := map[string]contentscan.Attestation{}
	for _, a := range atts {
		byRecord[a.Subject.Record] = a
	}
	a1 := byRecord["artifact/inscription/1"]
	if a1.Verdict != contentscan.VerdictClean || a1.Subject.SHA256 != hash(good) || a1.Subject.ChainID != "sparkdream-1" ||
		!a1.ExpiresAt.IsZero() || a1.Subject.URI != "" {
		t.Fatalf("clean inscription verdict: %+v", a1)
	}
	if a2 := byRecord["artifact/inscription/2"]; a2.Verdict != contentscan.VerdictRemoved || a2.Subject.SHA256 != hash(bad) {
		t.Fatalf("takedown-listed inscription: %+v", a2)
	}

	// An inscription never changes: a second poll issues nothing new.
	if err := w.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if again, _ := contentscan.ReadSegments(filepath.Join(dir, "feed", "segments")); len(again) != 2 {
		t.Fatalf("re-issued verdicts: %d", len(again))
	}

	// A worker with no classifier can clear nothing, so it reads each body
	// once and then leaves it alone instead of downloading it on every poll.
	const body1 = "/sparkdream/artifact/v1/inscription_body/1"
	w.done, w.skip, chain.gets = map[string]time.Time{}, nil, nil
	w.detector.Classifier = nil
	for i := 0; i < 3; i++ {
		if err := w.poll(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if chain.gets[body1] != 1 {
		t.Fatalf("an unjudgeable inscription was fetched %d times in 3 polls, want 1", chain.gets[body1])
	}

	// With x/artifact scanning off, inscriptions are not listed at all.
	w.cfg.Artifacts, chain.gets = false, nil
	if err := w.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := chain.gets["/sparkdream/artifact/v1/inscriptions"]; n != 0 {
		t.Fatalf("inscriptions listed %d times with CS_ARTIFACTS off", n)
	}
	w.cfg.Artifacts = true

	// A chain without inscriptions (before its upgrade) does not stop the scan.
	delete(routes, "/sparkdream/artifact/v1/inscriptions")
	if err := w.poll(context.Background()); err != nil {
		t.Fatalf("poll against a chain without inscriptions: %v", err)
	}
}
