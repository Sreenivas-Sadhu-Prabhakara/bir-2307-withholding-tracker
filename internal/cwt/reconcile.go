package cwt

import (
	"fmt"
	"sort"
)

// Match says how the certificates for one customer and quarter compare with
// the sales that should have produced them.
type Match string

const (
	Matched    Match = "matched"    // certificates cover the expected tax
	Missing    Match = "missing"    // tax was withheld and no certificate has arrived
	Short      Match = "short"      // certificates cover only part of it
	Over       Match = "over"       // certificates show more tax than the sales explain
	Unexpected Match = "unexpected" // a certificate with no sale logged against it
)

// Urgency says how pressing an uncertified amount is on the day asked about.
type Urgency string

const (
	None    Urgency = ""        // nothing outstanding
	Open    Urgency = "open"    // the quarter is still running
	Due     Urgency = "due"     // quarter closed; the customer is still inside its time to furnish
	Overdue Urgency = "overdue" // the customer is past its time to furnish
	Urgent  Urgency = "urgent"  // the return the credit belongs in is close
	Late    Urgency = "late"    // that return has fallen due; a later one in the same year can still take it
	Lapsed  Urgency = "lapsed"  // the annual return for the year has fallen due
)

var urgencyRank = map[Urgency]int{None: 0, Open: 1, Due: 2, Overdue: 3, Late: 4, Urgent: 5, Lapsed: 6}

// InvoiceRef is one sale inside a reconciliation row.
type InvoiceRef struct {
	Invoice string   `json:"invoice"`
	Date    Date     `json:"date"`
	Base    Centavos `json:"base"`
	Tax     Centavos `json:"tax"`
}

// Row is the reconciliation of one customer in one quarter.
type Row struct {
	CustomerID  int    `json:"customerId"`
	Customer    string `json:"customer"`
	TIN         string `json:"tin"`
	Period      Period `json:"period"`
	PeriodKey   string `json:"periodKey"`
	PeriodLabel string `json:"periodLabel"`

	Sales        int          `json:"sales"`
	Invoices     []InvoiceRef `json:"invoices"`
	ExpectedBase Centavos     `json:"expectedBase"`
	ExpectedTax  Centavos     `json:"expectedTax"`

	Certificates int      `json:"certificates"`
	ReceivedBase Centavos `json:"receivedBase"`
	ReceivedTax  Centavos `json:"receivedTax"`

	// Variance is received minus expected tax. Shortfall and Excess are the
	// two sides of it once the rounding tolerance is allowed for.
	Variance  Centavos `json:"variance"`
	Shortfall Centavos `json:"shortfall"`
	Excess    Centavos `json:"excess"`

	Match   Match   `json:"match"`
	Urgency Urgency `json:"urgency"`

	FurnishDue   Date   `json:"furnishDue"`
	FilingDue    Date   `json:"filingDue"`
	AnnualDue    Date   `json:"annualDue"`
	DaysToFiling int    `json:"daysToFiling"`
	Return       string `json:"return"`

	// TimingWith names the neighbouring quarter that carries the opposite
	// difference for the same customer, when there is one.
	TimingWith string `json:"timingWith"`
	Advice     string `json:"advice"`
}

// PeriodSummary totals one quarter across customers.
type PeriodSummary struct {
	Period       Period  `json:"period"`
	PeriodKey    string  `json:"periodKey"`
	PeriodLabel  string  `json:"periodLabel"`
	End          Date    `json:"end"`
	FurnishDue   Date    `json:"furnishDue"`
	FilingDue    Date    `json:"filingDue"`
	DaysToFiling int     `json:"daysToFiling"`
	Return       string  `json:"return"`
	Urgency      Urgency `json:"urgency"`

	ExpectedTax Centavos `json:"expectedTax"`
	ReceivedTax Centavos `json:"receivedTax"`
	Shortfall   Centavos `json:"shortfall"`
	Excess      Centavos `json:"excess"`
	Outstanding int      `json:"outstanding"` // customers with a shortfall

	// YearToDate is the tax on certificates in hand from the start of the
	// taxable year through this quarter: quarterly returns are cumulative,
	// so this is the credit the certificates support in this quarter's return.
	YearToDate Centavos `json:"yearToDate"`
}

// Alert is one thing the owner should act on, worst first.
type Alert struct {
	Level     Urgency  `json:"level"`
	PeriodKey string   `json:"periodKey"`
	Amount    Centavos `json:"amount"`
	Message   string   `json:"message"`
}

// Totals sums the rows in view.
type Totals struct {
	ExpectedTax Centavos `json:"expectedTax"`
	ReceivedTax Centavos `json:"receivedTax"`
	Shortfall   Centavos `json:"shortfall"`
	Excess      Centavos `json:"excess"`
	// Chase is the part of the shortfall in quarters that have closed: the
	// money a certificate should already exist for.
	Chase Centavos `json:"chase"`
}

// Pending counts sales to pay-basis customers, invoiced before
// PayableRuleFrom, that have not been paid, so no withholding is expected yet.
type Pending struct {
	Sales int      `json:"sales"`
	Tax   Centavos `json:"tax"`
}

// LawDatedSales counts invoices from PayableRuleFrom to customers set to
// withhold on payment: they are expected in the invoice quarter whatever the
// setting, and the user is told so rather than having the setting overruled
// without a word.
type LawDatedSales struct {
	From      Date     `json:"from"`
	Sales     int      `json:"sales"`
	Tax       Centavos `json:"tax"`
	Customers []string `json:"customers"`
}

// Reconciliation is the answer to "what is missing?" on a given day.
type Reconciliation struct {
	AsOf    Date            `json:"asOf"`
	Year    int             `json:"year"`
	Years   []int           `json:"years"`
	Periods []PeriodSummary `json:"periods"`
	Rows    []Row           `json:"rows"`
	Alerts  []Alert         `json:"alerts"`
	Totals  Totals          `json:"totals"`
	Pending Pending         `json:"pending"`
	// LawDated is not limited to the year in view, like Pending.
	LawDated LawDatedSales `json:"lawDated"`
}

type rowKey struct {
	customer int
	period   Period
}

// Reconcile compares every sale that should have produced withholding with
// the certificates received, per customer and quarter, as of a day. A year of
// 0 means every taxable year; otherwise only that year is returned.
func (b *Book) Reconcile(asOf Date, year int) Reconciliation {
	s := b.Settings
	start := s.StartMonth()
	out := Reconciliation{AsOf: asOf, Year: year, Years: []int{}, Periods: []PeriodSummary{}, Rows: []Row{}, Alerts: []Alert{},
		LawDated: LawDatedSales{From: PayableRuleFrom, Customers: []string{}}}
	named := map[int]bool{}

	rows := map[rowKey]*Row{}
	row := func(c Customer, p Period) *Row {
		k := rowKey{c.ID, p}
		if r, ok := rows[k]; ok {
			return r
		}
		r := &Row{
			CustomerID: c.ID, Customer: c.Name, TIN: c.TIN,
			Period: p, PeriodKey: p.Key(), PeriodLabel: p.Label(start), Invoices: []InvoiceRef{},
			FurnishDue: s.FurnishDue(p), FilingDue: s.FilingDue(p), AnnualDue: s.AnnualDue(p.Year), Return: s.ReturnName(p),
		}
		r.DaysToFiling = asOf.DaysUntil(r.FilingDue)
		rows[k] = r
		return r
	}

	for _, sale := range b.Sales {
		c, ok := b.Customer(sale.CustomerID)
		tax := sale.Expected()
		if !ok || tax == 0 {
			continue // nothing was withheld, so no certificate is owed
		}
		if sale.LawDated(c.Basis) {
			out.LawDated.Sales++
			out.LawDated.Tax += tax
			if !named[c.ID] {
				named[c.ID] = true
				out.LawDated.Customers = append(out.LawDated.Customers, c.Name)
			}
		}
		on := sale.WithheldDate(c.Basis)
		if on.Zero() {
			out.Pending.Sales++
			out.Pending.Tax += tax
			continue
		}
		r := row(c, PeriodOf(on, start))
		r.Sales++
		r.ExpectedBase += sale.Base
		r.ExpectedTax += tax
		r.Invoices = append(r.Invoices, InvoiceRef{Invoice: sale.Invoice, Date: on, Base: sale.Base, Tax: tax})
	}
	for _, cert := range b.Certificates {
		c, ok := b.Customer(cert.CustomerID)
		if !ok {
			continue
		}
		r := row(c, PeriodOf(cert.To, start))
		r.Certificates++
		r.ReceivedBase += cert.Base
		r.ReceivedTax += cert.Tax
	}

	for _, r := range rows {
		r.Variance = r.ReceivedTax - r.ExpectedTax
		if r.Variance < -s.Tolerance {
			r.Shortfall = -r.Variance
		}
		if r.Variance > s.Tolerance {
			r.Excess = r.Variance
		}
		switch {
		case r.Certificates == 0:
			r.Match = Missing
		case r.Sales == 0:
			r.Match = Unexpected
		case r.Shortfall > 0:
			r.Match = Short
		case r.Excess > 0:
			r.Match = Over
		default:
			r.Match = Matched
		}
		r.Urgency = urgency(*r, asOf, start, s.AlertDays)
		sort.Slice(r.Invoices, func(i, j int) bool { return r.Invoices[i].Date < r.Invoices[j].Date })
	}

	// A shortfall in one quarter beside the same excess in the next is one
	// certificate dated differently from the sale, not lost money.
	for k, r := range rows {
		if r.Shortfall == 0 {
			continue
		}
		for _, near := range []Period{k.period.Prev(), k.period.Next()} {
			other, ok := rows[rowKey{k.customer, near}]
			if ok && other.Excess > 0 && abs(other.Excess-r.Shortfall) <= s.Tolerance {
				r.TimingWith, other.TimingWith = other.PeriodKey, r.PeriodKey
			}
		}
	}

	// The credit the certificates support builds up through the taxable year,
	// whichever year is in view.
	received := map[Period]Centavos{}
	years := map[int]bool{}
	for _, r := range rows {
		received[r.Period] += r.ReceivedTax
		years[r.Period.Year] = true
	}
	for y := range years {
		out.Years = append(out.Years, y)
	}
	sort.Ints(out.Years)

	summaries := map[Period]*PeriodSummary{}
	for _, r := range rows {
		if year != 0 && r.Period.Year != year {
			continue
		}
		r.Advice = advice(*r)
		out.Rows = append(out.Rows, *r)

		p := r.Period
		sum, ok := summaries[p]
		if !ok {
			sum = &PeriodSummary{
				Period: p, PeriodKey: r.PeriodKey, PeriodLabel: r.PeriodLabel, End: p.End(start),
				FurnishDue: r.FurnishDue, FilingDue: r.FilingDue, DaysToFiling: r.DaysToFiling, Return: r.Return,
			}
			for q := 1; q <= p.Quarter; q++ {
				sum.YearToDate += received[Period{Year: p.Year, Quarter: q}]
			}
			summaries[p] = sum
		}
		sum.ExpectedTax += r.ExpectedTax
		sum.ReceivedTax += r.ReceivedTax
		sum.Shortfall += r.Shortfall
		sum.Excess += r.Excess
		if r.Shortfall > 0 {
			sum.Outstanding++
		}
		if urgencyRank[r.Urgency] > urgencyRank[sum.Urgency] {
			sum.Urgency = r.Urgency
		}

		out.Totals.ExpectedTax += r.ExpectedTax
		out.Totals.ReceivedTax += r.ReceivedTax
		out.Totals.Shortfall += r.Shortfall
		out.Totals.Excess += r.Excess
		if r.Urgency != Open {
			out.Totals.Chase += r.Shortfall
		}
	}

	sort.Slice(out.Rows, func(i, j int) bool {
		a, c := out.Rows[i], out.Rows[j]
		switch {
		case urgencyRank[a.Urgency] != urgencyRank[c.Urgency]:
			return urgencyRank[a.Urgency] > urgencyRank[c.Urgency]
		case a.Shortfall != c.Shortfall:
			return a.Shortfall > c.Shortfall
		case a.Period != c.Period:
			return a.Period.Less(c.Period)
		}
		return a.Customer < c.Customer
	})
	for _, sum := range summaries {
		out.Periods = append(out.Periods, *sum)
		if alert, ok := alertFor(*sum); ok {
			out.Alerts = append(out.Alerts, alert)
		}
	}
	sort.Slice(out.Periods, func(i, j int) bool { return out.Periods[i].Period.Less(out.Periods[j].Period) })
	sort.Slice(out.Alerts, func(i, j int) bool {
		a, c := out.Alerts[i], out.Alerts[j]
		if urgencyRank[a.Level] != urgencyRank[c.Level] {
			return urgencyRank[a.Level] > urgencyRank[c.Level]
		}
		return a.PeriodKey < c.PeriodKey
	})
	return out
}

func abs(c Centavos) Centavos {
	if c < 0 {
		return -c
	}
	return c
}

// urgency places an uncertified amount on the calendar. The checks run from
// the outside in: a quarter still running, then deadlines already past, then
// the alert window before the return, then the customer's own time to furnish.
func urgency(r Row, asOf Date, startMonth, alertDays int) Urgency {
	switch {
	case r.Shortfall == 0:
		return None
	case asOf <= r.Period.End(startMonth):
		return Open
	case asOf > r.AnnualDue:
		return Lapsed
	case asOf > r.FilingDue:
		return Late
	case r.DaysToFiling <= alertDays:
		return Urgent
	case asOf > r.FurnishDue:
		return Overdue
	}
	return Due
}

// advice is the sentence shown against a row: what the status means and what
// to do about it.
func advice(r Row) string {
	var out string
	switch r.Match {
	case Matched:
		return "Certificate in hand for the full amount."
	case Over, Unexpected:
		out = fmt.Sprintf("The certificate shows ₱%s more tax withheld than the sales logged here explain. Either a sale is missing from this log or the certificate is entered twice or under the wrong quarter. The customer reports these payments to the BIR against your TIN, so make sure the income is in your books.", r.Excess)
		if r.Excess == 0 {
			out = "A certificate is logged with no matching sale, within the rounding tolerance."
		}
	case Missing:
		out = fmt.Sprintf("₱%s was withheld and no certificate has been logged. ", r.Shortfall)
	case Short:
		out = fmt.Sprintf("The certificates cover ₱%s of ₱%s withheld; ₱%s is still uncertified. ", r.ReceivedTax, r.ExpectedTax, r.Shortfall)
	}
	switch r.Urgency {
	case Open:
		out += fmt.Sprintf("The quarter is still running; the customer has until %s to furnish it.", r.FurnishDue)
	case Due:
		out += fmt.Sprintf("The quarter has closed and the customer has until %s to furnish it.", r.FurnishDue)
	case Overdue:
		out += fmt.Sprintf("It was due from the customer by %s. Chase it now: the %s is due %s, in %d days.", r.FurnishDue, r.Return, r.FilingDue, r.DaysToFiling)
	case Urgent:
		out += fmt.Sprintf("The %s is due %s, in %d days. Without the certificate this credit cannot go into it.", r.Return, r.FilingDue, r.DaysToFiling)
	case Late:
		out += fmt.Sprintf("The %s fell due on %s. Quarterly returns are cumulative, so a certificate that arrives now can normally still be claimed in a later return for the same taxable year (annual return due %s). Confirm with your accountant.", r.Return, r.FilingDue, r.AnnualDue)
	case Lapsed:
		out += fmt.Sprintf("The annual return for this taxable year fell due on %s. Claiming this credit now would normally mean amending a filed return; ask your accountant.", r.AnnualDue)
	}
	if r.TimingWith != "" {
		out += fmt.Sprintf(" The opposite difference sits in %s for this customer, so this is probably timing: the customer dated its withholding in a different quarter from the one expected here. Check whether it withholds on the invoice or on payment; for invoices dated from %s the law puts the certificate in the quarter the customer booked your bill or you issued the invoice, whichever came first, not the quarter it paid.", r.TimingWith, PayableRuleFrom)
	}
	return out
}

// alertFor turns a quarter with uncertified tax into a line for the top of the
// page. A quarter still running raises nothing: no certificate is due yet.
func alertFor(sum PeriodSummary) (Alert, bool) {
	if sum.Shortfall == 0 || sum.Urgency == Open || sum.Urgency == None {
		return Alert{}, false
	}
	who := "1 customer"
	if sum.Outstanding != 1 {
		who = fmt.Sprintf("%d customers", sum.Outstanding)
	}
	msg := fmt.Sprintf("%s: ₱%s of tax withheld by %s has no certificate. ", sum.PeriodLabel, sum.Shortfall, who)
	switch sum.Urgency {
	case Due:
		msg += fmt.Sprintf("Customers have until %s to furnish; the %s is due %s.", sum.FurnishDue, sum.Return, sum.FilingDue)
	case Overdue:
		msg += fmt.Sprintf("The certificates were due by %s. The %s is due %s, in %d days.", sum.FurnishDue, sum.Return, sum.FilingDue, sum.DaysToFiling)
	case Urgent:
		msg += fmt.Sprintf("The %s is due %s, in %d days.", sum.Return, sum.FilingDue, sum.DaysToFiling)
	case Late:
		msg += fmt.Sprintf("The %s fell due on %s; claim it in a later return for the same year once the certificate arrives.", sum.Return, sum.FilingDue)
	case Lapsed:
		msg += "The annual return for that taxable year has fallen due; ask your accountant about amending."
	}
	return Alert{Level: sum.Urgency, PeriodKey: sum.PeriodKey, Amount: sum.Shortfall, Message: msg}, true
}
