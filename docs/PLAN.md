# taxfold plan

Status: **approved 2026-12-01.** Decisions:

- Name: taxfold, at github.com/CathalByrneGit/taxfold. Apache 2.0, following Kishtin.
- Interfaces: CLI plus a local web app (docbank-style). TUI later.
- First sources: Revolut, Raisin, bunq, and Irish banks (AIB, Bank of Ireland, PTSB).
- Scope: PAYE plus investments first (Form 12 + CG1), designed to grow to Form 11.
- Standard library plus `modernc.org/sqlite` (see AGENTS.md); SQLite store since 2026-12-01.

Milestones 1 to 5 are delivered as one vertical slice: import, classify,
compute and report, from both the CLI and the web app.

### Delivered (2026-12-01)

- Import with profiles for Revolut, bunq, Raisin, AIB, BOI, PTSB, plus generic and trades templates.
- Idempotent, content-addressed store; queued edits with history.
- Ireland 2026 and 2027 rule tables, each value sourced.
- Interest (DIRT at source vs untaxed), Irish and foreign dividends, Form 12 vs Form 11 test.
- CGT: FIFO, exemption, loss carry-forward, payment periods, 4-week rule flagged (not applied).
- CLI (`import`, `records`, `set-kind`, `review`, `settings`, `report`, `explain`, `serve`) with `--json`.
- Local web app: checklist, records with queued reclassification, review, import, settings, explain.
- Funds and ETFs: exit tax by year (38% 2026, 35% 2027) with a settings override, distributions,
  no loss relief, 8-year deemed disposal tasks, Form 11 when an EU (non-IE) fund is bought.
- SQLite store (`taxfold.db`, pure Go `modernc.org/sqlite`) behind a `store.Store`
  interface, with numbered migrations, record version history, a conformance suite
  for backends. The unreleased JSON store was removed without a migration.
- `taxfold mcp` (AI step A1): MCP over stdio, 13 tools (11 read, plus import and
  queue a kind change); agents cannot apply, discard or change settings.
- Completeness checks (`taxfold check`, Checks page, `run_checks`) and a deadlines
  calendar with `.ics` export (`taxfold deadlines`, Deadlines page, `list_deadlines`).
- Kind suggestions (A5): a model proposes kinds for up to 40 unclassified
  records; each is queued with "llm:<model>" and its reason (migration 0004),
  never replacing the person's own queued change (`taxfold review suggest`,
  Review page).
- Scanned PDF statements (A4): a stdlib PDF image reader (`internal/pdf`), page
  images sent only to a local model, rows checked and reconciled against the
  statement's balances, written as an `extracted` CSV the person imports
  (`taxfold extract`, Import page).
- Model-suggested mappings (AI step A3): opt-in model settings (any
  OpenAI-compatible server; local by default, cloud only with a named opt-in, keys from
  the environment), a redacted 8-row prompt shown before sending, every call
  logged in `model_calls` (migration 0003), proposals tested like any mapping and
  never saved automatically (`taxfold mapping suggest`, Formats and Settings pages).
- Mappings (AI step A2): JSON descriptions of cash statement formats, tested on a
  real file before saving (`taxfold mapping`, Formats page, MCP `test_mapping`), with
  each built-in cash profile proven equivalent in `testdata/mappings/`. Migration
  0002 stores them.

### Handoff (2026-12-01, after the SQLite migration)

State:
- `main` holds PRs #1 and #2. The SQLite migration is on branch
  `claude/sqlite-migration-qj790j` with its own PR; branch from it if that PR
  is still open.
- Go modules download in this sandbox (proxy.golang.org and sum.golang.org are
  allowed). `modernc.org/sqlite` was pinned to v1.45.0 for Go 1.24 until the Go 1.27 move (2026-12-06).

- The same branch also carries the AI/analytics plan and `taxfold mcp` (A1).
  MCP was checked with raw JSON-RPC sessions against the real binary; an
  official-SDK client check was not run (installing the Python `mcp` package
  was blocked in that session).

- Analytics 2 (completeness, without balances) and 3 (deadlines calendar) are
  also on that branch, with screenshots in docs/screenshots.

- A2 to A5 are on the same branch too. A3 to A5 were tested against fake model
  servers only; no real model was run. A4 keeps page and PDF hash per row but
  not bounding boxes (vision models place them unreliably).

First task for the next session: try A3 to A5 with real local models (llama.cpp:
a text model, and a vision model on a synthetic scan
with legible text) and tune the prompts. Then a text-PDF reader (Next #5), so
text PDFs need no model. Other candidates are the
running-balance check, XLSX ingest, or moving built-in cash profiles onto their
mapping twins.

### Next

Open items first, then what is done (for the record).

1. **Web app polish** (Svelte + kit-ui): a command palette (kit-ui
   CommandPalette: jump to a page, a record, a figure), keyboard shortcuts on
   Review (moneyflow style: move, change kind, queue, apply), and Playwright
   end-to-end tests run by `make check` (as Kishtin's `e2e/`), covering
   import, queue, apply, settings and values with synthetic data. Then delete
   the old classic-page screenshots in `docs/screenshots/` once PR #3 is merged.
2. **2027 rates**: add USC bands and PRSI to the 2027 table once Revenue and
   the DSP publish them. Until then a person can enter them, with the source
   page, in the app (done 2026-12-02: `taxfold value rates`, Values page);
   entered rates only fill a gap.
3. **Account balances**: done 2026-12-02 (`Record.Balance`, migration 0008;
   AIB, BOI CSV and PDF, Revolut, PTSB, generic, mappings). Checks compare
   balances within and between statements; Year by year shows average
   balance and effective interest rate per account.
4. Savings accounts with no export (Raisin): done 2026-12-02 (`taxfold value
   savings`, Values page); interest is worked out from the amount, rate and
   dates and flagged as an estimate.
   **Verify bank profiles** against real exports (shape only) and flip
   `Verified`: AIB, PTSB, bunq, Raisin, Revolut current account. DEGIRO
   (transactions, account statement, portfolio) verified 2026-12-02.
5. **ETFs from ISINs**: done for DEGIRO (UCITS in the name, or an IE/LU ISIN
   from a fund provider). Still to do: other brokers' exports with ISINs.
6. **More dividend treaties** beyond the US (UK, Germany, ...) as needed.
7. **First release**: when the user is happy with the state of `main`, they
   tag `v0.1.0`; check the CI's macOS and Windows test runs before that, and
   try the Windows binary once on a real PC (data directory, `serve`, file
   paths). Then drop "No version has been tagged yet" from the README.
8. **Form 11 scope**: rental income, self-employment, preliminary tax, the 3%
   USC surcharge on non-PAYE income over €100,000, medical-card USC, Class S PRSI.

Agreed 2026-12-06 (user: "do 2, 3 and 4"), in build order. Each one gets an
`internal/app` function, a CLI command, a web route and, where it reads
well, a TUI view (AGENTS.md #10).

9. **Evidence pack**: one zip per year with the report, every figure's
   explanation, the source files by SHA-256, applied history and entered
   values; for an accountant or a Revenue query. Done (`taxfold evidence`).
10. **Encrypted backup and restore** of a profile (database snapshot plus
    blobs), passphrase-protected, nothing sent anywhere. Done (`taxfold backup`, `restore`).
11. **Year-end document checklist**: for each institution imported, which
    annual documents to download and whether the year is covered. Done
    (`taxfold documents`, the Checks page and the TUI), per account as the
    checks name it.
12. **What if I sell**: holding, quantity, price and date give the lots
    matched (first in, first out and the 4-week rule), the gain, the CGT
    after exemption and losses, and when it is due. Done (`taxfold whatif`, the Plan
    page): the sale is added to the real computation, nothing is stored.
13. **Using the annual exemption**: how much gain can still be realised tax
    free before 31 December, per holding at a price you enter, with the
    4-week buy-back rule and the spouse rule spelled out. Done: the Plan's "tax-free to
    sell now" per holding with a price, and in each what-if; notes from
    Revenue's pages. Revenue's s581 manual says "the same person in the same
    capacity" and is silent on a spouse buying back, so taxfold says so and
    does not decide (#7).
14. **Couples**: a profile each and a joint view; the exemption is per
    person, losses can be set against a spouse's gains when jointly assessed.
15. **Excess foreign withholding**: tax withheld above the treaty rate (not
    creditable), per institution, with the W-8BEN fix.
16. **Filing sheet**: each figure against the form section where it is
    entered (Form 12, Form 11, CG1), in entry order. Done (`taxfold sheet`, Filing
    sheet page, MCP `get_filing_sheet`): line numbers read from Revenue's
    2025 paper forms (each set names its year); lines that depend on a
    bank's or company's country, unquoted shares or Irish-domiciled ETFs are
    "check" with the options. New figures `cgt.charged.initial/later` give
    CG1 lines 24 and 25.
17. **PAYE credits and reliefs**: medical expenses, rent tax credit, remote
    working relief, tuition fees, flat-rate expenses, pension and AVC limits,
    as entered values with receipts as evidence; the 4-year claim window.
    Done for 2026 (`taxfold reliefs`, Credits and reliefs page, MCP
    `get_reliefs`): health expenses at 20% (less refunds), the rent credit
    (€1,000, €2,000 jointly), remote working (30% of bills by days, at your
    marginal rate), tuition fees (€7,000 cap, the 2026 disregard pending the
    Finance Act 2026), flat-rate expenses (marginal rate) and pension
    contributions by age band up to €115,000 of earnings. Each line names
    its Form 12 panel and Form 11 line. Receipts are kept by SHA-256 and go
    in the evidence pack. Not yet: nursing home fees, AVCs through payroll,
    the flat-rate list itself (you enter your occupation's amount), lines on
    the Filing sheet.
18. **RSU and ESPP**: shares acquired through an employer, with cost at the
    market value taxed through payroll; sell-to-cover; the ESPP discount.
    Done: the trades template's `scheme` and `market_value_eur` columns; the
    cost is the market value on the day (s552, Revenue's Share Schemes
    manual ch. 8; Revenue's RSU and ESPP examples as tests), the amount
    taxed through payroll is a figure not to declare again, sell-to-cover
    sales are matched with the day's shares by the 4-week rule, and shares
    received at no cost are flagged. Not yet: broker exports (Morgan
    Stanley at Work, Schwab, E*Trade, Fidelity) read directly, share
    options, and ESPPs drafted as options before 2024 (taxed by the
    employee, not through payroll).
19. **More brokers and exchanges** (unverified until a real export is seen):
    Trading 212, Interactive Brokers, Trade Republic, eToro, Coinbase,
    Kraken; coins moved between your own exchanges matched.

Also open, from the same review (group 1): the deemed-disposal credit (enter
the value on the 8-year date, compute the exit tax and credit it on the
eventual sale), a flag for gains on foreign currency, and suggestions learned
from your own corrections.

Done:

- 4-week rule (s581) for shares: identification, loss restriction, and release
  of the restricted loss against a gain on the shares bought back (per lot,
  capped at that gain). Corporate actions with market values (`taxfold value
  reorg`), splits, cash takeovers, position closures, renames.
- Dividends: foreign tax credit (US 15%). USC and PRSI on investment income
  for 2026.
- Ingest: XLSX (excelize), Bank of Ireland PDF statements, Revolut trading
  (all-time history; its totals include commissions, checked against the PDF)
  and crypto exports. Employment income is out of scope (user, 2026-12-02):
  Revenue's PAYE records cover it; taxfold only takes gross pay as an optional
  setting for USC.
- FX: ECB rates on request (`taxfold fx update`, or `fx import` of
  eurofxref-hist or an ECB Data Portal CSV); trades and payments not in euro
  converted at the day's rate, with the file's SHA-256 as evidence.
- Crypto: rewards enter at zero cost and are flagged (Revenue's manual is
  silent on staking); coin prices and the rewards-income decision are the
  person's (`taxfold value`, Settings); token migrations become renames.
- Analytics: plan, year by year, deadlines, completeness checks (see below).
- AI: A1 to A5 (see below).
- Web app: every page in Svelte + kit-ui over the JSON API; html/template
  pages removed.
- TUI (2026-12-06): `taxfold tui` on Bubble Tea v2 and kenn-io's kit
  (tui/*), with Go 1.27.4; Checklist with figure explanations, Records with
  one-key kind queueing, Review (drop one, apply or discard after y), Plan,
  Year by year, Checks. `review drop ID` and the Review page's Drop button
  came with it. `version --json` prints kit's provenance record, which the
  release workflow checks against the built binary.
- Distribution (2026-12-03): CI (`make check` on Linux, Go tests on macOS
  and Windows) and a release workflow: a `v*` tag builds Linux, macOS and
  Windows binaries (`make dist`) with SHA256SUMS on a GitHub release.

## AI and analytics plan (agreed 2026-12-01)

The rule for every AI feature: **the model proposes, deterministic code
decides.** Model output becomes a parser mapping, a queued suggestion or a
flag. It never becomes a tax figure or an applied change. Invariants #2
(traceable), #6 (queued) and #7 (never guess) hold unchanged.

### AI steps, in order

| # | Step | Network | Done when |
|---|------|---------|-----------|
| A1 (**done**) | `taxfold mcp`: MCP server over stdio. Read tools (years, report, explain, records, files, profiles, settings, review queue) and two write tools (import a file, queue a kind change). No apply, discard or settings tools: those stay with the person. | None: the model lives in the client | An MCP client can import fixtures, compute, explain and queue a change; tests drive the protocol |
| A2 (**done**) | Declarative source profiles: a JSON mapping (columns, date format, sign convention, institution) usable instead of Go code, saved per header signature, `Verified: false` | None | A hand-written mapping imports a fixture to the same records as its Go profile |
| A3 (**done**) | Model-proposed mappings for unrecognised files. Redacted headers and a few rows go to a model, which returns an A2 mapping. taxfold parses with it and checks: every row used, sane dates, non-zero amounts (running balances not yet: they need `Record.Balance` kept at import). The person confirms once, then no model is needed for that layout. | Opt-in (allowed by #8 since 2026-12-01) | A wrong mapping is caught by reconciliation in tests (fake model) |
| A4 (**done**, no bounding boxes) | Vision model for scanned PDFs: table rows with page + bounding box as evidence, stored as a derived file linked to the PDF's hash, marked "extracted by <model>", checked against statement totals. Text PDFs get a plain parser first (Next #5). | Opt-in | Extracted rows reconcile with a synthetic statement's totals |
| A5 (**done**) | Model suggestions for leftover `unknown` records, as `KindBy: "llm:<model>"` entries in the review queue only | Opt-in | Suggestions never apply without `review apply` |

**Model provider (A3 to A5):** one small interface with a local backend
(such as llama.cpp, the default) and an opt-in cloud backend. Each call
shows what will be sent, redacts IBANs, PPSNs and card numbers with
`model.Redact`, and records the model name and a prompt hash as evidence.
AGENTS.md invariant #8 was changed on 2026-12-01 (user's decision) to allow
opt-in model calls, local by default, under the conditions listed there.

**MCP privacy note:** `taxfold mcp` sends tool results to whichever model the
client uses, which may be a cloud model. Account numbers are already redacted
at import; descriptions, amounts and dates are not. The docs must say so plainly.

### Analytics, by value

Each one is an `internal/app` function with a CLI command and a web page, so
it is also an MCP tool.

1. Tax planning (**done** 2026-12-02, `taxfold plan`, Plan page, MCP
   `get_plan`): tax-free room from the exemption and losses, payment dates
   by sale window, 4-week warnings, break-even and tax-free prices per
   holding; a closed year shows holdings at 31 December.
2. Completeness checks (**done**, except balances): late starts, early stops,
   month gaps and one-sided transfers. Still to do: running-balance gaps, which
   need `Record.Balance` kept at import (model, profiles and a schema migration).
3. Deadlines calendar, including future 8-year deemed disposals; `.ics` export (**done**).
4. Year over year (**done** 2026-12-02, `taxfold summary`, Year by year page,
   MCP `get_summary`): interest, dividends, fund distributions, fees and
   realised gains per year and institution. Still to do: effective interest
   rate per account (needs balances).
5. Unrealised position (**done** on the Plan page): cost, holding period,
   break-even, and value and gain if sold at a price the person entered.
6. Fees report (**done** as part of the summary): fee payments less refunds.
   Commissions sit inside trade totals; FX spreads are not in exports.
7. Preliminary tax estimate (with Form 11 scope).

### Order of work

1. A1 `taxfold mcp`.
2. Analytics 2 and 3 (completeness, deadlines calendar).
3. A2 declarative profiles.
4. A3 model-proposed mappings (#8 decided 2026-12-01).
5. A4 vision model for PDFs, after the text-PDF parser.

## Goal

A person drops their year's records into taxfold and gets back:

1. A checklist: which returns to file (Form 12, Form 11, CG1), what to pay, and by when.
2. The figures for each box, each traceable to source rows.
3. A list of items that need a human decision, with the reason.

## Architecture

```
files ─► ingest ─► raw rows ─► classify ─► typed records ─► juris/ie ─► report
 (csv,    (format   (stored by   (rules +    (Disposal,       (rules by    (checklist,
  xlsx,    readers +  SHA-256,    review      Interest,        tax year)    figures,
  pdf)     source     immutable)  queue)      Dividend...)                  deadlines,
           profiles)                                                        evidence)
```

- **Single Go binary**, pure Go, SQLite store in `~/.taxfold/<profile>/`.
- **CLI first** (`taxfold import`, `review`, `compute`, `report`, `explain`),
  every command with `--json`. TUI review screen later. MCP server after that.
- **Jurisdiction interface** so the UK, US etc. can follow without touching the core:

```go
type Jurisdiction interface {
    Code() string                                   // "IE"
    TaxYears() []int
    Compute(year int, recs []model.Record) (*Result, error)
    Checklist(r *Result) []report.Item
}
```

## Milestones

| # | Deliverable | Done when |
|---|-------------|-----------|
| 0 | Repo skeleton, AGENTS.md, Makefile, `money` package | `make check` passes (**done**) |
| 1 | Model + SQLite store + generic CSV import with column mapping | Import a synthetic CSV twice; second import is a no-op |
| 2 | Source profiles: bunq, Revolut, Raisin, Degiro, a crypto exchange CSV | Each profile has a synthetic fixture and golden test |
| 3 | Ireland CGT: FIFO matching, 4-week rule, exemption, losses, payment periods | Matches Revenue worked examples in tests |
| 4 | Ireland income side: foreign interest, DIRT, dividends, DWT, exit tax | Form 12 figures for a synthetic person match a hand-checked golden |
| 5 | Report: checklist + deadlines + evidence index (Markdown, CSV, JSON) | `taxfold report --year 2026` reads correctly end to end |
| 6 | XLSX (excelize) and text-PDF (statements, P60/Employment Detail Summary) ingest | Fixtures parse to the same records as their CSV twins |
| 7 | Review queue + Bubble Tea TUI | Queue, review, apply edits in one session |
| 8 | `taxfold mcp` for agents (step A1) | An agent can import, compute and explain via MCP (**done**) |

## Later options

- Svelte + kit-ui web app: done 2026-12-02 (polish is Next #1).
- Browser demo: the real web API as WebAssembly in a Web Worker, on an invented person's 2026, published to GitHub Pages (`internal/demo`, `cmd/taxfold-demo`, `e2e/`, `website/`). Built 2027-01-01; it goes live once the repository's Pages source is set to GitHub Actions. Non-goals: saving between visits, a hosted taxfold for real filing, offline use.
