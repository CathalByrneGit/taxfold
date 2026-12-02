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
- Model-suggested mappings (AI step A3): opt-in model settings (Ollama or
  OpenAI-compatible; local by default, cloud only with a named opt-in, keys from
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
  allowed). `modernc.org/sqlite` is pinned to v1.45.0 to stay on Go 1.24.

- The same branch also carries the AI/analytics plan and `taxfold mcp` (A1).
  MCP was checked with raw JSON-RPC sessions against the real binary; an
  official-SDK client check was not run (installing the Python `mcp` package
  was blocked in that session).

- Analytics 2 (completeness, without balances) and 3 (deadlines calendar) are
  also on that branch, with screenshots in docs/screenshots.

- A2 to A5 are on the same branch too. A3 to A5 were tested against fake model
  servers only; no real model was run. A4 keeps page and PDF hash per row but
  not bounding boxes (vision models place them unreliably).

First task for the next session: try A3 to A5 with real local models (Ollama:
a text model, and a vision model such as llama3.2-vision on a synthetic scan
with legible text) and tune the prompts. Then a text-PDF reader (Next #5), so
text PDFs need no model. Other candidates are the
running-balance check, XLSX ingest, or moving built-in cash profiles onto their
mapping twins.

### Next

1. Verify each bank profile against a real export (shape only) and flip `Verified`.
2. 4-week rule (s581): done for shares: identification, loss restriction,
   and release of the restricted loss against a gain on the shares bought
   back (tracked per lot, capped at that gain). Corporate actions with market
   values: done (`taxfold value reorg`).
3. Foreign tax credit per dividend: done for the US (15%); more treaty
   countries as needed. USC and PRSI on investment income: done for 2026
   (2027 rates to add once confirmed). Not covered: the 3% USC surcharge on
   non-PAYE income over €100,000, medical-card USC rates, Class S PRSI.
5. XLSX ingest: done with excelize (dates and numbers read as stored). Text PDFs: Bank of Ireland
   statements are done (`boi-pdf`, via the approved `ledongthuc/pdf`). The
   Revolut trading statement PDF is not needed for commissions: the CSV's
   totals already include them (checked 2026-12-02). Its ISINs would help
   recognise funds. Employment income is out of scope (user, 2026-12-02):
   Revenue's own PAYE records cover it; taxfold only takes gross pay as one
   optional setting, for USC on investment income.
6. FX conversion: done (2026-12-02). `taxfold fx update` fetches the ECB
   file on request, or `fx import` takes eurofxref-hist or an ECB Data Portal
   CSV; trades and payments not in euro are converted in the report at the
   day's rate, with the file's SHA-256 as a rule line.
9. Crypto (Revolut crypto export, done 2026-12-02): rewards have no value in
   the export and Revenue's crypto manual (Part 02-01-03) is silent on staking,
   so they enter the pool at zero cost and are flagged. Values the person
   enters (done 2026-12-02, `taxfold value`, Values page): coin prices value
   rewards, and market values settle mergers and spin-offs (s584). Whether
   rewards are income is the person's setting. Still to do: Revenue's own
   position on staking if it publishes one. Token migrations and ticker changes: done (`rename` side in the
   trades template).
7. Form 11 scope: rental income, self-employment, preliminary tax.
8. AI and analytics: see the next section. A1 (`taxfold mcp`), A2 (mappings)
   A3 (model-suggested mappings), A4 (scanned PDFs), A5 (kind suggestions) and
   analytics 2 and 3 are done.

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
(Ollama or llama.cpp, the default) and an opt-in cloud backend. Each call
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

- Svelte + kit-ui web app (started 2026-12-02, staged): the app shell,
  Checklist (with figure detail), Plan and Year by year are ported and read
  `/api/meta`, `/api/report`, `/api/explain`, `/api/plan` and `/api/summary`.
  Still classic (under `/classic/`): Records, Review, Deadlines, Checks,
  Import, Settings, Values, Formats. They need write endpoints (queue a kind,
  apply the queue, import, settings, values) before they move; then the
  classic pages and their templates are removed.
