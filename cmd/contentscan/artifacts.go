package main

import (
	"context"
	"encoding/json"
	"log"
	"net/url"
	"strings"
)

// x/artifact media (docs/content-scanning.md §5.1): the uri of every class,
// token and edition a viewer can see. Each is an ordinary URI subject, so
// its verdict is keyed by the address and the bytes fetched, wherever else
// the address appears; a client that knows the record's uri_hash shows the
// image only when that is the hash the scanners checked.

type artifactMetadata struct {
	URI string `json:"uri"`
}

type artifactClass struct {
	ID           string `json:"id"`
	URI          string `json:"uri"`
	TokenURIBase string `json:"token_uri_base"`
	TokenModel   string `json:"token_model"`
	NextTokenID  string `json:"next_token_id"`
}

type artifactToken struct {
	ID       string           `json:"id"`
	Metadata artifactMetadata `json:"metadata"`
}

// scannableURI reports whether the worker can fetch a URI at all. Anything
// else (a scheme this chain or a later one stores but no gateway serves) is
// left out, so it is not tried and logged on every poll.
func scannableURI(u string) bool {
	for _, p := range []string{"https://", "http://", "ar://", "ipfs://"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

// collectArtifacts lists the media addresses of x/artifact. The chain no
// longer hides artifact records; a release before that marked a hidden one
// withheld and blanked it, and such a record is still skipped here so the
// worker reads either release. A
// chain without the module answers the first query with an error; that is
// logged once per poll and the rest of the scan goes on.
func (w *Worker) collectArtifacts(ctx context.Context) []subject {
	var out []subject
	add := func(record, uri string) {
		if uri = strings.TrimSpace(uri); scannableURI(uri) {
			out = append(out, subject{kind: kindURI, record: record, uri: uri})
		}
	}

	var classes []artifactClass
	if err := pageAll(ctx, w.chain, "/sparkdream/artifact/v1/classes", func(raw json.RawMessage) (int, error) {
		var resp struct {
			Classes []struct {
				Class    artifactClass `json:"class"`
				Withheld bool          `json:"withheld"`
			} `json:"classes"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return 0, err
		}
		for _, c := range resp.Classes {
			if c.Withheld {
				continue
			}
			classes = append(classes, c.Class)
			add("artifact/class/"+c.Class.ID, c.Class.URI)
		}
		return len(resp.Classes), nil
	}); err != nil {
		log.Printf("contentscan: artifact classes: %v", err)
		return nil
	}

	for _, c := range classes {
		// Ids start at 1, so a class that has minted nothing has nothing to list.
		if c.NextTokenID == "" || c.NextTokenID == "0" || c.NextTokenID == "1" {
			continue
		}
		id := url.PathEscape(c.ID)
		base := strings.TrimSpace(c.TokenURIBase)
		if c.TokenModel == "TOKEN_MODEL_EDITIONS" {
			if err := pageAll(ctx, w.chain, "/sparkdream/artifact/v1/editions/"+id, func(raw json.RawMessage) (int, error) {
				var resp struct {
					Editions []struct {
						Edition  artifactToken `json:"edition"`
						Withheld bool          `json:"withheld"`
					} `json:"editions"`
				}
				if err := json.Unmarshal(raw, &resp); err != nil {
					return 0, err
				}
				for _, e := range resp.Editions {
					if !e.Withheld {
						add("artifact/edition/"+c.ID+"/"+e.Edition.ID, e.Edition.Metadata.URI)
					}
				}
				return len(resp.Editions), nil
			}); err != nil {
				log.Printf("contentscan: editions of artifact class %s: %v", c.ID, err)
			}
			continue
		}
		if err := pageAll(ctx, w.chain, "/sparkdream/artifact/v1/tokens/"+id, func(raw json.RawMessage) (int, error) {
			var resp struct {
				Tokens []struct {
					Token     artifactToken    `json:"token"`
					Withheld  bool             `json:"withheld"`
					Displayed artifactMetadata `json:"displayed_metadata"`
				} `json:"tokens"`
			}
			if err := json.Unmarshal(raw, &resp); err != nil {
				return 0, err
			}
			for _, t := range resp.Tokens {
				if t.Withheld {
					continue
				}
				rec := "artifact/token/" + c.ID + "/" + t.Token.ID
				// What viewers are shown (a schedule, an accepted media
				// version or a renderer may differ from what is stored),
				// then what is stored.
				shown, stored := strings.TrimSpace(t.Displayed.URI), strings.TrimSpace(t.Token.Metadata.URI)
				add(rec, shown)
				if stored != shown {
					add(rec, stored)
				}
				// A token without media of its own uses the class's base + id.
				if shown == "" && stored == "" && base != "" {
					add(rec, base+t.Token.ID)
				}
			}
			return len(resp.Tokens), nil
		}); err != nil {
			log.Printf("contentscan: tokens of artifact class %s: %v", c.ID, err)
		}
	}
	return out
}
