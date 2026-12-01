# Supported file formats

taxfold detects the format from a CSV's header row. Force one with
`taxfold import FILE --profile NAME`. Run `taxfold profiles` for the live list.

| Profile | Institution | Status | Required columns |
|---|---|---|---|
| `revolut` | Revolut | unverified | Type, Product, Started Date, Completed Date, Description, Amount, Fee, Currency, State |
| `bunq` | bunq | unverified | Date, Interest Date, Amount, Account, Counterparty, Name, Description |
| `raisin` | Raisin | unverified | Booking date, Transaction type, Amount, Currency, Partner bank |
| `aib` | AIB | unverified | Posted Account, Posted Transactions Date, Description1, Debit Amount, Credit Amount |
| `boi` | Bank of Ireland | unverified | Date, Details, Debit, Credit, Balance |
| `ptsb` | PTSB | unverified | Date, Description, Money In (€), Money Out (€) |
| `generic` | any | verified | date, description, amount, currency |
| `trades` | any | verified | date, asset, side, quantity, total_eur |

**Unverified** means the profile was written from public descriptions of the
export and has only been tested on synthetic files. If your file is rejected
or rows look wrong, use the `generic` template and open an issue describing
the header row (never attach the real file).

## Templates

Cash (`generic`): one row per payment, signed amount (money in positive).

```csv
date,description,amount,currency,institution
2026-03-31,Interest payment,12.40,EUR,Example Bank
```

Trades (`trades`): one row per buy or sell of shares or crypto, totals in EUR.

```csv
date,asset,side,quantity,total_eur
2024-03-01,BTC,buy,0.01,550.00
2026-11-20,BTC,sell,0.008,640.00
```

For buys, `total_eur` is what you paid including fees. For sells, it is what you
received after fees.

## Parsing rules

- Delimiter is detected (`,`, `;` or tab). A UTF-8 BOM is ignored.
- Amounts accept `1,234.56`, `1.234,56`, `3,50`, `€12.00` and `(12.00)`.
- Dates accept `YYYY-MM-DD` and `DD/MM/YYYY`; a trailing time is ignored.
- Account numbers are redacted to their last four characters on import.
