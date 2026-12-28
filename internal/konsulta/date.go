package konsulta

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone.
//
// Every date in a Konsulta claim is a day written on a form — a birth date, the
// day a member registered with the facility, the day a service was rendered.
// A clock and a zone have no business near any of them: comparing two
// time.Time values parsed in different zones is the classic way to be a day out
// on a date of service, so the type carries only the three numbers.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// ISO is the only format this tool reads or writes: YYYY-MM-DD, which is what
// an <input type="date"> sends and what a spreadsheet sorts correctly.
//
// A date that does not arrive in this form is refused rather than guessed at.
// A claim is a submission about a person's care: a tool that quietly reads
// 03/04/2026 as one of the two days it could mean has normalised somebody's
// date of service into a different day.
const ISO = "2006-01-02"

// NewDate normalises as it builds. Callers handling anything a person typed use
// ParseDate, which refuses a day that does not exist in its month.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Time is the midnight UTC instant of the day, used only as the engine for date
// arithmetic. It never leaves this package as a time.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Zero reports whether the date was never set. "Not recorded" is a meaningful
// state here, and a distinct one from any real day: a profiling field nobody
// filled in is exactly what the completeness check exists to find.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String renders YYYY-MM-DD, or an empty string for a date never set.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format(ISO)
}

// AddDays is the date n calendar days later.
func (d Date) AddDays(n int) Date { return fromTime(d.Time().AddDate(0, 0, n)) }

// Before, After and Equal compare calendar days.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }
func (d Date) After(o Date) bool  { return d.Time().After(o.Time()) }
func (d Date) Equal(o Date) bool  { return d == o }

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist in its
// month, so 2026-02-30 and 2027-02-29 are errors rather than quietly becoming
// March. An empty string parses to the zero date without complaint, because
// "nothing recorded" is a legitimate answer from a form and the completeness
// check, not the parser, is what decides whether it is acceptable.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	// time.Parse normalises an impossible day instead of refusing it, so the
	// only reliable check is to format it back and compare.
	if t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date", raw)
	}
	return fromTime(t), nil
}

// MustParseDate is for tests and literals in this repository, where a bad date
// is a bug rather than bad input.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// MarshalJSON writes the ISO string, and the zero date as "" rather than a
// 0000-00-00 that no date input would accept.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts the ISO string, and an object with year, month and day
// for a data file written by an earlier build.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseDate(s)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var shape struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	if shape.Year == 0 && shape.Month == 0 && shape.Day == 0 {
		*d = Date{}
		return nil
	}
	*d = NewDate(shape.Year, shape.Month, shape.Day)
	return nil
}

// Today is the day on this machine, in this machine's own zone. The clinic's
// local day is the one a date of service is written against.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// DaysBetween counts whole days from a to b, negative when b is earlier. It is
// exact across February in a leap year because it works in days of UTC
// midnight, where every day is the same length.
func DaysBetween(a, b Date) int {
	if a.Zero() || b.Zero() {
		return 0
	}
	return int(b.Time().Sub(a.Time()).Hours() / 24)
}

// AgeOn is a person's age in whole years on a given day, which several
// profiling requirements are written against ("blood pressure for members
// aged 20 and over"). It is nought for an unknown birth date and for a birth
// date in the future, both of which the completeness check reports separately.
func AgeOn(birth, on Date) int {
	if birth.Zero() || on.Zero() || birth.After(on) {
		return 0
	}
	years := on.Year - birth.Year
	if on.Month < birth.Month || (on.Month == birth.Month && on.Day < birth.Day) {
		years--
	}
	if years < 0 {
		years = 0
	}
	return years
}
