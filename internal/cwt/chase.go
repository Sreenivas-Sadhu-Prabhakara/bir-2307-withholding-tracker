package cwt

import (
	"fmt"
	"sort"
	"strings"
)

// Chase is everything one customer still owes certificates for, with a letter
// asking for them.
type Chase struct {
	CustomerID int      `json:"customerId"`
	Customer   string   `json:"customer"`
	Contact    string   `json:"contact"`
	Reach      string   `json:"reach"`
	Total      Centavos `json:"total"`
	Urgency    Urgency  `json:"urgency"`
	Lines      []Row    `json:"lines"`
	Letter     string   `json:"letter"`
}

// ChaseList groups every uncertified amount in a closed quarter by customer,
// most pressing first. Quarters still running are left out: nothing is owed
// for them yet.
func (b *Book) ChaseList(asOf Date) []Chase {
	byCustomer := map[int]*Chase{}
	for _, r := range b.Reconcile(asOf, 0).Rows {
		if r.Shortfall == 0 || r.Urgency == Open {
			continue
		}
		ch, ok := byCustomer[r.CustomerID]
		if !ok {
			c, _ := b.Customer(r.CustomerID)
			ch = &Chase{CustomerID: c.ID, Customer: c.Name, Contact: c.Contact, Reach: c.Reach}
			byCustomer[r.CustomerID] = ch
		}
		ch.Total += r.Shortfall
		ch.Lines = append(ch.Lines, r)
		if urgencyRank[r.Urgency] > urgencyRank[ch.Urgency] {
			ch.Urgency = r.Urgency
		}
	}
	out := make([]Chase, 0, len(byCustomer))
	for _, ch := range byCustomer {
		sort.Slice(ch.Lines, func(i, j int) bool { return ch.Lines[i].Period.Less(ch.Lines[j].Period) })
		ch.Letter = letter(b.Settings, *ch, asOf)
		out = append(out, *ch)
	}
	sort.Slice(out, func(i, j int) bool {
		if urgencyRank[out[i].Urgency] != urgencyRank[out[j].Urgency] {
			return urgencyRank[out[i].Urgency] > urgencyRank[out[j].Urgency]
		}
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Customer < out[j].Customer
	})
	return out
}

// letter writes the request in plain text, ready to paste into an email. It
// states only what the book holds: the invoices, the amounts and the dates.
func letter(s Settings, ch Chase, asOf Date) string {
	us := s.BusinessName
	if us == "" {
		us = "[your business name]"
	}
	var w strings.Builder
	fmt.Fprintf(&w, "Subject: Request for BIR Form 2307 — %s", us)
	if s.TIN != "" {
		fmt.Fprintf(&w, " (TIN %s)", s.TIN)
	}
	w.WriteString("\n\n")
	if ch.Contact != "" {
		fmt.Fprintf(&w, "%s\n", ch.Contact)
	} else {
		w.WriteString("Accounts Payable\n")
	}
	fmt.Fprintf(&w, "%s\n\nGood day.\n\n", ch.Customer)
	w.WriteString("Our records show creditable withholding tax deducted from your payments to us for which we have not yet received BIR Form 2307 (Certificate of Creditable Tax Withheld at Source):\n\n")

	var next Date // the nearest return still ahead of us
	for _, r := range ch.Lines {
		fmt.Fprintf(&w, "%s\n", r.PeriodLabel)
		for _, inv := range r.Invoices {
			fmt.Fprintf(&w, "  Invoice %s, %s: income payment PHP %s, tax withheld PHP %s\n", inv.Invoice, inv.Date.Long(), inv.Base, inv.Tax)
		}
		if r.ReceivedTax > 0 {
			fmt.Fprintf(&w, "  Tax withheld PHP %s, certificates received PHP %s, still to be certified PHP %s\n\n", r.ExpectedTax, r.ReceivedTax, r.Shortfall)
		} else {
			fmt.Fprintf(&w, "  Tax withheld and still to be certified: PHP %s\n\n", r.Shortfall)
		}
		for _, due := range []Date{r.FilingDue, r.AnnualDue} {
			if due >= asOf && (next.Zero() || due < next) {
				next = due
			}
		}
	}
	if len(ch.Lines) > 1 {
		fmt.Fprintf(&w, "Total still to be certified: PHP %s\n\n", ch.Total)
	}
	if next.Zero() {
		w.WriteString("The income tax return this credit belongs in has already fallen due, so we need the signed certificate as soon as you can send it.\n\n")
	} else {
		fmt.Fprintf(&w, "We can claim this credit in our income tax return due on %s only with the certificate in hand. Kindly send the signed Form 2307 for the period above well before that date.\n\n", next.Long())
	}
	w.WriteString("Section 2.58(B) of Revenue Regulations No. 2-98, as amended, has the payor furnish this certificate to the payee after the close of each quarter, or together with the payment when the payee asks for it.\n\n")
	w.WriteString("If your records differ from ours, please tell us which invoices or amounts, so that we can reconcile them.\n\nThank you.\n\n")
	if s.SignOff != "" {
		fmt.Fprintf(&w, "%s\n", s.SignOff)
	}
	fmt.Fprintf(&w, "%s\n", us)
	return w.String()
}
