# taxfold plan

Status: **draft, awaiting approval.** Nothing past milestone 0 is built yet.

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
| 8 | `taxfold mcp` for agents | An agent can import, compute and explain via MCP |

## Open questions for you

1. **Name and module path.** Working name `taxfold`, module `github.com/taxfold/taxfold`. What GitHub owner/repo should it live under?
2. **Interface.** CLI + TUI (moneyflow-style), or do you also want a local web UI (docbank-style) early?
3. **First sources.** I've assumed bunq, Revolut, Raisin, Degiro and one crypto exchange. Which ones do you actually use?
4. **Scope of year one.** PAYE individual with investments (Form 12 + CG1) only, or also self-employed (Form 11) from the start?
