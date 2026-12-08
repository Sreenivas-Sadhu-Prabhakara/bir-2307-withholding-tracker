package cwt

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// SalesColumns are the headers a sales CSV may carry, in any order. Only
// invoice, invoice_date, base and one of customer_tin or customer are needed.
var SalesColumns = []string{"customer_tin", "customer", "invoice", "invoice_date", "paid_on", "base", "rate_percent", "withheld", "note"}

// ImportResult reports what a sales import did.
type ImportResult struct {
	Added        int      `json:"added"`
	Updated      int      `json:"updated"`
	NewCustomers []string `json:"newCustomers"`
	Warnings     []string `json:"warnings"`
}

// ImportSales reads sales from a CSV exported from a billing or accounting
// system. A customer is matched by TIN, then by name, and created when neither
// is known. An invoice already logged for the same customer is updated, so the
// same file can be imported twice without doubling anything. A row that cannot
// be read is reported with its line number and skipped; the rest still go in.
func (b *Book) ImportSales(r io.Reader) (ImportResult, error) {
	res := ImportResult{NewCustomers: []string{}, Warnings: []string{}}
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	header, err := reader.Read()
	if err != nil {
		return res, errors.New("the file is empty or is not a CSV")
	}
	col := map[string]int{}
	for i, name := range header {
		name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))
		col[strings.ReplaceAll(name, " ", "_")] = i
	}
	for _, need := range []string{"invoice", "invoice_date", "base"} {
		if _, ok := col[need]; !ok {
			return res, fmt.Errorf("the file has no %q column; the columns are %s", need, strings.Join(SalesColumns, ", "))
		}
	}
	if _, tin := col["customer_tin"]; !tin {
		if _, name := col["customer"]; !name {
			return res, errors.New(`the file needs a "customer_tin" or a "customer" column to know who was billed`)
		}
	}

	for line := 2; ; line++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: could not be read: %v", line, err))
			continue
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(record) {
				return strings.TrimSpace(record[i])
			}
			return ""
		}
		if strings.Join(record, "") == "" {
			continue
		}
		added, err := b.importSale(get, &res)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: %v", line, err))
			continue
		}
		if added {
			res.Added++
		} else {
			res.Updated++
		}
	}
	return res, nil
}

func (b *Book) importSale(get func(string) string, res *ImportResult) (added bool, err error) {
	sale := Sale{Invoice: get("invoice"), Note: get("note")}
	if sale.InvoiceDate, err = ParseDate(get("invoice_date")); err != nil {
		return false, err
	}
	if sale.PaidOn, err = ParseDate(get("paid_on")); err != nil {
		return false, err
	}
	if sale.Base, err = ParsePesos(get("base")); err != nil {
		return false, fmt.Errorf("base: %w", err)
	}
	if raw := get("withheld"); raw != "" {
		withheld, err := ParsePesos(raw)
		if err != nil {
			return false, fmt.Errorf("withheld: %w", err)
		}
		sale.Withheld = &withheld
	}
	rate, rateGiven := Bps(0), get("rate_percent") != ""
	if rateGiven {
		if rate, err = ParseRate(get("rate_percent")); err != nil {
			return false, err
		}
	}

	tin, err := NormaliseTIN(get("customer_tin"))
	if err != nil {
		return false, err
	}
	name := get("customer")
	// TIN first; a name only matches a customer whose TIN does not contradict it.
	customer, found := Customer{}, false
	for _, c := range b.Customers {
		if tin != "" && c.TIN == tin {
			customer, found = c, true
			break
		}
		if !found && name != "" && strings.EqualFold(c.Name, name) && (tin == "" || c.TIN == "") {
			customer, found = c, true
		}
	}
	if !found {
		if name == "" {
			return false, fmt.Errorf("no customer has TIN %s, and the row gives no name to create one", tin)
		}
		if customer, err = b.PutCustomer(Customer{Name: name, TIN: tin, DefaultRate: rate}); err != nil {
			return false, err
		}
		// A customer created for a row that then fails is taken out again,
		// so a bad row cannot leave a customer behind with no sale.
		defer func() {
			if err != nil {
				_ = b.RemoveCustomer(customer.ID)
				return
			}
			res.NewCustomers = append(res.NewCustomers, customer.Name)
		}()
	}
	sale.CustomerID = customer.ID
	sale.Rate = customer.DefaultRate
	if rateGiven {
		sale.Rate = rate
	}
	for _, existing := range b.Sales {
		if existing.CustomerID == customer.ID && strings.EqualFold(existing.Invoice, sale.Invoice) {
			sale.ID = existing.ID
		}
	}
	_, err = b.PutSale(sale)
	return sale.ID == 0, err
}

// safeCell stops a spreadsheet from running a name or note as a formula when
// the export is opened: a cell that starts like one is written as text.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WriteReconciliationCSV writes the reconciliation rows, worst first.
func WriteReconciliationCSV(w io.Writer, rec Reconciliation) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"as_of", "period", "customer", "customer_tin", "sales", "expected_base", "expected_tax",
		"certificates", "received_base", "received_tax", "shortfall", "excess", "match", "urgency",
		"furnish_due", "filing_due", "days_to_filing", "advice"})
	for _, r := range rec.Rows {
		_ = out.Write([]string{string(rec.AsOf), r.PeriodKey, safeCell(r.Customer), r.TIN, strconv.Itoa(r.Sales),
			r.ExpectedBase.Plain(), r.ExpectedTax.Plain(), strconv.Itoa(r.Certificates), r.ReceivedBase.Plain(),
			r.ReceivedTax.Plain(), r.Shortfall.Plain(), r.Excess.Plain(), string(r.Match), string(r.Urgency),
			string(r.FurnishDue), string(r.FilingDue), strconv.Itoa(r.DaysToFiling), r.Advice})
	}
	out.Flush()
	return out.Error()
}

// WriteCertificatesCSV writes the certificates in hand, oldest period first: a
// working list for whoever prepares the return and its attachments. It is not
// the BIR's own alphalist file format.
func (b *Book) WriteCertificatesCSV(w io.Writer, year int) error {
	start := b.Settings.StartMonth()
	out := csv.NewWriter(w)
	_ = out.Write([]string{"period", "payor_tin", "payor", "from", "to", "atc", "income_payment", "tax_withheld", "received_on", "where_kept", "note"})
	certs := append([]Certificate(nil), b.Certificates...)
	sortCertificates(certs)
	for _, c := range certs {
		p := PeriodOf(c.To, start)
		if year != 0 && p.Year != year {
			continue
		}
		customer, _ := b.Customer(c.CustomerID)
		_ = out.Write([]string{p.Key(), customer.TIN, safeCell(customer.Name), string(c.From), string(c.To), safeCell(c.ATC),
			c.Base.Plain(), c.Tax.Plain(), string(c.ReceivedOn), safeCell(c.WhereKept), safeCell(c.Note)})
	}
	out.Flush()
	return out.Error()
}
