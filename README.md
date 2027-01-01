# taxfold

taxfold organises your tax records and tells you what to file, what to pay and
by when. It runs on your own computer. Ireland is the first country supported.

> Prepared by taxfold. Not tax advice. Check figures before filing.

**[Try it in your browser](https://cathalbyrnegit.github.io/taxfold/)** with an invented person's records. Nothing to install, and nothing is uploaded.

## What it does

1. **Import** bank and investment statements: Revolut (current account,
   stocks and crypto), DEGIRO, bunq, Raisin, AIB, Bank of Ireland (CSV or PDF statement), PTSB, or
   the generic cash and trades templates, as CSV or Excel (.xlsx). For any
   other bank, describe its export once in a small JSON *mapping*, test it on a
   real file and save it (see [docs/formats.md](docs/formats.md)).
2. **Classify** each payment (interest, dividend, salary, transfer...). Rules
   suggest; you review and confirm changes in one batch.
3. **Compute** the Irish figures for a tax year: untaxed deposit interest, DIRT,
   Irish and foreign dividends with the DWT credit, and capital gains (first in,
   first out, the €1,270 exemption, losses carried forward, both payment periods),
   shares from your employer (RSUs and ESPP: the cost is the market value taxed
   through payroll, sell-to-cover included), and funds and ETFs under exit tax (38% for 2026, 35% from 2027, or your own
   rate in settings), with distributions, no loss relief and 8-year deemed
   disposal reminders. USC and PRSI on dividends and interest are estimated
   for 2026 (enter your gross pay in settings for USC).
4. **Report** a checklist with deadlines, the figures for each form, and a list
   of anything that needs your decision. `explain` traces any figure back to the
   exact rows and the sourced rule behind it.
   `taxfold sheet` (the Filing sheet page) puts each figure against its line
   on Form 12, Form 11 or CG1, in the order the form asks for it, with line
   numbers from Revenue's forms. Where the line depends on something taxfold
   cannot know (which country a bank or company is in), it shows the choices.
   `taxfold reliefs` (the Credits and reliefs page) works out the PAYE
   credits and reliefs you enter for 2026: health expenses, the rent credit,
   remote working, tuition fees, flat-rate expenses and pension
   contributions, with the Form 12 panel and Form 11 line for each, the tax
   each saves and the last day to claim (four years). Receipts you add are
   kept unchanged and go in the evidence pack:
   `taxfold reliefs add health --year 2026 --amount 850 --receipt gp.pdf`.
5. **Check** that nothing is missing: statements that start late or stop early,
   months with no records, and transfers between your own accounts where only
   one side was imported. Accounts with too few records to judge are shown as
   not checked.
6. **Plan** with a deadlines calendar: every filing and payment date, plus the
   8-year deemed disposal of fund units you still hold, years ahead. Export it
   to your calendar app as an `.ics` file. `taxfold plan` (the Plan page)
   shows how much more gain is tax-free this year, when tax on a sale would be
   due, where the 4-week rule bites, and for each holding the break-even price
   and the price up to which selling it all stays tax-free (with a value and
   the gain if sold when you enter a price). `taxfold whatif BTC --qty 0.5
   --price 60000` (or *What if I sell* on the Plan page) tries a sale before
   you make it: the purchases it is matched with, the gain, how much more
   CGT or exit tax it adds and when that is due. Nothing is stored.
   With a price covering today (Values page), the Plan also shows how many
   units of each holding you can sell now and stay within the €1,270
   exemption, with the rules to know first: buying back within 4 weeks,
   and what Revenue says (and does not say) about spouses and civil partners.
   `taxfold summary` (Year by year)
   sets every year side by side: interest, dividends, fees and realised gains,
   per institution.

In the web app, tax terms (CGT, DIRT, exit tax, deemed disposal, Form 11,
the 4-week rule...) are underlined: hover over one, or tab to it, for a
plain-English meaning and the Revenue page it comes from. The Glossary page
lists them all, as does `taxfold glossary [TERM]`.

It never files anything with Revenue and never logs in to ROS or myAccount.

## Install

taxfold is a single program with nothing else to install: no database server,
no account, no internet connection needed.

**Download.** Each tagged version is published on the
[Releases page](https://github.com/CathalByrneGit/taxfold/releases) for
Windows, macOS and Linux, with a `SHA256SUMS` file to check the download
against. No version has been tagged yet; until then, build from source.

- Mac and Linux: rename the file to `taxfold` and make it runnable
  (`chmod +x taxfold`). The binaries are not signed, so the first time macOS
  says it cannot check the developer: run `xattr -d com.apple.quarantine taxfold`,
  or allow it under System Settings, Privacy & Security.
- Windows: SmartScreen may warn about an unrecognised app: choose
  *More info*, then *Run anyway*. taxfold runs in a terminal (PowerShell):
  `.\taxfold.exe serve` starts the web app.

**Build from source.** Needs Go 1.27.4 (an older Go downloads it automatically), [Bun](https://bun.sh) (for the web app,
which is compiled into the binary) and `make`. Clone with
`--recurse-submodules`, or let `make build` fetch the kit-ui submodule.
`make build` takes under a minute and writes `bin/taxfold`; `make dist`
builds every platform into `bin/dist`.

## Quick start

```sh
make build
./bin/taxfold import statements/*.csv
./bin/taxfold settings --marginal 40 --dirt Revolut=yes --exit-rate 35
./bin/taxfold report --year 2026
./bin/taxfold explain interest.untaxed --year 2026
./bin/taxfold check --year 2026         # anything missing?
./bin/taxfold deadlines --ics > taxfold.ics
./bin/taxfold serve            # local web app on 127.0.0.1 (open the printed link)
./bin/taxfold tui              # or the keyboard interface in the terminal
```

Live crypto prices are optional and off by default: `taxfold prices on`, then
`taxfold prices update` (or Settings, then Refresh on the Plan page). They come
from Kraken's public API, show what your coins are worth now and are never used
in tax figures.

Data lives in `~/.taxfold/default` (override with `--dir` or `TAXFOLD_DIR`):
a SQLite database, `taxfold.db`, plus a `blobs/` folder holding each imported
file unchanged, named by its SHA-256.

Every command accepts `--json` for scripts and agents.

## Evidence pack

`taxfold evidence --year 2026` (or *Download evidence pack* on the Checklist)
writes one zip with everything behind the year's figures: the report, every
figure with the rows and rules that produced it, your imported files unchanged
(named by SHA-256), the changes you applied or queued, the values you entered,
the checks, any model calls, the credits and reliefs you claimed with their
receipts, and a `SHA256SUMS` file. Give it to an accountant
or keep it for a Revenue query; taxfold sends it nowhere, and the same data
always gives the same zip.

## Documents to keep

`taxfold documents --year 2026` (or *Documents to keep* on the Checks page)
lists, for each account you imported, what to download at the end of the year
and keep in case Revenue asks: full-year statements, the interest and DIRT
statement from an Irish bank, a broker's annual report and the full history
of trades behind any sale. For statements it says whether your imported files
already cover the year, start late or stop early, or have too few records to
tell.

## Backup

`taxfold backup` writes an encrypted copy of the whole profile (imported files,
records, changes, values, settings); it asks for a passphrase twice, or reads
`TAXFOLD_PASSPHRASE` or `--passphrase-file`. The Settings page has the same
as a download. `taxfold restore FILE --dir NEW-FOLDER` brings it back into a
new folder, checks every file against its SHA-256 and never overwrites a
profile. Encryption is AES-256-GCM with a key derived from your passphrase
(PBKDF2-SHA256, 600,000 rounds); without the passphrase the backup cannot be
opened, by you or anyone.

## Keyboard interface (TUI)

`taxfold tui` opens the same data in the terminal, for fast review:

- `1`–`6` switch between Checklist, Records, Review, Plan, Year by year and
  Checks; `[` and `]` change the tax year; `?` lists every key.
- On Records, move with `j`/`k` and press one key to queue a kind for the
  selected record (`t` transfer, `i` interest, `d` foreign dividend, `e` Irish
  dividend, `f` fee, `o` other income, ...); the cursor moves on. `a` shows only
  unclassified records, `/` searches, `x` drops a queued change.
- `A` applies the queue, and only after you press `y`. On the Checklist,
  selecting a figure shows the records and rules behind it.

Settings, values and imports stay in the CLI and the web app.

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

## Reading scanned statements (optional)

taxfold can read scanned or photographed PDF statements itself, in about half
a second a page on a laptop CPU, with two small models from
[Pleias-OCR](https://huggingface.co/PleIAs/Pleias-OCR) (MIT). No Python and no
chat model is involved. It needs ONNX Runtime and the models in `~/models/pdf`;
on Linux (x86-64) this downloads both, about 55 MB:

```sh
scripts/get-pdf-reader.sh
```

On macOS, put `libonnxruntime.dylib`, `det.onnx`, `rec_base.onnx` and
`vocabs.json` there yourself. Then choose **Pleias-OCR** under Settings, AI,
Reading PDFs (or `taxfold settings --model on --read-model pleias`). Every row
it reads is checked against the statement's running balance, and nothing is
imported until you import it.

You can choose Pleias-OCR for PDF statements that have real text in them too
(`taxfold settings --text-model pleias`). taxfold uses the text directly when
it reads cleanly, and otherwise renders the pages with `pdftoppm` (from
poppler-utils) and reads those.

## Explore your payments and trades

The Explore page in the web app shows tables and charts of your payments and
trades, and `taxfold query 'SELECT ...'` does the same in the terminal
(`taxfold query` alone lists the tables). Queries run on a throwaway copy and
cannot change anything.

With a model switched on, the Ask page can write the query for you (each tool
it uses is shown, with what it was asked and what came back): "chart my dividends
by month". Type `#` to point a question at your payments or trades. You see the result and the query it wrote. You can also ask "what
if I sold half my Apple at 210?" and taxfold works out the tax on that sale, or
on several holdings sold together. It will ask you for a price rather than let
the model pick one. Models get queries wrong
sometimes, so check it before relying on a number.

## Model suggestions (optional, off by default)

For a bank taxfold does not read, a language model can propose the mapping.
It has to be a model on your own computer (llama.cpp, Unsloth Studio, LM
Studio); taxfold refuses to send anything to any other address.

If llama.cpp is installed (`llama-server`, or the `llama` command from
[llama.app](https://llama.app)) and you have already downloaded a model, you do not
need to start anything: pick the model in Settings (or use its name from
`taxfold settings`) and taxfold starts llama.cpp for each suggestion and stops
it after.

```sh
taxfold settings --model on --model-name qwen3-4b
taxfold mapping suggest export.csv                    # shows exactly what would be sent; sends nothing
taxfold mapping suggest export.csv --send --out mybank.json
taxfold mapping add mybank.json export.csv            # you save it, after checking
taxfold model-calls                                   # every call: when, where, rows, prompt hash
```

Two more things a model can do, each previewed before anything is sent:

- **Suggest kinds** for unclassified records (`taxfold review suggest`, or the
  Review page). Keyword rules go first; this is for what they leave. It works
  best with a decision model such as
  [Kev-4B](https://huggingface.co/ggml-org/Kev-4B-GGUF) saved in
  `~/models/decision` and chosen as the model for sorting payments
  (`testdata/eval` compares models). With a chat model: At most 40 records go, with descriptions redacted. Each
  suggestion is queued with the model's name and reason; only you apply it,
  and a change you queued yourself is never replaced.
- **Read a PDF statement** (`taxfold extract FILE.pdf --pages 1-3`, or the Import
  page), all of it or just the pages you choose. Scans go as page images and
  text pages as redacted text, to a model **on this computer only**. taxfold
  checks the rows against the statement's balances and gives you a CSV to
  import. Bank of Ireland PDFs need no model, and a CSV export from your bank
  is always better.

For mappings, what is sent is the column names and at most 8 rows, with IBANs, account,
card and PPS numbers reduced to their last four characters. The proposal is
tested on the whole file like any mapping and is never saved or used without
you. The web app's Settings and Formats pages do the same. An API key is read
from an environment variable you name; taxfold never stores it.

## Status

![taxfold checklist with the figure inspector open](docs/screenshots/app-checklist.png)

Early. Bank formats are unverified against real exports (see
[docs/formats.md](docs/formats.md)). Scope is a PAYE employee with savings and
investments (Form 12 and CG1); Form 11 and other countries are planned. See
[docs/PLAN.md](docs/PLAN.md).

## Contributing

Read [AGENTS.md](AGENTS.md) first: it holds the design rules, commands and the
private-data boundary. `make check` must pass before every commit.
