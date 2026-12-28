package cwt

import (
	"errors"
	"fmt"
	"strings"
)

// Basis is when a customer treats the withholding as arising, which decides
// the quarter its certificate will be dated in for invoices dated before
// PayableRuleFrom. Under Revenue Regulations No. 2-98, section 2.57.4 as it
// then read, the obligation arose when the income payment was paid, became
// payable or was accrued in the payor's books, whichever came first — so in
// practice some customers withheld when they booked the invoice and others
// when they paid it.
type Basis string

const (
	// BasisInvoice expects the certificate in the quarter of the invoice date.
	BasisInvoice Basis = "invoice"
	// BasisPayment expects it in the quarter the invoice was paid; an unpaid
	// invoice is not expected yet. It governs invoices dated before
	// PayableRuleFrom only.
	BasisPayment Basis = "payment"
)

// PayableRuleFrom is the first invoice date judged under the rule of the Ease
// of Paying Taxes Act: Tax Code s. 58(C) as amended by RA 11976, and RR 2-98
// s. 2.57.4 as amended by RR 4-2024, in effect from 27 April 2024. The duty to
// withhold arises when the income becomes payable: when the payor accrues or
// records it in its books, or when the seller issues the invoice, whichever
// comes first — not when the payor pays.
// Source: https://lawphil.net/statutes/repacts/ra2024/ra_11976_2024.html (s. 9);
// RR 4-2024 as quoted by KPMG Philippines, April 2024.
const PayableRuleFrom Date = "2024-04-27"

// Customer is a withholding agent: a client that deducts tax from what it pays
// and owes a Form 2307 for it.
type Customer struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	TIN         string `json:"tin"`
	Contact     string `json:"contact"`
	Reach       string `json:"reach"`
	DefaultRate Bps    `json:"defaultRate"`
	Basis       Basis  `json:"basis"`
	Note        string `json:"note"`
}

// Sale is one invoice that a customer should have withheld on.
type Sale struct {
	ID          int    `json:"id"`
	CustomerID  int    `json:"customerId"`
	Invoice     string `json:"invoice"`
	InvoiceDate Date   `json:"invoiceDate"`
	PaidOn      Date   `json:"paidOn"`
	// Base is the income payment the tax is worked on: the invoice amount
	// net of VAT.
	Base Centavos `json:"base"`
	Rate Bps      `json:"rate"`
	// Withheld is what the customer actually deducted, when the remittance
	// advice says. When it is nil the tool expects Base × Rate.
	Withheld *Centavos `json:"withheld"`
	Note     string    `json:"note"`
}

// Expected is the tax this sale should appear with on a certificate.
func (s Sale) Expected() Centavos {
	if s.Withheld != nil {
		return *s.Withheld
	}
	return TaxOn(s.Base, s.Rate)
}

// WithheldDate is the day the withholding is taken to have arisen, or the
// zero Date when it has not arisen yet. The invoice date picks the rule: before
// PayableRuleFrom the customer's basis decides; from then on the invoice date
// does, or an earlier payment (an advance the customer booked first), whatever
// the customer's basis.
func (s Sale) WithheldDate(basis Basis) Date {
	if s.PaidAhead() {
		return s.PaidOn
	}
	if s.InvoiceDate >= PayableRuleFrom {
		return s.InvoiceDate
	}
	if basis == BasisPayment {
		return s.PaidOn
	}
	return s.InvoiceDate
}

// PaidAhead is true for an invoice dated from PayableRuleFrom that was paid
// before it was issued: the customer booked the advance when it paid it, so
// the payment dates the withholding.
func (s Sale) PaidAhead() bool {
	return s.InvoiceDate >= PayableRuleFrom && !s.PaidOn.Zero() && s.PaidOn < s.InvoiceDate
}

// LawDated is true when the customer is set to withhold on payment but the
// invoice falls under the rule from PayableRuleFrom, so the law and not the
// setting dates it.
func (s Sale) LawDated(basis Basis) bool {
	return basis == BasisPayment && s.InvoiceDate >= PayableRuleFrom
}

// Certificate is one BIR Form 2307 received from a customer.
type Certificate struct {
	ID         int      `json:"id"`
	CustomerID int      `json:"customerId"`
	From       Date     `json:"from"`
	To         Date     `json:"to"`
	ATC        string   `json:"atc"`
	Base       Centavos `json:"base"`
	Tax        Centavos `json:"tax"`
	ReceivedOn Date     `json:"receivedOn"`
	WhereKept  string   `json:"whereKept"`
	Note       string   `json:"note"`
}

// Book is everything the tool knows: the whole content of the data file.
type Book struct {
	Settings     Settings      `json:"settings"`
	Customers    []Customer    `json:"customers"`
	Sales        []Sale        `json:"sales"`
	Certificates []Certificate `json:"certificates"`
	NextID       int           `json:"nextId"`
}

// New is an empty book with the default settings.
func New() *Book {
	b := &Book{Settings: DefaultSettings()}
	b.Normalise()
	return b
}

// Normalise repairs what a hand-edited or older data file can leave out, so
// the rest of the package never meets a nil slice or a reused ID.
func (b *Book) Normalise() {
	if b.Settings.Validate() != nil {
		keep := b.Settings
		b.Settings = DefaultSettings()
		b.Settings.BusinessName, b.Settings.SignOff = keep.BusinessName, keep.SignOff
		if _, err := NormaliseTIN(keep.TIN); err == nil {
			b.Settings.TIN = keep.TIN
		}
	}
	if b.Customers == nil {
		b.Customers = []Customer{}
	}
	if b.Sales == nil {
		b.Sales = []Sale{}
	}
	if b.Certificates == nil {
		b.Certificates = []Certificate{}
	}
	for _, c := range b.Customers {
		b.NextID = max(b.NextID, c.ID+1)
	}
	for _, s := range b.Sales {
		b.NextID = max(b.NextID, s.ID+1)
	}
	for _, c := range b.Certificates {
		b.NextID = max(b.NextID, c.ID+1)
	}
	b.NextID = max(b.NextID, 1)
}

func (b *Book) newID() int {
	id := b.NextID
	b.NextID++
	return id
}

// Empty reports whether nothing has been logged yet.
func (b *Book) Empty() bool {
	return len(b.Customers)+len(b.Sales)+len(b.Certificates) == 0
}

// Customer finds a customer by ID.
func (b *Book) Customer(id int) (Customer, bool) {
	for _, c := range b.Customers {
		if c.ID == id {
			return c, true
		}
	}
	return Customer{}, false
}

// NormaliseTIN formats a Philippine TIN — nine digits, optionally followed by
// a three- to five-digit branch code — as 123-456-789 or 123-456-789-00000.
// Only the shape is checked. An empty TIN is allowed.
func NormaliseTIN(raw string) (string, error) {
	var digits strings.Builder
	for _, c := range raw {
		switch {
		case c >= '0' && c <= '9':
			digits.WriteRune(c)
		case c == '-' || c == ' ':
		default:
			return "", fmt.Errorf("%q is not a TIN: digits and hyphens only", raw)
		}
	}
	d := digits.String()
	switch len(d) {
	case 0:
		return "", nil
	case 9:
		return d[:3] + "-" + d[3:6] + "-" + d[6:], nil
	case 12, 13, 14:
		return d[:3] + "-" + d[3:6] + "-" + d[6:9] + "-" + d[9:], nil
	}
	return "", fmt.Errorf("%q is not a TIN: it needs 9 digits, or 9 plus a 3- to 5-digit branch code", raw)
}

// text trims a free-text field and refuses one too long to be a mistake-free
// entry, so a pasted document cannot end up in the data file.
func text(field, raw string, limit int) (string, error) {
	s := strings.TrimSpace(raw)
	if len(s) > limit {
		return "", fmt.Errorf("%s is too long (%d characters at most)", field, limit)
	}
	return s, nil
}

// texts cleans several fields at once; each triple is label, pointer, limit.
func texts(fields ...any) error {
	for i := 0; i+2 < len(fields); i += 3 {
		target := fields[i+1].(*string)
		cleaned, err := text(fields[i].(string), *target, fields[i+2].(int))
		if err != nil {
			return err
		}
		*target = cleaned
	}
	return nil
}

// SetSettings validates and stores the settings.
func (b *Book) SetSettings(s Settings) error {
	if err := texts("the business name", &s.BusinessName, 200, "the sign-off", &s.SignOff, 200); err != nil {
		return err
	}
	if err := s.Validate(); err != nil {
		return err
	}
	s.TIN, _ = NormaliseTIN(s.TIN)
	if s.Taxpayer == Individual {
		s.FiscalStartMonth = 1
	}
	b.Settings = s
	return nil
}

// PutCustomer adds a customer (ID 0) or replaces the one with the same ID.
func (b *Book) PutCustomer(c Customer) (Customer, error) {
	if err := texts("the customer name", &c.Name, 200, "the contact", &c.Contact, 200,
		"the contact details", &c.Reach, 200, "the note", &c.Note, 500); err != nil {
		return Customer{}, err
	}
	if c.Name == "" {
		return Customer{}, errors.New("a customer needs a name")
	}
	tin, err := NormaliseTIN(c.TIN)
	if err != nil {
		return Customer{}, err
	}
	c.TIN = tin
	if c.DefaultRate < 0 || c.DefaultRate > 10000 {
		return Customer{}, errors.New("the usual rate must be between 0 and 100 per cent")
	}
	if c.Basis == "" {
		c.Basis = BasisInvoice
	}
	if c.Basis != BasisInvoice && c.Basis != BasisPayment {
		return Customer{}, fmt.Errorf("basis %q is not \"invoice\" or \"payment\"", c.Basis)
	}
	at := -1
	for i, other := range b.Customers {
		if other.ID == c.ID {
			at = i
			continue
		}
		if strings.EqualFold(other.Name, c.Name) {
			return Customer{}, fmt.Errorf("%s is already a customer", other.Name)
		}
		if c.TIN != "" && other.TIN == c.TIN {
			return Customer{}, fmt.Errorf("TIN %s is already on file for %s", c.TIN, other.Name)
		}
	}
	if c.ID != 0 && at < 0 {
		return Customer{}, fmt.Errorf("there is no customer %d to change", c.ID)
	}
	if at < 0 {
		c.ID = b.newID()
		b.Customers = append(b.Customers, c)
		return c, nil
	}
	b.Customers[at] = c
	return c, nil
}

// RemoveCustomer deletes a customer that has nothing logged against it. One
// with sales or certificates is refused: deleting it would silently take tax
// credits out of the reconciliation.
func (b *Book) RemoveCustomer(id int) error {
	for _, s := range b.Sales {
		if s.CustomerID == id {
			return errors.New("this customer has sales logged; remove those first")
		}
	}
	for _, c := range b.Certificates {
		if c.CustomerID == id {
			return errors.New("this customer has certificates logged; remove those first")
		}
	}
	for i, c := range b.Customers {
		if c.ID == id {
			b.Customers = append(b.Customers[:i], b.Customers[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no customer %d", id)
}

// PutSale adds a sale (ID 0) or replaces the one with the same ID.
func (b *Book) PutSale(s Sale) (Sale, error) {
	if err := texts("the invoice number", &s.Invoice, 60, "the note", &s.Note, 500); err != nil {
		return Sale{}, err
	}
	customer, ok := b.Customer(s.CustomerID)
	switch {
	case !ok:
		return Sale{}, errors.New("choose the customer the invoice was billed to")
	case s.Invoice == "":
		return Sale{}, errors.New("a sale needs its invoice number")
	case s.InvoiceDate.Zero():
		return Sale{}, errors.New("a sale needs its invoice date")
	case s.Base <= 0:
		return Sale{}, errors.New("the income payment (invoice amount net of VAT) must be more than zero")
	case s.Rate < 0 || s.Rate > 10000:
		return Sale{}, errors.New("the rate must be between 0 and 100 per cent")
	case s.Withheld != nil && (*s.Withheld < 0 || *s.Withheld > s.Base):
		return Sale{}, errors.New("the amount withheld cannot be more than the income payment")
	}
	for _, d := range []*Date{&s.InvoiceDate, &s.PaidOn} {
		parsed, err := ParseDate(string(*d))
		if err != nil {
			return Sale{}, err
		}
		*d = parsed
	}
	at := -1
	for i, other := range b.Sales {
		if other.ID == s.ID {
			at = i
			continue
		}
		if other.CustomerID == s.CustomerID && strings.EqualFold(other.Invoice, s.Invoice) {
			return Sale{}, fmt.Errorf("invoice %s to %s is already logged", other.Invoice, customer.Name)
		}
	}
	if s.ID != 0 && at < 0 {
		return Sale{}, fmt.Errorf("there is no sale %d to change", s.ID)
	}
	if at < 0 {
		s.ID = b.newID()
		b.Sales = append(b.Sales, s)
		return s, nil
	}
	b.Sales[at] = s
	return s, nil
}

// RemoveSale deletes a sale.
func (b *Book) RemoveSale(id int) error {
	for i, s := range b.Sales {
		if s.ID == id {
			b.Sales = append(b.Sales[:i], b.Sales[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no sale %d", id)
}

// PutCertificate adds a certificate (ID 0) or replaces the one with the same ID.
func (b *Book) PutCertificate(c Certificate) (Certificate, error) {
	if err := texts("the ATC", &c.ATC, 12, "where it is kept", &c.WhereKept, 300, "the note", &c.Note, 500); err != nil {
		return Certificate{}, err
	}
	c.ATC = strings.ToUpper(c.ATC)
	for _, d := range []*Date{&c.From, &c.To, &c.ReceivedOn} {
		parsed, err := ParseDate(string(*d))
		if err != nil {
			return Certificate{}, err
		}
		*d = parsed
	}
	start := b.Settings.StartMonth()
	_, ok := b.Customer(c.CustomerID)
	switch {
	case !ok:
		return Certificate{}, errors.New("choose the customer that issued the certificate")
	case c.From.Zero() || c.To.Zero():
		return Certificate{}, errors.New("a certificate needs the period it covers, from and to, as printed on the form")
	case c.To < c.From:
		return Certificate{}, fmt.Errorf("the period ends on %s, before it starts on %s", c.To, c.From)
	case PeriodOf(c.From, start) != PeriodOf(c.To, start):
		return Certificate{}, fmt.Errorf("the period %s to %s runs across two of your quarters; a Form 2307 covers one quarter, so log it as two entries or check the taxable year in settings", c.From, c.To)
	case c.ReceivedOn.Zero():
		return Certificate{}, errors.New("a certificate needs the date you received it")
	case c.Base <= 0 || c.Tax <= 0:
		return Certificate{}, errors.New("the income payment and the tax withheld must both be more than zero")
	case c.Tax > c.Base:
		return Certificate{}, errors.New("the tax withheld cannot be more than the income payment")
	}
	if c.ID == 0 {
		c.ID = b.newID()
		b.Certificates = append(b.Certificates, c)
		return c, nil
	}
	for i, other := range b.Certificates {
		if other.ID == c.ID {
			b.Certificates[i] = c
			return c, nil
		}
	}
	return Certificate{}, fmt.Errorf("there is no certificate %d to change", c.ID)
}

// RemoveCertificate deletes a certificate.
func (b *Book) RemoveCertificate(id int) error {
	for i, c := range b.Certificates {
		if c.ID == id {
			b.Certificates = append(b.Certificates[:i], b.Certificates[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("there is no certificate %d", id)
}
