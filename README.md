# taxfold

taxfold organises your tax records and tells you what to file, what to pay and
by when. It runs on your own computer. Ireland is the first country supported.

> Prepared by taxfold. Not tax advice. Check figures before filing.

## What it does

1. **Import** bank and investment statements: Revolut, bunq, Raisin, AIB,
   Bank of Ireland, PTSB, or the generic cash and trades templates. For any
   other bank, describe its export once in a small JSON *mapping*, test it on a
   real file and save it (see [docs/formats.md](docs/formats.md)).
2. **Classify** each payment (interest, dividend, salary, transfer...). Rules
   suggest; you review and confirm changes in one batch.
3. **Compute** the Irish figures for a tax year: untaxed deposit interest, DIRT,
   Irish and foreign dividends with the DWT credit, and capital gains (first in,
   first out, the €1,270 exemption, losses carried forward, both payment periods),
   and funds and ETFs under exit tax (38% for 2026, 35% from 2027, or your own
   rate in settings), with distributions, no loss relief and 8-year deemed
   disposal reminders.
4. **Report** a checklist with deadlines, the figures for each form, and a list
   of anything that needs your decision. `explain` traces any figure back to the
   exact rows and the sourced rule behind it.
5. **Check** that nothing is missing: statements that start late or stop early,
   months with no records, and transfers between your own accounts where only
   one side was imported. Accounts with too few records to judge are shown as
   not checked.
6. **Plan** with a deadlines calendar: every filing and payment date, plus the
   8-year deemed disposal of fund units you still hold, years ahead. Export it
   to your calendar app as an `.ics` file.

It never files anything with Revenue and never logs in to ROS or myAccount.

## Quick start

```sh
make build
./bin/taxfold import statements/*.csv
./bin/taxfold settings --marginal 40 --dirt Revolut=yes --exit-rate 35
./bin/taxfold report --year 2026
./bin/taxfold explain interest.untaxed --year 2026
./bin/taxfold check --year 2026         # anything missing?
./bin/taxfold deadlines --ics > taxfold.ics
./bin/taxfold serve            # local web app, opens on 127.0.0.1
```

Data lives in `~/.taxfold/default` (override with `--dir` or `TAXFOLD_DIR`):
a SQLite database, `taxfold.db`, plus a `blobs/` folder holding each imported
file unchanged, named by its SHA-256.

Every command accepts `--json` for scripts and agents.

## Use it from an AI assistant (MCP)

`taxfold mcp` serves your profile to an AI assistant over the Model Context
Protocol (stdio). There is no AI inside taxfold; the assistant brings its own.
It can import files, read the report, explain any figure, list records and
**queue** a reclassification. It cannot apply or discard queued changes or
change your settings: you review and apply with `taxfold review apply` or the
Review page.

Claude Code:

```
claude mcp add taxfold -- /path/to/bin/taxfold mcp --dir ~/.taxfold/default
```

Claude Desktop (`claude_desktop_config.json`), or any MCP client that runs a
local command:

```json
{"mcpServers": {"taxfold": {"command": "/path/to/bin/taxfold", "args": ["mcp", "--dir", "/home/you/.taxfold/default"]}}}
```

Privacy: whatever the tools return goes to the assistant's model, which may
run in the cloud. Account numbers are stored redacted, but dates, amounts and
descriptions are sent as they are. Use a local model if that matters to you.

## Status

![taxfold checklist with the figure inspector open](docs/screenshots/checklist.png)

Early. Bank formats are unverified against real exports (see
[docs/formats.md](docs/formats.md)). Scope is a PAYE employee with savings and
investments (Form 12 and CG1); Form 11 and other countries are planned. See
[docs/PLAN.md](docs/PLAN.md).

## Contributing

Read [AGENTS.md](AGENTS.md) first: it holds the design rules, commands and the
private-data boundary. `make check` must pass before every commit.
