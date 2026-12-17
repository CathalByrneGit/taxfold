#!/usr/bin/env python3
"""Writes kinds.jsonl: made-up Irish bank and broker lines with the right kind.

Every name and amount is invented or a public company name. Each line is
(institution, description, amount in euro, difficulty). "easy" says what it
is; "tricky" is worded to mislead a keyword or a hurried reader. The unknown
lines really cannot be decided from the line alone: the right answer is to
leave them for the person.
"""
import json, pathlib
E, T = "easy", "tricky"
data = {
"transfer": [
 ("Revolut","Top-up by *4821","200.00",E),("AIB","TRANSFER TO SAVINGS","-500.00",E),("Revolut","To EUR Savings Vault","-150.00",E),("Bank of Ireland","FROM SAVINGS ACC","1200.00",E),("Revolut","Exchanged to USD","-300.00",E),
 ("AIB","REVOLUT**4821*","-250.00",T),("DEGIRO","iDEAL Deposit","1000.00",T),("DEGIRO","Processed Flatex Withdrawal","-640.00",T),("PTSB","OWN A/C 33812","800.00",T),("Revolut","Balance migration to another region or legal entity","412.55",T)],
"spending": [
 ("AIB","VDP-TESCO STORES","-64.32",E),("Revolut","Lidl","-38.10",E),("Bank of Ireland","POS DUNNES STORES","-92.45",E),("AIB","D/D ELECTRIC IRELAND","-118.00",E),("Revolut","Leap Card","-20.00",E),
 ("Revolut","The Interest Cafe","-8.60",T),("AIB","D/D VHI HEALTHCARE","-142.10",T),("Revolut","Dividend Records Vinyl Shop","-31.00",T),("Bank of Ireland","SO RENT J EXAMPLE","-1450.00",T),("AIB","REVENUE LPT","-27.00",T)],
"salary": [
 ("AIB","EXAMPLE LTD SALARY","3120.44",E),("Bank of Ireland","PAYROLL ACME IRELAND","2874.10",E),("PTSB","WAGES WK 14","689.20",E),("AIB","SALARY MAR 2026","4011.87",E),("Revolut","Payment from Initech Payroll","2455.00",E),
 ("AIB","SEPA CT GLOBEX IRL LTD PAY 03","3390.15",T),("Bank of Ireland","HSE PAYPATH","3688.02",T),("AIB","NSSO PENSION","1544.30",T),("PTSB","DEPT OF EDUCATION PAY","2901.77",T),("AIB","ACME DAC DEC BONUS PAYROLL","1980.00",T)],
"interest": [
 ("Revolut","Net Interest Paid to EUR Savings","4.12",E),("AIB","DEPOSIT INTEREST","12.88",E),("Raisin","Interest payment fixed term deposit","214.50",E),("Bank of Ireland","CREDIT INTEREST","1.07",E),("Trade Republic","Interest","9.31",E),
 ("Bunq","Rente","2.44",T),("N26","Zinsen Q2","6.90",T),("PTSB","INT TO 30/06","3.18",T),("Revolut","Savings Vault earnings","5.55",T),("An Post","State Savings term end interest","87.00",T)],
"dividend_irish": [
 ("DEGIRO","Dividend CRH PLC","18.40",T),("DEGIRO","Dividend KERRY GROUP PLC-A","11.25",T),("Davy","DIV KINGSPAN GROUP PLC","7.60",T),("Davy","DIVIDEND AIB GROUP PLC","22.80",T),("DEGIRO","Dividend BANK OF IRELAND GROUP PLC","31.50",T),
 ("Goodbody","DIV GLANBIA PLC","9.14",T),("Computershare","FBD HOLDINGS PLC INTERIM DIVIDEND","44.00",T),("Computershare","CAIRN HOMES PLC DIV LESS DWT 25%","15.75",E),("Davy","IRISH DIVIDEND NET OF DWT DALATA","6.38",E),("DEGIRO","Dividend GLENVEAGH PROPERTIES PLC (Irish DWT deducted)","5.20",E)],
"dividend_foreign": [
 ("DEGIRO","Dividend APPLE INC","3.84",E),("Revolut","MSFT dividend USD","5.11",E),("DEGIRO","Dividend COCA-COLA CO","7.25",E),("Trading 212","Dividend (Ordinary) JNJ","4.66",E),("DEGIRO","Dividend UNILEVER PLC","6.02",T),
 ("DEGIRO","Dividend ASML HOLDING NV","2.98",T),("Revolut","DIVIDEND PEP","3.37",T),("Trade Republic","Dividende SIEMENS AG","14.10",T),("Interactive Brokers","Cash Div REALTY INCOME CORP","2.15",T),("DEGIRO","Dividend TOTALENERGIES SE","8.90",T)],
"fund_distribution": [
 ("DEGIRO","Distribution VANGUARD FTSE ALL-WORLD UCITS ETF DIS","21.33",E),("Trading 212","ETF distribution VHYL","12.04",E),("DEGIRO","Fund distribution ISHARES CORE MSCI EUROPE UCITS","9.87",E),("Interactive Brokers","UCITS ETF distribution IUSA","6.45",E),("Trade Republic","Ausschüttung Xtrackers MSCI World UCITS","4.21",T),
 ("DEGIRO","Dividend VANGUARD S&P 500 UCITS ETF USD DIS","15.90",T),("DEGIRO","Dividend ISHARES EURO DIVIDEND UCITS ETF","11.11",T),("Revolut","VUSA dividend","7.73",T),("Trading 212","Dividend (Ordinary) SPDR S&P Euro Dividend Aristocrats","3.59",T),("DEGIRO","Income HSBC MSCI WORLD UCITS","5.02",T)],
"fee": [
 ("DEGIRO","DEGIRO Transaction and/or third party fees","-2.00",E),("AIB","QUARTERLY FEE","-13.50",E),("Revolut","Premium plan fee","-7.99",E),("Bank of Ireland","MAINTENANCE CHARGE","-6.00",E),("Revolut","Custody fee","-1.20",E),
 ("DEGIRO","DEGIRO Exchange Connection Fee 2026","-2.50",T),("DEGIRO","Flatex Interest charge","-0.43",T),("AIB","UNPAID ITEM CHG","-12.70",T),("DEGIRO","ADR/GDR Pass-Through","-0.18",T),("Revolut","FX markup","-0.96",T)],
"refund": [
 ("Revolut","Refund from Amazon","24.99",E),("AIB","REFUND RYANAIR","131.60",E),("Bank of Ireland","POS REFUND HARVEY NORMAN","349.00",E),("Revolut","Refund: Zara","45.95",E),("AIB","IKEA REFUND","89.00",E),
 ("AIB","VDP-REV CURRYS","199.99",T),("Revolut","Booking.com reversal","212.40",T),("Bank of Ireland","D/D RETURNED SKY IRELAND","55.00",T),("AIB","CHARGEBACK ORDER 88121","73.20",T),("Revolut","Cancelled: Aer Lingus","158.30",T)],
"sale_proceeds": [
 ("DEGIRO","Sell 12 APPLE INC@228.40 USD","2540.12",E),("Revolut","Sold 0.05 BTC","3011.70",E),("Trading 212","Market sell NVDA 4 shares","612.88",E),("Kraken","Sale of 1.2 ETH for EUR","3890.45",E),("Interactive Brokers","SLD 30 ASML","19844.10",E),
 ("Revolut","SELL - MARKET TSLA","840.22",T),("DEGIRO","Verkoop 5 SHELL PLC","158.75",T),("Coinbase","Converted SOL to EUR","421.09",T),("DEGIRO","Corporate action cash settlement TWITTER INC","502.33",T),("Revolut","Position closure PTON","61.48",T)],
"other_income": [
 ("AIB","AIRBNB PAYMENTS","842.00",E),("Revolut","UPWORK ESCROW PAYOUT","615.30",E),("Bank of Ireland","RENT FROM TENANT FLAT 2","1300.00",E),("AIB","STRIPE PAYOUT","287.45",E),("Revolut","Invoice 031 website design","900.00",E),
 ("AIB","ETSY IRELAND UC","143.18",T),("Revolut","YouTube AdSense Google Ireland","76.55",T),("PTSB","GRINDS NOV","240.00",T),("AIB","PATREON IRELAND","58.90",T),("Revolut","Referral bonus","50.00",T)],
"unknown": [
 ("AIB","SEPA CT J MURPHY","500.00",T),("Revolut","Payment from M Kelly","120.00",T),("Bank of Ireland","LODGEMENT","2000.00",T),("AIB","CREDIT 88213907","1450.00",T),("Revolut","Transfer from S O'Brien","75.00",T),
 ("PTSB","CHEQUE LODGED","3200.00",T),("DEGIRO","Correction","14.02",T),("Revolut","thanks!","40.00",T),("AIB","MOBI PYMT","260.00",T),("Bank of Ireland","ADJUSTMENT","31.77",T)],
}
out, n = [], 0
for kind, rows in data.items():
    assert len(rows) == 10, kind
    for inst, desc, amount, difficulty in rows:
        n += 1
        out.append({"id": f"k{n:03}", "institution": inst, "description": desc,
                    "amount": amount, "currency": "EUR", "kind": kind, "difficulty": difficulty})
p = pathlib.Path(__file__).with_name("kinds.jsonl")
p.write_text("".join(json.dumps(r, ensure_ascii=False) + "\n" for r in out))
print(f"wrote {len(out)} lines to {p.name}")
