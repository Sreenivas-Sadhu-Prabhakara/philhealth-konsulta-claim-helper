package konsulta

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Centavos is an amount of Philippine pesos held as a whole number of
// centavos. A claim is money a clinic is owed, and money a clinic is owed is
// never a binary float: ₱1,234.56 has no exact representation in a float64,
// and a package of twenty services summed as floats does not add up to the
// figure the clinic typed in.
//
// Everything in this tool — every service amount, every claim total — is this
// type end to end, including in the JSON that is written to disk and exported.
type Centavos int64

// ParseAmount reads an amount a person typed, in pesos, with at most two
// decimal places, and converts it with integer arithmetic only.
//
// It accepts an empty string as nought, thousands separators, and a leading
// peso sign, because all three turn up when somebody copies a figure off an
// assessment. It refuses three decimal places rather than rounding them away:
// a third decimal in a peso amount means the person typed something they did
// not mean, and silently dropping it changes what they are claiming.
func ParseAmount(raw string) (Centavos, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "₱")
	text = strings.TrimPrefix(text, "PHP")
	text = strings.TrimPrefix(text, "Php")
	text = strings.ReplaceAll(strings.TrimSpace(text), ",", "")
	text = strings.ReplaceAll(text, " ", "")
	if text == "" {
		return 0, nil
	}

	negative := false
	switch text[0] {
	case '-':
		negative = true
		text = text[1:]
	case '+':
		text = text[1:]
	}
	if text == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}

	whole, fraction, hasFraction := strings.Cut(text, ".")
	if hasFraction && strings.Contains(fraction, ".") {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if whole == "" {
		whole = "0"
	}
	switch len(fraction) {
	case 0:
		fraction = "00"
	case 1:
		fraction += "0"
	case 2:
	default:
		return 0, fmt.Errorf("%q has more than two decimal places; a peso amount has at most two", raw)
	}

	var pesos int64
	for _, r := range whole {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		// Well below the int64 ceiling for any clinic's claim, and refused
		// here rather than silently wrapping into a negative amount.
		if pesos > (1<<62)/100 {
			return 0, fmt.Errorf("%q is larger than this tool will hold", raw)
		}
		pesos = pesos*10 + int64(r-'0')
	}
	var centavos int64
	for _, r := range fraction {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		centavos = centavos*10 + int64(r-'0')
	}

	total := pesos*100 + centavos
	if negative {
		total = -total
	}
	return Centavos(total), nil
}

// String renders the amount in pesos with two decimal places and no separators
// and no currency sign, which is the form ParseAmount reads back exactly.
func (c Centavos) String() string {
	sign := ""
	v := int64(c)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// MarshalJSON writes the amount as a JSON number of centavos — an integer, so
// no decoder anywhere can turn it into a float and back with a rounding error.
func (c Centavos) MarshalJSON() ([]byte, error) { return json.Marshal(int64(c)) }

// UnmarshalJSON reads a whole number of centavos, and refuses a fractional one
// rather than rounding it. Half a centavo in a data file is a sign the file was
// written by something that did its arithmetic in floats.
func (c *Centavos) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" {
		*c = 0
		return nil
	}
	if strings.ContainsAny(text, ".eE") {
		return errors.New("an amount must be a whole number of centavos, not a decimal")
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("could not read an amount from %s", text)
	}
	*c = Centavos(n)
	return nil
}

// SumAmounts adds amounts in centavos. Addition of int64 is exact, so the only
// thing worth guarding is the overflow that a pasted-in nonsense figure could
// cause, and ParseAmount has already refused anything that large.
func SumAmounts(values []Centavos) Centavos {
	var total Centavos
	for _, v := range values {
		total += v
	}
	return total
}
