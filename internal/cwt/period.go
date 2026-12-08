package cwt

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Date is a calendar day held as "YYYY-MM-DD", or "" when not given. ISO dates
// sort as text, so two Dates compare with < and > directly.
type Date string

const isoLayout = "2006-01-02"

// ParseDate reads YYYY-MM-DD, or MM/DD/YYYY as Form 2307 prints its periods.
// An empty string is the zero Date, not an error.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	layout := isoLayout
	if strings.Contains(s, "/") {
		layout = "1/2/2006"
	}
	t, err := time.Parse(layout, s)
	if err != nil || t.Year() < 1990 || t.Year() > 2200 {
		return "", fmt.Errorf("%q is not a date; use YYYY-MM-DD, or MM/DD/YYYY as printed on the form", raw)
	}
	return Date(t.Format(isoLayout)), nil
}

// NewDate builds a Date; month and day overflow normalise as time.Date does.
func NewDate(year int, month time.Month, day int) Date {
	return Date(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Format(isoLayout))
}

// Today is the local calendar day.
func Today() Date { return Date(time.Now().Format(isoLayout)) }

// Zero reports whether no date was given.
func (d Date) Zero() bool { return d == "" }

func (d Date) time() time.Time {
	t, _ := time.Parse(isoLayout, string(d))
	return t
}

// AddDays moves the date by n calendar days.
func (d Date) AddDays(n int) Date { return Date(d.time().AddDate(0, 0, n).Format(isoLayout)) }

// DaysUntil is the number of days from d to other; negative when other is past.
func (d Date) DaysUntil(other Date) int {
	return int(other.time().Sub(d.time()).Hours() / 24)
}

// Long renders the date for a letter: "15 May 2026".
func (d Date) Long() string {
	if d.Zero() {
		return ""
	}
	return d.time().Format("2 January 2006")
}

// Period is one quarter of the taxpayer's own taxable year. Year is the
// calendar year for a calendar-year taxpayer and the year the fiscal year ends
// in otherwise, which is how a fiscal year is normally named.
type Period struct {
	Year    int `json:"year"`
	Quarter int `json:"quarter"`
}

// PeriodOf is the quarter a date falls in for a taxable year that starts in
// startMonth (1 for a calendar year).
func PeriodOf(d Date, startMonth int) Period {
	t := d.time()
	month := int(t.Month())
	startYear := t.Year()
	if month < startMonth {
		startYear--
	}
	year := startYear
	if startMonth != 1 {
		year++
	}
	return Period{Year: year, Quarter: (month-startMonth+12)%12/3 + 1}
}

// Start is the first day of the quarter.
func (p Period) Start(startMonth int) Date {
	startYear := p.Year
	if startMonth != 1 {
		startYear--
	}
	return NewDate(startYear, time.Month(startMonth+3*(p.Quarter-1)), 1)
}

// End is the last day of the quarter.
func (p Period) End(startMonth int) Date { return p.Next().Start(startMonth).AddDays(-1) }

// Next is the following quarter.
func (p Period) Next() Period {
	if p.Quarter == 4 {
		return Period{Year: p.Year + 1, Quarter: 1}
	}
	return Period{Year: p.Year, Quarter: p.Quarter + 1}
}

// Prev is the preceding quarter.
func (p Period) Prev() Period {
	if p.Quarter == 1 {
		return Period{Year: p.Year - 1, Quarter: 4}
	}
	return Period{Year: p.Year, Quarter: p.Quarter - 1}
}

// Less orders periods chronologically.
func (p Period) Less(o Period) bool {
	return p.Year < o.Year || (p.Year == o.Year && p.Quarter < o.Quarter)
}

// Key is a stable identifier: "2026-Q1".
func (p Period) Key() string { return strconv.Itoa(p.Year) + "-Q" + strconv.Itoa(p.Quarter) }

// Label names the quarter for a person: "Q1 2026 (Jan–Mar)" or, for a fiscal
// year, "Q1 FY2027 (Apr 2026–Jun 2026)".
func (p Period) Label(startMonth int) string {
	s, e := p.Start(startMonth).time(), p.End(startMonth).time()
	if startMonth == 1 {
		return fmt.Sprintf("Q%d %d (%s–%s)", p.Quarter, p.Year, s.Format("Jan"), e.Format("Jan"))
	}
	return fmt.Sprintf("Q%d FY%d (%s–%s)", p.Quarter, p.Year, s.Format("Jan 2006"), e.Format("Jan 2006"))
}
