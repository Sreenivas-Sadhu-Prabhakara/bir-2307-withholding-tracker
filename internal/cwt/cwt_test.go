package cwt

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

func TestParsePesos(t *testing.T) {
	good := map[string]Centavos{
		"1,234.56": 123456, "₱1,234.5": 123450, "PHP 1234": 123400, "php0.05": 5,
		"0": 0, ".5": 50, "12.": 1200, " 100000 ": 10000000, "999999999999.99": 99999999999999,
	}
	for in, want := range good {
		got, err := ParsePesos(in)
		if err != nil || got != want {
			t.Errorf("ParsePesos(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", " ", ".", "-5", "1.234", "12a", "1e3", "1 000", "1234567890123", "+5"} {
		if got, err := ParsePesos(in); err == nil {
			t.Errorf("ParsePesos(%q) = %d, want an error", in, got)
		}
	}
}

func TestCentavosString(t *testing.T) {
	cases := map[Centavos]string{0: "0.00", 5: "0.05", 123456: "1,234.56", 100000000: "1,000,000.00", -250050: "-2,500.50", 99900: "999.00"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("Centavos(%d).String() = %q, want %q", in, got, want)
		}
	}
	if got := Centavos(123456).Plain(); got != "1234.56" {
		t.Errorf("Plain() = %q", got)
	}
}

func TestParseRateAndString(t *testing.T) {
	good := map[string]Bps{"2": 200, "2%": 200, " 1.5 % ": 150, "0": 0, "15": 1500, "0.25": 25, "100": 10000, ".5": 50}
	for in, want := range good {
		got, err := ParseRate(in)
		if err != nil || got != want {
			t.Errorf("ParseRate(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "%", "101", "-2", "+2", "1.234", "two", "1000", "."} {
		if got, err := ParseRate(in); err == nil {
			t.Errorf("ParseRate(%q) = %d, want an error", in, got)
		}
	}
	for in, want := range map[Bps]string{200: "2%", 150: "1.5%", 25: "0.25%", 0: "0%", 1000: "10%"} {
		if got := in.String(); got != want {
			t.Errorf("Bps(%d).String() = %q, want %q", in, got, want)
		}
	}
}

func TestTaxOnRoundsHalfUpToTheCentavo(t *testing.T) {
	cases := []struct {
		base Centavos
		rate Bps
		want Centavos
	}{
		{10000000, 200, 200000}, // ₱100,000 at 2% = ₱2,000
		{12345, 100, 123},       // ₱123.45 at 1% = ₱1.2345 → ₱1.23
		{12350, 100, 124},       // ₱1.235 → ₱1.24, half goes up
		{33333, 1500, 5000},     // ₱333.33 at 15% = ₱49.9995 → ₱50.00
		{1, 100, 0},
		{99999999999999, 10000, 99999999999999}, // the largest amount at 100% does not overflow
	}
	for _, c := range cases {
		if got := TaxOn(c.base, c.rate); got != c.want {
			t.Errorf("TaxOn(%d, %d) = %d, want %d", c.base, c.rate, got, c.want)
		}
	}
}

func TestParseDate(t *testing.T) {
	for in, want := range map[string]Date{"2026-03-31": "2026-03-31", "03/31/2026": "2026-03-31", "1/5/2026": "2026-01-05", "": "", "  ": ""} {
		got, err := ParseDate(in)
		if err != nil || got != want {
			t.Errorf("ParseDate(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"2026-02-30", "31/03/2026", "yesterday", "2026-3-1", "1889-01-01"} {
		if got, err := ParseDate(in); err == nil {
			t.Errorf("ParseDate(%q) = %q, want an error", in, got)
		}
	}
	if got := Date("2026-03-31").AddDays(20); got != "2026-04-20" {
		t.Errorf("AddDays = %q", got)
	}
	if got := Date("2026-05-05").DaysUntil("2026-05-15"); got != 10 {
		t.Errorf("DaysUntil = %d", got)
	}
	if got := Date("2026-05-15").Long(); got != "15 May 2026" {
		t.Errorf("Long = %q", got)
	}
}

func TestPeriodsOnACalendarYear(t *testing.T) {
	cases := map[Date]Period{
		"2026-01-01": {2026, 1}, "2026-03-31": {2026, 1}, "2026-04-01": {2026, 2},
		"2026-09-30": {2026, 3}, "2026-12-31": {2026, 4},
	}
	for d, want := range cases {
		if got := PeriodOf(d, 1); got != want {
			t.Errorf("PeriodOf(%s) = %v, want %v", d, got, want)
		}
	}
	p := Period{2026, 4}
	if p.Start(1) != "2026-10-01" || p.End(1) != "2026-12-31" {
		t.Errorf("Q4 runs %s to %s", p.Start(1), p.End(1))
	}
	if p.Next() != (Period{2027, 1}) || (Period{2026, 1}).Prev() != (Period{2025, 4}) {
		t.Error("Next/Prev do not cross the year")
	}
	if got := (Period{2026, 1}).Label(1); got != "Q1 2026 (Jan–Mar)" {
		t.Errorf("Label = %q", got)
	}
	if got := (Period{2026, 1}).Key(); got != "2026-Q1" {
		t.Errorf("Key = %q", got)
	}
}

func TestPeriodsOnAFiscalYearAreNamedByTheYearTheyEndIn(t *testing.T) {
	// A taxable year from April 2026 to March 2027 is fiscal year 2027.
	cases := map[Date]Period{
		"2026-04-01": {2027, 1}, "2026-06-30": {2027, 1}, "2026-07-01": {2027, 2},
		"2026-12-31": {2027, 3}, "2027-01-15": {2027, 4}, "2027-03-31": {2027, 4}, "2027-04-01": {2028, 1},
	}
	for d, want := range cases {
		if got := PeriodOf(d, 4); got != want {
			t.Errorf("PeriodOf(%s, April) = %v, want %v", d, got, want)
		}
	}
	q4 := Period{2027, 4}
	if q4.Start(4) != "2027-01-01" || q4.End(4) != "2027-03-31" {
		t.Errorf("fiscal Q4 runs %s to %s", q4.Start(4), q4.End(4))
	}
	if got := (Period{2027, 1}).Label(4); got != "Q1 FY2027 (Apr 2026–Jun 2026)" {
		t.Errorf("Label = %q", got)
	}
	// Every day of a year maps to a quarter whose own bounds contain it.
	for d := Date("2026-01-01"); d < "2028-01-01"; d = d.AddDays(1) {
		for _, start := range []int{1, 4, 7, 10, 11} {
			p := PeriodOf(d, start)
			if d < p.Start(start) || d > p.End(start) {
				t.Fatalf("%s is put in %v (start month %d), which runs %s to %s", d, p, start, p.Start(start), p.End(start))
			}
		}
	}
}

func TestIndividualDeadlines(t *testing.T) {
	s := DefaultSettings()
	want := map[int][2]Date{ // quarter → furnish due, filing due
		1: {"2026-04-20", "2026-05-15"},
		2: {"2026-07-20", "2026-08-15"},
		3: {"2026-10-20", "2026-11-15"},
		4: {"2027-01-20", "2027-04-15"}, // no Q4 return: it goes into the annual return
	}
	for q, w := range want {
		p := Period{2026, q}
		if got := s.FurnishDue(p); got != w[0] {
			t.Errorf("Q%d furnish due %s, want %s", q, got, w[0])
		}
		if got := s.FilingDue(p); got != w[1] {
			t.Errorf("Q%d filing due %s, want %s", q, got, w[1])
		}
	}
	if !strings.Contains(s.ReturnName(Period{2026, 1}), "1701Q") || !strings.Contains(s.ReturnName(Period{2026, 4}), "annual") {
		t.Error("the individual returns are misnamed")
	}
	// An individual is on the calendar year whatever the fiscal month says.
	s.FiscalStartMonth = 7
	if s.StartMonth() != 1 {
		t.Error("an individual was put on a fiscal year")
	}
}

func TestCorporateDeadlines(t *testing.T) {
	s := DefaultSettings()
	s.Taxpayer = Corporation
	if got := s.FilingDue(Period{2026, 1}); got != "2026-05-30" { // 31 March + 60 days
		t.Errorf("calendar Q1 filing due %s", got)
	}
	if got := s.FilingDue(Period{2026, 4}); got != "2027-04-15" {
		t.Errorf("calendar annual due %s", got)
	}
	s.FiscalStartMonth = 4                                        // April 2026 to March 2027
	if got := s.FilingDue(Period{2027, 1}); got != "2026-08-29" { // 30 June + 60 days
		t.Errorf("fiscal Q1 filing due %s", got)
	}
	if got := s.AnnualDue(2027); got != "2027-07-15" { // 15th day of the 4th month after March
		t.Errorf("fiscal annual due %s", got)
	}
	if !strings.Contains(s.ReturnName(Period{2027, 2}), "1702Q") {
		t.Error("the corporate quarterly return is misnamed")
	}
}

func TestSettingsValidation(t *testing.T) {
	if err := DefaultSettings().Validate(); err != nil {
		t.Fatalf("the defaults are refused: %v", err)
	}
	bad := []func(*Settings){
		func(s *Settings) { s.Taxpayer = "trust" },
		func(s *Settings) { s.FiscalStartMonth = 13 },
		func(s *Settings) { s.FurnishDays = -1 },
		func(s *Settings) { s.IndividualQ1 = MonthDay{2, 30} },
		func(s *Settings) { s.IndividualAnnual = MonthDay{2, 29} },
		func(s *Settings) { s.CorporateQuarterDays = 0 },
		func(s *Settings) { s.CorporateAnnualDay = 31 },
		func(s *Settings) { s.Tolerance = -1 },
		func(s *Settings) { s.TIN = "12-34" },
	}
	for i, change := range bad {
		s := DefaultSettings()
		change(&s)
		if s.Validate() == nil {
			t.Errorf("bad settings %d were accepted", i)
		}
	}
}

func TestNormaliseTIN(t *testing.T) {
	good := map[string]string{
		"": "", "123456789": "123-456-789", "123-456-789-000": "123-456-789-000",
		"123 456 789 00000": "123-456-789-00000", "1234567890001": "123-456-789-0001",
	}
	for in, want := range good {
		got, err := NormaliseTIN(in)
		if err != nil || got != want {
			t.Errorf("NormaliseTIN(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"12345678", "1234567890", "123-456-78X", "123456789000000"} {
		if got, err := NormaliseTIN(in); err == nil {
			t.Errorf("NormaliseTIN(%q) = %q, want an error", in, got)
		}
	}
}

// book returns a calendar-year individual with one customer per basis.
func book(t *testing.T) (b *Book, onInvoice, onPayment int) {
	t.Helper()
	b = New()
	a, err := b.PutCustomer(Customer{Name: "Alpha Corp", TIN: "111222333000", DefaultRate: 200})
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.PutCustomer(Customer{Name: "Payday Inc", DefaultRate: 100, Basis: BasisPayment})
	if err != nil {
		t.Fatal(err)
	}
	return b, a.ID, p.ID
}

func sale(t *testing.T, b *Book, s Sale) Sale {
	t.Helper()
	saved, err := b.PutSale(s)
	if err != nil {
		t.Fatalf("PutSale(%+v): %v", s, err)
	}
	return saved
}

func cert(t *testing.T, b *Book, c Certificate) Certificate {
	t.Helper()
	if c.ReceivedOn == "" {
		c.ReceivedOn = c.To.AddDays(10)
	}
	saved, err := b.PutCertificate(c)
	if err != nil {
		t.Fatalf("PutCertificate(%+v): %v", c, err)
	}
	return saved
}

func only(t *testing.T, rec Reconciliation) Row {
	t.Helper()
	if len(rec.Rows) != 1 {
		t.Fatalf("want one row, got %d: %+v", len(rec.Rows), rec.Rows)
	}
	return rec.Rows[0]
}

func TestBookValidation(t *testing.T) {
	b, a, _ := book(t)
	if _, err := b.PutCustomer(Customer{Name: "alpha corp"}); err == nil {
		t.Error("a duplicate customer name was accepted")
	}
	if _, err := b.PutCustomer(Customer{Name: "Other", TIN: "111-222-333-000"}); err == nil {
		t.Error("a duplicate TIN was accepted")
	}
	if _, err := b.PutCustomer(Customer{Name: "Other", Basis: "whenever"}); err == nil {
		t.Error("an unknown basis was accepted")
	}
	if _, err := b.PutCustomer(Customer{ID: 99, Name: "Ghost"}); err == nil {
		t.Error("an edit to a customer that does not exist was accepted")
	}

	ok := Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200}
	over := Centavos(10000001)
	badSales := []func(*Sale){
		func(s *Sale) { s.CustomerID = 99 },
		func(s *Sale) { s.Invoice = " " },
		func(s *Sale) { s.InvoiceDate = "" },
		func(s *Sale) { s.InvoiceDate = "10 Feb" },
		func(s *Sale) { s.Base = 0 },
		func(s *Sale) { s.Rate = 10001 },
		func(s *Sale) { s.Withheld = &over },
		func(s *Sale) { s.PaidOn = "soon" },
	}
	for i, change := range badSales {
		s := ok
		change(&s)
		if _, err := b.PutSale(s); err == nil {
			t.Errorf("bad sale %d was accepted", i)
		}
	}
	first := sale(t, b, ok)
	if _, err := b.PutSale(Sale{CustomerID: a, Invoice: "inv-1", InvoiceDate: "2026-02-11", Base: 100}); err == nil {
		t.Error("the same invoice was logged twice for one customer")
	}
	first.Base = 20000000
	if _, err := b.PutSale(first); err != nil || len(b.Sales) != 1 || b.Sales[0].Base != 20000000 {
		t.Errorf("an edit did not replace the sale: %v", err)
	}

	okCert := Certificate{CustomerID: a, From: "01/01/2026", To: "03/31/2026", ATC: "wc160", Base: 20000000, Tax: 400000, ReceivedOn: "2026-04-12"}
	badCerts := []func(*Certificate){
		func(c *Certificate) { c.CustomerID = 99 },
		func(c *Certificate) { c.From = "" },
		func(c *Certificate) { c.From, c.To = c.To, c.From },
		func(c *Certificate) { c.To = "2026-04-30" }, // runs across two quarters
		func(c *Certificate) { c.ReceivedOn = "" },
		func(c *Certificate) { c.Tax = 0 },
		func(c *Certificate) { c.Tax = c.Base + 1 },
		func(c *Certificate) { c.ATC = "A-VERY-LONG-CODE" },
	}
	for i, change := range badCerts {
		c := okCert
		change(&c)
		if _, err := b.PutCertificate(c); err == nil {
			t.Errorf("bad certificate %d was accepted", i)
		}
	}
	saved := cert(t, b, okCert)
	if saved.From != "2026-01-01" || saved.To != "2026-03-31" || saved.ATC != "WC160" {
		t.Errorf("the certificate was not normalised: %+v", saved)
	}

	if err := b.RemoveCustomer(a); err == nil {
		t.Error("a customer with sales and certificates was deleted")
	}
	if err := b.RemoveCertificate(saved.ID); err != nil {
		t.Error(err)
	}
	if err := b.RemoveSale(first.ID); err != nil {
		t.Error(err)
	}
	if err := b.RemoveCustomer(a); err != nil {
		t.Errorf("an empty customer could not be deleted: %v", err)
	}
	if b.RemoveSale(first.ID) == nil || b.RemoveCertificate(saved.ID) == nil || b.RemoveCustomer(a) == nil {
		t.Error("removing something already gone did not report it")
	}
}

func TestIDsAreNeverReused(t *testing.T) {
	b, a, _ := book(t)
	s := sale(t, b, Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-02-10", Base: 100000})
	if err := b.RemoveSale(s.ID); err != nil {
		t.Fatal(err)
	}
	again := sale(t, b, Sale{CustomerID: a, Invoice: "INV-2", InvoiceDate: "2026-02-10", Base: 100000})
	if again.ID == s.ID {
		t.Error("a deleted sale's ID was handed out again")
	}
	loaded := &Book{Customers: b.Customers, Sales: b.Sales}
	loaded.Normalise()
	if loaded.NextID <= again.ID {
		t.Errorf("a loaded book would reuse ID %d", loaded.NextID)
	}
	if loaded.Settings.Validate() != nil || loaded.Certificates == nil {
		t.Error("Normalise left a book the rest of the package cannot use")
	}
}

func TestAMissingCertificateEscalatesTowardsTheReturn(t *testing.T) {
	b, a, _ := book(t)
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200})

	steps := []struct {
		asOf Date
		want Urgency
	}{
		{"2026-03-15", Open},    // quarter still running
		{"2026-03-31", Open},    // its last day
		{"2026-04-01", Due},     // closed; customer has until 20 April
		{"2026-04-20", Due},     // the furnish deadline itself
		{"2026-04-21", Overdue}, // past it, 24 days to the return
		{"2026-05-01", Urgent},  // 14 days to 15 May
		{"2026-05-15", Urgent},  // the filing day
		{"2026-05-16", Late},    // Q1 return gone; the year is still open
		{"2027-04-15", Late},    // the annual return's own day
		{"2027-04-16", Lapsed},
	}
	for _, step := range steps {
		r := only(t, b.Reconcile(step.asOf, 0))
		if r.Match != Missing || r.Urgency != step.want {
			t.Errorf("as of %s: %s/%s, want missing/%s", step.asOf, r.Match, r.Urgency, step.want)
		}
		if r.Shortfall != 200000 || r.ExpectedTax != 200000 || r.FurnishDue != "2026-04-20" || r.FilingDue != "2026-05-15" {
			t.Errorf("as of %s: row %+v", step.asOf, r)
		}
		if r.Advice == "" {
			t.Errorf("as of %s: no advice", step.asOf)
		}
	}

	rec := b.Reconcile("2026-05-05", 0)
	if len(rec.Alerts) != 1 || rec.Alerts[0].Level != Urgent || rec.Alerts[0].Amount != 200000 ||
		!strings.Contains(rec.Alerts[0].Message, "in 10 days") || !strings.Contains(rec.Alerts[0].Message, "2,000.00") {
		t.Errorf("alerts = %+v", rec.Alerts)
	}
	if rec.Totals.Chase != 200000 {
		t.Errorf("chase total = %d", rec.Totals.Chase)
	}
	// A quarter still running is not something to chase and raises no alert.
	open := b.Reconcile("2026-03-15", 0)
	if len(open.Alerts) != 0 || open.Totals.Chase != 0 || open.Totals.Shortfall != 200000 {
		t.Errorf("an open quarter raised %+v, totals %+v", open.Alerts, open.Totals)
	}
}

func TestMatchStatuses(t *testing.T) {
	b, a, _ := book(t)
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-01-12", Base: 10000000, Rate: 200}) // ₱2,000
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-2", InvoiceDate: "2026-03-02", Base: 5000000, Rate: 200})  // ₱1,000
	asOf := Date("2026-04-25")

	part := cert(t, b, Certificate{CustomerID: a, From: "2026-01-01", To: "2026-03-31", Base: 10000000, Tax: 200000})
	r := only(t, b.Reconcile(asOf, 0))
	if r.Match != Short || r.Shortfall != 100000 || r.Variance != -100000 || r.Urgency != Overdue || r.Sales != 2 || r.Certificates != 1 {
		t.Errorf("a part certificate: %+v", r)
	}

	// A second certificate one peso short of the rest is rounding, not a shortfall.
	rest := cert(t, b, Certificate{CustomerID: a, From: "2026-03-01", To: "2026-03-31", Base: 5000000, Tax: 99900})
	r = only(t, b.Reconcile(asOf, 0))
	if r.Match != Matched || r.Shortfall != 0 || r.Urgency != None || r.Variance != -100 {
		t.Errorf("inside the tolerance: %+v", r)
	}
	// One centavo beyond the tolerance is a shortfall again.
	rest.Tax = 99899
	cert(t, b, rest)
	if r = only(t, b.Reconcile(asOf, 0)); r.Match != Short || r.Shortfall != 101 {
		t.Errorf("just outside the tolerance: %+v", r)
	}

	rest.Tax = 150000
	cert(t, b, rest)
	if r = only(t, b.Reconcile(asOf, 0)); r.Match != Over || r.Excess != 50000 || r.Shortfall != 0 || r.Urgency != None {
		t.Errorf("more certified than sold: %+v", r)
	}
	if !strings.Contains(r.Advice, "against your TIN") {
		t.Errorf("an over-certified row does not warn about unrecorded income: %q", r.Advice)
	}

	// A certificate in a quarter with no sales at all.
	if err := b.RemoveCertificate(part.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveCertificate(rest.ID); err != nil {
		t.Fatal(err)
	}
	cert(t, b, Certificate{CustomerID: a, From: "2026-07-01", To: "2026-09-30", Base: 1000000, Tax: 20000})
	rec := b.Reconcile("2026-10-25", 0)
	if len(rec.Rows) != 2 {
		t.Fatalf("rows = %+v", rec.Rows)
	}
	for _, r := range rec.Rows {
		if r.PeriodKey == "2026-Q3" && (r.Match != Unexpected || r.Excess != 20000) {
			t.Errorf("an unexpected certificate: %+v", r)
		}
		if r.PeriodKey == "2026-Q1" && (r.Match != Missing || r.Urgency != Late) {
			t.Errorf("the uncertified quarter: %+v", r)
		}
	}
	if rec.Rows[0].PeriodKey != "2026-Q1" {
		t.Error("rows are not worst first")
	}
}

func TestTheStatedWithheldAmountOverridesTheRate(t *testing.T) {
	b, a, _ := book(t)
	withheld := Centavos(150000)
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200, Withheld: &withheld})
	if r := only(t, b.Reconcile("2026-04-25", 0)); r.ExpectedTax != 150000 {
		t.Errorf("expected tax %d, want the stated 150000", r.ExpectedTax)
	}
	// A sale nothing was withheld on owes no certificate and makes no row.
	zero := Centavos(0)
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-2", InvoiceDate: "2026-05-10", Base: 10000000, Rate: 200, Withheld: &zero})
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-3", InvoiceDate: "2026-05-11", Base: 10000000, Rate: 0})
	only(t, b.Reconcile("2026-07-25", 0))
}

// Before 27 April 2024 a customer that withheld on payment dated the
// certificate by the payment.
func TestBeforeTheEOPTRuleAPayBasisCustomerIsExpectedInTheQuarterItPays(t *testing.T) {
	b, _, p := book(t)
	// 26 April 2024 is the last invoice date under the old rule.
	unpaid := sale(t, b, Sale{CustomerID: p, Invoice: "INV-9", InvoiceDate: "2024-04-26", Base: 10000000, Rate: 100})

	rec := b.Reconcile("2024-07-25", 0)
	if len(rec.Rows) != 0 || rec.Pending.Sales != 1 || rec.Pending.Tax != 100000 || rec.LawDated.Sales != 0 {
		t.Fatalf("an unpaid invoice: rows %+v pending %+v law-dated %+v", rec.Rows, rec.Pending, rec.LawDated)
	}
	if v := b.SaleViews()[0]; !v.Pending || v.LawDated || v.PeriodKey != "" || v.Expected != 100000 {
		t.Errorf("sale view %+v", v)
	}

	unpaid.PaidOn = "2024-07-18" // billed in Q2, paid in Q3
	sale(t, b, unpaid)
	r := only(t, b.Reconcile("2024-07-25", 0))
	if r.PeriodKey != "2024-Q3" || r.Urgency != Open || r.Invoices[0].Date != "2024-07-18" {
		t.Errorf("a paid invoice: %+v", r)
	}
	if v := b.SaleViews()[0]; v.Pending || v.PeriodKey != "2024-Q3" {
		t.Errorf("sale view %+v", v)
	}
}

// From 27 April 2024 the duty arises when the income becomes payable (Tax Code
// s. 58(C) as amended by RA 11976), so an unpaid invoice is expected in its
// own quarter even from a customer set to withhold on payment — and the user is
// told that the setting no longer decides.
func TestFromTheEOPTRuleTheInvoiceQuarterGovernsEvenForAPayBasisCustomer(t *testing.T) {
	b, _, p := book(t)
	unpaid := sale(t, b, Sale{CustomerID: p, Invoice: "INV-9", InvoiceDate: "2024-04-27", Base: 10000000, Rate: 100})

	rec := b.Reconcile("2024-08-25", 0)
	r := only(t, rec)
	if rec.Pending.Sales != 0 || r.PeriodKey != "2024-Q2" || r.Match != Missing || r.Shortfall != 100000 || r.Urgency == Open {
		t.Fatalf("an unpaid invoice under the new rule: row %+v pending %+v", r, rec.Pending)
	}
	if rec.Totals.Chase != 100000 {
		t.Errorf("the uncertified tax is not chased: %+v", rec.Totals)
	}
	if rec.LawDated.Sales != 1 || rec.LawDated.Tax != 100000 || rec.LawDated.From != PayableRuleFrom ||
		len(rec.LawDated.Customers) != 1 || rec.LawDated.Customers[0] != "Payday Inc" {
		t.Errorf("the user is not told the setting was overruled: %+v", rec.LawDated)
	}
	if v := b.SaleViews()[0]; v.Pending || !v.LawDated || v.PeriodKey != "2024-Q2" {
		t.Errorf("sale view %+v", v)
	}

	// Paid in the next quarter: still the invoice quarter.
	unpaid.PaidOn = "2024-07-18"
	sale(t, b, unpaid)
	if r := only(t, b.Reconcile("2024-08-25", 0)); r.PeriodKey != "2024-Q2" || r.Invoices[0].Date != "2024-04-27" {
		t.Errorf("a paid invoice under the new rule: %+v", r)
	}

	// An advance paid before the invoice is dated by the payment.
	sale(t, b, Sale{CustomerID: p, Invoice: "INV-10", InvoiceDate: "2024-10-02", PaidOn: "2024-09-20", Base: 10000000, Rate: 100})
	for _, r := range b.Reconcile("2024-12-01", 0).Rows {
		for _, inv := range r.Invoices {
			if inv.Invoice == "INV-10" && (r.PeriodKey != "2024-Q3" || inv.Date != "2024-09-20") {
				t.Errorf("an advance: %+v", r)
			}
		}
	}
}

// Review fix: from 27 April 2024 an advance the customer paid before the
// invoice is dated by the payment for every customer, not only for one set to
// withhold on payment, because the law and not the setting dates it. Invoices
// before that day keep the customer's basis.
func TestFromTheEOPTRuleAnAdvanceIsDatedByPaymentWhateverTheBasis(t *testing.T) {
	b, a, _ := book(t)
	sale(t, b, Sale{CustomerID: a, Invoice: "SI-0102", InvoiceDate: "2024-10-02", PaidOn: "2024-09-20", Base: 5000000, Rate: 200})
	r := only(t, b.Reconcile("2025-01-10", 2024))
	if r.PeriodKey != "2024-Q3" || r.ExpectedTax != 100000 || r.Invoices[0].Date != "2024-09-20" {
		t.Errorf("an advance to an invoice-basis customer: %+v", r)
	}
	if v := b.SaleViews()[0]; !v.PaidAhead || v.PeriodKey != "2024-Q3" {
		t.Errorf("the sale view does not say the payment dated it: %+v", v)
	}

	old, _, _ := book(t)
	sale(t, old, Sale{CustomerID: a, Invoice: "SI-0050", InvoiceDate: "2024-04-26", PaidOn: "2024-03-20", Base: 5000000, Rate: 200})
	if r := only(t, old.Reconcile("2025-01-10", 2024)); r.PeriodKey != "2024-Q2" {
		t.Errorf("an invoice before the rule keeps the customer's basis: %+v", r)
	}
}

func TestATimingDifferenceIsNamedAsOne(t *testing.T) {
	b, a, _ := book(t)
	// Billed late in Q1; the customer booked it in April and certified it in Q2.
	sale(t, b, Sale{CustomerID: a, Invoice: "INV-1", InvoiceDate: "2026-03-28", Base: 10000000, Rate: 200})
	cert(t, b, Certificate{CustomerID: a, From: "2026-04-01", To: "2026-06-30", Base: 10000000, Tax: 200000})

	rec := b.Reconcile("2026-07-25", 0)
	if len(rec.Rows) != 2 {
		t.Fatalf("rows = %+v", rec.Rows)
	}
	for _, r := range rec.Rows {
		other := map[string]string{"2026-Q1": "2026-Q2", "2026-Q2": "2026-Q1"}[r.PeriodKey]
		if r.TimingWith != other || !strings.Contains(r.Advice, "probably timing") {
			t.Errorf("%s: timing with %q, advice %q", r.PeriodKey, r.TimingWith, r.Advice)
		}
	}
	// A different amount next door is not a timing difference.
	b.Certificates[0].Tax = 120000
	for _, r := range b.Reconcile("2026-07-25", 0).Rows {
		if r.TimingWith != "" {
			t.Errorf("%s was called a timing difference with an unequal amount", r.PeriodKey)
		}
	}
}

func TestPeriodSummariesAndTheYearFilter(t *testing.T) {
	b, a, p := book(t)
	sale(t, b, Sale{CustomerID: a, Invoice: "A-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200})                      // Q1 ₱2,000
	sale(t, b, Sale{CustomerID: p, Invoice: "P-1", InvoiceDate: "2026-02-01", PaidOn: "2026-03-01", Base: 5000000, Rate: 100}) // Q1 ₱500
	sale(t, b, Sale{CustomerID: a, Invoice: "A-2", InvoiceDate: "2026-05-10", Base: 20000000, Rate: 200})                      // Q2 ₱4,000
	sale(t, b, Sale{CustomerID: a, Invoice: "A-0", InvoiceDate: "2025-11-10", Base: 1000000, Rate: 200})                       // 2025 Q4 ₱200
	cert(t, b, Certificate{CustomerID: a, From: "2026-01-01", To: "2026-03-31", Base: 10000000, Tax: 200000})
	cert(t, b, Certificate{CustomerID: a, From: "2026-04-01", To: "2026-06-30", Base: 20000000, Tax: 400000})

	rec := b.Reconcile("2026-08-01", 2026)
	if len(rec.Periods) != 2 || len(rec.Rows) != 3 {
		t.Fatalf("periods %+v rows %d", rec.Periods, len(rec.Rows))
	}
	q1, q2 := rec.Periods[0], rec.Periods[1]
	if q1.PeriodKey != "2026-Q1" || q1.ExpectedTax != 250000 || q1.ReceivedTax != 200000 || q1.Shortfall != 50000 ||
		q1.Outstanding != 1 || q1.Urgency != Late || q1.YearToDate != 200000 {
		t.Errorf("Q1 summary %+v", q1)
	}
	if q2.PeriodKey != "2026-Q2" || q2.Shortfall != 0 || q2.Urgency != None || q2.YearToDate != 600000 || q2.DaysToFiling != 14 {
		t.Errorf("Q2 summary %+v", q2)
	}
	if rec.Totals.ExpectedTax != 650000 || rec.Totals.ReceivedTax != 600000 || rec.Totals.Shortfall != 50000 {
		t.Errorf("totals %+v", rec.Totals)
	}
	if len(rec.Years) != 2 || rec.Years[0] != 2025 || rec.Years[1] != 2026 {
		t.Errorf("years %v", rec.Years)
	}
	all := b.Reconcile("2026-08-01", 0)
	if len(all.Periods) != 3 || all.Rows[0].PeriodKey != "2025-Q4" || all.Rows[0].Urgency != Lapsed {
		t.Errorf("all years: %d periods, first row %+v", len(all.Periods), all.Rows[0])
	}
	if all.Alerts[0].Level != Lapsed {
		t.Errorf("alerts are not worst first: %+v", all.Alerts)
	}
}

func TestChaseListAndLetter(t *testing.T) {
	b, a, p := book(t)
	b.Settings.BusinessName, b.Settings.TIN, b.Settings.SignOff = "Kusina ni Luz", "999-888-777-000", "Luz Reyes"
	b.Customers[0].Contact = "Ms. Dela Cruz"
	sale(t, b, Sale{CustomerID: a, Invoice: "A-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200})
	sale(t, b, Sale{CustomerID: a, Invoice: "A-2", InvoiceDate: "2026-03-05", Base: 5000000, Rate: 200})
	sale(t, b, Sale{CustomerID: a, Invoice: "A-3", InvoiceDate: "2026-05-05", Base: 5000000, Rate: 200}) // Q2, still open
	sale(t, b, Sale{CustomerID: p, Invoice: "P-1", InvoiceDate: "2026-01-05", PaidOn: "2026-01-30", Base: 2000000, Rate: 100})
	cert(t, b, Certificate{CustomerID: p, From: "2026-01-01", To: "2026-03-31", Base: 2000000, Tax: 20000})

	list := b.ChaseList("2026-05-05")
	if len(list) != 1 {
		t.Fatalf("chase list = %+v", list)
	}
	ch := list[0]
	if ch.Customer != "Alpha Corp" || ch.Total != 300000 || ch.Urgency != Urgent || len(ch.Lines) != 1 {
		t.Fatalf("chase = %+v", ch)
	}
	for _, want := range []string{
		"Subject: Request for BIR Form 2307 — Kusina ni Luz (TIN 999-888-777-000)",
		"Ms. Dela Cruz\nAlpha Corp",
		"Q1 2026 (Jan–Mar)",
		"Invoice A-1, 10 February 2026: income payment PHP 100,000.00, tax withheld PHP 2,000.00",
		"Invoice A-2, 5 March 2026",
		"still to be certified: PHP 3,000.00",
		"return due on 15 May 2026",
		"Section 2.58(B) of Revenue Regulations No. 2-98",
		"Luz Reyes\nKusina ni Luz\n",
	} {
		if !strings.Contains(ch.Letter, want) {
			t.Errorf("the letter lacks %q:\n%s", want, ch.Letter)
		}
	}
	if strings.Contains(ch.Letter, "A-3") {
		t.Error("the letter chases an invoice in a quarter that has not closed")
	}

	// After the Q1 return the letter points at the next return in the year.
	late := b.ChaseList("2026-12-01")[0]
	if len(late.Lines) != 2 || !strings.Contains(late.Letter, "return due on 15 April 2027") || !strings.Contains(late.Letter, "Total still to be certified: PHP 4,000.00") {
		t.Errorf("late letter:\n%s", late.Letter)
	}
	// Once every return has gone it says so rather than naming a past date.
	if gone := b.ChaseList("2027-06-01")[0]; !strings.Contains(gone.Letter, "already fallen due") {
		t.Errorf("lapsed letter:\n%s", gone.Letter)
	}
}

func TestImportSales(t *testing.T) {
	b, a, _ := book(t)
	sale(t, b, Sale{CustomerID: a, Invoice: "A-1", InvoiceDate: "2026-02-10", Base: 100, Rate: 200})

	file := "\ufeffCustomer TIN,Customer,Invoice,Invoice Date,Paid On,Base,Rate Percent,Withheld,Note\n" +
		"111-222-333-000,,A-1,02/10/2026,,\"100,000.00\",,,corrected amount\n" + // updates, takes Alpha's 2%
		",payday inc,P-7,2026-02-14,2026-03-01,50000,,,\n" + // matched by name
		"444555666,Bagong Kliyente Corp,B-1,2026-02-20,,25000.50,1,250.01,\n" + // new customer
		",,X-1,2026-02-20,,100,,,\n" + // nobody to bill
		"444555666,,B-2,2026-02-30,,100,,,\n" + // not a date
		",Isa Pa Inc,C-1,2026-02-21,,1.999,,,\n" + // not an amount: must not leave a customer behind
		"\n"
	res, err := b.ImportSales(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 || res.Updated != 1 || len(res.NewCustomers) != 1 || res.NewCustomers[0] != "Bagong Kliyente Corp" || len(res.Warnings) != 3 {
		t.Fatalf("result %+v", res)
	}
	if !strings.HasPrefix(res.Warnings[0], "line 5:") || !strings.HasPrefix(res.Warnings[1], "line 6:") || !strings.HasPrefix(res.Warnings[2], "line 7:") {
		t.Errorf("warnings %q", res.Warnings)
	}
	if len(b.Customers) != 3 || len(b.Sales) != 3 {
		t.Fatalf("%d customers, %d sales", len(b.Customers), len(b.Sales))
	}
	if s := b.Sales[0]; s.Base != 10000000 || s.Rate != 200 || s.Note != "corrected amount" {
		t.Errorf("the updated sale: %+v", s)
	}
	fresh := b.Sales[2]
	if fresh.Base != 2500050 || fresh.Rate != 100 || fresh.Withheld == nil || *fresh.Withheld != 25001 {
		t.Errorf("the new customer's sale: %+v", fresh)
	}
	if c, _ := b.Customer(fresh.CustomerID); c.TIN != "444-555-666" || c.DefaultRate != 100 {
		t.Errorf("the new customer: %+v", c)
	}

	// Importing the same file again changes nothing.
	again, err := b.ImportSales(strings.NewReader(file))
	if err != nil || again.Added != 0 || again.Updated != 3 || len(b.Sales) != 3 || len(b.Customers) != 3 {
		t.Errorf("a second import: %+v, %v", again, err)
	}

	for _, bad := range []string{"", "invoice,base\nA,1\n", "invoice,invoice_date,base\nA,2026-01-01,1\n"} {
		if _, err := b.ImportSales(strings.NewReader(bad)); err == nil {
			t.Errorf("a file without the needed columns was accepted: %q", bad)
		}
	}
}

func TestExports(t *testing.T) {
	b, a, _ := book(t)
	b.Customers[0].Name = "=HYPERLINK(\"http://x\")"
	sale(t, b, Sale{CustomerID: a, Invoice: "A-1", InvoiceDate: "2026-02-10", Base: 10000000, Rate: 200})
	cert(t, b, Certificate{CustomerID: a, From: "2026-01-01", To: "2026-03-31", ATC: "WC160", Base: 5000000, Tax: 100000, WhereKept: "Blue folder"})
	cert(t, b, Certificate{CustomerID: a, From: "2025-10-01", To: "2025-12-31", Base: 5000000, Tax: 100000})

	var out bytes.Buffer
	if err := WriteReconciliationCSV(&out, b.Reconcile("2026-04-25", 2026)); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("reconciliation csv: %v, %d rows", err, len(rows))
	}
	got := strings.Join(rows[1][:14], "|")
	want := "2026-04-25|2026-Q1|'=HYPERLINK(\"http://x\")|111-222-333-000|1|100000.00|2000.00|1|50000.00|1000.00|1000.00|0.00|short|overdue"
	if got != want {
		t.Errorf("reconciliation row\n got %s\nwant %s", got, want)
	}

	out.Reset()
	if err := b.WriteCertificatesCSV(&out, 0); err != nil {
		t.Fatal(err)
	}
	rows, _ = csv.NewReader(&out).ReadAll()
	if len(rows) != 3 || rows[1][0] != "2025-Q4" || rows[2][0] != "2026-Q1" || rows[2][5] != "WC160" || rows[2][7] != "1000.00" || rows[2][9] != "Blue folder" {
		t.Errorf("certificates csv: %v", rows)
	}
	out.Reset()
	_ = b.WriteCertificatesCSV(&out, 2026)
	if rows, _ = csv.NewReader(&out).ReadAll(); len(rows) != 2 {
		t.Errorf("the year filter kept %d rows", len(rows))
	}
	if views := b.CertificateViews(); len(views) != 2 || views[0].PeriodKey != "2026-Q1" {
		t.Errorf("certificate views are not newest first: %+v", views)
	}
}

func TestSampleDataShowsEveryKindOfRow(t *testing.T) {
	// Any day of the year must produce a valid sample, including the ones
	// where the previous quarter belongs to the previous year.
	for today := Date("2026-01-01"); today < "2027-01-01"; today = today.AddDays(7) {
		b := New()
		if err := b.LoadSample(today); err != nil {
			t.Fatalf("%s: %v", today, err)
		}
		rec := b.Reconcile(today, 0)
		seen := map[Match]bool{}
		for _, r := range rec.Rows {
			seen[r.Match] = true
		}
		if !seen[Matched] || !seen[Missing] || !seen[Short] || rec.Pending.Sales != 0 || rec.LawDated.Sales != 3 {
			t.Fatalf("%s: sample shows %v, pending %+v, law-dated %+v", today, seen, rec.Pending, rec.LawDated)
		}
		if rec.Totals.Chase != 1088500 { // ₱10,000 silent + ₱885 part-certified
			t.Fatalf("%s: chase total %d", today, rec.Totals.Chase)
		}
		if len(b.ChaseList(today)) != 2 {
			t.Fatalf("%s: chase list has %d customers", today, len(b.ChaseList(today)))
		}
		if b.LoadSample(today) == nil {
			t.Fatal("the sample loaded on top of existing records")
		}
	}
}
