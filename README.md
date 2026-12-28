# BIR 2307 Withholding Tracker

A free, single-binary register of the **BIR Form 2307** certificates a Philippine business is owed by the customers that withhold tax from its invoices. It reconciles the certificates received against the sales that should have produced them, per customer and per quarter, and names the tax credits still uncertified while there is time to chase them.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. No certificate is ever uploaded, and the tool makes no network call of any kind.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free tools for micro and small businesses in India and the Philippines.

**Explainer:** <https://sreenivas-sadhu-prabhakara.github.io/bir-2307-withholding-tracker/>

## What it does

When a corporate customer pays your invoice, it does not pay all of it. It deducts creditable withholding tax — commonly 1, 2, 5, 10 or 15 per cent of the income payment — remits that to the BIR against *your* TIN, and owes you a **Form 2307, Certificate of Creditable Tax Withheld at Source**, as proof. At filing time that certificate is what turns the deduction back into a tax credit. Without it, you were paid 98 per cent of the invoice and are taxed on 100 per cent of it. The loss is silent, it is exactly the amount withheld, and nobody tells you about it.

Tell the tool three things — the customers that withhold from you, the invoices they withheld on, and each Form 2307 as it arrives — and it does four things:

- **Works out what you are owed.** Income payment net of VAT × rate, rounded half up to the centavo, in whole centavos throughout. Where the remittance advice gave you the exact figure deducted, type that in and it uses that instead.
- **Puts every peso in a quarter.** For invoices dated from 27 April 2024 that is the invoice quarter (or the quarter of an advance paid before the invoice), because since the Ease of Paying Taxes Act the customer must withhold when it books your bill or you issue the invoice, whichever comes first — not when it pays. For earlier invoices it depends on whether the customer withheld when it *booked* the invoice or when it *paid* it; you set that per customer. An unpaid invoice dated before 27 April 2024 to a pay-basis customer is held out of the reconciliation and counted separately. A pay-basis customer with invoices from 27 April 2024 gets a notice saying the law, not the setting, now dates them.
- **Reconciles, per customer and per quarter.** Expected against certified, with a rounding tolerance you set, classified as *matched*, *missing*, *short*, *over* or *a certificate with no sale logged* — each with a plain sentence saying what it means.
- **Escalates against the real deadline.** Six tiers: quarter still open, due from the customer, overdue from the customer, return is close, return has passed, taxable year closed. Sorted worst first, measured against your own filing calendar, with one figure at the top of the page — the tax credit you are about to lose.

### The one piece of reasoning worth having

A shortfall in one quarter sitting beside an equal excess in the next, for the same customer, is **not lost money**. It is one certificate dated differently from the sale, because that customer withholds on payment and you logged it as an invoice, or the other way round. The tool looks for that pairing and says so on both rows, so you do not spend a morning chasing a certificate you already hold.

### A chase letter per customer

Every uncertified quarter for one customer, with the invoices, the amounts and the date of the next return the credit has to reach, written out ready to paste into an email. It states only what is in your register, and it cites section 2.58(B) of RR 2-98 for the customer's duty to furnish. Read it before you send it.

## Who it's for

Philippine MSMEs, freelancers and professionals who bill corporate customers: consultants, agencies, IT and creative shops, suppliers to large retailers and manufacturers, landlords, contractors, and any sole proprietor whose clients are big enough to be withholding agents. If your invoices are paid net of 2 per cent and a sheaf of certificates turns up in a drawer each quarter, this is the tool.

It suits both kinds of filer: an **individual** (sole proprietor, freelancer, professional) filing BIR Form 1701Q on a calendar year, and a **corporation or partnership** filing BIR Form 1702Q, on a calendar or a fiscal year.

## The named rules it implements

Every figure below is a **default you can change in the interface**, and every date the tool shows follows your figure once you have set one — because the BIR amends these.

| Rule the tool implements | Instrument |
| --- | --- |
| A claim for creditable withholding tax credit is allowed only if the income payment is declared as part of gross income and the fact of withholding is established by a copy of the withholding tax statement (Form 2307) issued by the payor | Revenue Regulations No. 2-98, s. 2.58.3 |
| The payor furnishes the payee with Form 2307 within **twenty days** following the close of the quarter, or on request simultaneously with the income payment | Revenue Regulations No. 2-98, s. 2.58(B), as amended |
| **Invoices dated from 27 April 2024:** the obligation to withhold arises when the income becomes *payable* — when the payor accrues or records it in its books, or when the seller issues the sales invoice, **whichever comes first** — not when the payor pays. The tool expects the certificate in the invoice quarter (an advance paid first: the payment quarter), whatever the customer's setting. The date is `PayableRuleFrom` in `internal/cwt/book.go`. | National Internal Revenue Code s. 58(C) as amended by the Ease of Paying Taxes Act (RA 11976) s. 9 — [lawphil.net](https://lawphil.net/statutes/repacts/ra2024/ra_11976_2024.html); Revenue Regulations No. 2-98 s. 2.57.4 as amended by RR 4-2024, quoted in [KPMG Philippines, April 2024](https://kpmg.com/ph/en/insights/2024/04/special-intax-april-2024-issue-1-volume-3.html); effective date from [Grant Thornton Philippines, 12 April 2024](https://www.grantthornton.com.ph/insights/articles-and-updates1/tax-notes/eopt-is-here-revised-rules-on-tax-filing-and-payment-and-matters-affecting-the-declaration-of-taxable-income/) — read 22 Dec 2026 |
| **Invoices dated before 27 April 2024:** the obligation arose when the income payment was paid, became payable, or was accrued or recorded as an expense in the payor's books, **whichever came first** — hence invoice basis vs payment basis, set per customer | Revenue Regulations No. 2-98, s. 2.57.4, before RR 4-2024 |
| Withholding of tax at source; returns and payment of tax withheld | National Internal Revenue Code, ss. 57–58 |
| Individuals: quarterly declarations on **15 May, 15 August and 15 November** (BIR Form 1701Q); no fourth-quarter declaration | National Internal Revenue Code, s. 74, as amended |
| Individuals: annual return on or before **15 April** of the following year (BIR Form 1701 / 1701A) | National Internal Revenue Code, s. 51(C)(1) |
| Corporations and partnerships: quarterly return within **sixty days** following the close of each of the first three quarters (BIR Form 1702Q) | National Internal Revenue Code, s. 77(B) |
| Corporations and partnerships: final adjustment return on the **fifteenth day of the fourth month** following the close of the taxable year (BIR Form 1702) | National Internal Revenue Code, s. 77(B) |
| Indicative expanded withholding tax rates offered as presets — 1%, 2%, 5%, 10%, 15% — **labelled indicative, check current rules** | Revenue Regulations No. 2-98, s. 2.57.2, as amended by Revenue Regulations No. 11-2018 |

Two figures are **this tool's own convention and are labelled as such** in the interface: the fourteen-day alert window before a return, and the ₱1.00 rounding tolerance that stops a few centavos' difference from reading as a missing certificate.

**The tool never moves a deadline forward.** When one of these dates lands on a weekend or a public holiday the BIR accepts the next working day, and the Bureau extends deadlines by issuance from time to time. The tool shows the date the rule gives, so what you see is never *later* than the real deadline.

## Install and run

One binary, nothing outside the Go standard library. Go 1.25 or later.

```sh
# build it once, then run the binary anywhere
go build -o bir-2307-withholding-tracker .
./bir-2307-withholding-tracker

# or run it straight from the source directory
go run .

# choose a different port or data file
./bir-2307-withholding-tracker -addr 127.0.0.1:8215 -data ~/withholding.json

# the checks
gofmt -l .
go vet ./...
go test ./...
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address, so it is not reachable from your network unless you deliberately change `-addr`.

On an empty register, **Deadlines & data** offers to load invented sample data — three customers and a handful of invoices arranged so the reconciliation has a fully certified quarter, a silent customer, a partly certified one, and a customer set to withhold on payment whose invoices the law now dates by the invoice (so it shows the notice). Every name is marked *Sample*; no company is real, and the sample only loads into an empty register so it can never mix with your own records.

### Getting your invoices in

Export them from your billing or accounting system and import the CSV. Columns in any order:

```
customer_tin, customer, invoice, invoice_date, paid_on, base, rate_percent, withheld, note
```

Only `invoice`, `invoice_date`, `base` and one of `customer_tin` or `customer` are needed. Dates as `YYYY-MM-DD` or `MM/DD/YYYY` as Form 2307 prints them. A customer is matched by TIN first, then by name, and created when neither is known. An invoice already logged for the same customer is **updated rather than duplicated**, so importing the same file twice doubles nothing. A row that cannot be read is reported with its line number and skipped; the rest still go in.

### What it stores

One JSON file, at the path given by `-data`, printed when the tool starts and shown in the interface. It holds your customers, your sales, your certificates and your settings, written with owner-only permissions and written atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. Back it up by copying that one file, and do back it up: these are books of account.

Nothing leaves your machine. The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font, and no connection to any BIR system.

## Scope and accuracy — what it does **not** do

- **It does not read your certificates.** No upload, no scanning, no OCR, no document vault. Each entry carries a note in your own words of where the signed paper or the scan is kept. A tool that holds a business's certificates is a tool that can lose them. If reading the forms is what you want, a [separate Open MSME tool](https://sreenivas-sadhu-prabhakara.github.io/bir-2307-scanner-withholding-matcher/) does that; this one is the register and the deadline.
- **It does not file anything** and is connected to no BIR system. It is not eBIRForms, not eFPS, and it does not produce the BIR's alphalist file format. The certificates export is a working list for whoever prepares your return and its attachments.
- **It does not compute your income tax.** It tracks one line of the return — the creditable withholding tax credit — and the certificates behind it.
- **It does not know your VAT.** You enter the income payment net of VAT, which is the figure the withholding was worked on, because that is the figure your customer used.
- **It does not decide whether a customer should be withholding from you.** That turns on what you sell and whether the customer is a designated withholding agent. It records what happens.
- **It does not validate ATCs.** The ATC printed on your certificate is recorded as free text and is not checked against a list: that list is long, it changes, and getting it wrong would be worse than not having it.
- **It does not shift deadlines for weekends, holidays or BIR extensions**, deliberately — see above.
- **It reconciles what you typed in and nothing else.** A sale you did not log cannot show as missing, a date typed wrongly stays wrong, and a certificate entered under the wrong quarter will read as both a shortfall and an excess.

This is a planning and bookkeeping aid. It is **not tax advice**, it is not a filing service, and it submits nothing on your behalf. Confirm your filing dates, your rates and your treatment of any late certificate with your accountant or your revenue district office before you act on anything here.

## How it is built

```
main.go                 flags, the embedded interface, the loopback server
server.go               stdlib net/http JSON API; no arithmetic, no rules
store.go                one local JSON file, atomic write, owner-only
internal/cwt/           the rules, as pure logic over plain values
  money.go              centavos and basis points; no float ever touches money
  period.go             dates, quarters, calendar and fiscal taxable years
  settings.go           who the taxpayer is, and every deadline figure
  book.go               customers, sales, certificates and their validation
  reconcile.go          expected vs certified, urgency, timing differences
  chase.go              grouping by customer and the letter to send
  csv.go                sales import; reconciliation and certificate exports
  views.go              list views and the invented sample data
web/                    the interface, embedded in the binary
docs/                   the GitHub Pages explainer
```

`internal/cwt` has no clock, no files and no network: the day to reconcile as of is always passed in, which is what makes the deadline tiers testable. The web interface works nothing out for itself — it draws what the API returns — so there is no second copy of the rules to drift out of step with the tested one.

## Licence

MIT. See [LICENSE](LICENSE).
