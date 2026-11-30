# Development Conventions

Project-wide engineering conventions that are referenced from code comments, test scripts, and other spec docs. Keep this doc authoritative — when a section here is referenced elsewhere by name (e.g. "AppModule Value-Copy Bug"), update the cross-references if you rename a section.

Related references:
- [security-hardening.md](security-hardening.md) — immutable parameters (mint inflation authority, committee constraints, Three Pillars hierarchy).
- [tokenomics.md](tokenomics.md) — SPARK / DREAM economics; mint params are held by the [x/guardian](../x/guardian/) authority, whose filter keeps the inflation fields immutable.

---

## Build & Run

### Use `ignite chain build` + `ignite chain init` + `sparkdreamd start`, not `ignite chain serve`

`ignite chain serve` runs an internal build pipeline that regenerates proto files and can produce different artifacts than `ignite chain build`. When `ignite chain build` succeeds but `ignite chain serve` panics (e.g. depinject cyclic-dependency errors), the issue is ignite's serve pipeline, not the chain code.

Use this workflow instead:

```bash
ignite chain build
ignite chain init
sparkdreamd start --home ~/.sparkdream
```

If you must use `ignite chain serve`, always pass `-o <logfile>` to disable the bubbletea TUI (which crashes without an interactive terminal):

```bash
ignite chain serve --reset-once -o /tmp/ignite-serve.log &
```

### Stale `sparkdreamd` binary problem

`ignite chain serve` may pick up a stale `sparkdreamd` binary in the project root (`./sparkdreamd`), `build/`, or `/tmp/sparkdreamd` instead of the GOPATH binary. After proto schema changes these local copies become outdated and produce wrong genesis or depinject panics.

**Invariant**: there must only be ONE `sparkdreamd` binary — the one at `$(go env GOPATH)/bin/sparkdreamd` installed by `ignite chain build`.

Cleanup:

```bash
rm -f ./sparkdreamd build/sparkdreamd /tmp/sparkdreamd
rm -f ~/.ignite/local-chains/sparkdream/exported_genesis.json
```

The `exported_genesis.json` cache is also worth deleting — ignite will merge it into a fresh genesis if present.

### Ignite scaffolding & proto generation

- `ignite scaffold` commands ALWAYS take `-y` to auto-answer the uncommitted-changes prompt (the prompt requires a TTY and will hang otherwise). Example: `ignite scaffold message Foo bar:string --module mymodule --signer creator -y`.
- `ignite generate proto-go` likewise takes `-y`. Example: `ignite generate proto-go -y`.
- Use `ignite scaffold` to add new messages, queries, types, or modules. Scaffolding generates correct boilerplate (unique store keys, proper sim weights) and avoids the subtle bugs that manual duplication produces.
- Do NOT alter Ignite-generated patterns (`query_params.go`, `genesis.go`, codec registration) without checking the diff against another module first. These follow standard Cosmos SDK conventions shared across modules.

---

## `rm -rf` is forbidden project-wide

An unguarded `rm -rf "$X"` with an empty or unexpected `$X` can escalate from a no-op to wiping the user's home directory. Project-wide rule: do not use `rm -rf` in scripts.

Use the helpers in [test/_safe_rm.sh](../test/_safe_rm.sh) instead:

- `safe_rmtree <path>` — remove the path's contents and the path itself.
- `safe_rmtree_contents <path>` — remove the path's contents but keep the directory.

Both refuse to operate on `""`, `/`, `$HOME`, or relative paths. They use `find -depth -delete` internally so files are removed before their parent directories, matching `rm -rf` semantics on a directory tree.

For one-off cleanups inside a script that already validates its path, `find <path> -delete` (or `find <path> -mindepth 1 -delete` to keep the parent) is the direct equivalent.

---

## Depinject Cyclic Dependencies

In Cosmos SDK depinject, even `optional:"true"` dependencies participate in cycle detection. The ONLY way to break a keeper-graph cycle is to completely remove the interface from `ModuleInputs` and wire it manually in `app.go` via a `Set*Keeper()` method after `depinject.Inject()` returns.

Many cross-module keepers in this project are wired this way — see the late-wiring section in [app/app.go](../app/app.go) (~ lines 228-259 at the time of writing). When adding new cross-module dependencies, wire them in `app.go` rather than adding optional depinject fields.

The convenience of `optional:"true"` is exactly the trap: it looks like cycle-breaking but is not.

---

## AppModule Value-Copy Bug

**Symptom**: a keeper has its `Set*Keeper()` setter called from `app.go` after depinject returns, but the message server (or invariants, hooks, etc. that go through `AppModule`) still sees `nil` for that dependency.

**Cause**: `AppModule.keeper` is stored as a **value type**, not a pointer. `ProvideModule` constructs the keeper `k`, then calls `NewAppModule(k)` — the resulting `AppModule` holds a **snapshot** of `k`. Post-depinject `Set*Keeper()` calls in `app.go` modify the exported `app.FooKeeper` field but NOT the snapshot inside the `AppModule`. The msg_server reads `am.keeper.dep`, sees the snapshot's `nil`, and silently no-ops (or panics, depending on the code path).

**Fix**: add the late-wired keeper as an `optional:"true"` depinject input on `ModuleInputs`, and wire it onto the keeper inside `ProvideModule` BEFORE the `NewAppModule(*k)` call. That way the value-copy captures the populated dependency.

For more complex graphs (multiple late keepers, cyclic deps that can't be broken by depinject ordering alone), use a `lateKeepers struct` pointer that the keeper holds and that `app.go` mutates after `depinject.Inject()` — both the snapshot and the exported keeper share the pointer, so writes are visible everywhere. See `x/rep` and `x/commons` for the pattern.

Examples of the value-copy fix in the codebase:
- [x/blog/module/depinject.go](../x/blog/module/depinject.go) — `RepKeeper`, `IdentityKeeper` wired before `NewAppModule`.
- [x/name/module/depinject.go](../x/name/module/depinject.go) — `IdentityKeeper`.
- [x/forum/module/depinject.go](../x/forum/module/depinject.go) — `IdentityKeeper`.
- [x/collect/module/depinject.go](../x/collect/module/depinject.go) — `IdentityKeeper`.
- [x/federation/module/depinject.go](../x/federation/module/depinject.go) — same pattern.
- [x/identity/module/depinject.go](../x/identity/module/depinject.go) — keeper held by pointer specifically to dodge this bug for the `bankKeeper` field.

**Rule (guarded):** on a keeper whose `AppModule` holds it by value, every
`Set*` setter must write through the shared `k.late` pointer struct, never a
direct field: an optional depinject input only helps when depinject actually
supplies the dependency, and a setter called from `app.go` alone otherwise
reaches only `app.go`'s copy. `app/late_wiring_guard_test.go` fails on a direct
assignment. This caught x/blog's commons keeper, x/forum's season keeper,
x/season's blog/forum/collect/artifact keepers and x/futarchy's hooks (market
resolution in the EndBlocker never called `AfterMarketResolved`), all
silently nil in the message servers or blockers.

**Identity is the canonical example**: it wires several SDK keepers as `*Keeper`-by-pointer for the same reason — see [x/identity/module/module.go](../x/identity/module/module.go).

---

## Amino Names on Every Signer Msg

Every proto message that has `option (cosmos.msg.v1.signer) = "...";` MUST also have:

```proto
option (amino.name) = "sparkdream/x/<module>/Msg<Name>";
```

…and the file must `import "amino/amino.proto";`.

The SDK's `cosmossdk.io/x/tx/signing/aminojson` handler reads this option to build `SIGN_MODE_LEGACY_AMINO_JSON` sign-docs. **Without it, Ledger users get "signature verification failed"** because Keplr+Ledger only supports amino-JSON signing.

The regression guard at [x/commons/types/amino_name_test.go](../x/commons/types/amino_name_test.go) catches missing/wrong amino names for commons messages — extend it (or add a sibling test) when adding signer Msgs to other modules. (x/collect has a service-walking sibling at [x/collect/types/amino_name_test.go](../x/collect/types/amino_name_test.go) that covers new messages automatically — prefer that pattern.)

Additional rationale worth knowing:

- The other failure symptom besides "signature verification failed" is Ledger rejecting the sign-doc outright with "JSON Dictionaries are not sorted".
- Amino names are part of the signing contract with wallets — never rename one once clients depend on it; the regression test pins the exact strings.
- Client side: `@sparkdreamnft/sparkdreamjs` must be regenerated/republished after amino-name additions so its amino converters emit the same `type` strings the chain produces.
- Messages that nest `repeated google.protobuf.Any` (e.g. `MsgSubmitProposal`, `MsgSubmitAnonymousProposal`) need CUSTOM client-side amino converters: the default `Any` encoder base64-dumps proto bytes, which Ledger's strict validator rejects. Each inner message must be recursively amino-encoded as `{type: <amino.name>, value: <amino-form>}` with alphabetically sorted keys at every nesting level.
- **The chain signs from re-encoded messages, not from the client's bytes.** Decoding a tx, the SDK unpacks each message into its gogoproto Go type and replaces its bytes with that value's re-encoding (`UnpackAny` ends in `NewAnyWithValue`); the aminojson handler renders from those. A `gogoproto.nullable = false` field is a plain value in the Go type and is always written, so the sign bytes carry it even when the client left it out: an embedded message comes back present (a `Coin` as `{"amount":"0"}`, a `stdtime` as `0001-01-01T00:00:00Z`), an empty `Int`/`LegacyDec` customtype as `"0"`. A JS client that omits such a field signs a document the chain never rebuilds, and a Ledger user gets "signature verification failed". This is what broke session keys and spending allowances over amino (`SessionKeyPayload.spent`/`last_used_at`, `SpendingAllowancePayload.spent_in_current_period`: server-side counters the client never sets). sparkdreamjs renders these fields the way the chain does, and `aminogolden` applies the same re-encoding in `golden` and `verify` (`gogoCanonical`); the `absent_non_nullable` and `bare` golden variants pin it, and [app/amino_reencode_test.go](../app/amino_reencode_test.go) pins the chain side.
- **Request messages carry client inputs only.** Do not embed a stored record type in a new Msg (as `MsgCreateGrant` does with `SessionKeyPayload`): its server-side fields (counters, timestamps the keeper sets) become part of every client's sign bytes, and each client must know to render them. Give the Msg its own input type and build the stored record in the keeper. Existing messages stay as they are (protos are append-only); clients handle them through the re-encoding rule above.
- **The golden records are tied to the chain by a test.** The rendering lives in [tools/aminogolden](../tools/aminogolden/aminogolden.go) (`cmd/aminogolden` is a thin wrapper). [app/amino_golden_test.go](../app/amino_golden_test.go) pushes every golden record, in every variant, through the app's own `TxDecoder` and sign mode handler and requires the same JSON, so "a client matches the golden records" means "the chain accepts its signatures". If it fails (an SDK bump, a tool change), fix the tool, never the test, then regenerate the clients.
- **Clients must be regenerated with the chain.** [deploy/scripts/check-amino-clients.sh](../deploy/scripts/check-amino-clients.sh) regenerates schema and golden from the current tree and fails when the copies in `../sparkdreamjs` or `../sparkdream-ui` are stale, when sparkdream-ui depends on an older sparkdreamjs than the checkout, or when a transaction sparkdream-ui amino-signs in its tests does not pass `aminogolden verify`. `prepare-release.sh` runs it as step 0, before anything is rewritten. sparkdream-ui signs the messages its forms really build (pure builders the forms call, e.g. `src/lib/grantMsgs.ts`), so a new form gets chain-checked signing by adding its builder to `aminoSigning.test.ts`.
- **Two characters cannot be amino-signed.** Go's JSON encoder escapes U+2028 and U+2029 and JavaScript's does not, so a text field holding either (they arrive by paste) signs bytes the chain never rebuilds. Clients replace them with line breaks before signing (sparkdream-ui: `src/lib/signText.ts`, applied to every message in `signAndBroadcast`); a new client must do the same.
- [cmd/aminogolden](../cmd/aminogolden/main.go) exports what a client needs to sign exactly as the chain renders: `schema` (descriptors of every sparkdream Msg with the options aminojson acts on), `golden` (sample messages as bytes next to the chain's amino JSON, seven variants each) and `verify` (checks amino-signed txs from stdin with the SDK's own sign-mode handler). sparkdreamjs (0.0.47+) builds every module's amino converters from the schema and tests them against the golden records, and sparkdream-ui tests its signing setup against them, so rerun `schema` and `golden` after any proto change (the sparkdreamjs sync-protos skill does; commands in the tool's header comment).

---

## Test Script Patterns

- Test scripts live under `test/<module>/`. Each module has `setup_test_accounts.sh`, `run_all_tests.sh`, and individual `*_test.sh` files.
- Snapshots: `test/<module>/snapshots/post-setup/` for fast iteration. `--save-setup` creates a snapshot, `--restore-setup` runs from snapshot. A plain `run_all_tests.sh` reuses the snapshot automatically only while its fingerprint (the setup script, the `sparkdreamd` binary and `config.yml`; [test/_snapshot_fingerprint.sh](../test/_snapshot_fingerprint.sh)) still matches, so a rebuilt binary or a genesis change refreshes it on the next run. `--restore-setup` restores unconditionally.
- The parallel runner is [test/run_parallel.sh](../test/run_parallel.sh).
- Proto3 JSON omits zero-value fields. When parsing query responses with `jq`, use `(.field // 0)` defaults for any field that could legitimately be zero/empty.
- Avoid mocking the proto LegacyDec round-trip — `cosmossdk.io/math.LegacyDec` JSON output is the internal integer representation (e.g. `"1000000000000000000"` for `1.0`); shoving that back into a tx message double-encodes. Convert before re-sending.

---

## Adding a Module Parameter

Modules with a committee-tunable `*OperationalParams` message keep a **subset**
of `Params` that a committee may edit without a full governance vote, merged
back in by `ApplyOperationalParams`. A knob that belongs in both costs six edits
in `x/<module>/types/params.go`, and missing any one of them fails somewhere
unhelpful:

1. `DefaultParams()`
2. `Params.Validate()`
3. `Default<Module>OperationalParams()`
4. `<Module>OperationalParams.Validate()`
5. `ApplyOperationalParams()`
6. `ExtractOperationalParams()`

Plus the field in **both** proto messages, plus a value in the devnet, testnet
and mainnet `genesis.json`. `make verify-genesis` has a param-completeness check
that fails loudly on that last one — run it; it is the backstop. The value
itself is checked by `make test-production`, which runs `genesis validate`
over each network's genesis under its own build tag
(`TestCheckNetworkBuildGenesisValidates`); bounds that compare against
compiled per-tag constants only pass there, never under the testparams
binary.

**Decide whether the knob belongs in operational params at all.** Economic
security parameters are better left `Params`-only, so governance moves them and
a committee cannot. That is also the cheapest option, because it avoids the E2E
churn below entirely.

Traps, all of them learned the hard way:

- **A new operational-params field silently breaks the E2E suite.**
  `MsgUpdateOperationalParams` validates the *whole* submitted payload, and the
  shell tests build that payload from a hand-maintained `jq` field list. Omit
  the new field and it decodes as zero, which a `(0,1]` range check rejects — so
  every op-params proposal in the suite fails to execute. Update both the `jq`
  projection *and* the `DEC_FIELDS` list (the CLI renders `LegacyDec` as a raw
  18-precision integer that proto-JSON will not accept). For x/rep that is three
  lists in `test/rep/operational_params_test.sh` and two in
  `test/rep/project_lifecycle_test.sh`. **`make verify-genesis` does not catch
  this.**
- **A new non-nullable `LegacyDec` is nil on an already-running chain.** If the
  module has no migration handler and `ConsensusVersion` is still 1, any code
  path multiplying by it panics. Either guard at the read site or accept that
  genesis is the only supported route.

  **Networks are upgraded in place, so genesis is no longer enough.** A new
  param on an existing module needs a migration handler on a bumped
  `ConsensusVersion` that writes its value, run by the release's entry in
  `upgrades.All` ([chain-upgrades.md](chain-upgrades.md)). The genesis default
  still has to be added, for new chains and tests. Guarding nil reads at the
  call site is still worth doing where it is cheap, because it keeps a node
  from panicking mid-block if a migration missed a value.
- **Editing `genesis.json` with Python's `json.dumps` mangles it.** Pass
  `ensure_ascii=False`, or every emoji and em dash in unrelated seed content
  becomes `\uXXXX` and you get a several-hundred-line diff.

## Proto Field Numbering

Proto messages are append-only: never renumber a field. Networks are upgraded
in place, so stored records and signed txs keep the tags they were written
with, and a renumbering would need a migration that re-encodes every record.

- **Adding a field:** take `max(tag) + 1`, counting `reserved` tags. Compute it
  rather than trusting a comment: brace-match the message body, collect every
  `= N` and every `reserved` tag, and check there are no duplicates.
- **Removing a field:** leave `reserved N;` and `reserved "name";` so neither
  the tag nor the name is reused. Add a migration only if the stored value has
  to be cleared.
- **Never renumber to close a gap**, whether or not the field has shipped.

`make proto-gen` runs `ignite generate proto-go`.

## Proto Map Fields Must Use the Stable Marshaler

gogoproto encodes a `map<...>` field by ranging over the Go map, so the same
state serializes to different bytes on different nodes and the app hash
splits (found by `TestAppStateDeterminism`: two runs of one seed stored
`Member.reputation_scores` in different orders). Every proto file with a map
field sets `option (gogoproto.stable_marshaler_all) = true;` (with
`import "gogoproto/gogo.proto";`), which sorts map keys when encoding.
`x/common/types/proto_maps_test.go` fails on a map-bearing file without it.

## REST Gateway Routes

The LCD surface is rebuilt at boot by [app/gateway_fix.go](../app/gateway_fix.go),
which replaces the SDK's gateway mux wholesale. grpc-gateway v1 is
first-registered-wins, so the SDK's mux cannot be amended in place — replacing
it is what lets the block-endpoint pre-intercept and the marshaler options be
installed at all.

- **Never hand-maintain a module list there.** Routes are registered by
  iterating the module manager, so a new module's REST endpoints appear the
  moment it is wired into the app. The file did keep such a list once, and four
  modules (federation, guardian, identity, service) were silently missing from
  it — nothing fails at build or boot, the endpoints just answer `501`.
- **Nothing about that failure is loud**, which is why it is guarded by tests
  rather than review: `TestEveryModuleRegistersGatewayRoutes` and
  `TestGatewayMuxServesEveryModulePrefix` in
  [app/gateway_routes_test.go](../app/gateway_routes_test.go) cover the routing
  table in-process, and `test/rest/lcd_routes_test.sh` covers the live serving
  path against a running node.
- **Registration order is sorted, not map order.** first-registered-wins means
  a random order would resolve any future path collision differently from run
  to run.
- **Codec safety comes from `clientCtx`, not from a wrapper.** All three of its
  query paths use the SDK's gogoproto codec — the default gRPC conn and any
  historical conns are dialed with `grpc.ForceCodec(gogo)`, and the ABCI
  fallback marshals with `ctx.gRPCCodec()`. That is what keeps proto v2
  reflection away from gogoproto custom types (`math.Int`, `math.LegacyDec`).
- **The block endpoints are answered ahead of the mux** by `preIntercept`,
  because the gogogateway JSONPb marshaler cannot render their `*time.Time`
  fields. Everything else falls through.
- **The mux's marshaler is load-bearing, and a module can steal it.**
  `EmitDefaults` + `OrigName` produce `default_send_enabled: false` rather than
  an omitted `defaultSendEnabled`. More importantly the marshaler must be the
  *gogo* one: grpc-gateway's own `JSONPb` marshals through
  `github.com/golang/protobuf/jsonpb`, which hits proto v2 reflection and
  **panics on every `math.Int` / `math.LegacyDec` field**.

  `RegisterGRPCGatewayRoutes` is an open door here — `x/gnovm` calls
  `runtime.SetHTTPBodyMarshaler(mux)`, which overwrites the single wildcard
  marshaler entry and so breaks *every* route, not just its own. That is why
  `registerGatewayRoutes` re-asserts the marshaler after the module loop, and
  why it wraps it in `HTTPBodyMarshaler` (keeping the `google.api.HttpBody`
  rendering gnovm wanted, without the proto v2 marshaler underneath).

  When this regressed, all 17 endpoints whose response carries a custom type
  answered 500 while the other 16 stayed green, and the only evidence anywhere
  was one `gateway_fix: handler panic` line per request on the node's stderr.
  Assert the marshaler **after** registration, never on a freshly built mux — a
  fresh-mux check passes while the live node is fully broken.

## Linting and Error Handling

`make lint` runs golangci-lint with [.golangci.yml](../.golangci.yml); the
`lint` GitHub workflow runs it on every push and pull request. Besides the
defaults it enables errorlint, misspell (no locale: British spellings such as
`CANCELLED` are deliberate), nolintlint, gosec G115 (integer conversions that
can overflow) and forbidigo, which bans `time.Now` and `math/rand` /
`crypto/rand` in on-chain module code (`x/`, `app/`); validators would
disagree. Generated `*.pb.go` files are excluded.

- **Never discard a store error.** A failed `Set`/`Remove`/`Walk` must not
  vanish behind `_ =` or a bare call. In a msg handler or a keeper function
  that returns an error, return it. In BeginBlock/EndBlock paths and
  cross-module callbacks, where a returned error would halt the chain or
  change the caller's contract, log it through the context logger
  (`sdk.UnwrapSDKContext(ctx).Logger().Error(...)`).
- **`IndexedMap.Remove` fails on a missing key** (it reads the value to drop
  its index entries); a plain `Map.Remove` does not. To "make sure it is
  gone", use `commontypes.RemoveIndexed(ctx, m, key)` from
  [x/common/types/collections.go](../x/common/types/collections.go), which
  treats a missing record as removed and returns every other error.
- **Compare errors with `errors.Is`.** collections wraps `ErrNotFound`
  (`"%w: key ..."`), so `err == collections.ErrNotFound` is never true.
- **Tests check setup writes** with `require.NoError(t, ...)`; a silently
  failed fixture makes a test pass or fail for the wrong reason.
- **Run the app simulations with `make test-sim`**, not with the default
  seed. The four simulation tests in `app/sim_test.go` only prove something
  on a seed that runs to the end. The SDK simulator draws its own evidence
  rate from the seed, double-sign evidence tombstones a validator for good,
  and on many seeds (42, the default of `ignite chain simulate`, among them)
  its mock validator set empties part-way; the run then ends with
  `t.Skip("skipping: empty validator set")`, which `go test` reports as `ok`
  although no import/export comparison and no end-of-run invariant was
  evaluated. `test/run_simulations.sh` runs the four tests on a fixed list of
  completing seeds at ignite's default size and fails on a skip. The list
  goes stale when simulation operations are added or reweighted (the random
  stream shifts): replace a seed that starts to skip with
  `test/run_simulations.sh --scan 1 30`.
- **Simulations deliver real transactions** (`GenAndDeliverTxWithRandFees`)
  wherever a sim account can satisfy the handler, prechecking every handler
  precondition; a delivered tx the handler rejects fails the whole
  simulation. Do not write collections directly to fake a handler's effect
  (that produced state the chain never creates), and never make a sim account
  a group or committee policy: x/rep and x/vault correctly refuse such
  accounts as persons. Ops only a policy address can sign return a `NoOpMsg`
  explaining why.
- **Integer conversions (G115).** Use the helpers in
  [x/common/types/intconv.go](../x/common/types/intconv.go):
  `commontypes.Checked[T](v)` returns an error for untrusted input that may
  not fit (a msg field, say), and `commontypes.Saturate[T](v)` clamps
  values bounded by construction (block heights, epoch counts, lengths). A
  negative difference clamps to 0 instead of wrapping into a huge number
  that would pass a cooldown check. Compare a length against a param in the
  wider type: `len(x) > int(params.Max)`. A deliberate bit reinterpretation
  (a hash read as a PRNG seed) keeps its conversion with
  `//nolint:gosec // seed bits; wraparound is intended`. Do not import
  x/common/types from `tools/crypto` or `tools/tle` (built for wasm).
- **`//nolint` needs a linter and a reason**: `//nolint:gosec // bounded by
  max_x`, never a bare `//nolint`.

## Writing Regression Guards

- **Prove a new guard fails against the old behaviour.** Temporarily revert the
  predicate and re-run. It is the only way to tell a real regression guard from
  a test that passes vacuously, and it routinely turns up something — on one
  x/rep change it exposed a nil-pointer crash and revealed that one of six tests
  was not testing what it claimed.
- **Assert nil-safely on optional custom types.** A bare `.String()` on an unset
  `*math.Int` segfaults the *whole test binary*, hiding every other test in the
  run behind one panic. Use the `Deref*` helpers.
- **Check what the fixture's default authorization policy actually does.** In
  x/rep, `initFixture` defaults to `AlwaysAuthorized`, so every caller reads as
  Operations Committee and a test meant to exercise a staker-only path silently
  takes the committee branch and proves nothing. `NeverAuthorized` is too blunt
  — it also blocks setup calls like `ApproveProject`.

---

## When in Doubt

- Module specs live in `docs/x-<module>-spec.md`.
- Architecture overview: [architecture.md](architecture.md).
- Tokenomics: [tokenomics.md](tokenomics.md).
- Security: [security-hardening.md](security-hardening.md), [security-audit.md](untracked/security-audit.md), [security-audit-app.md](untracked/security-audit-app.md).
