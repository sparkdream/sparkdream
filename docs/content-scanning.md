# Content Scanning: Media Labels, Scanner Verdicts and Operator Rewards

Status: **chain side of every phase implemented (§14 maps the code); reference worker in `cmd/contentscan`; client integration lives in sparkdream-ui.** Supersedes the "content gateway" proxy design that sparkdream-ui 1.0.82 integrated against (see [Migration from the gateway contract](#10-migration-from-the-gateway-contract)).

## 1. Problem

Spark Dream content is public and permanent. Anyone can run a frontend that reads it, and some of what gets posted will be abusive: illegal media, spam, material a frontend operator cannot legally serve. Three facts shape the design:

- **Filtering cannot be enforced.** Independent operators read the chain directly. Any filter binds only the frontends that opt in, so the design serves willing operators and does not pretend otherwise. The only moderation that binds everyone is the onchain kind (`*_STATUS_HIDDEN`).
- **Media is where the risk is, and some of it is onchain.** Bodies can carry inline `data:` URIs or compressed blobs, and they arrive with the record in every query response, before any client-side check can run. Off-chain references (IPFS, Arweave, Filecoin, Jackal, collection URIs) are safer only because the client controls the fetch.
- **Hash lists are not enough.** Generative models can produce unlimited novel abuse material, which no list of known hashes will match. First detection needs a classifier.

## 2. Overview

```
            ┌──────────────────────────── chain ────────────────────────────┐
  author ──►│ Msg handler labels media (no decompression, no URL parsing)   │
            │ queries return metadata; flagged bodies only via body query   │
            │ x/service: content-scanner operators, bonds, checkpoints, pay │
            └──────────────┬────────────────────────────────▲───────────────┘
                           │ reads blocks                    │ checkpoint (height, root)
                           ▼                                 │
               scanner workers (independent, any host) ──────┘
                           │ publish signed verdict lists
                           ▼
               static hosting / mirrors / anyone's merged file
                           │
                           ▼
          client: show plain text at once; fetch media, flagged bodies
          and links only after the combined verdict says clean
```

Four parts:

1. **Chain media labels** (§3). The chain labels every content record at write time and withholds flagged bodies from list and show queries.
2. **Scanner workers and the verdict feed** (§4, §5). Workers follow the chain, check flagged content and external URIs, and publish signed verdicts. No request from a reader ever goes through a scanner.
3. **Client behavior** (§6). Clients combine the verdicts of trusted workers and fetch only what has cleared.
4. **Operators and rewards** (§8). Workers are `x/service` operators: bonded, paid through commons, slashable.

## 3. Chain: media labels

### 3.1. Rules

The chain labels content from information it already has, plus one cheap, deterministic scan of uncompressed text. It **never decompresses** `GZIP`/`ZSTD` bodies and **never parses or fetches external links**. Those are the scanner's job.

New in `common/v1`:

```proto
// MediaFlag bits, OR-ed into a record's media_flags.
enum MediaFlag {
  MEDIA_FLAG_NONE         = 0;
  MEDIA_FLAG_INLINE_DATA  = 1; // a text body contains a data URI (§3.2)
  MEDIA_FLAG_COMPRESSED   = 2; // content_type is GZIP or ZSTD; never inspected
  MEDIA_FLAG_OFFCHAIN_REF = 4; // content_type is IPFS / ARWEAVE / FILECOIN / JACKAL
  MEDIA_FLAG_EXTERNAL_URI = 8; // a structured URI field is set (collect items, collections)
}
```

| Record | Labelled from | Flags |
|---|---|---|
| blog `Post`, blog `Reply`, forum `Post` with `TEXT` / `MARKDOWN` / `HTML` | data URI scan of `body` / `content` (§3.2) | `INLINE_DATA` or none |
| same records with `GZIP` / `ZSTD` | `content_type` only | `COMPRESSED` |
| same records with `IPFS` / `ARWEAVE` / `FILECOIN` / `JACKAL` | `content_type` only | `OFFCHAIN_REF` |
| collect `Item` | `image_uri` set, `reference_type` is `LINK` or `NFT` | `EXTERNAL_URI` |
| collect `Collection` | `cover_uri` set | `EXTERNAL_URI` |
| federation `FederatedContent` | `body` scanned as text; `content_uri` set | `INLINE_DATA` / `EXTERNAL_URI` |
| artifact `Class`, `Token`, `Edition` | `uri` set (for a class, also `token_uri_base`) | `EXTERNAL_URI` |
| artifact `Inscription` | no label: every inscription is an image, by construction | (always media) |

URLs inside text bodies (for example `<img src="https://...">` in HTML) are **not** labelled. The chain does not look for them. Clients treat every external URL in a rendered body as unchecked until it has a verdict (§6).

**Inscriptions** are the one place where image bytes are on chain on purpose ([x-artifact-spec.md](x-artifact-spec.md) §7.28). They are not labelled, because there is nothing to detect: an inscription is a PNG or JPEG inside the storage file profile, checked by the chain when it is inscribed. Its bytes never arrive with a record: only `Query/InscriptionBody` returns them, so a client decides whether to fetch them, as for an off-chain file. An artifact `uri` of the form `inscription:<id>` names one.

The chain never hides or deletes an inscription, so for them a scanner verdict is the whole of moderation: clients show a body only after a clean verdict (§6). A node operator can also keep their own node from serving listed files by pointing `app.toml` `[artifact] inscription-takedown-file` at a copy of a scanner's `takedown-hashes.json`; the body query of that node then answers `withheld` for them. That is the node's own choice and changes nothing on chain. A worker that should judge every inscription reads from a node without such a list.

The same holds for every other x/artifact record: no class, token or edition is hidden, blanked or scrubbed on chain ([x-artifact-spec.md](x-artifact-spec.md) §7.11). Their names and descriptions are always returned, and a client shows their media only after a clean verdict for the `uri` (§6).

Collect records never carry inline bytes: a data URI in any collect string field is **rejected** at message validation (§3.3), so collect labels come from which fields are set, never from a scan.

### 3.2. Data URI rule

A data URI has the shape `data:[<mediatype>][;base64],<data>` (RFC 2397). A plain substring search for `data:` would also match ordinary prose ("metadata:", "Data: 5 records") and hold back harmless posts, so the rule matches the URI shape instead. It must also match what a **browser** reads as a data URI, not just the literal text, or a body can carry an inline image that is never labelled: shown "fail open" (§6), never indexed by a scanner (§5.1), and let past the media gate, so anonymous and low-trust authors could post inline media (§9). Rules version 1 missed `data:image/png;base64&#44;…` (entity-encoded comma), `data&#58;…` (entity-encoded colon), a tab or newline anywhere in the URI, and media types longer than 256 characters. Rules version 2 missed numeric references with more than eight digits (`&#0000000058;`, leading zeros are legal and unlimited in HTML) and CSS line continuations (a backslash before a newline inside a `url("…")` string is dropped, so `da\<LF>ta:` reads `data:`).

**Rules version 3** (`MediaRulesVersion = 3`, `tools/datauri`, shared by the chain and the scanners so both agree byte for byte):

1. **Normalise** the text the way a browser reads a URL in it: decode HTML character references once (numeric `&#58;` / `&#x3a;`, with or without the closing `;`, with any number of digits and leading zeros, a value above U+10FFFF reading as U+FFFD, and the named `&colon;` `&semi;` `&comma;` `&sol;` `&Tab;` `&NewLine;`), decode CSS escapes (`\3a `, `\:`, as in a `style` attribute's `url()`; a backslash before LF, CR, CRLF or FF is a line continuation and reads as nothing), and remove ASCII tab, CR and LF (the URL parser strips them anywhere in a URL, so `da<TAB>ta:` is `data:`). Because removing them also joins words (`intro\ndata:`), the text is matched a second time with them read as spaces; either reading counts.
2. **Match**, case-insensitively, `data:` not preceded by a URI-scheme character (letter, digit, `+`, `.`, `-`) and followed by a media-type token and one of `/`, `;` or `,` (`data:image/png;…`, `data:text,…`, `data:;base64,…`, `data:,…`), or by spaces and then a `type/` token or `;` (`data: image/png;…`). There is no length bound on the media type and no literal comma is required.

```
(?i)(^|[^a-z0-9+.-])data:(?:[TOKEN]*[/;,]|[ ]+(?:[TOKEN]+/|;))      TOKEN = RFC 7230 token characters
```

"Data: 5 records, all valid" and "metadata: x" still do not match; rare prose like "data:input/output" now does (a text post flagged by mistake only waits for the scanner; a missed image is the worse failure). Any media type is flagged, not only `image/` and its relatives.

The same rule is used for rejection in collect and artifact fields (§3.3). Clients must still refuse to load a `data:` URL from a body whose `media_flags == 0` (§6): the chain's rule is a filter, not a sanitiser.

### 3.3. New fields

Each labelled record gets:

```proto
uint32 media_flags         = N;   // OR of MediaFlag bits
uint32 media_rules_version = N+1; // labelling rules that produced media_flags; 1 for this spec
bytes  body_hash           = N+2; // sha256 of the body exactly as stored (post-encoding, pre-decompression)
```

`body_hash` lets a scanner key its verdict by content rather than by record, and lets a client verify that the body it fetches is the one that was scanned. `FederatedContent` already carries `content_hash`; it gains only the two label fields.

Labels are recomputed on every edit (`MsgUpdatePost` and equivalents) and on inbound federation receive. They are never set by the author.

Collect messages that create or update items and collections reject a data URI (§3.2) in `image_uri`, `cover_uri`, `link.uri`, `nft.token_uri`, `custom.value`, `custom.extra` values and `attributes` values. Those fields point at things elsewhere or hold short text; nothing legitimate embeds bytes there, and collect records are not withheld (§3.4), so rejection is the only way to keep inline bytes out of them. The chain still does not look for links in these fields. Clients render attribute and custom values as plain text, and treat any value they turn into a link as an unchecked URL.

### 3.4. Withholding flagged bodies

List and show queries keep their signatures, but return the body as `""` whenever `media_flags != 0`. A new body query per module returns the full body for one record:

| Module | Queries that withhold | New query |
|---|---|---|
| blog | `ShowPost`, `ListPost`, `ListPostsByCreator`, `ListPostsByTag`, `ListPinnedPosts`, `ShowReply`, `ListReplies`, `ListExpiringContent` | `PostBody(id)`, `ReplyBody(id)` |
| forum | `GetPost`, `AllPost`, `Posts`, `Thread`, `UserPosts`, `TopPosts`, `PinnedPosts`, `LockedThreads` | `PostContent(id)` |
| federation | queries returning `FederatedContent` | `FederatedContentBody(id)` |

A guard test in each module's keeper package (`TestEveryPostQueryWithholdsFlaggedContent` in forum, `TestEveryContentQueryWithholdsFlaggedBodies` in blog and federation, helpers in `testutil/contentguard`) walks the module's Query service and fails when a query whose response holds a `Post`, `Reply` or `FederatedContent` is not exercised against a flagged record or serves its body. Plain-text content, which will be most content, behaves exactly as today. Only flagged content costs the client a second request, made after the verdict check. Collect records are not withheld: they carry URI strings, never media bytes (§3.3).

**Withholding is a display convention, not confidentiality.** A withheld body is still in the original transaction bytes (tx queries, block explorers), in the raw KV store (`abci_query /store/...`) and in genesis exports. The body queries exist so honest clients wait for a verdict; anyone can read the bytes another way. Operators must not treat withholding (or a removed verdict) as a takedown of the data itself.

### 3.5. Cost and determinism

The data URI rule is a single linear pass over a body that is already size-limited (`max_body_length` in blog, `max_content_size` in forum), so its gas is bounded. Implement it as a hand-written scanner or with Go's `regexp` (RE2, linear time, no backtracking); either gives the same result on every node. `body_hash` is one sha256 per write.

### 3.6. Migration

Every module's `InitGenesis` recomputes labels for the records it imports instead of trusting the file, so a network relaunched from a genesis exported by an older binary comes up labelled under the current rules version (3) with `body_hash` filled. It needs no decompression or network access. If live in-place upgrades are ever introduced, the same recomputation runs as a store iteration in the upgrade handler. Existing collect records that already hold a data URI cannot be rejected after the fact: relabelling gives them `MEDIA_FLAG_INLINE_DATA`, and clients do not render the affected fields.

## 4. Verdicts

### 4.1. Attestation format

Each worker signs every verdict it issues:

```jsonc
{
  "v": 1,
  "worker": "sprkdrm1...",            // x/service operator address
  "subject": {
    "chain_id": "sparkdream-1",
    "record": "blog/post/123",        // module/type/id; absent for bare-hash subjects
    "sha256": "…",                    // body_hash, or sha256 of the exact bytes fetched
    "cid": "bafy…",                   // for off-chain references
    "uri": "https://…",               // for external URIs
    "pdq": "…"                        // perceptual hash for images, when computed
  },
  "verdict": "clean | held | removed",
  "category": "csam | illegal | sexual | violence | spam | test | none",
  "ruleset": {
    "version": "2026.10.1",
    "models": { "image-safety": "sha256:…", "age-estimate": "sha256:…" },
    "thresholds": { "sexual": 0.8, "minor": 0.6 }
  },
  "scanned_height": 1234567,
  "issued_at": "2026-10-09T12:00:00Z",
  "expires_at": "2026-11-08T12:00:00Z", // required for plain-URI subjects (content can change)
  "sig": "…"                             // ed25519, over the canonical JSON of everything above
}
```

**Canonical JSON** (what `sig` covers): the attestation without `sig`, object keys sorted lexicographically, no insignificant whitespace, no HTML escaping, numbers as written, timestamps RFC 3339 UTC. Optional subject fields and `expires_at` are omitted when empty. `issued_at` and `expires_at` must be **UTC whole seconds** (`YYYY-MM-DDTHH:MM:SSZ`): `Validate`, and so `Sign` and `Verify`, refuse any other offset or a fraction, because Go would write a numeric offset or a trimmed fraction that a port re-deriving the bytes from parsed JSON gets wrong. The bytes are re-derived from the parsed attestation, so unknown fields are not signed and are dropped. Floats are written as Go's `encoding/json` writes them (`1e-7`, `1e+21`); integers are exact (`scanned_height` may exceed 2^53, so JavaScript ports must parse it as a big integer). The test vectors in `tools/contentscan/contentscan_test.go` (`TestSigningBytesAreCanonical`, `TestSigningBytesVectors`) pin the exact bytes; every client implementation must reproduce them.

Verdicts are signed with a dedicated **ed25519 verdict key**, never the operator's wallet key. On decentralized compute the hosting provider can read the worker's memory, so the key a worker holds must not be able to move funds. ed25519 is fast and deterministic and has libraries everywhere clients run.

Including the hash of the exact bytes checked is essential. If a host serves different files to different workers, their hashes differ, so the trick can never be counted as agreement.

### 4.2. Verdict states

- **clean**: checked and nothing found. Clients may show and fetch it.
- **held**: a classifier or rule scored above threshold. Hidden until reviewed, but not removed. A false positive costs a delay, not a takedown.
- **removed**: confirmed by hash match, by review, or by a mandatory category.

### 4.3. Categories

- **Mandatory** (`csam`, `illegal`): an operator applying this system is expected to honour them unconditionally.
- **Advisory** (`sexual`, `violence`, `spam`): each operator chooses whether to hide, blur or ignore.
- **`test`**: canary items (§8.4). Never shown to readers either way.

### 4.4. Combining verdicts

Only verdicts from workers that are currently `ACTIVE` `content-scanner` operators count (§8.1). For a given subject:

1. **removed** if any trusted worker says removed.
2. otherwise **held** if any trusted worker says held.
3. otherwise **clean** if at least `Q` independent trusted workers say clean **for the same hash**, where `Q` is the service type's `attestation_quorum` (§8.1).
4. otherwise **unchecked**.

The rule is asymmetric on purpose. A false "removed" only hides content, which is the safe failure. A false "clean" can put abuse in front of readers, so it needs agreement from several independent workers, and a single bad worker or provider cannot cause it.

A client's effective scanned height is the lowest `scanned_height` among the `Q` most advanced trusted workers. Flagged content above that height is unchecked.

When workers disagree (removed against clean), removed wins and the conflict is logged for council review (§7).

## 5. Scanner workers

### 5.1. What a worker does

1. Follows blocks and indexes every record with `media_flags != 0`, plus external URLs found in rendered text bodies. For x/artifact that is the `uri` of every class, token and edition: what a token's viewers are shown (`displayed_metadata`) as well as what is stored, and `token_uri_base` plus the token id for a token with no media of its own. Each is a plain URI subject, so the verdict is about the address and the bytes fetched; a client shows the image only if those bytes are also the file the record's `uri_hash` names, when it names one.
2. Fetches the material: flagged bodies through the body queries, off-chain references through storage gateways, external URIs over HTTP, and every inscription through `Query/InscriptionBody` (subject record `artifact/inscription/<id>`, keyed by the inscription's hash; an inscription never changes, so it is judged once). Bytes that do not hash to the record, or fall outside the file profile, get no verdict.
3. Decompresses, decodes and hashes it in a sandbox. Data URIs are extracted from the text after the same normalisation as the chain's rule (§3.2), so entity-encoded or line-wrapped payloads are decoded too. A blob is classified by its bytes, not its declared type: a browser picks the image decoder by sniffing, so `data:text/plain;base64,<png>` is still an image. The worker sniffs every decoded payload and judges it as media when either the declared or the sniffed type is media (`EffectiveMediaType`). A decoded payload that holds data URIs of its own (an HTML or SVG document) is extracted recursively, three levels deep; markers past that depth count as unextracted (step 4). Sniffing never yields SVG (`http.DetectContentType` has no SVG pattern, as the MIME sniffing standard has none), so an SVG declared as text is judged as text; that is not a bypass, because browsers equally refuse to render SVG in `<img>` without the `image/svg+xml` type, while an SVG declared as such is media, and raster data URIs nested in a text-declared SVG are still extracted and judged. `TestSVGSniffAssumption` in `tools/contentscan` pins this. Fetched bytes are different: there the type that decides is the host's, which the worker does not see, so a fetched document whose root element is `svg` (`IsSVG`) is named `image/svg+xml` whatever it sniffs as, and refused (§5.2).
4. Runs detection (§5.2) and signs a verdict. **A worker never signs a verdict for a body it could not fully extract**: if any data-URI payload fails to decode, or fewer blobs come out than the chain's rule counts data URIs, it signs nothing (`ErrIncompleteExtraction`) and the subject stays unchecked. Judging only what decoded would sign "clean" for media nobody looked at, and every worker running the same code would agree, so the quorum would too.
5. Appends the verdict to its feed, and periodically posts a checkpoint onchain (§8.2). For x/federation it is also the image attachments a record lists in `protocol_metadata.attachments` (the bridge links only a file whose bytes it hashed under `ap-canonical-v2`): each is a URI subject, video and audio are left out, and a `HIDDEN` or `REJECTED` record's files are not fetched. A client shows such an image only as bytes that hash to the attachment's `digest`.

**Rescan requests.** The file at an `http(s)` address can change, and its verdict lasts `CS_URI_TTL`; the worker looks again shortly before it lapses. A worker that serves the pre-check (`CS_PRECHECK_TOKEN`) also takes `POST /rescan` with the same token and `{"uri": "https://..."}`, so the operator's site can pass on a reader's request for an earlier look. A request only makes the worker forget that it judged the address: the address is fetched on the next poll only if a record on chain still shows it, so the endpoint cannot point the worker at anything else. One address is taken at most every 30 minutes, and addresses that name their bytes (`ipfs://`, `ar://`) are refused. The new verdict is later than the old one, so it replaces it for clients (§4.4). Only the worker that was asked looks again: with a quorum above one, a changed file stays unchecked until the other workers' own rescans.

A worker reads only public data and serves no reader traffic. It can run on a personal machine, a server or decentralized compute (Akash). Where it runs is a deployment choice; what it publishes and how its verdicts combine is protocol.

### 5.2. Detection, layered

No commercial detection services. Open tools only:

| Layer | Tool | Catches | Output |
|---|---|---|---|
| Exact hash | sha256, CID | resubmission of anything already removed | removed |
| Perceptual hash | Meta's PDQ (images), TMK+PDQF (video), open source | resized or recompressed copies of removed material, on this chain or peers | removed |
| Known-abuse hash lists | NCMEC / IWF lists, if membership is obtained later | known material on first appearance | removed |
| Classifier | pinned open-weight image safety models (e.g. ShieldGemma 2, Llama Guard vision variants) | novel material, including AI-generated | held, or advisory category |
| CSAM heuristic | sexual-content score combined with an age estimate | likely CSAM | held, category `csam` |
| Text | open toxicity / spam classifiers | abusive text | advisory only |

The takedown hash list is built from the system's own removed verdicts and published with the feed. Publishing hashes, never media, is standard practice.

Classifiers are probabilistic, so a verdict carries the exact model hashes and thresholds that produced it, and workers run inference reproducibly (CPU, fixed precision). Two workers scoring the same bytes with the same ruleset then agree, which the quorum rule needs. Classifier output alone never yields **removed**: at most **held**, pending review.

**The reference worker's built-in model.** `contentscan` carries its own image classifier ([tools/contentscan/vision](../tools/contentscan/vision)), so a worker needs no model server:

- **Model:** [Marqo/nsfw-image-detection-384](https://huggingface.co/Marqo/nsfw-image-detection-384) (Apache 2.0), a ViT-tiny/16 at 384x384 with two classes, NSFW and SFW. The weights file is pinned by sha256 (`vision.PinnedWeights`), shipped in the `sdap` image, and published as `models["image-safety"]` in every verdict.
- **Inference** is plain Go on the CPU: float32 arithmetic in a fixed order, and integer resampling that reproduces Pillow's bicubic resize exactly. Workers with the same weights compute the same scores, whatever their core count. Tests pin the implementation to the reference one (timm) on fixtures.
- **What it looks at:** PNG, JPEG, GIF, BMP and still WebP, decoded by sniffed type, with EXIF rotation applied. A wide or tall image is covered by several squares along its length, a transparent one is judged over black and over white, and an animated GIF by a spread of its frames as shown. The score is the highest of these.
- **SVG is refused, by every worker:** `Judge` returns `ErrUnsupportedMedia` for `image/svg+xml` before any classifier is asked, built-in or HTTP, so an SVG is never called clean (the hash lists still apply, so a listed SVG is still `removed`). An SVG is drawing instructions, not pixels. Judging one means rendering it exactly as the reader's browser will, and anything the scanner's renderer skips but a browser draws is a place to hide a picture behind identical bytes. Clients refuse to load `image/svg+xml` for the same reason (§6).
- **What it does not look at:** video, audio, archives, SVG, AVIF/HEIC, animated PNG and animated WebP. For those it returns no score and the worker issues no verdict (`ErrUnsupportedMedia`), so the subject stays unchecked rather than being called clean on a partial look.
- **A worker with no classifier at all** (`CS_IMAGE_MODEL` unset and no `CS_CLASSIFIER_URL`) clears no media: it issues no verdict for it, and leaves each such subject alone for six hours instead of fetching it again on every poll. The hash lists still apply.
- **What it scores:** `sexual` only. It does not estimate age and does not score violence, so the CSAM heuristic below cannot fire from this model alone: sexual imagery is held under `sexual`. A worker that needs the other scores sets `CS_CLASSIFIER_URL` to a model server, which then replaces the built-in model.

Without access to known-abuse hash lists, known material is caught only after someone reports it. That gap is accepted for now and closes if a membership is obtained. The list's terms will decide whether it may sit on decentralized workers or only on workers the council controls.

### 5.3. Worker safety

- **No media at rest.** Fetched files are hashed and classified in memory and never written to disk. Possessing illegal material is the central legal risk of running a worker.
- **Egress through a VPN or proxy**, and refuse every non-public destination at dial time (after DNS resolution), so a posted URL cannot reveal the worker's IP or reach its local network (SSRF): loopback, RFC 1918, link-local, multicast and unspecified, plus the IANA special-purpose ranges `net.IP` doesn't cover — `0.0.0.0/8`, `100.64.0.0/10` (CGNAT, Tailscale/Headscale overlays), `192.0.0.0/24`, the documentation and benchmarking ranges, `240.0.0.0/4`, NAT64 (`64:ff9b::/96`, `64:ff9b:1::/48`, which reach internal IPv4 hosts through a translator), Teredo, 6to4, ORCHID, unique-local and site-local IPv6. An IPv4-mapped IPv6 address is judged as its IPv4 address.
- **Sandbox all decoding.** Image, video and archive parsers run on attacker-chosen input.
- **Limits** on fetch size, decompressed size and time.

### 5.4. Feed layout

```
<feed-root>/manifest.json        // worker, latest segment, scanned_height, merkle root, signing key
<feed-root>/segments/000001.jsonl // append-only signed attestations
<feed-root>/takedown-hashes.json  // sha256 + PDQ hashes of removed subjects
```

Feeds are static files on any hosting and can be mirrored freely. Anyone may publish a **merged** file, the concatenation of several workers' attestations. The merger needs no trust, because clients verify each signature themselves. Lightweight clients fetch one merged file instead of one feed per worker.

## 6. Clients

1. **Trusted workers** are read from the chain: `OperatorsByServiceType("content-scanner")`, `ACTIVE` only, signing keys from operator metadata.
2. **Verdicts** come from a merged file or the workers' own feeds, signatures checked, combined per §4.4.
3. **Display policy:**

| Content | Before a clean verdict | Held | Removed |
|---|---|---|---|
| plain text (`media_flags == 0`) | shown immediately (fail open) | placeholder | "Not available on this site" |
| flagged body | "Being checked" placeholder; body not fetched | placeholder | "Not available on this site" |
| off-chain reference, image URI | never fetched | never fetched | never fetched |
| inscription (`inscription:<id>`) | body not fetched | not fetched | not fetched |
| link | URL text shown, not clickable | not clickable | not shown |
| external URL inside a rendered body | not loaded | not loaded | not loaded |

4. **Never load a `data:` URL from an unflagged body.** The chain's rule (§3.2) is a filter, not a sanitiser; a renderer that shows `media_flags == 0` bodies (HTML or Markdown) strips or refuses `data:` URLs in them.
5. **Verify what is fetched.** A body fetched through a body query must match `body_hash`. An inscription body must match the record's `hash`, and is shown as an image of the recorded content type, never rendered as a document. A link with `content_hash` must match it. On mismatch, treat as unchecked.
6. **Freshness.** If the newest verdict data is older than an operator-configured limit, flagged content stays unchecked. Text keeps working, so a stale feed degrades the site but never takes it down.

Encrypted collections (`encrypted_data`) cannot be scanned: only members can decrypt them. Their contents are the members' responsibility, and clients render decrypted media under the same hold-until-checked policy where the client controls the fetch.

## 7. Human review

- Categories other than `csam` go through the existing flag, sentinel and jury flows. x/artifact has none: for its records there is the verdict feed, and x/rep member reports against the member who issued the content.
- **Likely CSAM is never shown to people.** Not to sentinels, not to randomly drawn jurors: that harms them and is illegal in most places. For this category, one trusted worker's removal stands alone, and any review uses only metadata (account, scores, hashes, the workers' signed verdicts).
- Some jurisdictions oblige platforms to report suspected CSAM. A classifier hit may trigger that for operators subject to it.

## 8. Operators and rewards

Scanning is real, ongoing work with real costs, and the quorum rule needs several independent workers to keep running. The chain pays for it, building on `x/service`, which exists for "off-chain agents performing work the chain cannot natively verify".

### 8.1. Registration

| Need | Mechanism |
|---|---|
| Register a worker | `x/service` operator with `service_type = "content-scanner"`, SPARK bond per its `ServiceTypeConfig` |
| Trusted keys | operator `metadata`: ed25519 verdict public key (§4.1), feed URL, ruleset version and model hashes. Trust follows operator status: an operator that is slashed, unbonding or retired stops counting. No separate key registry. |
| Quorum `Q` | generic `ServiceTypeConfig.attestation_quorum` (uint32, x/gov), meaning "how many operators must agree" for any service whose operators attest to something; 0 means the type does not attest. `elevated_attestation_quorum` (0 = same as `Q`, else ≥ `Q`) is the bar for media from low-trust authors (§9). Clients read both from the chain, so every frontend sees the same baseline; a frontend may require more. |
| Metadata format | JSON `{"v":1,"verdict_key":"<base64 ed25519>","feed_url":"…","ruleset_version":"…","models":{…}}` (`contentscan.OperatorMetadata`; `contentscan metadata` prints it). |
| Hiring | the operator's `controller`, a commons council |
| Pay | `MsgScheduleRecurringSpend` from commons to the operator |
| Penalties | `x/service` two-tier slashing: council for routine lapses, jury for serious ones |

### 8.2. Checkpoints (new)

The chain cannot see feeds, so each worker periodically submits:

```proto
message MsgSubmitCheckpoint {
  string operator     = 1;
  string service_type = 2;
  int64  height       = 3; // scanned up to
  bytes  root         = 4; // merkle root of the operator's feed up to this point
}
```

This belongs in `x/service` as a generic, service-agnostic message: other operator types can use it too. One cheap transaction:

- makes liveness measurable onchain, so `x/service` system reports can fire automatically when a worker falls behind,
- makes the feed tamper-evident: a worker cannot rewrite past verdicts,
- gives performance pay something to measure.

Rules: the signer is the operator (ACTIVE or UNDERFUNDED under `service_type`), or a session key acting for it — `MsgSubmitCheckpoint` is in the default x/session allowlist, so the worker host never holds the bond key. `height` must exceed the operator's previous checkpoint and must not exceed the current block; `root` is 32 bytes. Each submission replaces the previous `Checkpoint` record; `Checkpoint` and `CheckpointsByServiceType` serve them, and they survive genesis export.

**Feed root.** `root` is the RFC 6962 merkle tree hash over the feed's attestations in order, each leaf `sha256(0x00 ‖ canonical JSON including sig)`, interior nodes `sha256(0x01 ‖ left ‖ right)`, empty feed `sha256("")` (`contentscan.MerkleRoot`). Anyone holding the feed recomputes the root over its first N entries and compares it to a past checkpoint; a mismatch proves the feed was rewritten.

**Liveness.** `ServiceTypeConfig.checkpoint_max_lag_blocks` (0 = off) is how far an operator's checkpoint height may trail the chain; it is measured from registration until the first checkpoint. When it is exceeded the x/service EndBlocker files a system report against the operator (reporter: the x/service module account; proposed slash: the type's `challenge_default_slash_bps`, which must be > 0 when liveness is on) and the controller council resolves it like any report. A worker that stays down is reported once per lag window, never once per block. Changing the lag reschedules every live operator of the type at once.

### 8.3. Evidence

Signed verdicts are self-incriminating. A worker that signed **clean** on a hash later confirmed as abusive has proven its own failure. A jury can decide from the signed verdicts, the hashes and the other workers' verdicts, without anyone viewing the content.

### 8.4. Performance pay

Paying per verdict would reward rubber-stamping "clean" cheaply. Instead:

- **Base pay for coverage:** keeping up with flagged content within a target delay, measured from checkpoints.
- **Accuracy multiplier:** upheld versus overturned verdicts on appeal, over a rolling window (the design proposed for sentinels in [sentinel-accuracy-window.md](sentinel-accuracy-window.md)).
- **Canary items:** the council posts harmless test content whose correct verdict (category `test`) is known in advance, for example images whose hashes are on a test list. A worker that misses them is provably not running its pipeline, a slashable lapse. Canaries are only ever harmless material.

How the pieces are computed (decided): the chain stores no verdicts, so the controller council computes the multiplier off-chain from the operator's signed feed, the checkpoints (coverage and delay) and appeal outcomes (§8.3 evidence), and applies it by sizing the operator's recurring spend for the next period (`MsgCancelRecurringSpend` + a new `MsgScheduleRecurringSpend`). The council distributes the canary hash list to workers (`CS_CANARY_LIST`); a worker can only match a canary by actually fetching and hashing the content, which is what the check proves. Missing a canary is filed as an ordinary `MsgReportOperator` with the canary's post and the worker's verdict (or its absence from a feed whose checkpoint covers that height) as evidence.

### 8.5. Funding

Commons recurring spend covers base pay. A **scanning fee** (`media_scan_fee` in blog and forum params, default 0) is charged on every write the chain labels as media: whoever adds scanning work pays for it, and media spam costs more. Plain text stays free.

Decided: the fee is **burned**, like the storage fee, rather than routed into a scanner pool. A pool would need its own claim path, and paying workers from per-item fees would recreate the per-verdict incentive §8.4 rejects. The fee prices the work; the council funds the workers.

### 8.6. Independence

The chain cannot verify that two workers run on different providers or belong to different people. One party running several workers to control the quorum is the residual risk. Bonds and member identity raise its cost; the hiring council must judge independence when it approves operators.

### 8.7. Permanent-copy requests (x/storage)

A permanent copy cannot be taken back, so x/storage ([x-storage-spec.md](x-storage-spec.md)) is stricter than the display rules above:

- **Subjects.** A worker follows `storage.request_created`, `source_added`, `completion_voided` and `request_reopened` and scans each scanned request as the subject `storage/request/<id>` with the request's `sha256`. It tries each source until one serves bytes with that hash, and signs nothing if none does.
- **A fresh verdict per attempt.** A completion counts only verdicts whose `record` is its own request, whose `chain_id` is this chain's, and whose `scanned_height` is at or after the request's `opened_at`, which moves on every void and reopen. A verdict held for the same hash from a post, or from before a void, does not count.
- **The file profile.** `contentscan.FileProfile(content_type, bytes)` decides whether a file is one x/storage keeps: PNG or JPEG, one still image, no transparency, no metadata, no colour management. A worker signs nothing for a file outside it. Clients, workers and storage operators call the same function; its answers are pinned by `fileprofile_test.go`. Media in posts is not held to the profile.
- **Approved scanners.** x/storage counts a worker's flags and clean verdicts only after its controller council, or governance, has approved it there (`MsgApproveScanner`). A storage operator's combined verdict reads approved scanners only, for held and removed as well as clean. Display in clients goes on counting every `ACTIVE` worker.
- **Flags.** A worker that signs **removed** for a storage request, or for any other subject whose bytes a storage request names, sends `MsgFlagRemoved` (session-delegable, capped per window) once the verdict is in its feed. The flag carries `contentscan.AttestationHash` of that verdict: the sha256 of the signed attestation's canonical JSON, signature included. A completion's `attestations` are the same hash of the clean verdicts it relied on. The worker keeps a flag as owed until it reads its own flag back from the chain, and sends it again every 10 minutes until then: an accepted broadcast is not a recorded flag.
- **Reference worker.** `cmd/contentscan` does all of the above when `CS_STORAGE` is `true` (the default): its session key must also cover `/sparkdream.storage.v1.MsgFlagRemoved`. On a chain without x/storage it logs the failed query and scans everything else.

## 9. Trust and cost for media

An open classifier can be defeated: anyone can download the weights and tune generated images until they pass. Generation is cheap; getting past a bonded, invite-only identity system repeatedly is not. The rules, all governance parameters:

- **Higher quorum for low-trust media.** Media authored by `TRUST_LEVEL_NEW` or `TRUST_LEVEL_PROVISIONAL` members needs `elevated_attestation_quorum` clean verdicts (x/service, content-scanner type) instead of `attestation_quorum`. Clients look up the author's trust level and apply `contentscan.QuorumFor`.
- **Minimum trust or a bond to post media.** blog and forum each carry `media_min_trust_level` (default 1, PROVISIONAL) and `media_author_bond_min` (default 100 DREAM; 0 disables the bond path). A write the chain labels as media (`media_flags != 0`) is accepted only from an active member at that trust level, or, at creation, one who attaches an author bond of at least `media_author_bond_min`. Edits that introduce media have no bond path. Non-members cannot post media. Rejections are `ErrMediaNotPermitted` (blog 1232, forum 2500).
- **No anonymous media.** Shield-routed (anonymous) content can never carry media: it would combine the riskiest content with the least accountability, and no bond can attach to it.
- **A confirmed abuse verdict costs the author their bond and standing** through the existing author-bond slash and member-accountability flows (§7).

The gate is the same function in both modules (`commontypes.CheckMediaPermitted`); each module owns its params, because each already owns its posting gates and author bonds.

## 10. Migration from the gateway contract

sparkdream-ui 1.0.82 integrated against a filtering proxy: an `X-Content-Policy-Version` header, `REQUIRE_CONTENT_GATEWAY=true` to fail closed, `451` for removed records and `_moderation` stubs in lists. Under this design:

- the header check becomes the freshness check of §6,
- `451` and stubs become client-side results of combining verdicts (the UI's "Not available on this site" copy is kept),
- no proxy sits in the request path, and the UI's README section on the gateway is rewritten.

## 11. Rollout

| Phase | Scope | Status |
|---|---|---|
| 0 | sparkdream-ui stops auto-loading collection item images; click to load. | done |
| 1 | Chain: `MediaFlag`, label fields, `body_hash`, body queries, withholding, migration. sparkdreamjs regenerated (amino checklist in sparkdream-ui `CLAUDE.md` applies). | chain done; sparkdreamjs regeneration pending |
| 2 | `content-scanner` service type with `attestation_quorum = 1`; one worker; feed format; clients consume verdicts; recurring pay. With one worker the protection against a bad worker does not exist yet, so that worker should be one the council controls directly. | chain + reference worker done; UI consumption pending; registering the first worker and its recurring spend are council actions |
| 3 | `MsgSubmitCheckpoint`; several workers; `attestation_quorum` raised to 2 or more; merged feeds. | chain done (checkpoints, liveness reports); raising `Q` is a gov proposal once independent workers run |
| 4 | Accuracy pay, canaries, scanning fee, trust rules for media. | chain rules done (trust/bond gate, anonymous ban, scan fee, elevated quorum); accuracy pay and canaries are council procedures (§8.4) supported by the worker |

## 12. Threats

| Threat | Mitigation |
|---|---|
| Abuse media inline in a body | labelled `INLINE_DATA` / `COMPRESSED`, body withheld until clean |
| Host serves scanners and readers different files | verdicts keyed by hash of bytes fetched; client verifies hashes; plain-URI verdicts expire |
| Novel AI-generated material | classifier layer; held pending review |
| Adversarially tuned media | trust/bond rules for posting media; quorum for clean |
| Malicious or compromised worker or provider | quorum for clean; signed verdicts as evidence; slashing |
| One party controls the quorum | bonds, identity, council judgement (§8.6) |
| Worker's IP exposed, SSRF | proxied egress; private ranges refused |
| Parser exploits | sandboxed decoding |
| Stale feeds | freshness limit; text unaffected |
| Rubber-stamping "clean" | canaries; accuracy multiplier; coverage-based pay |

## 13. Decisions and open questions

Decided:

1. **Data URIs in collect fields are rejected** (§3.3), not labelled.
2. **Collect `custom` and `attributes` values** get the data URI check (rejection) but no link detection. Clients render them as plain text.
3. **`Q` is `ServiceTypeConfig.attestation_quorum`**, a generic x/service field set by governance; the bar for low-trust media is the sibling `elevated_attestation_quorum` (§9).
4. **Verdicts are signed with ed25519**, using a key separate from the operator wallet.
5. **Short profile and proposal text** (no `content_type`) stays unlabelled while clients render it as plain text.
6. **Trust rules for media are owned by each content module** (blog, forum params), sharing one gate function; the quorum bump lives with the quorum in x/service (§9).
7. **Anonymous content cannot carry media** (§9).
8. **The scanning fee is burned**, not pooled (§8.5).
9. **Liveness is enforced by x/service system reports** from a checkpoint-lag deadline queue (§8.2); accuracy pay and canary checks stay council procedures because verdicts live off-chain (§8.4).
10. **Migration relabels in `InitGenesis`** (§3.6).

Open:

1. **Known-abuse hash lists:** whether and how to obtain NCMEC or IWF membership once there is real media traffic, and whether its terms allow the list on decentralized workers. The worker already accepts such a list (`CS_TAKEDOWN_LIST`).
2. **Perceptual hashing:** no Go PDQ / TMK+PDQF implementation is vendored yet; until one is, resized copies of removed material are caught only by the classifier (§5.2).
3. **Age estimate and violence scores:** the built-in model scores sexual content only (§5.2). Until a pinned open-weight age-estimation model is added, a held image is categorised `sexual`, never `csam`, so §7's rule that likely CSAM is never shown to reviewers has no signal to act on. Reviewers of held `sexual` images must be told that.
4. **Unsupported media:** video, audio, SVG, AVIF/HEIC and animated PNG/WebP get no verdict from the built-in model and stay unchecked.

## 14. Implementation map

| Piece | Where |
|---|---|
| Labelling rule, `MediaFlag`, media gate | [x/common/types/media_labels.go](../x/common/types/media_labels.go), `proto/sparkdream/common/v1/media_flag.proto` |
| Data-URI rule shared by chain and scanners (normalisation, match, count) | [tools/datauri](../tools/datauri) |
| Labels, withholding, body queries, media gate | `x/blog/keeper/media_labels.go`, `x/forum/keeper/media_labels.go`, `x/federation/keeper/media_labels.go`; `PostBody` / `ReplyBody`, `PostContent`, `FederatedContentBody` |
| Collect data-URI rejection and labels | `x/collect/keeper/media_labels.go` (`ErrDataURINotAllowed`, 1271) |
| `content-scanner` type, quorum, checkpoints, liveness | `x/service/types/genesis.go` (seed), `x/service/keeper/checkpoints.go`, `msg_server_submit_checkpoint.go`, `query_checkpoint*.go` |
| Verdict format, combine rule, feed, metadata, fetch guard, detection | [tools/contentscan](../tools/contentscan) |
| Permanent-copy requests: storage subjects, file profile, flags | `cmd/contentscan/storage.go`, [tools/fileprofile](../tools/fileprofile) (`contentscan.FileProfile`), `contentscan.AttestationHash` |
| x/artifact media addresses as URI subjects (`CS_ARTIFACTS`, default on) | `cmd/contentscan/artifacts.go` |
| Federated posts' image attachments as URI subjects | `cmd/contentscan/sources.go` (`fedAttachmentURIs`) |
| Rescan requests (`POST /rescan`) | `cmd/contentscan/rescan.go` |
| Inscriptions: on-chain images, their body query and the worker's source (scanned with `CS_ARTIFACTS`) | `x/artifact/keeper/inscriptions.go`, `query_inscription_body.go`, `x/artifact/types/inscription.go`; `cmd/contentscan/inscriptions.go` |
| Reference worker | [cmd/contentscan](../cmd/contentscan) (shipped in the `sparkdreamnft/sdap` image: `docker run … sdap:<ver> contentscan`) |
| Built-in image-safety model (ViT inference, image decoding, views) | [tools/contentscan/vision](../tools/contentscan/vision); weights pinned in [Dockerfile-sdap](../deploy/docker/Dockerfile-sdap) |
| Verifier compatibility (withheld federated bodies) | `cmd/sdapverify` reads `federated_content_body` for labelled rows |

Running a worker: `contentscan keygen verdict.key`, then `contentscan metadata` (with `CS_FEED_URL`) for the operator metadata; register under `content-scanner` with a council as controller; grant the worker host an x/session key covering `MsgSubmitCheckpoint`, and `MsgFlagRemoved` too once the scanner is approved for storage (a key naming only `MsgSubmitCheckpoint`, or only it and `MsgFlagRemoved`, may run 30 days, x/session's `narrow_session_max_expiration`; renew it before it lapses, since a stalled checkpoint draws a liveness report); run `contentscan` with `CS_SESSION_KEY_FILE`/`CS_GRANTER`, a classifier (the built-in image model through `CS_IMAGE_MODEL`, which the `sdap` image sets, or a model server through `CS_CLASSIFIER_URL`) and the council's canary list; publish `CS_FEED_DIR` on static hosting, or set `CS_LISTEN` to have the worker serve it itself (the state file and verdict key must lie outside `CS_FEED_DIR`).

Pre-check for upload services: with `CS_PRECHECK_TOKEN` set (32 characters or more, and `CS_LISTEN`), the worker also answers `POST /precheck` beside its feed. A caller holding the token posts image bytes with `Authorization: Bearer <token>` and gets `{"sha256", "verdict", "category", "ruleset", "models"}`: the verdict this worker's detector (hash lists, then the classifier) gives those bytes. Text, SVG and media the classifier cannot decode get 422 and no verdict, never `clean`. It is advice to the caller, not an attestation: nothing is signed and nothing enters the feed, so an image accepted this way still gets its verdict the usual way once a record on chain links to it. It exists so that a site that takes uploads (sparkdream-ui's member image uploads) can refuse an image before storing it. One image is judged at a time, with a short queue; callers past it get 503 and `Retry-After`. Bodies are capped by `CS_PRECHECK_MAX_BYTES` (4 MiB by default).

`contentscan classify <file>...` prints the scores and verdict the configured classifier and thresholds give local files, without touching the chain or the feed.
