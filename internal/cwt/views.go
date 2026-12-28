package cwt

import (
	"errors"
	"sort"
)

// SaleView is a sale with what the tool works out about it.
type SaleView struct {
	Sale
	Customer    string   `json:"customer"`
	Expected    Centavos `json:"expected"`
	PeriodKey   string   `json:"periodKey"`
	PeriodLabel string   `json:"periodLabel"`
	// Pending is true when the customer withholds on payment and the invoice,
	// dated before PayableRuleFrom, is unpaid, so no certificate is expected
	// for it yet.
	Pending bool `json:"pending"`
	// LawDated is true when the customer is set to withhold on payment but the
	// invoice is dated from PayableRuleFrom, so its quarter follows the law.
	LawDated bool `json:"lawDated"`
	// PaidAhead is true when an advance paid before the invoice dates it.
	PaidAhead bool `json:"paidAhead"`
}

// CertificateView is a certificate with the quarter it counts towards.
type CertificateView struct {
	Certificate
	Customer    string `json:"customer"`
	PeriodKey   string `json:"periodKey"`
	PeriodLabel string `json:"periodLabel"`
}

// SaleViews lists every sale, newest invoice first.
func (b *Book) SaleViews() []SaleView {
	start := b.Settings.StartMonth()
	out := make([]SaleView, 0, len(b.Sales))
	for _, s := range b.Sales {
		c, _ := b.Customer(s.CustomerID)
		v := SaleView{Sale: s, Customer: c.Name, Expected: s.Expected(), LawDated: s.LawDated(c.Basis), PaidAhead: s.PaidAhead()}
		if on := s.WithheldDate(c.Basis); on.Zero() {
			v.Pending = true
		} else {
			p := PeriodOf(on, start)
			v.PeriodKey, v.PeriodLabel = p.Key(), p.Label(start)
		}
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].InvoiceDate != out[j].InvoiceDate {
			return out[i].InvoiceDate > out[j].InvoiceDate
		}
		return out[i].ID > out[j].ID
	})
	return out
}

func sortCertificates(certs []Certificate) {
	sort.SliceStable(certs, func(i, j int) bool {
		if certs[i].To != certs[j].To {
			return certs[i].To < certs[j].To
		}
		return certs[i].ID < certs[j].ID
	})
}

// CertificateViews lists every certificate, newest period first.
func (b *Book) CertificateViews() []CertificateView {
	start := b.Settings.StartMonth()
	certs := append([]Certificate(nil), b.Certificates...)
	sortCertificates(certs)
	out := make([]CertificateView, 0, len(certs))
	for i := len(certs) - 1; i >= 0; i-- {
		c, _ := b.Customer(certs[i].CustomerID)
		p := PeriodOf(certs[i].To, start)
		out = append(out, CertificateView{Certificate: certs[i], Customer: c.Name, PeriodKey: p.Key(), PeriodLabel: p.Label(start)})
	}
	return out
}

// LoadSample fills an empty book with invented customers and invoices around
// the day given, so the reconciliation has something to show: one customer
// fully certified, one silent, one who sent a certificate for part of the
// quarter, and one customer set to withhold on payment whose invoices the law
// now dates by the invoice (see PayableRuleFrom). Every name is
// marked as a sample; none is a real company.
func (b *Book) LoadSample(today Date) error {
	if !b.Empty() {
		return errors.New("the sample only loads into an empty register, so it can never mix with your own records")
	}
	start := b.Settings.StartMonth()
	now := PeriodOf(today, start)
	last := now.Prev()
	lastStart, lastEnd := last.Start(start), last.End(start)
	olderStart, olderEnd := last.Prev().Start(start), last.Prev().End(start)

	must := func(err error) {
		if err != nil {
			panic("sample data is invalid: " + err.Error()) // caught by the tests, never by a user
		}
	}
	customer := func(name, tin string, rate Bps, basis Basis) int {
		c, err := b.PutCustomer(Customer{Name: name, TIN: tin, DefaultRate: rate, Basis: basis, Contact: "Accounts Payable"})
		must(err)
		return c.ID
	}
	sale := func(id int, invoice string, on, paid Date, pesos int64, rate Bps) {
		_, err := b.PutSale(Sale{CustomerID: id, Invoice: invoice, InvoiceDate: on, PaidOn: paid, Base: Centavos(pesos * 100), Rate: rate})
		must(err)
	}
	cert := func(id int, from, to Date, atc string, pesos int64, rate Bps) {
		base := Centavos(pesos * 100)
		_, err := b.PutCertificate(Certificate{CustomerID: id, From: from, To: to, ATC: atc, Base: base, Tax: TaxOn(base, rate),
			ReceivedOn: to.AddDays(12), WhereKept: "Sample — no paper exists"})
		must(err)
	}

	foods := customer("Sample: Malaya Food Ventures Corp.", "000-000-001-00000", 100, BasisInvoice)
	property := customer("Sample: Bantayog Property Holdings Inc.", "000-000-002-00000", 200, BasisPayment)
	trading := customer("Sample: Dalisay Trading Co.", "000-000-003-00000", 100, BasisInvoice)

	// Two quarters ago: certified in full.
	sale(foods, "S-1001", olderStart.AddDays(20), olderStart.AddDays(50), 180000, 100)
	cert(foods, olderStart, olderEnd, "WC158", 180000, 100)

	// Last quarter: the one a return is coming due for.
	sale(foods, "S-1014", lastStart.AddDays(9), lastStart.AddDays(40), 120000, 100)
	sale(foods, "S-1022", lastStart.AddDays(41), lastStart.AddDays(70), 95000, 100)
	cert(foods, lastStart, lastEnd, "WC158", 215000, 100)

	sale(property, "S-1017", lastStart.AddDays(14), lastStart.AddDays(45), 250000, 200)
	sale(property, "S-1025", lastStart.AddDays(48), lastStart.AddDays(80), 250000, 200)

	sale(trading, "S-1019", lastStart.AddDays(18), lastStart.AddDays(47), 64000, 100)
	sale(trading, "S-1027", lastStart.AddDays(60), lastStart.AddDays(85), 88500, 100)
	cert(trading, lastStart, lastEnd, "WC158", 64000, 100)

	// This quarter: one billed and not yet paid by a customer who withholds
	// on payment. Under the rule since 27 April 2024 it is still expected in
	// this quarter.
	sale(property, "S-1031", now.Start(start), "", 250000, 200)
	return nil
}
