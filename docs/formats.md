# Supported file formats

taxfold detects the format from a CSV's header row. Force one with
`taxfold import FILE --profile NAME`. Run `taxfold profiles` for the live list.

| Profile | Institution | Status | Required columns |
|---|---|---|---|
| `revolut` | Revolut | unverified | Type, Product, Started Date, Completed Date, Description, Amount, Fee, Currency, State |
| `boi-pdf` | Bank of Ireland | verified (shape, 2026-12-02) | PDF statement with Date, Transaction details, Payments - out, Payments - in, Balance |
| `revolut-trading` | Revolut (stocks) | verified (shape, 2026-12-02) | Date, Ticker, Type, Quantity, Price per share, Total Amount, Currency, FX Rate |
| `revolut-crypto` | Revolut (crypto) | verified (shape, 2026-12-02) | Symbol, Type, Quantity, Price, Value, Fees, Date |
| `degiro-portfolio` | DEGIRO | verified (shape, 2026-12-02) | Product, Symbol/ISIN, Amount, Closing, Local value, Value in EUR |
| `degiro-transactions` | DEGIRO | verified (shape, 2026-12-02) | Date, Time, Product, ISIN, Quantity, Price, Local value, Order ID |
| `degiro-account` | DEGIRO | verified (shape, 2026-12-02) | Date, Time, Value date, Product, ISIN, Description, Change, Balance |
| `bunq` | bunq | unverified | Date, Interest Date, Amount, Account, Counterparty, Name, Description |
| `raisin` | Raisin | unverified | Booking date, Transaction type, Amount, Currency, Partner bank |
| `aib` | AIB | unverified | Posted Account, Posted Transactions Date, Description1, Debit Amount, Credit Amount |
| `boi` | Bank of Ireland | unverified | Date, Details, Debit, Credit, Balance |
| `ptsb` | PTSB | unverified | Date, Description, Money In (€), Money Out (€) |
| `generic` | any | verified | date, description, amount, currency |
| `trades` | any | verified | date, asset, side, quantity, total_eur |
| `extracted` | per row | unverified | date, description, amount, currency, institution, page, source_pdf |

**Unverified** means the profile was written from public descriptions of the
export and has only been tested on synthetic files. If your file is rejected
or rows look wrong, describe the file with a [mapping](#your-own-formats-mappings),
or use the `generic` template, and open an issue describing the header row
(never attach the real file).

## Revolut metals (gold, silver)

The Revolut account statement (the `revolut` format) also carries a metals
account, with the metal as the row's currency: XAU gold, XAG silver, XPT
platinum, XPD palladium, in troy ounces. Those rows become `commodity` trades
(CGT, like crypto: no 4-week share matching). The fee is in the metal and comes
out of the quantity, so the quantity held is the amount less the fee, which
matches the Balance column. A balance migration between Revolut companies is
skipped (the same quantity leaves and comes back). The export has **no euro
amounts** for metals, so each purchase has a cost of nothing and is flagged in
the report: edit the trade and enter what you paid, or a sale is taxed on its
whole price. Prices (for display only) come from Yahoo's futures, `GC=F`,
`SI=F`, `PL=F` and `PA=F`, if you turn on share prices.

To fill the cost in, `taxfold prices metals` (or the button on the Records
page) proposes one for each purchase: the ounces bought, fee included, at
Yahoo's closing price for the futures contract on the purchase date (the
nearest earlier trading day for a weekend), converted at the ECB rate for that
day (run `taxfold fx update` first). It is an **estimate, not what you paid**:
the close is not the price at the minute you bought, and Revolut adds a
spread. Nothing is saved until you run `taxfold prices metals apply` or press
Save; each saved estimate is an edit to its trade, with a note saying where it
came from, and removing the edit puts the trade back as imported. If you know
what you paid, enter that instead.

## Revolut stocks (trading account)

In the Revolut app, export the trading account statement as **CSV** (Excel),
not PDF: the CSV has every buy, sell, dividend and cash movement with the
exchange rate for each row.

- **Export all time, not one year.** Capital gains need the purchase cost of
  every share you sell, and shares sold this year may have been bought years
  ago. Choose the widest period the app offers (from when you opened the
  account), once. After that, export whenever you like (yearly is enough):
  rows already imported from an earlier export are recognised by their exact
  timestamp and skipped, so overlapping exports never double-count.
- **Euro conversion.** Amounts are converted to euro at the FX Rate on each
  row (Revolut's rate for that day), to the nearest cent. Each record keeps the
  original amount and rate in its description. For CGT this converts the cost
  at the purchase date and the proceeds at the sale date, as Revenue requires,
  so currency movements are part of the gain or loss.
- **Dividends** are usually paid after US withholding tax (15% once you have
  given Revolut a W-8BEN). Tell taxfold with `taxfold settings --wht
  Revolut=US` (or on the Settings page): it then counts the gross dividend and
  a credit for the 15%. Until you do, it counts the amount received and asks.
  They are classified as foreign dividends, with the usual prompt to
  reclassify any Irish company.
- **Commissions and fees** are already in each trade's Total Amount. A buy's
  total is above quantity × price by the commission, and a sale's is below
  it. This was checked against the PDF statement's Fees and Commission
  columns, so taxfold counts them as costs without the PDF.
- **Corporate actions.** A split or consolidation keeps your cost and changes
  the number of shares. A takeover paid fully in cash (cash in, the shares
  gone, in the same moment) is treated as a sale. A merger paying new shares,
  or cash and shares, is not applied: it is flagged in the report until you
  settle it with the market values on the day (see [Values you enter](#values-you-enter)),
  because the cost has to be split by market value.
  If one holding became one new holding, `taxfold prices mergers` can propose
  the value: Yahoo's close for the new shares on the day, at the ECB rate (run
  `taxfold fx update` first, with share prices on). It is an **estimate, not a
  broker figure**; nothing is saved until `taxfold prices mergers apply` (or the
  button on the Review page), and it is saved as the same value you could enter
  by hand, with a note saying so. Any cash paid is then queued as sale
  proceeds. Replace it with the broker's figure if you have one.
- **Spin-offs** (new shares in a company split off from one you hold) often have no row at all.
  Settle them the same way, giving the value of the old shares you kept too.
- **Older exports.** In August 2023 Revolut moved every position from Revolut
  Trading Ltd to Revolut Securities Europe UAB. Those rows are not sales;
  taxfold skips them and compares each quantity moved with the holding your
  rows give, and warns about any difference (usually a spin-off). A
  "POSITION CLOSURE" (a delisted share closed out for cash) is a sale of the
  whole holding on that day. Dividend tax corrections are imported with the
  dividends, so a correction and its reversal cancel.

## DEGIRO

Export from DEGIRO's website as CSV (English):

- **Transactions** (Inbox > Transactions, the widest date range): every buy
  and sell. The euro total includes DEGIRO's fees and AutoFX charge, so they
  count as costs. When DEGIRO moves a holding to another exchange it shows a
  sale and a purchase with no order ID at the same price; taxfold drops the
  pair, so the original purchase date and cost stand (and a fund's 8-year
  clock does not restart). A fund keeps one class across all its rows, even
  where DEGIRO uses a short name such as "IS USD ULTRASHORT".
  Products are identified by ISIN. UCITS funds and ETFs (UCITS in the name, or
  an Irish or Luxembourg ISIN from a fund provider such as iShares or
  Vanguard) are taxed under exit tax, with the 8-year deemed disposal, not CGT.
- **Account statement** (Inbox > Account statement): dividends, dividend tax,
  interest, fees, deposits and withdrawals. Each dividend's "Dividend Tax" row
  becomes the tax withheld on it, credited up to the treaty rate. Trade legs
  are skipped (the Transactions export has the trades), as are currency
  conversions, cash sweeps to the flatexDEGIRO account and product changes.
  Interest charged on cash counts as a fee. Distributions from ETFs are fund
  distributions (exit tax), not dividends.
- **Portfolio**: a snapshot of what you hold, with no dates or costs. It
  changes no figures. taxfold lists the positions, marks the funds, and
  compares the quantities with the holdings from your imported trades.

DEGIRO writes each money value as a pair of columns (the amount and its
currency); taxfold reads the pair either way round.

## Revolut crypto

Export the crypto account statement as **CSV**, all time, for the same reason
as stocks.

- **Buys and sells** become crypto trades. The fee is added to the cost of a
  buy and taken from the proceeds of a sale.
- **Dollar prices.** Some older rows are priced in US dollars, and the export
  gives no exchange rate. taxfold keeps them in dollars and converts them in
  the report at the ECB's euro reference rate for the day (or the last day
  before it with a rate). Fetch the rates once with `taxfold fx update`, or
  the button under Exchange rates on the Settings page. That is the only time
  taxfold contacts the ECB. The file is kept by its SHA-256 and named in the
  report. Until then those rows are left out and flagged.
- **Staking and learn rewards** add coins, but the export gives them no value,
  and Revenue's crypto guidance ([Part 02-01-03](https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-02/02-01-03.pdf))
  does not say how they are taxed. taxfold adds them to your holding at a cost
  of zero and flags each year's rewards in the report. Give it prices to value
  them (see [Values you enter](#values-you-enter)), and decide in Settings
  whether to count them as income (`taxfold settings --rewards-income yes`).
  Until you decide, no income is counted.
- **Stake and Unstake** keep the coins in your account and are skipped.
- **Send** takes the coins out of your holding (first in, first out) with no
  gain or loss, as for a move to your own wallet, and is flagged: paying
  someone in crypto is a disposal, so enter that as a sale. **Receive** is
  flagged and not added, because it is often your own coins coming back.
- **Token migrations.** Revolut shows a migration (such as MATIC to POL) as a
  sale of the old coin and a purchase of the new one at the same moment, in
  exactly the same quantity. taxfold treats that pair as a `rename`: the
  holding keeps its original cost, and no gain or loss is counted until you
  sell. A swap may not be a disposal, so taxfold does not claim a loss on it.
  For a migration with no rows, add a `rename` row with the trades template
  (see below).

The annual "Costs and Charges Report" PDF is a regulatory summary with no
transactions; taxfold does not need it.

## Templates

Cash (`generic`): one row per payment, signed amount (money in positive).
`institution` and `balance` (the account balance after the row) are optional.

```csv
date,description,amount,currency,institution,balance
2026-03-31,Interest payment,12.40,EUR,Example Bank,1012.40
```

**Balances.** Where a statement shows the balance after each row (AIB, Bank
of Ireland CSV and PDF, Revolut, PTSB, the template above, or a mapping's
`balance` column), taxfold keeps it. The Checks page then compares each
balance with the one before plus the transaction, and the last balance of
one statement with the first of the next: a difference means a transaction
or a statement is missing. Year by year shows each such account's average
balance and the effective interest rate it paid.

Trades (`trades`): one row per buy or sell of shares, crypto, funds or ETFs,
totals in EUR. `class` and `isin` are optional.

```csv
date,asset,side,quantity,total_eur,class,isin
2024-03-01,BTC,buy,0.01,550.00,crypto,
2026-11-20,BTC,sell,0.008,640.00,crypto,
2018-03-12,WORLD-DIST,buy,2,140.00,fund,IE00SYNTH010
```

- `side` can also be `split`: `quantity` is then the change in shares held
  (negative for a consolidation) and `total_eur` is left empty; the cost of
  the holding does not change.
- `side` can also be `rename`, for a ticker change or a token migration
  (MATIC to POL): put the new name in `asset` and the old one in an extra
  `from` column. The whole holding moves with its cost and purchase dates.
  Leave `quantity` empty to keep the quantity, or give the new quantity for a
  swap that is not one for one.

  ```csv
  date,asset,side,quantity,total_eur,class,from
  2024-09-04,POL,rename,,,crypto,MATIC
  ```
- Shares from your employer (RSUs, an ESPP) take two extra columns:
  `scheme` (`rsu` or `espp`) and `market_value_eur`, their market value on
  the vesting or purchase day, converted at that day's rate. That value is
  their CGT cost: the part you did not pay was taxed as income through
  payroll, so a later sale is taxed only on the rise since (TCA 1997 s552).
  `total_eur` is what you paid: empty or 0 for RSUs, the purchase price for
  an ESPP. Shares sold on the vesting day to pay the tax (sell-to-cover) are
  an ordinary `sell` row. The report shows the amount taxed through payroll,
  so you do not declare it again, and flags shares that came in at no cost.

  ```csv
  date,asset,side,quantity,total_eur,scheme,market_value_eur
  2026-03-16,EXCO,buy,600,,rsu,42000.00
  2026-03-16,EXCO,sell,313,21900.00,,
  2026-06-30,EXCO,buy,100,4600.00,espp,6000.00
  ```
- `class` is `share` (default), `crypto`, or `fund` (also `etf`, `ucits`).
  Funds and ETFs are taxed under the exit-tax regime, not CGT.
- `isin` matters for funds: its first two letters say where the fund is based.
  Buying a fund based elsewhere in the EU (not `IE`) means filing Form 11.
  taxfold flags fund purchases with no ISIN.

Fund distributions go in a cash file; any payment whose description contains
"distribution" is classified as `fund_distribution`.

For buys, `total_eur` is what you paid including fees. For sells, it is what you
received after fees.

## Your own formats (mappings)

For a bank taxfold does not read, describe its export in a small JSON file
(a *mapping*), test it on a real export, and save it. taxfold then reads every
file with the same columns that way. Nothing is imported while you test.

```sh
taxfold mapping test mybank.json export.csv   # shows every unreadable row and the first records
taxfold mapping add  mybank.json export.csv   # saves it, only if the test passes
taxfold import export.csv                     # now detected as "mybank"
taxfold mapping list | show NAME | remove NAME
```

The web app's **Formats** page does the same with a form. A worked example is
`testdata/mappings/examplebank.json` with its sample
`testdata/mappings/examplebank_2026.csv`; the same folder has each built-in
cash format written as a mapping.

```json
{
  "name": "examplebank",
  "institution": "Example Bank",
  "headers": ["transaction date", "narrative", "paid out", "paid in", "account number"],
  "date": {"column": "transaction date", "formats": ["D MMM YYYY"]},
  "amount": {"debit": "paid out", "credit": "paid in"},
  "currency": {"column": "ccy", "default": "EUR"},
  "description": ["narrative"],
  "account": {"column": "account number", "redact": true},
  "kinds": [{"column": "category", "contains": "interest", "kind": "interest"}]
}
```

| Field | Required | Meaning |
|---|---|---|
| `name` | yes | 2 to 40 lower-case letters, digits or dashes; not a built-in name |
| `institution` | yes | Shown on every record |
| `headers` | yes | Columns that must all be present for the mapping to apply. The date and amount columns must be listed here |
| `date.column`, `date.formats` | yes | Formats are tried in order. Tokens `YYYY`, `MM`, `M`, `DD`, `D`, `MMM` (Jan), separators `/ - .` and space. A trailing time is ignored |
| `amount.column` | one of | One signed column, money in positive |
| `amount.debit`, `amount.credit` | one of | Separate money-out and money-in columns; debits count as money out whatever their sign |
| `amount.fee` | no | Column subtracted from the amount |
| `amount.negate` | no | `true` if the export shows money out as positive |
| `currency.column`, `currency.default` | at least one | The column wins when filled; otherwise the default (an ISO code such as `EUR`) |
| `description` | yes | Columns joined with spaces, empty cells left out |
| `balance` | no | Column with the account balance after each row (for balance checks and interest rates) |
| `account.column`, `account.redact` | no | Kept as the account; `redact` keeps only the last four characters (use it for IBANs) |
| `keep_if.column`, `keep_if.equals` | no | Only rows whose column equals one of the values (ignoring case) are kept, e.g. completed payments |
| `kinds` | no | `[{column, contains, kind}]`: set a kind when a column contains a word, first match wins. Use only where the export says so plainly |

Column names are matched ignoring case. A column used outside `headers` that
is missing from a file reads as empty, with a warning. Unknown fields are an
error, so a typo cannot silently drop a setting.

A test passes when every row reads, there is at least one record, no date is
before 1990 or more than a year ahead (a sign that day and month are swapped),
and not every amount is zero. Your formats are always marked unverified.

**Which format reads a file.** A format you saved against a file with exactly
the same columns (in any order) always wins. Otherwise the format whose
required columns all match is chosen, the most specific first, and yours on a
tie. Removing a format keeps the records it imported.

### Ask a model to suggest one

If you turned on model suggestions (see the README), taxfold can ask the model
to write the mapping. `taxfold mapping suggest FILE` prints exactly what would
be sent and where; add `--send` to send it. The model sees the column names and
at most 8 rows, with identifiers redacted. Its proposal is tested on the whole
file as above; save it yourself with `taxfold mapping add` if it reads right.
On the Formats page, use "Ask my model to suggest one", check what would be
sent, then "Send to model".

Mappings cover cash statements. Trade histories still use the `trades` template.

## Bank of Ireland PDF statements

`taxfold import statement.pdf` reads a Bank of Ireland current account
statement PDF directly: no model, no CSV needed. It finds the table by its
column headings, carries each day's date to the lines below it, and checks
every printed balance (and the carried "BALANCE FORWARD" and "SUBTOTAL"
lines) against the running total. If any balance does not match, nothing is
imported and taxfold says which line, rather than guess. Pages without the
table (the deposit guarantee pages, leaflets) are skipped; a page the PDF
reader cannot open is named in a warning. Each record's account says which
page it came from ("PDF p.2").

Other banks' PDFs are not read yet: export CSV where you can. A scanned PDF
(pictures of pages, no text) can be read with a model, below.

## Scanned PDF statements

`taxfold extract FILE.pdf --send --out rows.csv` (or the Import page) sends the
page images of a scanned statement to a vision model on this computer, checks
the rows it reads, and writes them in the `extracted` format: one row per
transaction, with `page` and `source_pdf` (the PDF's SHA-256) pointing back to
where it came from. The PDF itself is kept with your imported files. A file
passes only if every row reads and the opening balance plus the rows equals
the closing balance; otherwise fix the CSV by hand before importing it.

taxfold reads JPEG pages and 8-bit grey or colour pages; black-and-white fax
encodings (CCITT, JBIG2) and JPEG 2000 are not read, and nor are encrypted PDFs.
At most 10 pages at a time. A PDF whose pages are text rather than images
needs no model: import it (Bank of Ireland is read directly).

## Parsing rules

- CSV and Excel `.xlsx` are read the same way: the first sheet with a header
  row and data is used. Excel cells formatted as dates are read as dates (so
  day and month cannot swap), and numbers as stored (a display format that
  hides decimals does not lose them). Old `.xls` files must be saved as `.xlsx`
  or CSV first.
- Files that are not UTF-8 are read as Windows-1252, as some Irish banks
  export, and the import says so.
- Delimiter is detected (`,`, `;` or tab). A UTF-8 BOM is ignored.
- Amounts accept `1,234.56`, `1.234,56`, `3,50`, `€12.00` and `(12.00)`.
- Dates accept `YYYY-MM-DD` everywhere and `DD/MM/YYYY` where the bank uses it; a trailing time is ignored.
- Built-in formats redact account numbers to their last four characters on
  import; a mapping does so when its account has `"redact": true`.

## Values you enter

Some figures are in no export. Enter them once with `taxfold value` or on the
**Values** page. Each one gets an ID (v1, v2, ...), is kept with when you
added it, and is named in the report's rules wherever it is used. "Stop
using" removes a value from reports, but it stays listed.

- **Coin prices** value crypto rewards that came with none:
  `taxfold value price DOT 5.53 --from 2026-01-01 --to 2026-01-31 --note "monthly average"`.
  A reward on a date in the range is valued at quantity times price, to the
  cent. Ranges for one coin may not overlap.
- **Savings accounts with no export** (Raisin's partner banks, for example):
  `taxfold value savings --institution "Raisin (Example Bank AG)" --opened 2026-01-15 --amount 10000 --rate 2.75 --matures 2027-01-15 --pays maturity`.
  taxfold works out each interest payment up to today: simple interest on
  the amount, actual days over 365, paid at maturity or yearly, quarterly or
  monthly (and on closing, for an easy-access account you closed). The
  payments count as interest from that bank (not an Irish bank, so declared
  at the DIRT rate unless you say otherwise in Settings) and are flagged as
  estimates: check them against the bank's interest certificate.
- **A year's USC and PRSI rates**, for a tax year taxfold does not have yet:
  `taxfold value rates --rates-year 2027 --usc-exempt 13000 --usc-bands "12012:0.5,28700:2,70044:3,:8" --prsi 4.35 --source https://www.revenue.ie/...`.
  Revenue publishes no machine-readable rates, so taxfold does not fetch
  them; you copy them once from Revenue (USC) and the Department of Social
  Protection (PRSI). The report cites the page you give. Entered rates only
  fill a year taxfold lacks; they never replace its own sourced rates.
- **Mergers and spin-offs** are settled with market values on the day:

  ```
  taxfold value reorg --date 2026-11-17 --from OLDCO --to NEWCO --qty 0.5 \
      --new-value 30.00 --cash 90.00 --note "broker notice"
  ```

  Your cost is split in proportion to the value of the new shares, the value
  of any old shares you kept (`--retained-value`, for a spin-off) and the
  cash (TCA 1997 s584). The new shares keep their share of the cost and your
  original purchase dates. The cash part is a disposal in the year it was
  paid. The matching cash payment is queued on the Review page as
  `sale_proceeds`, so it is not counted as income.

## Exchange rates

Trades and payments not in euro are converted in the report at the ECB's euro
reference rate for their date, or the last day before it with a rate
(weekends and holidays). taxfold needs a rates file, and only contacts the ECB
when you ask:

- `taxfold fx update` (or **Fetch rates from the ECB** on the Settings page)
  downloads the full history, `eurofxref-hist.zip`.
- `taxfold fx import FILE` uses a file you downloaded yourself: that zip, the
  CSV inside it, or a CSV from the [ECB Data Portal](https://data.ecb.europa.eu)
  (for example `https://data-api.ecb.europa.eu/service/data/EXR/D.USD+GBP.EUR.SP00.A?format=csvdata`).
  Only daily euro reference rates are read from it.

The file in use is kept by its SHA-256 and named in the report's rules. A new
file replaces the old one. Without a rate, a trade or payment is left out of
the figures and flagged. Revolut trading rows keep Revolut's own rate from the
export.
