// Command taxfold organises a person's tax records and compiles what they need to file.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"go.kenn.io/kit/tui/termtext"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/mcp"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
	"github.com/CathalByrneGit/taxfold/internal/tui"
	"github.com/CathalByrneGit/taxfold/internal/web"
	"github.com/charmbracelet/x/term"
	"go.kenn.io/kit/provenance"
)

// Release builds stamp these with -ldflags -X (make dist); `version --json`
// prints them as kit's provenance record, which the release workflow checks.
var (
	version      = "0.1.0-dev"
	commit       = ""       // full commit hash
	sourceTime   = ""       // commit time, RFC 3339
	distribution = "source" // "github-release" for release downloads
)

const usage = `taxfold - organise your tax records (Ireland first)

Usage: taxfold <command> [flags]

Commands:
  import FILE...        import statements: CSV, Excel (.xlsx) or PDF (Revolut, DEGIRO,
                        bunq, Raisin, AIB, BOI, PTSB, templates, your own mappings)
  profiles              list supported file formats (built-in and your own)
  mapping test MAPPING.json FILE   try a format you described on a sample file
  mapping add MAPPING.json FILE    save it (only if the test passes)
  mapping list|show NAME|remove NAME
  mapping suggest FILE [--send] [--out F]  ask your model to propose a mapping:
                        shows what would be sent; --send sends it (opt-in in settings)
  extract FILE.pdf [--send] [--out F.csv]  read a scanned PDF statement with your
                        local model; shows what would be sent; --send reads it and
                        checks the rows against the statement's balances
  model-calls           every call made to a model: when, where, what (hashes)
  value list            values you entered that no file holds (prices, mergers)
  value price ASSET EUR --from D [--to D] [--note N]
                        a coin's price in euro over dates, to value rewards
  value reorg --date D --from OLD --to NEW --qty Q --new-value EUR
              [--retained-value EUR] [--cash EUR] [--note N]
                        resolve a merger or spin-off with market values on the day
  value savings --institution BANK --opened D --amount EUR --rate PCT
              [--matures D] [--closed D] [--pays maturity|annually|quarterly|monthly]
              [--name N] [--note N]
                        a savings account with no export (e.g. Raisin): taxfold
                        works out the interest it pays, as an estimate
  value rates --year Y --usc-exempt EUR --usc-bands "12012:0.5,28700:2,70044:3,:8"
              --prsi PCT --source URL
                        a year's USC and PRSI rates, for a year taxfold does not
                        have yet (entered rates never replace built-in ones)
  value remove ID       stop using a value (it stays listed)
  fx                    show the exchange-rate file used for trades not in euro
  fx update             fetch the ECB's euro reference rates (the only time taxfold
                        contacts the ECB; kept by SHA-256 as evidence)
  fx import FILE        use a rates file you downloaded: eurofxref-hist.zip (or .csv),
                        or a CSV from the ECB Data Portal (data.ecb.europa.eu)
  prices [on|off|update]  current crypto prices for the Plan, from Kraken. Off by
                        default; "update" is the only one that goes online
  file HASH             what an imported file holds and what was read from it
  income YEAR PAY [RATE] pay and tax rate for a year that was different (PAY - for usual)
  warnings [hide|show|done|undo ID]  hide a warning on the Checklist, or check it
                        off as fine (display only: reports keep every warning)
  trade edit ID [--side buy|sell|reward|action|exclude] [--qty N] [--total EUR]
                        [--class share|fund|crypto] [--note N]
                        correct an imported trade; undo with "value remove"
  records [--all]       list imported records, for a year or all of them
  set-kind ID KIND      queue a change to a record's classification
  review [apply|discard|drop ID]  show, apply or discard queued changes, or drop one
  review suggest [--send] ask your model to suggest kinds for unclassified records;
                        shows what would be sent; --send queues its suggestions
  settings              show or change facts taxfold cannot read from files
  report                checklist, figures and deadlines for a tax year
  explain FIGURE-ID     show the records and rules behind a figure
  ask QUESTION [--figure ID] [--send]   ask your model about your figures
  query 'SELECT ...'    run a read-only SQL query over your payments and trades
                        ("query" alone lists the tables)
  sheet [--year Y]      where each figure goes on Form 12 / Form 11 / CG1, in
                        the order the form asks for it
  glossary [TERM]       what a term means (CGT, DIRT, deemed disposal...), with its source
  reliefs [--year Y]    PAYE credits and reliefs you entered: health, rent, remote
                        working, tuition, flat-rate expenses, pension; the panel
                        or line for each and the tax they save
  reliefs add KIND --year Y --amount EUR [--receipt FILE]...
                        enter a claim (KIND: health, rent, remote, tuition,
                        flat_rate, pension; "reliefs add" alone lists the flags)
  summary               year by year: interest, dividends, fees and realised gains,
                        per institution
  plan                  what you can still do this year: tax-free room for gains,
                        when tax on a sale is due, the 4-week rule, your holdings
  whatif BTC=0.5@60000 ETH=all@1300
                        several sales together (ASSET=UNITS@PRICE), sharing one exemption
  whatif ASSET --price P [--qty N] [--date D]
                        the tax on a sale you are considering (price per unit
                        after fees, or --total); nothing is stored
  check                 look for missing statements and one-sided transfers
  deadlines [--ics]     every filing, payment and deemed-disposal date;
                        --ics writes a calendar file to stdout
  serve                 start the local web app
  documents [--year Y]  the statements and certificates to download and keep,
                        per account, and whether your files cover the year
  evidence [--year Y] [--out F.zip]
                        a zip of the year's report, the rows and rules behind
                        every figure and your imported files, for an accountant
  backup [--out F] [--passphrase-file F]
                        an encrypted copy of the whole profile (asks for a
                        passphrase; or TAXFOLD_PASSPHRASE)
  restore FILE --dir NEW-FOLDER
                        restore a backup into a new folder (never over a profile)
  tui [--year Y]        keyboard interface in the terminal: review and queue
                        kinds fast, read the checklist, plan and checks
  mcp                   serve AI agents over MCP (stdio); they can read and
                        queue changes, never apply them
  version               print version

Common flags: --dir DIR (default $TAXFOLD_DIR or ~/.taxfold/default), --json

` + ie.Notice + "\n"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "taxfold:", err)
		os.Exit(1)
	}
}

// versionInfo is the provenance record of this binary.
func versionInfo() provenance.Info {
	info := provenance.Info{SchemaVersion: provenance.SchemaVersion, Version: version, Commit: commit, Distribution: distribution}
	if t, err := time.Parse(time.RFC3339, sourceTime); err == nil {
		info.SourceTime = t
	}
	return info
}

func defaultDir() string {
	if d := os.Getenv("TAXFOLD_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".taxfold"
	}
	return filepath.Join(home, ".taxfold", "default")
}

// flags common to every command.
type common struct {
	dir  string
	json bool
	year int
}

func newFlags(name string, c *common) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&c.dir, "dir", defaultDir(), "data directory")
	fs.BoolVar(&c.json, "json", false, "JSON output")
	fs.IntVar(&c.year, "year", 0, "tax year (default: latest with data)")
	return fs
}

// parse lets flags appear before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return nil
	}
	cmd, rest := args[0], args[1:]
	var c common
	fs := newFlags(cmd, &c)
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	case "version":
		if len(rest) > 0 && rest[0] == "--json" {
			return json.NewEncoder(out).Encode(versionInfo())
		}
		fmt.Fprintln(out, "taxfold", version)
		return nil
	}

	var profile, addr string
	var marginal int
	var rateBand string
	var exitRate float64
	var dirt, paye, wht string
	var ics, send bool
	var outFile, passFile string
	var mf modelFlags
	var vf valueFlags
	var rewards string
	var sale app.SaleForm
	var rf app.ReliefForm
	var receipts multiFlag
	payeIncome := "unset"
	var figureID, pageSpec string
	var allYears bool
	var tef app.TradeEditForm
	switch cmd {
	case "trade":
		fs.StringVar(&tef.Side, "side", "", "what it is: buy, sell, reward, action or exclude")
		fs.StringVar(&tef.Qty, "qty", "", "quantity")
		fs.StringVar(&tef.Total, "total", "", "total in euro")
		fs.StringVar(&tef.Class, "class", "", "share, fund or crypto")
		fs.StringVar(&tef.Note, "note", "", "why you changed it")
	case "records":
		fs.BoolVar(&allYears, "all", false, "list records from every year")
	case "reliefs":
		fs.StringVar(&rf.Amount, "amount", "", "euro paid in the year (health, rent, tuition, pension) or the flat-rate expense")
		fs.StringVar(&rf.Description, "description", "", "what it was for, e.g. \"GP visits\" or \"MSc fees 2026/27\"")
		fs.StringVar(&rf.Refund, "refund", "", "health: euro paid back by insurance or the HSE")
		fs.BoolVar(&rf.Dental, "dental", false, "health: non-routine dental treatment (Med 2)")
		fs.BoolVar(&rf.Joint, "joint", false, "rent: you are jointly assessed with a spouse or civil partner")
		fs.StringVar(&rf.HeatElec, "heat", "", "remote: the year's heat and electricity bills in euro")
		fs.StringVar(&rf.Broadband, "broadband", "", "remote: the year's broadband bills in euro")
		fs.IntVar(&rf.Days, "days", 0, "remote: days worked from home")
		fs.StringVar(&rf.Allowance, "allowance", "", "remote: euro your employer paid you tax-free for working from home")
		fs.BoolVar(&rf.PartTime, "part-time", false, "tuition: a part-time course")
		fs.IntVar(&rf.Age, "age", 0, "pension: your age on 31 December")
		fs.StringVar(&rf.Earnings, "earnings", "", "pension: net relevant earnings in euro")
		fs.Var(&receipts, "receipt", "a receipt to keep with the claim (repeat for more)")
	case "value":
		fs.StringVar(&vf.from, "from", "", "price: first date; reorg: the old shares")
		fs.StringVar(&vf.to, "to", "", "price: last date (default: --from); reorg: the new shares")
		fs.StringVar(&vf.date, "date", "", "reorg: the day it happened (YYYY-MM-DD)")
		fs.StringVar(&vf.qty, "qty", "", "reorg: number of new shares received")
		fs.StringVar(&vf.newValue, "new-value", "", "reorg: market value in euro of the new shares received, on the day")
		fs.StringVar(&vf.retained, "retained-value", "", "reorg (spin-off): market value in euro of the old shares you kept, on the day")
		fs.StringVar(&vf.cash, "cash", "", "reorg: cash received in euro")
		fs.StringVar(&vf.note, "note", "", "where the value came from (e.g. broker notice)")
		fs.StringVar(&vf.institution, "institution", "", "savings: the bank, e.g. \"Raisin (Example Bank AG)\"")
		fs.StringVar(&vf.name, "name", "", "savings: the account's name, e.g. \"12-month fixed term\"")
		fs.StringVar(&vf.opened, "opened", "", "savings: the day the money went in")
		fs.StringVar(&vf.amount, "amount", "", "savings: euro deposited")
		fs.StringVar(&vf.rate, "rate", "", "savings: yearly interest rate in percent, e.g. 2.75")
		fs.StringVar(&vf.matures, "matures", "", "savings: maturity date of a fixed term")
		fs.StringVar(&vf.closed, "closed", "", "savings: the day an easy-access account was closed")
		fs.IntVar(&vf.year, "rates-year", 0, "rates: the tax year (also --year)")
		fs.StringVar(&vf.uscExempt, "usc-exempt", "", "rates: USC exemption limit in euro, e.g. 13000")
		fs.StringVar(&vf.uscBands, "usc-bands", "", "rates: USC bands as limit:rate, the last with no limit, e.g. \"12012:0.5,28700:2,70044:3,:8\"")
		fs.StringVar(&vf.prsi, "prsi", "", "rates: PRSI on unearned income for the year, in percent, e.g. 4.35")
		fs.StringVar(&vf.source, "source", "", "rates: the Revenue or gov.ie page the rates came from")
		fs.StringVar(&vf.pays, "pays", "", "savings: when interest is paid: maturity (default), annually, quarterly or monthly")
	case "whatif":
		fs.StringVar(&sale.Qty, "qty", "", "units to sell (default: the whole holding)")
		fs.StringVar(&sale.Price, "price", "", "price per unit in euro, after fees")
		fs.StringVar(&sale.Total, "total", "", "or: the whole proceeds in euro, after fees")
		fs.StringVar(&sale.Date, "date", "", "the day of the sale (default today)")
	case "import":
		fs.StringVar(&profile, "profile", "", "force a profile instead of detecting it")
	case "deadlines":
		fs.BoolVar(&ics, "ics", false, "write an iCalendar (.ics) file to stdout")
	case "serve":
		fs.StringVar(&addr, "addr", "127.0.0.1:8765", "listen address (loopback only)")
	case "settings":
		fs.IntVar(&marginal, "marginal", -1, "marginal income tax rate in percent (20 or 40)")
		fs.StringVar(&rateBand, "rate-band", "", "work the income tax rate out from --paye-income: single, single_parent or married_one")
		fs.Float64Var(&exitRate, "exit-rate", -1, "override the exit-tax rate on funds/ETFs in percent (e.g. 35); 0 = use the rate in law")
		fs.StringVar(&dirt, "dirt", "", "INSTITUTION=yes|no|unknown: does it deduct DIRT from interest?")
		fs.StringVar(&paye, "paye", "", "true if you are a PAYE employee or pensioner")
		fs.StringVar(&payeIncome, "paye-income", "unset", "gross pay and pensions for the year in euro, before tax (for USC on investment income); 0 clears")
		fs.StringVar(&rewards, "rewards-income", "", "yes|no|unknown: count crypto staking rewards as income at their value")
		fs.StringVar(&wht, "wht", "", "INSTITUTION=US|none|unknown: tax withheld abroad on its foreign dividends (US: 15% under the treaty); add @YEAR for an answer from that year on, e.g. DEGIRO=US@2025")
		fs.StringVar(&mf.on, "model", "", "on or off: allow model suggestions (off by default)")
		fs.StringVar(&mf.provider, "model-provider", "", "openai: any OpenAI-compatible server, such as llama.cpp (the default)")
		fs.StringVar(&mf.endpoint, "model-endpoint", "", "base URL; 'default' for the provider's local address")
		fs.StringVar(&mf.name, "model-name", "", "model name, e.g. qwen3-4b")
		fs.StringVar(&mf.sort, "sort-model", "", "a decision model in ~/models/decision to sort unclassified payments with, e.g. Kev-4B-Q4_K_M; 'none' to clear")
		fs.StringVar(&mf.read, "read-model", "", "what reads scanned PDF pages: pleias (installed in ~/models/pdf), or 'none' for the chat model")
		fs.StringVar(&mf.text, "text-model", "", "what reads PDFs that have real text: pleias (installed in ~/models/pdf), or 'none' for the chat model")
		fs.StringVar(&mf.keyEnv, "model-key-env", "", "name of the environment variable holding an API key; 'none' to clear")
	case "extract":
		fs.BoolVar(&send, "send", false, "send the pages to your local model")
		fs.StringVar(&pageSpec, "pages", "", "which pages to read, e.g. 2, 1-3 or 1,4 (default: all)")
		fs.StringVar(&outFile, "out", "", "write the checked rows to this CSV file")
	case "evidence":
		fs.StringVar(&outFile, "out", "", "zip file to write (default taxfold-evidence-YEAR.zip)")
	case "backup":
		fs.StringVar(&outFile, "out", "", "file to write (default taxfold-backup-DATE.tfbak)")
		fs.StringVar(&passFile, "passphrase-file", "", "read the passphrase from this file instead of asking")
	case "restore":
		fs.StringVar(&passFile, "passphrase-file", "", "read the passphrase from this file instead of asking")
	case "review":
		fs.BoolVar(&send, "send", false, "suggest: send the shown prompt to your model")
	case "ask":
		fs.BoolVar(&send, "send", false, "send the question to your model")
		fs.StringVar(&figureID, "figure", "", "ask about one figure (its ID, as in `taxfold explain`)")
	case "mapping":
		fs.BoolVar(&send, "send", false, "suggest: send the shown prompt to your model")
		fs.StringVar(&outFile, "out", "", "suggest: also write the proposed mapping to this file")
	}
	pos, err := parse(fs, rest)
	if err != nil {
		return err
	}
	if cmd == "restore" { // before Open: the target folder must not hold a profile yet
		return cmdRestore(out, c, pos, passFile)
	}
	a, err := app.Open(c.dir)
	if err != nil {
		return err
	}
	defer a.Close()
	a.Version = version
	if c.year == 0 {
		c.year = a.Years()[0]
	}

	switch cmd {
	case "profiles":
		return cmdProfiles(out, a, c)
	case "mapping":
		if len(pos) > 0 && pos[0] == "suggest" {
			return cmdSuggest(out, a, c, pos, send, outFile)
		}
		return cmdMapping(out, a, c, pos)
	case "model-calls":
		return cmdModelCalls(out, a, c)
	case "fx":
		return cmdFX(out, a, c, pos)
	case "trade":
		if len(pos) != 2 || pos[0] != "edit" {
			return errors.New("usage: taxfold trade edit TRADE-ID [--side S] [--qty N] [--total EUR] [--class C] [--note N]")
		}
		tef.TradeID = pos[1]
		v, err := a.EditTrade(tef)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, v)
		}
		fmt.Fprintf(out, "%s: %s\nUndo with `taxfold value remove %s`.\n", v.ID, v.Summary, v.ID)
		return nil
	case "warnings":
		return cmdWarnings(out, a, c, pos)
	case "prices":
		return cmdPrices(out, a, c, pos)
	case "file":
		if len(pos) != 1 {
			return errors.New("usage: taxfold file HASH (the start of an imported file's SHA-256)")
		}
		v, err := a.OpenFile(pos[0])
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, v)
		}
		fmt.Fprintf(out, "%s (%s): %d row(s); taxfold read %d payment(s) and %d trade(s) from it.\n", v.File.Name, v.File.Profile, v.TotalRows, len(v.Records), len(v.Trades))
		if v.Note != "" {
			fmt.Fprintln(out, v.Note)
		}
		return nil
	case "income":
		if len(pos) < 2 || len(pos) > 3 {
			return errors.New("usage: taxfold income YEAR PAY [20|40|single|single_parent|married_one], or taxfold income YEAR clear")
		}
		y, err := strconv.Atoi(pos[0])
		if err != nil {
			return fmt.Errorf("income: year %q: want a year such as 2024", pos[0])
		}
		pay, rate := pos[1], ""
		if len(pos) == 3 {
			rate = pos[2]
		}
		if pay == "clear" || pay == "-" {
			pay = ""
		}
		if err := a.SetYearIncome(y, pay, rate); err != nil {
			return err
		}
		fmt.Fprintf(out, "Saved income for %d.\n", y)
		return nil
	case "value":
		return cmdValue(out, a, c, pos, vf)
	case "extract":
		return cmdExtract(out, a, c, pos, send, outFile, pageSpec)
	case "import":
		return cmdImport(out, a, c, pos, profile)
	case "records":
		if allYears {
			c.year = app.AllYears
		}
		return cmdRecords(out, a, c)
	case "set-kind":
		if len(pos) != 2 {
			return errors.New("usage: taxfold set-kind RECORD-ID KIND")
		}
		if err := a.QueueKind(pos[0], pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "Queued: %s -> %s. Run `taxfold review apply` to commit.\n", pos[0], pos[1])
		return nil
	case "review":
		if len(pos) > 0 && pos[0] == "suggest" {
			return cmdSuggestKinds(out, a, c, send)
		}
		return cmdReview(out, a, c, pos)
	case "settings":
		if err := mf.apply(a); err != nil {
			return err
		}
		if payeIncome != "unset" {
			if err := a.SetPAYEIncome(payeIncome); err != nil {
				return err
			}
		}
		if rewards != "" {
			if err := a.SetRewardsIncome(rewards); err != nil {
				return err
			}
		}
		if wht != "" {
			inst, val, ok := strings.Cut(wht, "=")
			if !ok {
				return errors.New("--wht wants INSTITUTION=US|none|unknown")
			}
			set := func() error { return a.SetDividendWithholding(inst, val) }
			// INSTITUTION=US@2025: the answer from 2025 onwards; =@2025 removes it.
			if v, y, ok := strings.Cut(val, "@"); ok {
				year, err := strconv.Atoi(y)
				if err != nil {
					return fmt.Errorf("--wht: %q is not a year", y)
				}
				set = func() error { return a.SetDividendWithholdingFrom(inst, year, v) }
			}
			if err := set(); err != nil {
				return err
			}
		}
		return cmdSettings(out, a, c, marginal, rateBand, exitRate, dirt, paye)
	case "report":
		res, err := a.Report(c.year)
		if err != nil {
			return err
		}
		if c.json {
			return report.JSON(out, res)
		}
		return report.Markdown(out, res)
	case "plan":
		return cmdPlan(out, a, c)
	case "summary":
		return cmdSummary(out, a, c)
	case "query":
		return cmdQuery(out, a, c, strings.Join(pos, " "))
	case "ask":
		return cmdAsk(out, a, c, strings.Join(pos, " "), figureID, send)
	case "explain":
		if len(pos) != 1 {
			return errors.New("usage: taxfold explain FIGURE-ID [--year Y]")
		}
		return cmdExplain(out, a, c, pos[0])
	case "deadlines":
		return cmdDeadlines(out, a, c, ics)
	case "check":
		return cmdCheck(out, a, c, pos)
	case "serve":
		return web.Serve(a, addr, out)
	case "evidence":
		return cmdEvidence(out, a, c, outFile)
	case "documents":
		return cmdDocuments(out, a, c)
	case "sheet":
		return cmdSheet(out, a, c)
	case "reliefs":
		return cmdReliefs(out, a, c, pos, rf, receipts)
	case "glossary":
		terms := a.Glossary(strings.Join(pos, " "))
		if c.json {
			return writeJSON(out, terms)
		}
		if len(terms) == 0 {
			fmt.Fprintln(out, "No term matches. `taxfold glossary` lists them all.")
		}
		for _, t := range terms {
			fmt.Fprintf(out, "%s\n  %s\n  Source: %s\n\n", t.Term, t.Text, t.Source)
		}
		return nil
	case "whatif":
		if len(pos) > 0 && strings.Contains(pos[0], "@") {
			return cmdWhatIfMany(out, a, c, sale.Date, pos)
		}
		if len(pos) != 1 {
			return errors.New("usage: taxfold whatif ASSET --price P [--qty N] [--total T] [--date YYYY-MM-DD]")
		}
		sale.Asset = pos[0]
		return cmdWhatIf(out, a, c, sale)
	case "backup":
		return cmdBackup(out, a, c, outFile, passFile)
	case "tui":
		if c.json {
			return fmt.Errorf("tui is interactive; every other command takes --json")
		}
		return tui.Run(a, c.year)
	case "mcp":
		if len(pos) != 0 {
			return errors.New("usage: taxfold mcp [--dir DIR]")
		}
		return mcp.New(a, version, os.Stderr).Serve(os.Stdin, out)
	}
	return fmt.Errorf("unknown command %q (run `taxfold help`)", cmd)
}

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdProfiles(out io.Writer, a *app.App, c common) error {
	type p struct {
		Name, Institution string
		Verified          bool
		Custom            bool `json:"custom"`
		Columns           []string
		Notes             string
	}
	ps := []p{}
	for _, x := range a.Profiles() {
		ps = append(ps, p{x.Name, x.Institution, x.Verified, x.Custom, x.Headers, x.Notes})
	}
	if c.json {
		return writeJSON(out, ps)
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "PROFILE\tINSTITUTION\tVERIFIED\tYOURS\tNOTES")
	for _, x := range ps {
		yours := ""
		if x.Custom {
			yours = "yes"
		}
		fmt.Fprintf(tw, "%s\t%s\t%v\t%s\t%s\n", x.Name, x.Institution, x.Verified, yours, x.Notes)
	}
	return tw.Flush()
}

const mappingUsage = "usage: taxfold mapping test|add MAPPING.json FILE, mapping list, mapping show NAME, mapping remove NAME"

func cmdMapping(out io.Writer, a *app.App, c common, pos []string) error {
	if len(pos) == 0 {
		return errors.New(mappingUsage)
	}
	switch pos[0] {
	case "test", "add":
		if len(pos) != 3 {
			return errors.New(mappingUsage)
		}
		spec, err := os.ReadFile(pos[1])
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(pos[2])
		if err != nil {
			return err
		}
		var res *app.MappingTest
		var saveErr error
		if pos[0] == "test" {
			if res, err = a.TestMapping(spec, pos[2], raw); err != nil {
				return err
			}
		} else if res, saveErr = a.SaveMapping(spec, pos[2], raw); res == nil {
			return saveErr
		}
		if c.json {
			if err := writeJSON(out, res); err != nil {
				return err
			}
			return saveErr
		}
		printMappingTest(out, res)
		switch {
		case saveErr != nil:
			return saveErr
		case pos[0] == "add":
			fmt.Fprintf(out, "\nSaved %s. Files with these columns now import with it: taxfold import %s\n", res.Mapping, filepath.Base(pos[2]))
		case res.OK:
			fmt.Fprintf(out, "\nLooks right? Save it with: taxfold mapping add %s %s\n", pos[1], pos[2])
		}
		return nil
	case "list":
		ms := a.Mappings()
		if c.json {
			return writeJSON(out, ms)
		}
		if len(ms) == 0 {
			fmt.Fprintln(out, "No formats of your own yet. See `taxfold mapping test`.")
			return nil
		}
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tINSTITUTION\tSAVED\tPROBLEM")
		for _, m := range ms {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", m.Name, m.Institution, m.CreatedAt, m.Problem)
		}
		return tw.Flush()
	case "show":
		if len(pos) != 2 {
			return errors.New(mappingUsage)
		}
		for _, m := range a.Mappings() {
			if m.Name == pos[1] {
				_, err := fmt.Fprintf(out, "%s\n", m.Spec)
				return err
			}
		}
		return fmt.Errorf("no format named %q", pos[1])
	case "remove":
		if len(pos) != 2 {
			return errors.New(mappingUsage)
		}
		if err := a.RemoveMapping(pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed %s. Records it imported are kept.\n", pos[1])
		return nil
	}
	return errors.New(mappingUsage)
}

func printMappingTest(out io.Writer, t *app.MappingTest) {
	fmt.Fprintf(out, "%s on %s: %d row(s), %d record(s), %d skipped, %d unreadable\n", t.Mapping, t.File, t.Rows, t.Records, t.Skipped, len(t.RowErrors))
	for _, e := range t.RowErrors {
		fmt.Fprintf(out, "  row %d: %s\n", e.Row, e.Message)
	}
	for _, p := range t.Problems {
		fmt.Fprintf(out, "  problem: %s\n", p)
	}
	for _, w := range t.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", w)
	}
	if len(t.Preview) > 0 {
		fmt.Fprintln(out, "\nFirst records:")
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, r := range t.Preview {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", r.Date, r.Amount, r.Kind, r.Account, r.Description)
		}
		tw.Flush()
	}
	if t.OK {
		fmt.Fprintln(out, "\nResult: every row read and nothing looks wrong.")
	} else {
		fmt.Fprintln(out, "\nResult: not ready to save. Fix the problems above and test again.")
	}
}

func cmdImport(out io.Writer, a *app.App, c common, files []string, profile string) error {
	if len(files) == 0 {
		return errors.New("usage: taxfold import FILE... [--profile NAME]")
	}
	var results []any
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		o, err := a.Import(f, raw, profile)
		if err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		results = append(results, map[string]any{"file": filepath.Base(f), "outcome": o})
		if c.json {
			continue
		}
		if o.Duplicate {
			fmt.Fprintf(out, "%s: already imported (no change)\n", filepath.Base(f))
			continue
		}
		r := o.Result
		fmt.Fprintf(out, "%s: %s profile, %d records, %d trades, %d skipped\n",
			filepath.Base(f), r.Profile, len(r.Records), len(r.Trades), r.Skipped)
		for _, w := range r.Warnings {
			fmt.Fprintf(out, "  warning: %s\n", w)
		}
		if len(r.Positions) > 0 {
			for _, w := range a.ComparePositions(r.Positions) {
				fmt.Fprintf(out, "  %s\n", w)
			}
		}
	}
	if c.json {
		return writeJSON(out, results)
	}
	return nil
}

// cmdPricesMetals proposes a cost for each metals purchase that has none, from
// Yahoo's close on the purchase date; "apply" saves them as trade edits.
func cmdPricesMetals(out io.Writer, a *app.App, c common, pos []string) error {
	if len(pos) > 1 || len(pos) == 1 && pos[0] != "apply" {
		return errors.New("usage: taxfold prices metals [apply]")
	}
	var est []app.CostEstimate
	var err error
	if len(pos) == 1 {
		est, err = a.ApplyMetalCosts(context.Background())
	} else {
		est, err = a.EstimateMetalCosts(context.Background())
	}
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, est)
	}
	if len(est) == 0 {
		fmt.Fprintln(out, "No metals purchase is missing a cost.")
		return nil
	}
	for _, e := range est {
		fmt.Fprintf(out, "%s  %s oz %s  close of %s on %s: $%s per oz at %s USD/EUR  ->  %s\n", e.Date, e.Ounces, e.Asset, e.Symbol, e.PriceDate, e.USDPerOz, e.Rate, e.Total)
	}
	if len(pos) == 1 {
		fmt.Fprintf(out, "Saved %d estimates as edits to those trades. They are estimates, not what you paid; remove an edit to undo it.\n", len(est))
	} else {
		fmt.Fprintln(out, "Estimates only, nothing saved. Run `taxfold prices metals apply` to save them as edits to those trades.")
	}
	return nil
}

// cmdPricesMergers proposes market values for mergers that gave new shares,
// from Yahoo's close on the day; "apply" saves them as reorganisations.
func cmdPricesMergers(out io.Writer, a *app.App, c common, pos []string) error {
	if len(pos) > 1 || len(pos) == 1 && pos[0] != "apply" {
		return errors.New("usage: taxfold prices mergers [apply]")
	}
	var res *app.ReorgEstimates
	var err error
	if len(pos) == 1 {
		res, err = a.ApplyReorgEstimates(context.Background())
	} else {
		res, err = a.EstimateReorgs(context.Background())
	}
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, res)
	}
	for _, e := range res.Estimates {
		fmt.Fprintf(out, "%s  %s %s -> %s %s  close of %s on %s: %s %s  ->  new shares worth %s, cash %s\n",
			e.Date, e.FromQty, e.From, e.ToQty, e.To, e.NewValue.Symbol, e.NewValue.PriceDate, e.NewValue.Price, e.NewValue.Currency, e.NewValue.EUR, e.Cash)
	}
	for _, s := range res.Skipped {
		fmt.Fprintln(out, "not estimated: "+s)
	}
	switch {
	case len(res.Estimates) == 0 && len(res.Skipped) == 0:
		fmt.Fprintln(out, "No merger is waiting for a value.")
	case len(pos) == 1:
		fmt.Fprintf(out, "Saved %d estimates as reorganisations. They are estimates, not broker figures; remove one on the Values page to undo it.\n", len(res.Estimates))
	case len(res.Estimates) > 0:
		fmt.Fprintln(out, "Estimates only, nothing saved. Run `taxfold prices mergers apply` to save them as reorganisations.")
	}
	return nil
}

func cmdPrices(out io.Writer, a *app.App, c common, pos []string) error {
	switch {
	case len(pos) == 3 && pos[0] == "set":
		eur := pos[2]
		if eur == "clear" {
			eur = ""
		}
		if err := a.SetManualPrice(pos[1], eur); err != nil {
			return err
		}
		fmt.Fprintln(out, "Saved. It shows on the Plan and changes no tax figures.")
		return nil
	case len(pos) >= 1 && pos[0] == "mergers":
		return cmdPricesMergers(out, a, c, pos[1:])
	case len(pos) >= 1 && pos[0] == "metals":
		return cmdPricesMetals(out, a, c, pos[1:])
	case len(pos) == 2 && pos[0] == "shares":
		var err error
		switch pos[1] {
		case "on", "off":
			err = a.SetSharePrices(pos[1] == "on")
		case "update":
			_, err = a.UpdateSharePrices(context.Background())
		default:
			return errors.New("usage: taxfold prices shares [on | off | update]")
		}
		if err != nil {
			return err
		}
		sp := a.SharePrices()
		if c.json {
			return writeJSON(out, sp)
		}
		fmt.Fprintf(out, "Share prices are %s; %d held, %d without a price.\n", map[bool]string{true: "on", false: "off"}[sp.Enabled], len(sp.Prices)+len(sp.Missed), len(sp.Missed))
		return nil
	}
	var err error
	switch {
	case len(pos) == 0:
	case len(pos) == 1 && pos[0] == "on":
		err = a.SetLivePrices(true)
	case len(pos) == 1 && pos[0] == "off":
		err = a.SetLivePrices(false)
	case len(pos) == 1 && pos[0] == "update":
		_, err = a.UpdateLivePrices(context.Background())
	default:
		return errors.New("usage: taxfold prices [on | off | update | shares on|off|update | metals [apply] | mergers [apply] | set ASSET EUROS|clear]")
	}
	if err != nil {
		return err
	}
	lp := a.LivePrices()
	switch {
	case c.json:
		return writeJSON(out, lp)
	case !lp.Enabled:
		fmt.Fprintln(out, "Live crypto prices are off. Turn them on with `taxfold prices on`.")
	case lp.Fetched == "":
		fmt.Fprintln(out, "Live crypto prices are on; none fetched yet. Run `taxfold prices update`.")
	default:
		fmt.Fprintf(out, "%d euro prices from Kraken, fetched %s. They show on the Plan and change no tax figures.\n", len(lp.Prices), lp.Fetched)
	}
	return nil
}

func cmdWarnings(out io.Writer, a *app.App, c common, pos []string) error {
	switch {
	case len(pos) == 0:
	case len(pos) == 2 && (pos[0] == "done" || pos[0] == "undo"):
		if err := a.SetWarningDone(c.year, pos[1], pos[0] == "done"); err != nil {
			return err
		}
		done, err := a.DoneWarnings(c.year)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, done)
		}
		fmt.Fprintf(out, "%d warning(s) checked off for %d.\n", len(done), c.year)
		return nil
	case len(pos) == 2 && (pos[0] == "hide" || pos[0] == "show"):
		if err := a.SetWarningHidden(pos[1], pos[0] == "hide"); err != nil {
			return err
		}
	default:
		return errors.New("usage: taxfold warnings [hide ID | show ID | done ID | undo ID]")
	}
	hidden := a.HiddenWarnings()
	if c.json {
		return writeJSON(out, hidden)
	}
	if len(hidden) == 0 {
		fmt.Fprintln(out, "No warnings are hidden.")
	}
	for _, id := range hidden {
		fmt.Fprintf(out, "hidden: %s\n", id)
	}
	return nil
}

func cmdRecords(out io.Writer, a *app.App, c common) error {
	recs := a.RecordsIn(c.year, "")
	if c.json {
		return writeJSON(out, recs)
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tDATE\tINSTITUTION\tAMOUNT\tKIND\tBY\tDESCRIPTION")
	for _, r := range recs {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Date, r.Institution, r.Amount, r.Kind, r.KindBy, r.Description)
	}
	return tw.Flush()
}

// passphrase reads a backup passphrase: from TAXFOLD_PASSPHRASE, a file, or
// the terminal without echo (twice when making a backup).
func passphrase(file string, confirm bool) ([]byte, error) {
	if p := os.Getenv("TAXFOLD_PASSPHRASE"); p != "" {
		return []byte(p), nil
	}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return bytes.TrimRight(b, "\r\n"), nil
	}
	fd := os.Stdin.Fd()
	if !term.IsTerminal(fd) {
		return nil, fmt.Errorf("no passphrase: run in a terminal, or use --passphrase-file or TAXFOLD_PASSPHRASE")
	}
	fmt.Fprint(os.Stderr, "Passphrase: ")
	p, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil || !confirm {
		return p, err
	}
	fmt.Fprint(os.Stderr, "Again: ")
	again, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(p, again) {
		return nil, fmt.Errorf("the passphrases differ")
	}
	return p, nil
}

func cmdBackup(out io.Writer, a *app.App, c common, path, passFile string) error {
	if path == "" {
		path = "taxfold-backup-" + time.Now().Format("2006-01-02") + ".tfbak"
	}
	pass, err := passphrase(passFile, true)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("backup: %w (choose another --out; an existing file is never overwritten)", err)
	}
	info, err := a.Backup(f, pass)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return err
	}
	if c.json {
		return writeJSON(out, info)
	}
	fmt.Fprintf(out, "Wrote %s (%d bytes, encrypted): %d files, %d records, %d trades, %d values.\n", path, info.Bytes, info.Files, info.Records, info.Trades, info.Values)
	fmt.Fprintln(out, "Keep the passphrase safe: without it the backup cannot be opened, by you or anyone.")
	return nil
}

func cmdRestore(out io.Writer, c common, pos []string, passFile string) error {
	if len(pos) != 1 {
		return fmt.Errorf("usage: taxfold restore FILE --dir NEW-FOLDER")
	}
	f, err := os.Open(pos[0])
	if err != nil {
		return err
	}
	defer f.Close()
	pass, err := passphrase(passFile, false)
	if err != nil {
		return err
	}
	info, err := app.Restore(f, pass, c.dir)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, info)
	}
	fmt.Fprintf(out, "Restored into %s: %d files, %d records, %d trades, %d values (backup made %s by taxfold %s).\n", c.dir, info.Files, info.Records, info.Trades, info.Values, info.Created, info.Version)
	return nil
}

// cmdSheet prints the filing sheet: each figure against its form line.
func cmdSheet(out io.Writer, a *app.App, c common) error {
	sh, err := a.FilingSheet(c.year)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, sh)
	}
	fmt.Fprintf(out, "Filing sheet for %d: %s (line numbers from the %d forms)\n", sh.Year, strings.Join(sh.Forms, " and "), sh.FormYear)
	form := ""
	for _, l := range sh.Lines {
		if l.Form != form {
			form = l.Form
			fmt.Fprintf(out, "\n%s  (%s)\n", form, sh.FormSources[form])
		}
		mark := "   "
		if l.Status == "check" {
			mark = "[?]"
		}
		amount := ""
		if l.Amount != nil {
			amount = l.Amount.String()
		}
		if l.Count > 0 {
			amount = fmt.Sprintf("%d disposals, %s", l.Count, amount)
		}
		fmt.Fprintf(out, "%s %-24s %s\n    %s\n", mark, l.Line, l.Text, amount)
		for _, o := range l.Options {
			fmt.Fprintf(out, "      - %s\n", o)
		}
		if l.Note != "" {
			fmt.Fprintf(out, "    %s\n", l.Note)
		}
	}
	if len(sh.Lines) == 0 {
		fmt.Fprintln(out, "\nNothing to enter for this year from the records imported.")
	}
	fmt.Fprintln(out)
	for _, n := range sh.Notes {
		fmt.Fprintf(out, "- %s\n", n)
	}
	fmt.Fprintf(out, "\n[?] taxfold cannot tell which line: choose from the options.  `taxfold explain FIGURE-ID` shows the rows behind an amount.\n\n%s\n", sh.Notice)
	return nil
}

// multiFlag is a flag that may be given more than once.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// cmdReliefs lists a year's credits and reliefs, or adds a claim.
func cmdReliefs(out io.Writer, a *app.App, c common, pos []string, f app.ReliefForm, receipts []string) error {
	switch {
	case len(pos) == 0:
	case pos[0] == "add" && len(pos) == 2:
		f.Year, f.Kind = c.year, pos[1]
		files := map[string][]byte{}
		for _, p := range receipts {
			raw, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("receipt: %w", err)
			}
			files[filepath.Base(p)] = raw
		}
		v, err := a.AddRelief(f, files)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, v)
		}
		fmt.Fprintf(out, "Added %s: %s\n(`taxfold value remove %s` takes it out; it stays listed.)\n\n", v.ID, v.Summary, v.ID)
	default:
		return fmt.Errorf("usage: taxfold reliefs [--year Y] | taxfold reliefs add KIND --year Y [--amount EUR] [--receipt FILE]...\n  KIND is one of: %s", strings.Join(app.ReliefKinds(), ", "))
	}
	rv, err := a.Reliefs(c.year)
	if err != nil {
		return err
	}
	if c.json && len(pos) == 0 {
		return writeJSON(out, rv)
	}
	fmt.Fprintf(out, "Credits and reliefs for %d (claim by %s)\n", rv.Year, rv.ClaimBy)
	if rv.Expired {
		fmt.Fprintln(out, "The four-year time limit for this year has passed.")
	}
	for _, l := range rv.Lines {
		fmt.Fprintf(out, "\n%s\n  claimed %s, allowed %s, saves about %s\n  Form 12: %s.  Form 11: line %s\n", l.Label, l.Claimed, l.Allowed, l.Saving, l.Form12, l.Form11)
		for _, d := range l.Detail {
			fmt.Fprintf(out, "  - %s\n", d)
		}
	}
	if len(rv.Lines) == 0 {
		fmt.Fprintf(out, "\nNo claims entered for %d. Add one with `taxfold reliefs add KIND --year %d --amount EUR`.\n", rv.Year, rv.Year)
	} else {
		fmt.Fprintf(out, "\nEstimated tax saved: %s\n", rv.Total)
	}
	for _, fl := range rv.Flags {
		fmt.Fprintf(out, "[!] %s\n", fl.Message)
	}
	fmt.Fprintf(out, "\n%s\n", rv.Notice)
	return nil
}

// cmdWhatIf shows the tax on a sale the person is considering.
func cmdWhatIfMany(out io.Writer, a *app.App, c common, date string, args []string) error {
	var forms []app.SaleForm
	for _, arg := range args {
		asset, rest, ok1 := strings.Cut(arg, "=")
		units, price, ok2 := strings.Cut(rest, "@")
		if !ok1 || !ok2 {
			return fmt.Errorf("whatif: %q: write each sale as ASSET=UNITS@PRICE, e.g. BTC=0.5@60000 or ETH=all@1300", arg)
		}
		if strings.EqualFold(units, "all") {
			units = ""
		}
		forms = append(forms, app.SaleForm{Asset: asset, Qty: units, Price: price})
	}
	w, err := a.WhatIfMany(date, forms)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, w)
	}
	printWhatIfMany(out, w)
	return nil
}

func printWhatIfMany(out io.Writer, w *app.WhatIfMany) {
	fmt.Fprintf(out, "What if you sell these on %s (nothing is stored)\n\n", w.Date)
	for _, s := range w.Sales {
		fmt.Fprintf(out, "  %s %s: proceeds %s, cost %s, gain %s\n", report.Qty(s.Qty), s.Asset, s.Proceeds, s.Cost, s.Gain)
	}
	fmt.Fprintf(out, "\nTogether: gain %s. %d CGT %s now, %s after. Exit tax %s now, %s after. %s more tax.\n\n%s\n",
		w.Gain, w.Year, w.CGT.Before, w.CGT.After, w.ExitTax.Before, w.ExitTax.After, w.Extra, w.Notice)
}

func cmdWhatIf(out io.Writer, a *app.App, c common, f app.SaleForm) error {
	w, err := a.WhatIf(f)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, w)
	}
	printWhatIf(out, w)
	return nil
}

func printWhatIf(out io.Writer, w *app.WhatIf) {
	regime := "CGT"
	if w.Regime == "exit_tax" {
		regime = "exit tax"
	}
	fmt.Fprintf(out, "What if you sell %s %s on %s (nothing is stored)\n\n", report.Qty(w.Qty), w.Asset, w.Date)
	fmt.Fprintf(out, "  Proceeds   %s\n  Cost       %s\n  Gain       %s\n", w.Proceeds, w.Cost, w.Gain)
	if w.RestrictedLoss.Minor != 0 {
		fmt.Fprintf(out, "  Restricted %s (4-week rule)\n", w.RestrictedLoss)
	}
	fmt.Fprintf(out, "\nMatched with (in order):\n")
	for _, l := range w.Lots {
		fmt.Fprintf(out, "  %s units bought %s, costing %s\n", report.Qty(l.Qty), l.Date, l.Cost)
	}
	fmt.Fprintf(out, "\n%d %s: %s now, %s with this sale: %s more", w.Year, regime, w.TaxBefore, w.TaxAfter, w.Extra)
	if w.Due != "" {
		fmt.Fprintf(out, ", due %s", w.Due)
	}
	fmt.Fprintln(out)
	if w.TaxFreeQty != nil {
		fmt.Fprintf(out, "  - At this price, selling up to %s %s on %s adds no CGT.\n", report.Qty(*w.TaxFreeQty), w.Asset, w.Date)
	}
	for _, n := range w.Notes {
		fmt.Fprintf(out, "  - %s\n", n)
	}
	fmt.Fprintf(out, "\n%s\n", w.Notice)
}

// cmdDocuments lists the year-end documents to download and keep.
func cmdDocuments(out io.Writer, a *app.App, c common) error {
	d := a.Documents(c.year)
	if c.json {
		return writeJSON(out, d)
	}
	fmt.Fprintf(out, "Documents to keep for %d (as of %s)\n", d.Year, d.AsOf)
	if len(d.Items) == 0 {
		fmt.Fprintln(out, "\nNothing imported yet.")
	}
	last := ""
	for _, it := range d.Items {
		if it.Institution != last {
			fmt.Fprintf(out, "\n%s\n", it.Institution)
			last = it.Institution
		}
		mark := map[string]string{"covered": "[x]", "gaps": "[!]", "unchecked": "[?]", "get": "[ ]"}[it.Status]
		fmt.Fprintf(out, "  %s %s\n      %s\n", mark, it.Document, it.Why)
		if it.Detail != "" {
			fmt.Fprintf(out, "      %s\n", it.Detail)
		}
	}
	fmt.Fprintf(out, "\n[x] your files cover the year  [!] they start late or stop early  [?] too few records to tell  [ ] download and keep it\n\n%s\n", d.Notice)
	return nil
}

// cmdEvidence writes the year's evidence pack to a zip file.
func cmdEvidence(out io.Writer, a *app.App, c common, path string) error {
	if path == "" {
		path = fmt.Sprintf("taxfold-evidence-%d.zip", c.year)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("evidence: %w (choose another --out; an existing file is never overwritten)", err)
	}
	pack, err := a.EvidencePack(c.year, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return err
	}
	if c.json {
		return writeJSON(out, pack)
	}
	fmt.Fprintf(out, "Wrote %s: %d files for tax year %d.\n", path, len(pack.Entries), pack.Year)
	for _, m := range pack.Missing {
		fmt.Fprintf(out, "  missing: %s (its stored copy is gone; re-import it)\n", m)
	}
	fmt.Fprintf(out, "Check it with: unzip -p %s SHA256SUMS\n\n%s\n", path, pack.Notice)
	return nil
}

func cmdReview(out io.Writer, a *app.App, c common, pos []string) error {
	action := ""
	if len(pos) > 0 {
		action = pos[0]
	}
	switch action {
	case "apply":
		n, err := a.S.ApplyQueue()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Applied %d change(s).\n", n)
		return nil
	case "drop":
		if len(pos) != 2 {
			return fmt.Errorf("usage: taxfold review drop RECORD-ID")
		}
		if err := a.Unqueue(pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "Dropped the queued change for %s.\n", pos[1])
		return nil
	case "discard":
		if err := a.S.DiscardQueue(); err != nil {
			return err
		}
		fmt.Fprintln(out, "Discarded queued changes.")
		return nil
	case "":
		q := a.S.Queue()
		if c.json {
			return writeJSON(out, q)
		}
		if len(q) == 0 {
			fmt.Fprintln(out, "No queued changes.")
			return nil
		}
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "RECORD\tFROM\tTO\tSUGGESTED BY")
		for _, e := range q {
			by := "you"
			if e.By != "" {
				by = e.By + ": " + e.Reason
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.RecordID, e.From, e.To, by)
		}
		tw.Flush()
		fmt.Fprintln(out, "\nRun `taxfold review apply` to commit, `taxfold review drop ID` to drop one, or `taxfold review discard` to drop all.")
		return nil
	}
	return fmt.Errorf("unknown review action %q", action)
}

type modelFlags struct{ on, provider, endpoint, name, keyEnv, sort, read, text string }

// apply saves any model flags that were given.
func (f modelFlags) apply(a *app.App) error {
	if f == (modelFlags{}) {
		return nil
	}
	m := a.S.Settings().Model
	switch strings.ToLower(f.on) {
	case "":
	case "on", "true", "yes":
		m.Enabled = true
	case "off", "false", "no":
		m.Enabled = false
	default:
		return fmt.Errorf("--model wants on or off, got %q", f.on)
	}
	clear := func(v string) string {
		if v == "none" || v == "default" {
			return ""
		}
		return v
	}
	if f.provider != "" {
		m.Provider = f.provider
	}
	if f.endpoint != "" {
		m.Endpoint = clear(f.endpoint)
	}
	if f.name != "" {
		m.Name = f.name
	}
	if f.sort != "" {
		m.SortName = clear(f.sort)
	}
	if f.read != "" {
		m.ReadName = clear(f.read)
	}
	if f.text != "" {
		m.TextName = clear(f.text)
	}
	if f.keyEnv != "" {
		m.KeyEnv = clear(f.keyEnv)
	}
	return a.SetModel(m)
}

func cmdSuggest(out io.Writer, a *app.App, c common, pos []string, send bool, outFile string) error {
	if len(pos) != 2 {
		return errors.New("usage: taxfold mapping suggest FILE [--send] [--out MAPPING.json]")
	}
	raw, err := os.ReadFile(pos[1])
	if err != nil {
		return err
	}
	if !send {
		sg, err := a.PrepareSuggestion(pos[1], raw)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, sg)
		}
		printSuggestionPreview(out, sg)
		if sg.Blocked == "" {
			fmt.Fprintf(out, "\nNothing has been sent. To send exactly this: taxfold mapping suggest %s --send\n", pos[1])
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sg, err := a.SendSuggestion(ctx, pos[1], raw)
	if sg == nil {
		return err
	}
	if c.json {
		if werr := writeJSON(out, sg); werr != nil {
			return werr
		}
		return err
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Sent %d row(s) of %s to %s at %s (logged: taxfold model-calls).\n\n", sg.Prompt.Rows, sg.File, sg.Model, sg.Endpoint)
	if sg.Invalid != "" {
		fmt.Fprintf(out, "The model's reply is not a usable mapping: %s\n", sg.Invalid)
		if sg.Reply != "" {
			fmt.Fprintf(out, "\nReply:\n%s\n", sg.Reply)
		} else if sg.Spec != "" {
			fmt.Fprintf(out, "\nProposed:\n%s\n", sg.Spec)
		}
		return nil
	}
	fmt.Fprintf(out, "Proposed mapping:\n%s\n\n", sg.Spec)
	printMappingTest(out, sg.Test)
	if outFile != "" {
		if err := os.WriteFile(outFile, []byte(sg.Spec+"\n"), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(out, "\nWrote %s. ", outFile)
		if sg.Test.OK {
			fmt.Fprintf(out, "Save it with: taxfold mapping add %s %s\n", outFile, pos[1])
		} else {
			fmt.Fprintf(out, "Edit it, then: taxfold mapping test %s %s\n", outFile, pos[1])
		}
	} else {
		fmt.Fprintf(out, "\n%s Run again with --out FILE to keep it, then: taxfold mapping add FILE %s\n", sg.NextSteps, pos[1])
	}
	return nil
}

func printSuggestionPreview(out io.Writer, sg *app.Suggestion) {
	if sg.Blocked != "" {
		fmt.Fprintf(out, "Cannot send: %s\n", sg.Blocked)
		fmt.Fprintln(out, "Turn model suggestions on with e.g.: taxfold settings --model on --model-name qwen3-4b")
		fmt.Fprintln(out, "\nThis is what would be sent:")
	} else {
		where := "on this computer"
		if !sg.Local {
			where = "not on this computer"
		}
		fmt.Fprintf(out, "Would send to %s at %s (%s).\n", sg.Model, sg.Endpoint, where)
	}
	fmt.Fprintf(out, "%d row(s) of %s, %d cell(s) redacted. Prompt SHA-256 %s\n", sg.Prompt.Rows, sg.File, sg.Prompt.Redacted, sg.Prompt.SHA256)
	fmt.Fprintf(out, "\n--- instructions ---\n%s\n\n--- data ---\n%s", sg.Prompt.System, sg.Prompt.User)
}

func cmdSuggestKinds(out io.Writer, a *app.App, c common, send bool) error {
	if !send {
		run, err := a.PrepareKindSuggestions(c.year)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, run)
		}
		if run.Blocked != "" {
			fmt.Fprintf(out, "Cannot send: %s\n\nThis is what would be sent:\n", run.Blocked)
		} else {
			where := "on this computer"
			if !run.Local {
				where = "not on this computer"
			}
			fmt.Fprintf(out, "Would send to %s at %s (%s).\n", run.Model, run.Endpoint, where)
		}
		fmt.Fprintf(out, "%d of %d unclassified record(s) in %d, %d description(s) redacted. Prompt SHA-256 %s\n",
			run.Prompt.Rows, run.Unknown, run.Year, run.Prompt.Redacted, run.Prompt.SHA256)
		fmt.Fprintf(out, "\n--- instructions ---\n%s\n\n--- data ---\n%s", run.Prompt.System, run.Prompt.User)
		if run.Blocked == "" {
			fmt.Fprintf(out, "\nNothing has been sent. To send exactly this: taxfold review suggest --year %d --send\n", run.Year)
		}
		return nil
	}
	run, err := a.SendKindSuggestions(context.Background(), c.year)
	if run == nil {
		return err
	}
	if c.json {
		if werr := writeJSON(out, run); werr != nil {
			return werr
		}
		return err
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Sent %d record(s) to %s at %s (logged: taxfold model-calls).\n", run.Prompt.Rows, run.Model, run.Endpoint)
	if run.Invalid != "" {
		fmt.Fprintf(out, "The reply was not usable: %s\n%s\n", run.Invalid, run.Reply)
		return nil
	}
	fmt.Fprintf(out, "Queued %d suggestion(s); the model was unsure about %d.\n", len(run.Queued), run.Unsure)
	for _, d := range run.Dropped {
		fmt.Fprintf(out, "  dropped: %s\n", d)
	}
	for _, id := range run.Kept {
		fmt.Fprintf(out, "  kept your own queued change for %s\n", id)
	}
	fmt.Fprintln(out, "\nNothing is applied yet. Check them with `taxfold review`, then `taxfold review apply` or `taxfold review discard`.")
	return nil
}

func cmdExtract(out io.Writer, a *app.App, c common, pos []string, send bool, outFile, pageSpec string) error {
	if len(pos) != 1 {
		return errors.New("usage: taxfold extract FILE.pdf [--send] [--out ROWS.csv]")
	}
	raw, err := os.ReadFile(pos[0])
	if err != nil {
		return err
	}
	if !send {
		e, err := a.PrepareExtraction(pos[0], raw, pageSpec)
		if err != nil {
			return err
		}
		if c.json {
			return writeJSON(out, e)
		}
		if e.Blocked != "" {
			fmt.Fprintf(out, "Cannot send: %s\n", e.Blocked)
		} else if e.Text {
			fmt.Fprintf(out, "Would send the text of %d page(s) of %s to %s at %s (on this computer), with account numbers hidden.\n", e.Pages, e.File, e.Model, e.Endpoint)
		} else {
			fmt.Fprintf(out, "Would send %d page image(s) of %s (%d KB) to %s at %s (on this computer).\n", e.Pages, e.File, e.ImageBytes>>10, e.Model, e.Endpoint)
		}
		for _, s := range e.Skipped {
			fmt.Fprintf(out, "  skipped: %s\n", s)
		}
		if !e.Text {
			fmt.Fprintln(out, "Images are sent as they are: they cannot be redacted.")
		}
		fmt.Fprintf(out, "Prompt SHA-256 %s\n\n--- instructions ---\n%s\n", e.Prompt.SHA256, e.Prompt.System)
		if e.Blocked == "" {
			fmt.Fprintf(out, "\nNothing has been sent. To send exactly this: taxfold extract %s --send --out ROWS.csv\n", pos[0])
		}
		return nil
	}
	e, err := a.SendExtraction(context.Background(), pos[0], raw, pageSpec)
	if e == nil {
		return err
	}
	if c.json {
		if werr := writeJSON(out, e); werr != nil {
			return werr
		}
		return err
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Sent %d page(s) of %s to %s (logged: taxfold model-calls).\n", e.Pages, e.File, e.Model)
	if e.Invalid != "" {
		fmt.Fprintf(out, "The reply was not usable: %s\n%s\n", e.Invalid, e.Reply)
		return nil
	}
	fmt.Fprintf(out, "%s, %s: %d row(s) read", e.Institution, e.Currency, len(e.Rows))
	if e.Opening != nil && e.Closing != nil {
		fmt.Fprintf(out, ", opening %s, closing %s", e.Opening, e.Closing)
	}
	fmt.Fprintln(out)
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	for _, r := range e.Rows {
		fmt.Fprintf(tw, "  p.%d\t%s\t%s\t%s\n", r.Page, r.Date, r.Amount, r.Description)
	}
	tw.Flush()
	for _, p := range e.RowProblems {
		fmt.Fprintf(out, "  row problem: %s\n", p)
	}
	for _, p := range e.Problems {
		fmt.Fprintf(out, "  problem: %s\n", p)
	}
	for _, w := range e.Warnings {
		fmt.Fprintf(out, "  warning: %s\n", w)
	}
	if e.OK {
		fmt.Fprintln(out, "\nResult: every row read and they add up to the statement's closing balance.")
	} else {
		fmt.Fprintln(out, "\nResult: not checked. Compare the rows with the statement and fix the CSV before importing.")
	}
	if outFile != "" {
		if err := os.WriteFile(outFile, []byte(e.CSV), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s. Import it with: taxfold import %s\n", outFile, outFile)
	} else {
		fmt.Fprintln(out, "Use --out ROWS.csv to keep the rows, then import that file.")
	}
	return nil
}

func cmdSummary(out io.Writer, a *app.App, c common) error {
	s, err := a.Summary()
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, s)
	}
	if len(s.Years) == 0 {
		fmt.Fprintln(out, "No records yet. Import some statements first.")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "YEAR\tINTEREST\tDIVIDENDS\tFUND DIST.\tFEES PAID\tGAINS\tLOSSES\tSALES\t")
	for _, y := range s.Years {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t\n", y.Year, y.Interest.Decimal(), y.Dividends.Decimal(), y.FundDistributions.Decimal(),
			y.Fees.Decimal(), y.Gains.Decimal(), y.Losses.Decimal(), y.Disposals)
	}
	tw.Flush()
	for _, y := range s.Years {
		if len(y.Accounts) > 0 {
			fmt.Fprintf(out, "\n%d accounts with balances\n", y.Year)
			tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', tabwriter.AlignRight)
			fmt.Fprintln(tw, "ACCOUNT\tFROM\tTO\tAVERAGE BALANCE\tINTEREST\tEFFECTIVE RATE\t")
			for _, a := range y.Accounts {
				rate := a.EffectiveRate
				if rate == "" {
					rate = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t\n", a.Account, a.From, a.To, a.AverageBalance.Decimal(), a.Interest.Decimal(), rate)
			}
			tw.Flush()
		}
		if len(y.Institutions) == 0 {
			continue
		}
		fmt.Fprintf(out, "\n%d by institution\n", y.Year)
		tw = tabwriter.NewWriter(out, 0, 2, 2, ' ', tabwriter.AlignRight)
		fmt.Fprintln(tw, "INSTITUTION\tINTEREST\tDIVIDENDS\tFUND DIST.\tFEES PAID\tRECORDS\t")
		for _, in := range y.Institutions {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t\n", in.Institution, in.Interest.Decimal(), in.Dividends.Decimal(), in.FundDistributions.Decimal(), in.Fees.Decimal(), in.Records)
		}
		tw.Flush()
	}
	fmt.Fprintln(out, "\nAmounts in euro, as received (dividends after any tax withheld). Gains and losses are realised CGT before losses carried and the exemption.")
	if s.NotInEUR > 0 {
		fmt.Fprintf(out, "%d payment(s) not in euro are left out: fetch exchange rates with `taxfold fx update`.\n", s.NotInEUR)
	}
	for _, n := range s.FeesNotes {
		fmt.Fprintln(out, n)
	}
	fmt.Fprintf(out, "\n%s\n", s.Notice)
	return nil
}

func cmdPlan(out io.Writer, a *app.App, c common) error {
	p, err := a.Plan(c.year)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, p)
	}
	fmt.Fprintf(out, "Tax year %d, as of %s\n\n", p.Year, p.AsOf)
	fmt.Fprintf(out, "Gains %s, losses %s, carried in %s: net %s.\n", p.Gains, p.Losses, p.LossesCarried, p.Net)
	fmt.Fprintf(out, "Tax-free room for further gains this year: %s\n  %s\n\n", p.TaxFree, p.TaxFreeNote)
	for _, pay := range p.Payments {
		state := ""
		if pay.Past {
			state = " (closed)"
		}
		fmt.Fprintf(out, "%s: CGT due %s%s\n", pay.Window, pay.Due, state)
	}
	if len(p.Holdings) > 0 {
		fmt.Fprintf(out, "\nHoldings as of %s (values use a price you entered or, for crypto, one from `taxfold prices update`):\n", p.HoldingsAsOf)
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "ASSET\tQUANTITY\tCOST\tBREAK-EVEN\tTAX-FREE UP TO\tSINCE\tVALUE\tGAIN IF SOLD")
		for _, h := range p.Holdings {
			since := ""
			if len(h.Lots) > 0 {
				since = h.Lots[0].Date
			}
			value, gain := "", ""
			if h.Value != nil {
				value, gain = fmt.Sprintf("%s (€%s, %s)", h.Value, h.Price, h.PriceID), h.Unrealised.String()
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", h.Asset, report.Qty(h.Qty), h.Cost, h.BreakEven, h.TaxFreeUpTo, since, value, gain)
		}
		tw.Flush()
		fmt.Fprintln(out, "Break-even and tax-free prices are per unit, in euro, for selling the whole holding.")
		for _, h := range p.Holdings {
			if h.TaxFreeQty != nil {
				fmt.Fprintf(out, "At €%s (%s) you can sell up to %s %s now tax-free (a gain of %s).\n", h.Price, h.PriceID, report.Qty(*h.TaxFreeQty), h.Asset, h.TaxFreeGain)
			}
		}
	}
	for _, w := range p.Warnings {
		fmt.Fprintf(out, "\n! %s", w)
	}
	if len(p.Warnings) > 0 {
		fmt.Fprintln(out)
	}
	if p.Open && len(p.ExemptionNotes) > 0 {
		fmt.Fprintln(out, "\nBefore selling to use the exemption:")
		for _, n := range p.ExemptionNotes {
			fmt.Fprintf(out, "  - %s\n    Source: %s\n", n.Text, n.Source)
		}
	}
	fmt.Fprintf(out, "\n%s\n", p.Notice)
	return nil
}

type valueFlags struct {
	from, to, date, qty, newValue, retained, cash, note            string
	institution, name, opened, amount, rate, matures, closed, pays string
	year                                                           int
	uscExempt, uscBands, prsi, source                              string
}

func cmdValue(out io.Writer, a *app.App, c common, pos []string, f valueFlags) error {
	var v app.Value
	var err error
	switch {
	case len(pos) == 0 || pos[0] == "list" && len(pos) == 1:
		vs := a.Values()
		if c.json {
			return writeJSON(out, vs)
		}
		if len(vs) == 0 {
			fmt.Fprintln(out, "No values entered. Add one with `taxfold value price` or `taxfold value reorg`.")
			return nil
		}
		for _, v := range vs {
			state := ""
			if v.RemovedAt != "" {
				state = " [removed " + v.RemovedAt + "]"
			}
			fmt.Fprintf(out, "%s  %-5s  %s%s\n", v.ID, v.Kind, v.Summary, state)
		}
		return nil
	case pos[0] == "remove" && len(pos) == 2:
		if err := a.RemoveValue(pos[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed %s. It stays listed; reports no longer use it.\n", pos[1])
		return nil
	case pos[0] == "price" && len(pos) == 3:
		v, err = a.AddPrice(model.Price{Asset: pos[1], EUR: pos[2], From: f.from, To: f.to, Note: f.note})
	case pos[0] == "rates" && len(pos) == 1:
		y := f.year
		if y == 0 {
			y = c.year
		}
		v, err = a.AddRates(app.RatesForm{Year: y, USCExempt: f.uscExempt, USCBands: f.uscBands, PRSI: f.prsi, Source: f.source, Note: f.note})
	case pos[0] == "savings" && len(pos) == 1:
		v, err = a.AddSavings(app.SavingsForm{Institution: f.institution, Name: f.name, Opened: f.opened, Amount: f.amount, Rate: f.rate,
			Matures: f.matures, Closed: f.closed, Pays: f.pays, Note: f.note})
	case pos[0] == "reorg" && len(pos) == 1:
		v, err = a.AddReorgForm(f.date, f.from, f.to, f.qty, f.newValue, f.retained, f.cash, f.note)
	default:
		return errors.New("usage: taxfold value [list | price ASSET EUR --from D [--to D] | reorg --date D --from OLD --to NEW --qty Q --new-value EUR [--retained-value EUR] [--cash EUR] | remove ID]")
	}
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, v)
	}
	fmt.Fprintf(out, "Added %s: %s\n", v.ID, v.Summary)
	if v.Reorg != nil && v.Reorg.Cash.Minor > 0 {
		fmt.Fprintln(out, "The matching cash payment, if any, is queued as sale proceeds: run `taxfold review` to see it and `taxfold review apply` to commit.")
	}
	return nil
}

func cmdFX(out io.Writer, a *app.App, c common, pos []string) error {
	var st app.FXStatus
	var err error
	switch {
	case len(pos) == 0:
		st = a.FXStatus()
	case pos[0] == "update" && len(pos) == 1:
		st, err = a.UpdateFX(context.Background())
	case pos[0] == "import" && len(pos) == 2:
		raw, rerr := os.ReadFile(pos[1])
		if rerr != nil {
			return rerr
		}
		st, err = a.ImportFX(pos[1], raw)
	default:
		return errors.New("usage: taxfold fx [update | import FILE]")
	}
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, st)
	}
	if !st.Loaded {
		fmt.Fprintf(out, "No exchange rates. Run `taxfold fx update` to fetch the ECB's reference rates from %s.\n", st.URL)
	} else {
		fmt.Fprintf(out, "ECB reference rates %s to %s, from %s (%s), SHA-256 %s.\n", st.First, st.Last, st.Source, st.Fetched, st.SHA256)
	}
	fmt.Fprintf(out, "%d trade(s) not in euro, %d without a rate; %d payment(s) not in euro, %d without a rate.\n", st.NonEUR, st.Missing, st.NonEURPayments, st.MissingPayments)
	return nil
}

func cmdModelCalls(out io.Writer, a *app.App, c common) error {
	calls := a.S.ModelCalls()
	if c.json {
		return writeJSON(out, calls)
	}
	if len(calls) == 0 {
		fmt.Fprintln(out, "No model calls. taxfold only calls a model when you send a suggestion.")
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "WHEN\tPURPOSE\tMODEL\tENDPOINT\tROWS\tOUTCOME\tPROMPT SHA-256")
	for _, m := range calls {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s…\n", m.At, m.Purpose, m.Model, m.Endpoint, m.RowsSent, m.Outcome, m.PromptSHA256[:12])
	}
	return tw.Flush()
}

func cmdSettings(out io.Writer, a *app.App, c common, marginal int, band string, exitRate float64, dirt, paye string) error {
	set := a.S.Settings()
	changed := false
	if marginal >= 0 {
		if marginal != 20 && marginal != 40 && marginal != 0 {
			return errors.New("--marginal must be 20 or 40 (or 0 for unknown)")
		}
		set.MarginalRateBps, set.RateBand, changed = int64(marginal*100), "", true
	}
	if band != "" {
		if marginal >= 0 || !model.ValidBand(band) {
			return errors.New("--rate-band must be single, single_parent or married_one, and cannot be combined with --marginal")
		}
		set.RateBand, set.MarginalRateBps, changed = band, 0, true
	}
	if exitRate >= 0 {
		bps, err := app.PercentToBps(exitRate)
		if err != nil {
			return err
		}
		set.ExitTaxRateBps, changed = bps, true
	}
	if dirt != "" {
		inst, val, ok := strings.Cut(dirt, "=")
		if !ok {
			return errors.New("--dirt wants INSTITUTION=yes|no|unknown")
		}
		t, err := app.ParseTri(val)
		if err != nil {
			return err
		}
		set.DIRTAtSource[inst], changed = t, true
	}
	if paye != "" {
		b, err := strconv.ParseBool(paye)
		if err != nil {
			return err
		}
		set.PAYE, changed = b, true
	}
	if changed {
		if err := a.S.UpdateSettings(set); err != nil {
			return err
		}
	}
	if c.json {
		return writeJSON(out, set)
	}
	rate := "unknown"
	if set.MarginalRateBps > 0 {
		rate = fmt.Sprintf("%d%%", set.MarginalRateBps/100)
	} else if set.RateBand != "" {
		rate = "worked out from gross pay (" + set.RateBand + ")"
	}
	exit := "rate in law for each tax year"
	if set.ExitTaxRateBps > 0 {
		exit = app.BpsToPercent(set.ExitTaxRateBps) + " (your override)"
	}
	fmt.Fprintf(out, "PAYE: %v\nMarginal rate: %s\nExit tax on funds/ETFs: %s\n", set.PAYE, rate, exit)
	if set.PAYEIncomeCents > 0 {
		fmt.Fprintf(out, "Gross pay and pensions: %s\n", money.New(set.PAYEIncomeCents, "EUR"))
	} else {
		fmt.Fprintln(out, "Gross pay and pensions: not given (USC on dividends is not estimated)")
	}
	switch set.RewardsIncome {
	case model.Yes:
		fmt.Fprintln(out, "Crypto rewards: counted as income at their value")
	case model.No:
		fmt.Fprintln(out, "Crypto rewards: not counted as income")
	default:
		fmt.Fprintln(out, "Crypto rewards as income: not decided (no income counted)")
	}
	st := a.ModelStatus()
	switch {
	case !st.Enabled:
		fmt.Fprintln(out, "Model suggestions: off")
	case st.Blocked != "":
		fmt.Fprintf(out, "Model suggestions: on, but blocked: %s\n", st.Blocked)
	case st.Local:
		fmt.Fprintf(out, "Model suggestions: on, %s via %s at %s (this computer)\n", st.Name, st.Provider, st.ResolvedEndpoint)
	default:
		fmt.Fprintf(out, "Model suggestions: on, %s at %s (not this computer)\n", st.Name, st.ResolvedEndpoint)
	}
	if st.LlamaFound && len(st.LlamaModels) > 0 {
		fmt.Fprintln(out, "llama.cpp found. Use one of these as --model-name and taxfold starts it for you:")
		for _, name := range st.LlamaModels {
			fmt.Fprintf(out, "  %s\n", name)
		}
	}
	if insts := a.DividendInstitutions(); len(insts) > 0 {
		fmt.Fprintln(out, "Tax withheld abroad on foreign dividends:")
		for _, inst := range insts {
			v := a.S.Settings().DividendWithholding[inst]
			switch v {
			case "":
				v = "unknown (taxfold counts the amount received)"
			case "none":
				v = "none"
			default:
				v += " treaty rate"
			}
			fmt.Fprintf(out, "  %s: %s\n", inst, v)
		}
	}
	fmt.Fprintln(out, "DIRT deducted at source:")
	for _, inst := range a.Institutions() {
		v := string(set.DIRTAtSource[inst])
		if v == "" || v == string(model.TriUnknown) {
			v = "unknown (taxfold assumes not deducted)"
			if ie.AssumesDIRT(inst) {
				v = "unknown (taxfold assumes deducted: Irish bank)"
			}
		}
		fmt.Fprintf(out, "  %s: %s\n", inst, v)
	}
	return nil
}

func cmdCheck(out io.Writer, a *app.App, c common, pos []string) error {
	if len(pos) == 2 && (pos[0] == "done" || pos[0] == "undo") {
		if err := a.SetFindingDone(c.year, pos[1], pos[0] == "done"); err != nil {
			return err
		}
		fmt.Fprintf(out, "%d finding(s) checked off for %d.\n", len(a.DoneFindings(c.year)), c.year)
		return nil
	}
	res := a.Checks(c.year)
	if c.json {
		return writeJSON(out, res)
	}
	if len(res.Accounts) == 0 {
		fmt.Fprintf(out, "No records in %d. Import some statements first.\n", c.year)
		return nil
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "ACCOUNT\tRECORDS\tFIRST\tLAST\tCHECKED")
	for _, ac := range res.Accounts {
		checked := "yes"
		if !ac.Checked {
			checked = "no: " + ac.Reason
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", ac.Name, ac.Records, ac.First, ac.Last, checked)
	}
	tw.Flush()
	if len(res.Findings) == 0 {
		fmt.Fprintf(out, "\nNothing looks missing for %d (as of %s).\n", c.year, res.AsOf)
		return nil
	}
	fmt.Fprintf(out, "\n%d thing(s) to look at for %d (as of %s):\n", len(res.Findings), c.year, res.AsOf)
	for _, f := range res.Findings {
		fmt.Fprintf(out, "- [%s] %s\n", f.Check, f.Message)
	}
	return nil
}

func cmdDeadlines(out io.Writer, a *app.App, c common, ics bool) error {
	cal, err := a.Deadlines()
	if err != nil {
		return err
	}
	if ics {
		return cal.ICS(out, time.Now())
	}
	if c.json {
		return writeJSON(out, cal)
	}
	if len(cal.Deadlines) == 0 {
		fmt.Fprintln(out, "No deadlines yet. Import some statements first.")
	} else {
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "DATE\tTAX YEAR\tWHAT\t")
		for _, d := range cal.Deadlines {
			past := ""
			if d.Past {
				past = "(past)"
			}
			fmt.Fprintf(tw, "%s\t%d\t%s\t%s\n", d.Date, d.TaxYear, d.Title, past)
		}
		tw.Flush()
	}
	fmt.Fprintf(out, "\nAs of %s. Save to your calendar: taxfold deadlines --ics > taxfold.ics\n%s\n", cal.AsOf, cal.Notice)
	return nil
}

func cmdAsk(out io.Writer, a *app.App, c common, question, figure string, send bool) error {
	if question == "" {
		return errors.New("usage: taxfold ask QUESTION [--figure ID] [--year Y] [--send]")
	}
	in := app.AskInput{Year: c.year, Figure: figure, Question: question, Preview: !send}
	res, err := a.Ask(context.Background(), in)
	if err != nil {
		return err
	}
	if res.Blocked != "" {
		return fmt.Errorf("not sent: %s", res.Blocked)
	}
	if c.json {
		return writeJSON(out, res)
	}
	if !send {
		fmt.Fprintf(out, "Would send this to %s at %s:\n\n%s\nRun again with --send to ask.\n", res.Model, res.Endpoint, res.Prompt.User)
		return nil
	}
	if res.WhatIf != nil {
		printWhatIf(out, res.WhatIf)
		return nil
	}
	if res.WhatIfMany != nil {
		printWhatIfMany(out, res.WhatIfMany)
		return nil
	}
	if res.Card != nil {
		fmt.Fprintf(out, "%s\n\n", termtext.SanitizeLine(res.Card.Title))
		printResult(out, res.Card.Result)
		fmt.Fprintf(out, "\nQuery: %s\n", termtext.SanitizeLine(res.Card.SQL))
		return nil
	}
	fmt.Fprintln(out, res.Answer)
	if len(res.Unverified) > 0 {
		fmt.Fprintf(out, "\nCheck this: the answer mentions %s, which is not a number taxfold gave the model.\n", strings.Join(res.Unverified, ", "))
	}
	return nil
}

func cmdExplain(out io.Writer, a *app.App, c common, id string) error {
	ex, err := a.Explain(c.year, id)
	if err != nil {
		return err
	}
	if c.json {
		return writeJSON(out, ex)
	}
	f := ex.Figure
	fmt.Fprintf(out, "%s\n  %s = %s\n", f.ID, f.Label, f.Amount)
	if f.Note != "" {
		fmt.Fprintf(out, "  Note: %s\n", f.Note)
	}
	if len(ex.Records) > 0 {
		fmt.Fprintln(out, "\nRecords:")
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, r := range ex.Records {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", r.ID, r.Date, r.Institution, r.Amount, r.Description)
		}
		tw.Flush()
	}
	if len(ex.Trades) > 0 {
		fmt.Fprintln(out, "\nTrades:")
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, t := range ex.Trades {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Date, t.Side, t.Asset, report.Qty(t.Qty), t.Total)
		}
		tw.Flush()
	}
	if len(ex.Files) > 0 {
		fmt.Fprintln(out, "\nFrom files:")
		for _, file := range ex.Files {
			fmt.Fprintf(out, "  %s (%s, sha256 %s…, imported %s)\n", file.Name, file.Profile, file.Hash[:12], file.ImportedAt[:10])
		}
	}
	if len(ex.Rules) > 0 {
		fmt.Fprintln(out, "\nRules:")
		for _, v := range ex.Rules {
			fmt.Fprintf(out, "  %s: %s = %s\n    %s\n", v.ID, v.Label, report.Value(v), v.Source)
		}
	}
	fmt.Fprintf(out, "\n%s\n", ie.Notice)
	return nil
}
