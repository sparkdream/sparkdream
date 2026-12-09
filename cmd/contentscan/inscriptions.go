package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"

	"sparkdream/tools/contentscan"
)

// kindInscription is an x/artifact inscription: an image file stored on
// chain (docs/x-artifact-spec.md §7.28, docs/content-scanning.md §3.1). The
// subject is the inscription record and the verdict is keyed by its hash,
// which never changes: an inscription is immutable, so it is judged once.
const kindInscription = "inscription"

type inscription struct {
	ID          string `json:"id"`
	ContentType string `json:"content_type"`
	Hash        string `json:"hash"`
}

// errInscriptionWithheld means the node this worker reads from does not
// serve the bytes: its operator lists the file in the node's own takedown
// list. The chain itself never withholds an inscription, so a worker that
// should judge every file reads from a node without such a list.
var errInscriptionWithheld = errors.New("inscription is withheld by the node")

// collectInscriptions lists every inscription: the chain keeps them all for
// good. A chain without inscriptions answers the query
// with an error; it is logged and the rest of the scan goes on.
func (w *Worker) collectInscriptions(ctx context.Context) []subject {
	var out []subject
	if err := pageAll(ctx, w.chain, "/sparkdream/artifact/v1/inscriptions", func(raw json.RawMessage) (int, error) {
		var resp struct {
			Inscriptions []inscription `json:"inscriptions"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return 0, err
		}
		for _, in := range resp.Inscriptions {
			if len(in.Hash) != 64 {
				continue
			}
			out = append(out, subject{
				kind: kindInscription, record: "artifact/inscription/" + in.ID,
				contentType: in.ContentType, wantSHA256: in.Hash,
				bodyPath: "/sparkdream/artifact/v1/inscription_body/" + url.PathEscape(in.ID),
			})
		}
		return len(resp.Inscriptions), nil
	}); err != nil {
		log.Printf("contentscan: inscriptions: %v", err)
	}
	return out
}

// judgeInscription reads an inscription's bytes from the chain and judges
// them. The bytes must hash to the record's hash, and must be inside the
// file profile the chain enforced when they were inscribed, so that the
// pixels judged here are the pixels a viewer sees; anything else gets no
// verdict.
func (w *Worker) judgeInscription(ctx context.Context, s subject, a contentscan.Attestation) (contentscan.Attestation, error) {
	var resp struct {
		Data     string `json:"data"`
		Withheld bool   `json:"withheld"`
	}
	if err := w.chain.GetJSON(ctx, s.bodyPath, &resp); err != nil {
		return a, err
	}
	if resp.Withheld || resp.Data == "" {
		return a, errInscriptionWithheld
	}
	data, err := base64.StdEncoding.DecodeString(resp.Data)
	if err != nil {
		return a, fmt.Errorf("inscription body is not base64: %w", err)
	}
	if contentscan.SHA256Hex(data) != s.wantSHA256 {
		return a, errors.New("inscription body does not match the record's hash")
	}
	if err := contentscan.FileProfile(s.contentType, data); err != nil {
		return a, fmt.Errorf("%w: %v", contentscan.ErrUnsupportedMedia, err)
	}
	a.Subject.SHA256 = s.wantSHA256
	a.Verdict, a.Category, err = w.detector.Judge(ctx, []contentscan.Blob{{Data: data, MediaType: s.contentType, Source: "inscription"}})
	return a, err
}
