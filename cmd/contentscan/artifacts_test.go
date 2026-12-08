package main

import (
	"context"
	"sort"
	"testing"
)

func TestCollectArtifacts(t *testing.T) {
	chain := &fakeChain{routes: map[string]string{
		"/sparkdream/artifact/v1/classes": `{"classes":[
			{"class":{"id":"1","uri":"ar://phoenixcover","token_uri_base":"https://aurora.example/t/","next_token_id":"4"},"withheld":false},
			{"class":{"id":"2","uri":"https://aurora.example/hidden.png","next_token_id":"2"},"withheld":true},
			{"class":{"id":"3","uri":"","next_token_id":"1"},"withheld":false},
			{"class":{"id":"4","uri":"inscription:7","token_model":"TOKEN_MODEL_EDITIONS","next_token_id":"3"},"withheld":false}]}`,
		"/sparkdream/artifact/v1/tokens/1": `{"tokens":[
			{"token":{"id":"1","metadata":{"uri":"ar://zenithone"}},"displayed_metadata":{"uri":"ar://zenithone"}},
			{"token":{"id":"2","metadata":{"uri":"ar://stored"}},"displayed_metadata":{"uri":"ar://shown"}},
			{"token":{"id":"3","metadata":{"uri":""}},"displayed_metadata":{"uri":""}},
			{"token":{"id":"9","metadata":{"uri":"https://aurora.example/withheld.png"}},"withheld":true}]}`,
		"/sparkdream/artifact/v1/editions/4": `{"editions":[
			{"edition":{"id":"1","metadata":{"uri":"https://aurora.example/e1.png"}}},
			{"edition":{"id":"2","metadata":{"uri":"https://aurora.example/e2.png"}},"withheld":true}]}`,
	}}
	w := &Worker{chain: chain}
	var got []string
	for _, s := range w.collectArtifacts(context.Background()) {
		if s.kind != kindURI {
			t.Fatalf("artifact media must be a URI subject: %+v", s)
		}
		got = append(got, s.record+" "+s.uri)
	}
	sort.Strings(got)
	want := []string{
		"artifact/class/1 ar://phoenixcover",
		"artifact/edition/4/1 https://aurora.example/e1.png",
		"artifact/token/1/1 ar://zenithone",
		"artifact/token/1/2 ar://shown",
		"artifact/token/1/2 ar://stored",
		"artifact/token/1/3 https://aurora.example/t/3",
	}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("subject %d: got %q, want %q", i, got[i], want[i])
		}
	}

	// A chain without the module: logged, and nothing to scan.
	if out := (&Worker{chain: &fakeChain{routes: map[string]string{}}}).collectArtifacts(context.Background()); out != nil {
		t.Fatalf("want no subjects without the module, got %+v", out)
	}
}

func TestFedAttachmentURIs(t *testing.T) {
	meta := func(s string) string { return b64([]byte(s)) }
	atts := `{"hash_rule":"ap-canonical-v2","attachments":[
		{"media_type":"image/png","name":"a phoenix","url":"https://aurora.example/media/1.png","digest":"sha256:aa"},
		{"media_type":"video/mp4","url":"https://aurora.example/media/2.mp4","digest":"sha256:bb"},
		{"media_type":"image/jpeg","name":"too large to attest","digest":"oversize"},
		{"media_type":"","url":"https://aurora.example/media/3"},
		{"media_type":"image/png","url":"ftp://aurora.example/x.png"}]}`
	got := fedAttachmentURIs(fedContent{ID: "5", Status: "FEDERATED_CONTENT_STATUS_ACTIVE", ProtocolMetadata: meta(atts)})
	want := []string{"https://aurora.example/media/1.png", "https://aurora.example/media/3"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, st := range []string{"FEDERATED_CONTENT_STATUS_HIDDEN", "FEDERATED_CONTENT_STATUS_REJECTED"} {
		if out := fedAttachmentURIs(fedContent{Status: st, ProtocolMetadata: meta(atts)}); out != nil {
			t.Fatalf("%s: %q", st, out)
		}
	}
	for _, bad := range []string{"", "not base64!", meta("not json"), meta(`{"attachments":"x"}`), meta(`{}`)} {
		if out := fedAttachmentURIs(fedContent{ProtocolMetadata: bad}); out != nil {
			t.Fatalf("%q: %q", bad, out)
		}
	}
}
