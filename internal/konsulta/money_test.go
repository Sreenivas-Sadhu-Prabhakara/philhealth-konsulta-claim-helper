package konsulta

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseAmount(t *testing.T) {
	cases := []struct {
		name  string
		raw   string
		want  Centavos
		isErr bool
	}{
		{name: "nothing typed is nought", raw: "", want: 0},
		{name: "whole pesos", raw: "500", want: 50000},
		{name: "pesos and centavos", raw: "1234.56", want: 123456},
		{name: "one decimal place is tens of centavos", raw: "10.5", want: 1050},
		{name: "a trailing point is whole pesos", raw: "10.", want: 1000},
		{name: "centavos only", raw: ".75", want: 75},
		{name: "thousands separators as pasted off an assessment", raw: "1,234,567.89", want: 123456789},
		{name: "a peso sign", raw: "₱250.00", want: 25000},
		{name: "PHP prefix", raw: "PHP 99.99", want: 9999},
		{name: "surrounding space", raw: "  42.10  ", want: 4210},
		{name: "a negative figure, for a correction", raw: "-30.25", want: -3025},
		{name: "the classic float rounding case is exact", raw: "0.07", want: 7},
		{name: "a figure a float cannot hold exactly", raw: "0.1", want: 10},
		{name: "three decimal places are refused, not rounded", raw: "10.125", isErr: true},
		{name: "two decimal points", raw: "1.2.3", isErr: true},
		{name: "letters", raw: "five hundred", isErr: true},
		{name: "just a sign", raw: "-", isErr: true},
		{name: "a figure far larger than any claim", raw: "99999999999999999999", isErr: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseAmount(c.raw)
			if c.isErr {
				if err == nil {
					t.Fatalf("ParseAmount(%q) = %d, wanted an error", c.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAmount(%q): %v", c.raw, err)
			}
			if got != c.want {
				t.Fatalf("ParseAmount(%q) = %d centavos, want %d", c.raw, got, c.want)
			}
		})
	}
}

func TestAmountStringRoundTrips(t *testing.T) {
	for _, raw := range []string{"0", "0.01", "0.1", "1234.56", "-30.25", "999999.99"} {
		parsed, err := ParseAmount(raw)
		if err != nil {
			t.Fatalf("ParseAmount(%q): %v", raw, err)
		}
		again, err := ParseAmount(parsed.String())
		if err != nil {
			t.Fatalf("ParseAmount(%q): %v", parsed.String(), err)
		}
		if again != parsed {
			t.Fatalf("%q printed as %q and read back as %d, not %d", raw, parsed.String(), again, parsed)
		}
	}
}

func TestAmountIsIntegerCentavosInJSON(t *testing.T) {
	raw, err := json.Marshal(Centavos(123456))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "123456" {
		t.Fatalf("an amount encoded as %s; it must be a whole number of centavos", raw)
	}

	var back Centavos
	if err := json.Unmarshal([]byte("123456"), &back); err != nil {
		t.Fatal(err)
	}
	if back != 123456 {
		t.Fatalf("read back %d, want 123456", back)
	}

	// A decimal in the data file means something did its arithmetic in
	// floats; it is refused rather than rounded into place.
	if err := json.Unmarshal([]byte("1234.56"), &back); err == nil {
		t.Fatal("a fractional centavo was accepted; it must be refused")
	} else if !strings.Contains(err.Error(), "whole number of centavos") {
		t.Fatalf("unhelpful error: %v", err)
	}
}

func TestSumAmountsIsExact(t *testing.T) {
	// Ten amounts that a float64 sum famously gets wrong.
	var amounts []Centavos
	for i := 0; i < 10; i++ {
		amounts = append(amounts, 10) // ₱0.10 each
	}
	if got := SumAmounts(amounts); got != 100 {
		t.Fatalf("ten lots of ten centavos summed to %d, want 100", got)
	}
	if got := SumAmounts(nil); got != 0 {
		t.Fatalf("an empty claim summed to %d, want 0", got)
	}
}
