package konsulta

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		want  Date
		isErr bool
	}{
		{name: "nothing recorded", raw: "", want: Date{}},
		{name: "an ordinary day", raw: "2026-03-04", want: NewDate(2026, time.March, 4)},
		{name: "a leap day that exists", raw: "2028-02-29", want: NewDate(2028, time.February, 29)},
		{name: "space around it", raw: " 2026-03-04 ", want: NewDate(2026, time.March, 4)},
		{name: "a leap day that does not exist", raw: "2027-02-29", isErr: true},
		{name: "the thirtieth of February", raw: "2026-02-30", isErr: true},
		{name: "day and month the wrong way round", raw: "04-03-2026", isErr: true},
		{name: "slashes", raw: "2026/03/04", isErr: true},
		{name: "a month that is not one", raw: "2026-13-01", isErr: true},
		{name: "not a date at all", raw: "last Tuesday", isErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseDate(c.raw)
			if c.isErr {
				if err == nil {
					t.Fatalf("ParseDate(%q) = %s, wanted an error", c.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDate(%q): %v", c.raw, err)
			}
			if got != c.want {
				t.Fatalf("ParseDate(%q) = %s, want %s", c.raw, got, c.want)
			}
		})
	}
}

func TestDateJSONRoundTrip(t *testing.T) {
	for _, raw := range []string{"", "2026-03-04", "1954-12-31"} {
		d := MustParseDate(raw)
		encoded, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var back Date
		if err := json.Unmarshal(encoded, &back); err != nil {
			t.Fatalf("unmarshalling %s: %v", encoded, err)
		}
		if back != d {
			t.Fatalf("%q went out as %s and came back as %s", raw, encoded, back)
		}
		if back.String() != raw {
			t.Fatalf("%q round-tripped to %q", raw, back.String())
		}
	}
}

func TestAgeOn(t *testing.T) {
	cases := []struct {
		name  string
		birth string
		on    string
		want  int
	}{
		{name: "the day before a birthday", birth: "2006-03-05", on: "2026-03-04", want: 19},
		{name: "on the birthday", birth: "2006-03-04", on: "2026-03-04", want: 20},
		{name: "the day after", birth: "2006-03-03", on: "2026-03-04", want: 20},
		{name: "born on a leap day, checked in a common year", birth: "2008-02-29", on: "2026-02-28", want: 17},
		{name: "born on a leap day, the day after", birth: "2008-02-29", on: "2026-03-01", want: 18},
		{name: "a newborn", birth: "2026-03-04", on: "2026-03-04", want: 0},
		{name: "no birth date recorded", birth: "", on: "2026-03-04", want: 0},
		{name: "a birth date in the future is nought, not negative", birth: "2030-01-01", on: "2026-03-04", want: 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := AgeOn(MustParseDate(c.birth), MustParseDate(c.on)); got != c.want {
				t.Fatalf("AgeOn(%q, %q) = %d, want %d", c.birth, c.on, got, c.want)
			}
		})
	}
}

func TestDaysBetweenCrossesFebruary(t *testing.T) {
	if got := DaysBetween(MustParseDate("2028-02-27"), MustParseDate("2028-03-01")); got != 3 {
		t.Fatalf("across a leap February = %d days, want 3", got)
	}
	if got := DaysBetween(MustParseDate("2027-02-27"), MustParseDate("2027-03-01")); got != 2 {
		t.Fatalf("across a common February = %d days, want 2", got)
	}
	if got := DaysBetween(MustParseDate("2026-03-04"), MustParseDate("2026-03-01")); got != -3 {
		t.Fatalf("backwards = %d days, want -3", got)
	}
}
