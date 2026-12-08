package cwt

import (
	"errors"
	"fmt"
	"time"
)

// Taxpayer is the kind of income tax return the business files, which decides
// its quarterly deadlines.
type Taxpayer string

const (
	// Individual covers sole proprietors, freelancers and professionals, who
	// file BIR Form 1701Q on a calendar year.
	Individual Taxpayer = "individual"
	// Corporation covers corporations and partnerships, who file BIR Form
	// 1702Q on a calendar or fiscal year.
	Corporation Taxpayer = "corporation"
)

// MonthDay is a fixed date in a year, such as 15 May.
type MonthDay struct {
	Month int `json:"month"`
	Day   int `json:"day"`
}

func (m MonthDay) valid() bool {
	// 2001 is not a leap year, so 29 February is refused: a deadline has to
	// exist every year.
	return m.Month >= 1 && m.Month <= 12 && m.Day >= 1 &&
		NewDate(2001, time.Month(m.Month), m.Day) == Date(fmt.Sprintf("2001-%02d-%02d", m.Month, m.Day))
}

// Settings holds who the taxpayer is and every figure the deadlines are worked
// out from. Each figure is a default taken from the rule named beside it and is
// editable, because the BIR extends deadlines and the rules are amended.
type Settings struct {
	BusinessName string   `json:"businessName"`
	TIN          string   `json:"tin"`
	SignOff      string   `json:"signOff"`
	Taxpayer     Taxpayer `json:"taxpayer"`

	// FiscalStartMonth is the first month of the taxable year. Individuals
	// are always on the calendar year, so it is read as 1 for them.
	FiscalStartMonth int `json:"fiscalStartMonth"`

	// FurnishDays is how long after the close of a quarter the payor has to
	// furnish Form 2307 — Revenue Regulations No. 2-98, section 2.58(B).
	FurnishDays int `json:"furnishDays"`

	// AlertDays is this tool's own convention: how close to a filing deadline
	// a missing certificate turns urgent.
	AlertDays int `json:"alertDays"`

	// Tolerance is this tool's own convention: a difference this small between
	// the certificate and the sales is treated as rounding, not a shortfall.
	Tolerance Centavos `json:"tolerance"`

	// Individuals: the quarterly declarations fall on fixed dates in the
	// taxable year (Tax Code section 74) and the annual return on a fixed
	// date in the following year (section 51(C)(1)).
	IndividualQ1     MonthDay `json:"individualQ1"`
	IndividualQ2     MonthDay `json:"individualQ2"`
	IndividualQ3     MonthDay `json:"individualQ3"`
	IndividualAnnual MonthDay `json:"individualAnnual"`

	// Corporations: each quarterly return is due a number of days after the
	// quarter closes, and the annual return on a day of the Nth month after
	// the taxable year closes (Tax Code section 77(B)).
	CorporateQuarterDays  int `json:"corporateQuarterDays"`
	CorporateAnnualMonths int `json:"corporateAnnualMonths"`
	CorporateAnnualDay    int `json:"corporateAnnualDay"`
}

// DefaultSettings are the figures as the rules stood when this was written.
func DefaultSettings() Settings {
	return Settings{
		Taxpayer:              Individual,
		FiscalStartMonth:      1,
		FurnishDays:           20,
		AlertDays:             14,
		Tolerance:             100,
		IndividualQ1:          MonthDay{Month: 5, Day: 15},
		IndividualQ2:          MonthDay{Month: 8, Day: 15},
		IndividualQ3:          MonthDay{Month: 11, Day: 15},
		IndividualAnnual:      MonthDay{Month: 4, Day: 15},
		CorporateQuarterDays:  60,
		CorporateAnnualMonths: 4,
		CorporateAnnualDay:    15,
	}
}

// Validate refuses settings the deadline arithmetic cannot work with.
func (s Settings) Validate() error {
	switch {
	case s.Taxpayer != Individual && s.Taxpayer != Corporation:
		return fmt.Errorf("taxpayer type %q is not \"individual\" or \"corporation\"", s.Taxpayer)
	case s.FiscalStartMonth < 1 || s.FiscalStartMonth > 12:
		return errors.New("the taxable year must start in a month from 1 to 12")
	case s.FurnishDays < 0 || s.FurnishDays > 120:
		return errors.New("days to furnish the certificate must be between 0 and 120")
	case s.AlertDays < 0 || s.AlertDays > 120:
		return errors.New("alert days must be between 0 and 120")
	case s.Tolerance < 0 || s.Tolerance > 100000:
		return errors.New("the rounding tolerance must be between ₱0 and ₱1,000")
	case !s.IndividualQ1.valid() || !s.IndividualQ2.valid() || !s.IndividualQ3.valid() || !s.IndividualAnnual.valid():
		return errors.New("each individual deadline needs a real month and day")
	case s.CorporateQuarterDays < 1 || s.CorporateQuarterDays > 180:
		return errors.New("days after the quarter for the corporate quarterly return must be between 1 and 180")
	case s.CorporateAnnualMonths < 1 || s.CorporateAnnualMonths > 12:
		return errors.New("the corporate annual return month must be between 1 and 12 months after year end")
	case s.CorporateAnnualDay < 1 || s.CorporateAnnualDay > 28:
		return errors.New("the corporate annual return day must be between 1 and 28")
	}
	if _, err := NormaliseTIN(s.TIN); err != nil {
		return err
	}
	return nil
}

// StartMonth is the first month of the taxable year actually in force.
func (s Settings) StartMonth() int {
	if s.Taxpayer == Individual || s.FiscalStartMonth < 1 || s.FiscalStartMonth > 12 {
		return 1
	}
	return s.FiscalStartMonth
}

// FurnishDue is the last day for the customer to furnish the certificate for a
// quarter.
func (s Settings) FurnishDue(p Period) Date {
	return p.End(s.StartMonth()).AddDays(s.FurnishDays)
}

// AnnualDue is the deadline of the annual return for a taxable year.
func (s Settings) AnnualDue(year int) Date {
	if s.Taxpayer == Individual {
		return NewDate(year+1, time.Month(s.IndividualAnnual.Month), s.IndividualAnnual.Day)
	}
	end := Period{Year: year, Quarter: 4}.End(s.StartMonth()).time()
	return NewDate(end.Year(), end.Month()+time.Month(s.CorporateAnnualMonths), s.CorporateAnnualDay)
}

// FilingDue is the deadline of the return a quarter's credit is first claimed
// in. There is no fourth-quarter return: the last quarter goes into the annual
// return.
//
// The date is the one the rule gives. When it lands on a weekend or holiday
// the BIR accepts the next working day; this tool does not move it, so what it
// shows is never later than the real deadline.
func (s Settings) FilingDue(p Period) Date {
	if p.Quarter == 4 {
		return s.AnnualDue(p.Year)
	}
	if s.Taxpayer == Individual {
		md := [...]MonthDay{s.IndividualQ1, s.IndividualQ2, s.IndividualQ3}[p.Quarter-1]
		return NewDate(p.Year, time.Month(md.Month), md.Day)
	}
	return p.End(s.StartMonth()).AddDays(s.CorporateQuarterDays)
}

// ReturnName names the return a quarter's credit is first claimed in.
func (s Settings) ReturnName(p Period) string {
	switch {
	case s.Taxpayer == Individual && p.Quarter == 4:
		return "annual return (BIR Form 1701 or 1701A)"
	case s.Taxpayer == Individual:
		return "quarterly return (BIR Form 1701Q)"
	case p.Quarter == 4:
		return "annual return (BIR Form 1702)"
	default:
		return "quarterly return (BIR Form 1702Q)"
	}
}

// RatePreset is a commonly met expanded withholding tax rate. They are offered
// as starting points only: the rate and the ATC printed on the certificate are
// what govern.
type RatePreset struct {
	Rate  Bps    `json:"rate"`
	Label string `json:"label"`
}

// RatePresets are indicative rates under section 2.57.2 of Revenue Regulations
// No. 2-98 as amended by Revenue Regulations No. 11-2018. Check current rules.
func RatePresets() []RatePreset {
	return []RatePreset{
		{Rate: 100, Label: "1% — goods sold to a top withholding agent"},
		{Rate: 200, Label: "2% — services to a top withholding agent; contractors"},
		{Rate: 500, Label: "5% — rent; professional fees, lower tier (individual)"},
		{Rate: 1000, Label: "10% — professional fees, higher tier (individual) or lower tier (non-individual)"},
		{Rate: 1500, Label: "15% — professional fees, higher tier (non-individual)"},
	}
}
