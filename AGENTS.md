# AGENTS.md

Instructions for coding agents working on **taxfold**: a local-first tool that
takes a person's financial records (CSV, Excel, PDF, bank and broker exports),
normalises them, and compiles what they need to file and pay. Ireland is the
first jurisdiction.

Read this file at the start of every session. When you hit a recurring mistake,
add a rule here in the same change that fixes it.

## What taxfold is (and is not)

- It **organises and computes**. It produces a checklist of filings, the figures
  for each one, deadlines, and an evidence index pointing back to source rows.
- It **never files or pays** anything with Revenue, and never logs in to ROS or
  myAccount.
- Every output carries the notice: "Prepared by taxfold. Not tax advice. Check
  figures before filing."
- Inspirations: Kenn Software's docbank (local-first, agent-native, verifiable,
  versions instead of overwrites) and Wes McKinney's moneyflow (load once,
  compute locally, fast keyboard UI, edits are queued and reviewed before they
  are committed).

## Build and test

- Go version: `go.mod` is the authority (Go 1.27.4 since 2026-12-06, the
  floor kenn-io's kit sets; the user approved the move). An older installed
  Go downloads 1.27.4 itself (`GOTOOLCHAIN=auto`, through the module proxy).
  Check unfamiliar syntax against that toolchain before calling it an error.
- Pure Go, standard library plus **six approved modules** (the user asked on
  2026-12-02 to use existing modules where they clearly beat hand-written code,
  without redoing finished work):
  - `modernc.org/sqlite` (approved 2026-12-01; v1.64.0 since the Go 1.27 move).
  - `github.com/ncruces/go-sqlite3` (MIT; v0.39.1; approved by the user
    2027-01-01 for the browser demo). It is compiled only under
    `//go:build js` (`driver_js.go`, `limits_js.go`), as the in-memory SQLite
    for the demo; it replaces nothing. `go list -deps ./cmd/taxfold` must
    never list it. It brings `ncruces/go-sqlite3-wasm/v6` (MIT-0, SQLite
    translated to Go) and `ncruces/julianday` (MIT). `make test-wasm` runs the
    store and query tests as `js/wasm`.
  - `github.com/ledongthuc/pdf` (BSD-3, no dependencies, Go 1.24; approved
    2026-12-02) for text PDFs, used only through `internal/pdf/text.go`, which
    turns its panics into errors and reads each page in isolation.
  - `github.com/xuri/excelize/v2` (BSD-3; v2.11.1) for .xlsx, used only in
    `internal/ingest/table.go`. It brings `golang.org/x/text` (used for
    Windows-1252 CSVs), `x/crypto`, `x/net`, `richardlehane/mscfb` and
    `msoleps` (Apache-2.0), `tiendc/go-deepcopy` (MIT), `xuri/efp`, `xuri/nfp`.
  - `go.kenn.io/kit` (Kenn Software, Apache-2.0; v0.64.0; approved 2026-12-06
    with the Go 1.27 move). Import only `tui/*` (in `internal/tui`) and
    `provenance` (`version --json`). Never import `telemetry` or
    `selfupdate` (#8), nor its storage, embedding or agent packages without
    asking: taxfold has its own.
  - Charm's `charm.land/bubbletea/v2` and `charm.land/lipgloss/v2` (MIT;
    approved 2026-12-06) for `taxfold tui`, the versions kit's `tui/*` use.
    Bubbles is not used: the TUI's tables are a few lines over kit. Their
    `github.com/charmbracelet/x/term` is also used directly, to read a
    backup passphrase without echo (same module and version, nothing new).
- Backups (`internal/app/backup.go`) use only the standard library:
  AES-256-GCM, PBKDF2-HMAC-SHA256 (`crypto/pbkdf2`), gzip and tar. The
  unencrypted database snapshot is staged inside the profile folder, never
  in a shared temp folder. Restore writes only into a new, empty folder.
  `CGO_ENABLED=0` must always
  build. Adding any other module needs the user's approval and a note here.
- The web app's frontend (approved by the user 2026-12-02, Kishtin's stack):
  Svelte 5 (runes, TypeScript strict), `@kenn-io/kit-ui` as a git submodule
  in `frontend/vendor/kit-ui` (Apache-2.0, pinned commit), `@lucide/svelte`,
  built with Vite and Bun into `frontend/dist/`, embedded with `//go:embed`.
  Nothing from `dist/` is committed: `make build`, `make test` and
  `make check` run `make frontend` first, so building from source needs Bun;
  a plain `go build` fails clearly until then. kit-ui's peers (marked,
  shiki, DOMPurify, @videojs/html) are installed so its source compiles and
  are bundled only where used. Never use kit-ui's `browser-telemetry` util
  (#8). Adding any other npm package needs the user's approval, a pinned
  version and a line in `NOTICE`.
  `@playwright/test` 1.66.1 (Apache-2.0; approved by the user 2027-01-01) is
  used only by `e2e/`, for the browser demo's tests.
  Before bumping a module, check its `go` directive does not raise ours:
  `curl -s https://proxy.golang.org/<module>/@v/<version>.mod | grep '^go '`.
- Storage is SQLite (`internal/store/sqlite`, `taxfold.db` per profile) behind
  the `store.Store` interface. The original JSON store was removed before
  any release, with no migration path (user, 2026-12-01). Every backend must pass
  `internal/store/storetest`; new store behaviour gets a case there.
- Commands:
  - `make build` builds `bin/taxfold`
  - `make test` runs `go test ./...` with the race detector off and `-count=1`
  - `make lint` runs `go vet ./...` and `gofmt -l` (must print nothing)
  - `make test-wasm` runs the store, query and worker-bridge tests as `js/wasm`
    under Node. `make demo` builds the browser demo into `frontend/dist-demo`,
    `make demo-e2e` runs the Playwright tests against it (locally with the
    installed Google Chrome, in CI with Chromium), and `make site` builds the
    published site into `bin/site`. The CI `demo` job runs `test-wasm` and
    `demo-e2e`; `.github/workflows/pages.yml` publishes `make site` on a push
    to `main`.
  - `make check` runs lint and test. Run it before every commit, chained:
    `make check && git commit ...`. Piping its output (`make check | grep`)
    hides a failure and lets a broken commit through (happened 2026-12-01).
- Every `testdata/*.csv` must import with the built-in formats: several tests
  import them all by glob. A fixture that needs a mapping lives beside it in
  `testdata/mappings/`.
- Golden files: `go test ./... -update` rewrites `testdata/*.golden`. Review
  every golden diff by hand before committing it. `.gitattributes` marks
  `testdata/**` `-text` so Windows checkouts keep LF (a CRLF golden failed
  CI on Windows, 2026-12-06). Paths passed to SQLite or into URIs must work
  with Windows drive letters (`C:/...`); `TestFileURI` covers the database.
- CI and releases: `.github/workflows/ci.yml` runs `make check` on Linux and
  `go test` on macOS and Windows; `release.yml` runs on a `v*` tag, builds
  every platform with `make dist` (version, commit, source time and
  distribution stamped with `-X`), checks the Linux binary's
  `version --json` with kit's `provenance.Check` (`TestReleaseBinary`,
  skipped elsewhere) and publishes a GitHub release. Only the user tags
  releases; agents never push tags. Workflows use only `actions/*` and
  `oven-sh/setup-bun`; another action needs the user's approval. The binary
  never checks for updates (#8).
- Never call work done until `make check` passes and you have run the CLI on a
  fixture in `testdata/` and read the output.
- Environment variables do not persist between agent shell commands. Pass
  `--dir` explicitly when importing fixtures and starting `serve` for
  screenshots, or the server reads an empty default profile.
- External modules: never turn off checksum verification (`GOSUMDB=off`,
  `GONOSUMDB`, `GOFLAGS=-insecure`) or route around the egress proxy. If
  `go get` cannot reach `proxy.golang.org` / `sum.golang.org`, stop and ask
  the user to allow those hosts or to vendor the module. Check first with
  `go list -m -versions modernc.org/sqlite`.
- Sessions here may start in a clone of `main` only. If `main` lacks recent
  work, check open PRs (`gh api repos/CathalByrneGit/taxfold/pulls`) and their
  branches before starting, and branch from the newest one.

## Repository layout

```
cmd/taxfold/          CLI entry point only. No business logic.
frontend/             Svelte 5 + kit-ui web app, built into frontend/dist/ and embedded (embed.go).
internal/model/       Core types: Record, Kind, Disposal, Settings, Redact.
internal/money/       Integer-cent arithmetic and currency.
internal/ingest/      CSV reader, delimiter/date sniffing, source profiles.
internal/store/       Store interface and shared types.
internal/store/sqlite SQLite backend (default) and its numbered migrations.
internal/store/storetest  Conformance suite every backend must pass.
internal/classify/    Keyword rules that suggest a Kind for each record.
internal/checks/      Completeness checks (coverage, month gaps, one-sided transfers). Data checks, not tax rules.
internal/juris/ie/    Ireland: rules by tax year, CGT, DIRT, dividends, checklist.
internal/report/      Markdown and JSON rendering of a computed result.
internal/web/         Local web app: the JSON API (api.go) and serving the embedded Svelte app.
internal/tui/         `taxfold tui`: Bubble Tea + kit/tui keyboard interface over internal/app.
internal/mcp/         `taxfold mcp`: MCP server (JSON-RPC over stdio) for AI agents.
cmd/taxfold-demo/     The browser demo's program (GOOS=js only): the web API as WebAssembly, in a Web Worker.
internal/demo/        The demo's invented person and the routes a browser tab cannot serve. Native tests.
e2e/                  Playwright tests for the demo (test tool only, never shipped).
website/              The landing page published with the demo.
internal/llm/         Opt-in model client (OpenAI-compatible); enforces #8 before any request.
internal/assist/      Builds the redacted prompt for a model; no calls, no tax logic.
internal/query/       Read-only SQL over a throwaway, redacted in-memory copy of payments and trades.
internal/fx/          ECB euro reference rates: parse the historical file, look up a date's rate, fetch on request.
internal/pdf/         Reads page images (and whether pages have text) from PDFs; stdlib only. pdftest writes synthetic PDFs.
docs/                 User and contributor docs. docs/PLAN.md is the roadmap.
testdata/             Synthetic fixtures and golden outputs only.
```

The root holds only entry points, `go.mod`, `Makefile`, `LICENSE`, `NOTICE`, the README and tool config.
Build output goes to ignored `bin/`. Scratch notes go to ignored `.scratch/`.

## Design invariants

1. **Money is never a float.** Use `money.Amount` (int64 minor units plus an
   ISO 4217 currency). Rounding happens only at defined points, using the rule
   the jurisdiction specifies, and is tested.
2. **Every figure is traceable.** Each computed number holds the IDs of the
   source rows (file hash + row/page) and the rule IDs that produced it.
   `taxfold explain <figure-id>` must be able to show the full chain.
3. **Tax rules are data with sources.** Rates, thresholds and deadlines live in
   per-year tables (`internal/juris/ie/rules_2026.go`, etc.). Each value has a
   `Source` URL (revenue.ie, irishstatutebook.ie, Finance Act) and an
   `Effective` date. No magic numbers in calculation code.
4. **Tax years are explicit.** A rule change (e.g. exit tax 38% in 2026, 35%
   from 1 Jan 2027) is a new table entry, never an edit to the old one.
5. **Ingest is lossless and immutable.** Imported files are stored by SHA-256
   and never modified. Re-importing the same file is a no-op. Corrections are
   new record versions, not overwrites.
6. **Edits are queued.** Classification changes go into a review queue and are
   applied together after the user confirms (moneyflow pattern). Nothing the
   user typed is silently overridden by a rule.
7. **Unknown is a valid answer.** If the engine cannot classify a row or is
   unsure a rule applies (e.g. whether a crowdfunding loan loss is a
   "debt on a security"), it flags the item for a human. It never guesses.
8. **Local-first.** Nothing leaves the machine except four kinds of call, all
   optional and switched on by the person. No telemetry, ever.
   - **FX rates**: ECB reference-rate fetches, cached and recorded as evidence.
   - **Live share prices** (approved by the user 2026-12-17): Yahoo Finance's
     public API, off by default, only when the person presses Refresh. The
     requests name the shares held (never quantities). Display only: no
     report or figure may read them.
   - **Live crypto prices** (approved by the user 2026-12-17): Kraken's public
     ticker, off by default, fetched only when the person presses Refresh or
     runs `taxfold prices update`. Requests ask for all pairs and never name
     the person's coins. For display on the Plan and filling in a what-if
     only; no report or figure may read them (`TestLivePrices`).
   - **Model calls** (AI plan A3 to A5; approved by the user 2026-12-01). Off
     by default, enabled per profile in settings. Only a model on this
     computer (for example llama.cpp on 127.0.0.1); cloud models were removed
     at the user's request on 2026-12-17 and any other endpoint is refused. Before each call taxfold shows what
     will be sent, with one exception (approved by the user 2026-12-17): the Ask
     page sends without a confirmation step, because the model is local. The
     person can open the prompt in a sidebar before or after sending; do not
     add the confirmation back. The assistant only
     reads, and answers from figures taxfold computed. For questions about the
     year it may also write a read-only SELECT over payments and trades
     (approved by the user 2026-12-17): taxfold runs it through
     `internal/query` and shows the rows to the person with the query; the
     rows are not sent back to the model and are never tax figures. It may also
     ask for a what-if sale (approved by the user 2026-12-17): the model only
     names the holding, amount and price, `App.WhatIf` does the computation,
     and a price or number of units is used only if the person typed it. It sends the fewest rows needed, redacts IBANs, PPSNs and
     card numbers with `model.Redact`, and records the model, endpoint and a
     SHA-256 of the prompt as evidence. A model's output is only ever a
     proposal (a mapping, a queued suggestion, a flag) that deterministic code
     checks; never a figure, never an applied change (#2, #6, #7). Images
     (scanned pages) cannot be redacted, so they are only ever sent to a model
     on this computer. Tests use a fake model and
     make no network calls. Providers use `net/http` from the
     standard library; an SDK module still needs approval. If no endpoint is
     set and the model name is a GGUF already on this computer, taxfold starts
     the installed `llama-server` for that one call and stops it after. It
     never downloads a model or a binary.
9. **Agent-native.** Every CLI command supports `--json` with a stable schema.
   Agents and humans use the same commands. Lists are `[]`, never `null`.
10. **The web app is local-only.** It binds to 127.0.0.1, requires the random
    token printed at startup, and calls the same packages as the CLI
    (`internal/app`). No business logic in handlers, templates or Svelte
    components. Every new feature gets a CLI command and a web route
    alongside its UI, both calling the same `internal/app` function.
    - The web app is Svelte + kit-ui (user, 2026-12-02; the html/template
      pages were ported in stages and removed once every page had moved). It
      is served at `/` and reads the JSON API under `/api/` (`writeAPI`:
      JSON, errors as `{"error": ...}`). A new page is an `internal/app`
      function, an API route in `internal/web/api.go` with a test in
      `api_test.go`, and a Svelte view. Writes take JSON
      (`readJSON`, Content-Type application/json, which a cross-site form
      cannot send) or multipart uploads; `guard` checks the session cookie,
      Host and Origin first.
    - Svelte: use kit-ui components (Table with TableSort or `unsorted`,
      Notice, Chip, Card, MetricCard, Button) instead of hand-rolled ones;
      `kit-ui-check` and `svelte-check --fail-on-warnings` run in
      `make check`. Format money only from integer minor units
      (`frontend/src/lib/api.ts`), never as floating-point euros.
    - Layout follows docbank through kit-ui's AppSidebar and TopBar: sidebar,
      top bar, workspace, and a right detail panel for the selected figure or
      record.
    - Colours and type come from kit-ui's tokens (theme.css, DESIGN.md);
      no hex colours in the app (kit-ui-check enforces it).
    - The CSP forbids inline scripts (Vite emits none). The app needs
      JavaScript; the CLI and MCP server are the no-JavaScript surfaces.
    - UI text is plain English for someone doing their own taxes. Buttons say
      what they do ("Queue change", "Apply all").
    - PRs that change a page include a screenshot of the real page with
      synthetic data (headless Chrome is fine).
    - **The browser demo is the one exception** (approved by the user
      2027-01-01): a separate build (`cmd/taxfold-demo`, `GOOS=js`), hosted
      publicly on GitHub Pages, that runs the same `internal/app` and
      `internal/web` code as WebAssembly in the visitor's own tab on an invented
      person's 2026 (`internal/demo`). `taxfold serve` and its checks (`guard`)
      are unchanged; the demo meets them rather than loosening them. It makes
      **no network request after it has loaded**, and a Playwright test
      enforces it (`e2e/tests/demo.spec.ts`, which presses every price,
      exchange-rate and model button). Demo code stays out of the normal
      binary and the normal app: `go list -deps ./cmd/taxfold` must not list
      `ncruces/go-sqlite3` or `internal/demo`, `__DEMO__` (a Vite `define`) gates
      the Svelte side, and `make frontend && ! grep -rlE "taxfold\.wasm|sample-bunq" frontend/dist`
      must succeed. Its date is fixed at 1 December 2026 (`demo.Today`). Visitors
      may import their own files (nothing leaves the tab).
    - The TUI (`internal/tui`) is a fourth surface over the same functions,
      for keyboard review (moneyflow style): one key queues a kind, `x`
      drops one, `A` applies only after `y`. It reads and queues; settings,
      values, imports and model calls stay in the CLI and web app. Text from
      statements goes through `termtext.SanitizeLine` before it is printed
      (statements are untrusted). Tests render every view at a split and a
      stacked size and check no line is wider than the terminal.
    - MCP (`internal/mcp`) is a third surface over the same `internal/app`
      functions. Agents may read anything and may only import files and
      queue kind changes. Never add an MCP tool that applies or discards the
      queue, changes settings or deletes data: those stay with the person.
      `TestToolList` pins the set of write tools. Tool errors use
      `isError` results; tool output never carries absolute paths.
11. **Bank formats are unverified until proven.** Source profiles are built
    from public descriptions of each export. Mark a profile `Verified: false`
    until someone confirms it against a real export (shape only, never commit
    the file). Unrecognised headers fall back to the generic profile and are
    flagged, never silently misread. A person's own formats are mappings
    (`ingest.Mapping`, JSON), always unverified, saved only after a test on
    a real file passes. Agents may test mappings (`test_mapping`), never save
    them. A built-in cash profile should have a twin in `testdata/mappings/`
    that `TestMappingsMatchBuiltins` proves gives identical records.
12. **Scope is PAYE-first, built for more.** Year one is a PAYE employee with
    savings and investments (Form 12 + CG1). Keep self-employed (Form 11),
    rental income and other countries possible: new income types are new
    `Kind`s and new rule tables, not special cases in existing code.

## Storage: SQLite migration

Done 2026-12-01 (approved by the user the same day). These rules still apply
to every later storage change:

- Driver: `modernc.org/sqlite` (pure Go, BSD-3), through `database/sql`.
  `CGO_ENABLED=0` must still build. Add it to `NOTICE`.
- Keep the `store` API (`Import`, `Records`, `Trades`, `QueueEdit`,
  `ApplyQueue`, `Settings`, ...) so `internal/app`, the CLI and the web app do
  not change. It is an interface (`store.Store`).
- One shared conformance test suite (Kishtin pattern) runs against every
  backend. Existing `store_test.go` cases move into it.
- Schema in `internal/store/sqlite/migrations/NNNN_name.sql`, applied in
  order and recorded in a `schema_migrations` table. Never edit a migration
  that has shipped.
- Tables: `files` (hash PK, name, profile, imported_at), `blobs` stay on disk
  by SHA-256, `records` with a `record_versions` history (corrections add a
  version, never overwrite), `trades`, `queue`, `history`, `settings`
  (key/value JSON).
- Enums (`kind`, `side`, `class`) are TEXT validated in Go, not SQLite CHECKs
  (docbank rule: CHECK and UNIQUE only for permanent invariants). Money is
  INTEGER minor units plus a TEXT currency.
- Rule suggestions (`ApplyRules`) refresh the latest `record_versions` row
  while its `kind_by` is not `user` or `profile`; only human corrections add a
  version, so `Record.Version` counts corrections.
- Reads come from an in-memory copy reloaded when `PRAGMA data_version`
  changes (another process committed), so `taxfold serve` sees CLI changes.
- Use WAL mode, one writer, `busy_timeout`; open with `_pragma=foreign_keys(1)`.

## Candidate dependencies (ask before adding each)

| Need | Module | Licence | Replaces |
|---|---|---|---|
| Storage (added) | `modernc.org/sqlite` | BSD-3 | JSON store |
| Demo storage (added) | `github.com/ncruces/go-sqlite3` (js build only) | MIT | nothing (modernc does not build for js/wasm) |
| Excel import (added) | `github.com/xuri/excelize/v2` | BSD-3 | hand-rolled zip/xml reader (planned, not built) |
| MCP (declined) | `github.com/modelcontextprotocol/go-sdk` | MIT | `internal/mcp`, already built and tested: not worth redoing |
| PDF text (added) | `github.com/ledongthuc/pdf` | BSD-3 | nothing (text PDFs were refused) |
| Web UI (added) | Svelte + kit-ui (as docbank/Kishtin) | MIT / Apache-2.0 | html/template pages (removed 2026-12-02) |
| TUI (added) | `go.kenn.io/kit` (tui/*, provenance) + Bubble Tea v2 + Lip Gloss v2 | Apache-2.0 / MIT | nothing (new surface) |

## Ireland: first jurisdiction

The `ie` package implements, per tax year:

- **CGT**: share matching (FIFO; s581: shares bought in the 4 weeks before a
  sale are matched first, latest first, and a loss is restricted when the
  shares are bought back within 4 weeks after), splits keep cost (s584), cash
  takeovers are sales, share exchanges and mixed mergers are flagged (s586) until
  the person settles them with market values (`taxfold value reorg`: cost split
  by value, cash part a disposal), a
  broker's position closure sells the whole holding, crypto disposals (rewards
  enter at the value given, else zero, and are flagged: Revenue's crypto manual
  is silent on staking; coins sent or received are flagged), the €1,270 annual exemption, loss carry-forward, the two payment
  periods (gains 1 Jan to 30 Nov due 15 Dec; December gains due 31 Jan) and the
  return deadline (31 October of the following year, Form CG1 or Form 11).
- **Debts**: losses on simple debts are not allowable for the original creditor
  (TCA 1997 s541). Crowdfunding subordinated loans are flagged for review, never
  auto-claimed.
- **Deposit interest**: Irish DIRT-deducted interest vs foreign or untaxed
  interest (declared on Form 12/11 at the DIRT rate).
- **Dividends**: Irish (25% DWT credit) and foreign, taxed on the gross at the
  marginal rate. Foreign tax is credited up to the treaty rate (table
  `DividendTreatyRate`, US 15% so far) and capped at the Irish tax on the
  dividend; who withheld is a per-institution setting, unknown by default.
- **USC and PRSI** on investment income (rules tables `USCBands`,
  `USCExempt`, `PRSIUnearned`; 2026 only so far). USC is stacked on the gross
  pay the person enters (`paye_income_cents`) and never charged on deposit
  interest; PRSI (PAYE only, blended rate for a mid-year change) covers
  dividends and interest. A year without rates is flagged, never guessed;
  the person can enter that year's rates with their source page
  (`taxfold value rates`), which fill the gap but never override a table.
  Rates are not fetched: Revenue publishes none machine-readable, and #8
  does not allow it.
- **Funds/ETFs** (`funds.go`): trades with `Class: fund` skip CGT. Sales are
  matched FIFO per ISIN and taxed at the exit-tax rate for the year (or
  `Settings.ExitTaxRateBps` if set, shown as `settings.exit.rate`); no
  exemption and no loss relief. Distributions (`fund_distribution`) are taxed
  at the same rate. Every 8th anniversary of units still held is a deemed
  disposal task (taxfold has no prices, so the person supplies the value).
  Buying a non-IE EU fund (by ISIN prefix) makes the person chargeable:
  Form 11 replaces Form 12.
- **Filing triage**: Form 12 vs Form 11 (non-PAYE income over €5,000 gross).

Any rate or rule you add needs a source URL and a test with a worked example
taken from Revenue guidance where one exists.

## Private data boundary

- Tracked files use **synthetic data only**. No real names, IBANs, PPSNs,
  account numbers, file paths or amounts from a real person.
- Never commit anything under a user's data directory (`~/.taxfold/`).
- Logs must never print full IBANs, PPSNs or card numbers. Use `model.Redact`.
- If a user asks you to run taxfold on their real files, keep the files
  read-only, write output outside the repo, and delete temporary copies after.

## Conventions

- Format with `gofmt`; `make check` must pass before committing.
- Return errors with context: `fmt.Errorf("import %s: %w", name, err)`. Do not
  panic in request paths.
- Table-driven tests. Every threshold (exemption, Form 11 limits) is tested
  below, on and above its boundary.
- Golden files (`testdata/*.golden`) change only on purpose; say why in the commit.
- Don't document unbuilt features as if they exist. AGENTS.md and docs/PLAN.md
  describe intent; README and docs/formats.md describe what ships.

## Licence and dependencies

- taxfold is Apache 2.0 (`LICENSE`, `NOTICE`), like docbank and Kishtin.
- Standard library first. Ask before adding any module and explain what it
  replaces. Only licences compatible with Apache 2.0 (MIT, BSD, ISC, Apache
  2.0); never GPL or AGPL. Record any new dependency in `NOTICE`.

## Git rules

- Work on feature branches. Never commit to or push to `main`. Never amend or
  force-push. Agents open PRs and never merge them.
- One logical change per commit. Run `make check` first.
- PR descriptions lead with the user-visible result, in plain English.

## Never do

- Use floats for money.
- Hard-code a rate, threshold or deadline in calculation code.
- Submit, upload or send anything to a tax authority.
- Call a model without the person's opt-in, send it unredacted identifiers, or
  let its output become a figure or an applied change.
- Auto-claim a relief or loss the rules mark as uncertain.
- Commit real personal data or leave real-data copies behind.
- Commit to `main`, force-push, or merge PRs.

## PDF reader

`internal/ocr` reads scanned statement pages with two Pleias-OCR models in ONNX
Runtime, loaded at run time through `github.com/ebitengine/purego` (a dependency
the user approved on 2026-12-17). It stays optional: taxfold must build with
`CGO_ENABLED=0` for every release platform and work with none of its files
installed. Tests must not need them.
