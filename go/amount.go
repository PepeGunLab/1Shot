package oneshot

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// GRAM is the network's own coin, as the API names it.
const GRAM = "native"

// GramDecimals is how many decimals GRAM has.
const GramDecimals = 9

// Amount is a whole number of a coin's smallest unit, written out: "10000000000" is 10 GRAM, whose smallest unit is a billionth.
//
// It is what the API sends and takes. There is no way to give it a float: 0.1 + 0.2 is not 0.3, and an amount of money is never "about" something. [ParseUnits] makes one of what a person types,
// [FormatUnits] writes one for a person, [Amount.Int] gives the number to count with, [AmountOf] takes it back.
//
// The empty Amount means that nothing was told. An amount that could not be read is never told as zero.
type Amount string

// AmountOf writes a number out as an Amount.
func AmountOf(n *big.Int) Amount { return Amount(n.String()) }

// Int is the amount as a number to count with. It is nil when the text is no whole number, and for the empty Amount; an amount the API gave always is one.
func (a Amount) Int() *big.Int {
	if !whole(strings.TrimPrefix(string(a), "-")) {
		return nil
	}
	n, _ := new(big.Int).SetString(string(a), 10)
	return n
}

// MarshalJSON writes null when nothing was told, as the API does.
func (a Amount) MarshalJSON() ([]byte, error) {
	if a == "" {
		return []byte("null"), nil
	}
	return json.Marshal(string(a))
}

// UnmarshalJSON takes what the API sends, a string of digits or null, and nothing else.
func (a *Amount) UnmarshalJSON(b []byte) error {
	var s *string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*a = ""
	if s != nil {
		if len(*s) > 40 || !whole(*s) {
			return fmt.Errorf("an amount that is no whole number: %.60q", *s)
		}
		*a = Amount(*s)
	}
	return nil
}

// whole: digits, at least one.
func whole(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// spendable: what the API takes as an amount to swap, a whole number above zero.
func (a Amount) spendable() bool {
	return len(a) <= 40 && whole(string(a)) && strings.Trim(string(a), "0") != ""
}

// ParseUnits puts a person's number into a coin's smallest unit, exactly: ParseUnits("12.5", 9) is "12500000000". More decimals than the coin has is an error, not a rounding; so is anything that is not a plain
// decimal number ("1e9", "1,5", "-1").
func ParseUnits(s string, decimals int) (Amount, error) {
	bad := func(format string, a ...any) (Amount, error) {
		return "", &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf(format, a...)}
	}
	if decimals < 0 || decimals > 255 {
		return bad("decimals are a whole number from 0 to 255, not %d", decimals)
	}
	units, part, _ := strings.Cut(strings.TrimSpace(s), ".")
	if len(units)+len(part) > 300 || !whole(units) || part != "" && !whole(part) {
		return bad("not a plain decimal number: %.60q", s)
	}
	part = strings.TrimRight(part, "0")
	if len(part) > decimals {
		return bad("%.60q has more than %d decimals", s, decimals)
	}
	units = strings.TrimLeft(units+part+strings.Repeat("0", decimals-len(part)), "0")
	if units == "" {
		units = "0"
	}
	return Amount(units), nil
}

// MustParseUnits is [ParseUnits] for a number that stands in your code: it panics when that is none.
func MustParseUnits(s string, decimals int) Amount {
	a, err := ParseUnits(s, decimals)
	if err != nil {
		panic(err)
	}
	return a
}

// ParseGram is [ParseUnits] for GRAM: ParseGram("12.5") is "12500000000".
func ParseGram(s string) (Amount, error) { return ParseUnits(s, GramDecimals) }

// MustParseGram is [ParseGram] for a number that stands in your code: it panics when that is none.
func MustParseGram(s string) Amount { return MustParseUnits(s, GramDecimals) }

// FormatGram is [FormatUnits] for GRAM, the number alone: FormatGram("12500000000") is "12.5".
func FormatGram(a Amount, digits ...int) string { return FormatUnits(a, GramDecimals, digits...) }

// FormatUnits writes an amount for a person: FormatUnits("12500000000", 9) is "12.5". With digits it shows at most so many decimals, cut off, never rounded up: FormatUnits("123456789", 9, 2) is "0.12".
//
// It gives "" for an amount that was not told or is no whole number, so that nothing false is ever shown.
func FormatUnits(a Amount, decimals int, digits ...int) string {
	n := a.Int()
	if n == nil || decimals < 0 || decimals > 255 {
		return ""
	}
	s := new(big.Int).Abs(n).String()
	if len(s) <= decimals {
		s = strings.Repeat("0", decimals-len(s)+1) + s
	}
	units, part := s[:len(s)-decimals], s[len(s)-decimals:]
	if len(digits) > 0 {
		part = part[:min(len(part), max(0, digits[0]))]
	}
	if part = strings.TrimRight(part, "0"); part != "" {
		units += "." + part
	}
	if n.Sign() < 0 && units != "0" {
		units = "-" + units
	}
	return units
}

// WorthGram says about how many GRAM a sale of so many units of a coin would bring now, to show what a wallet's coins are worth. known is false when nobody knows its price or its decimals.
//
// A pool gives no more than it holds, so it is less than the amount times [Token.PriceGram], much less for a holding as large as the pool. The coin's own tax is taken off, and one that cannot be sold is worth 0.
// It is a number to show: a trade asks for a quote.
func WorthGram(a Amount, t *Token) (gram float64, known bool) {
	if t.Address == GRAM {
		gram, err := strconv.ParseFloat(FormatGram(a), 64)
		return gram, err == nil
	}
	if t.Check.Verdict == "honeypot" {
		return 0, true
	}
	if t.Decimals == nil || t.PriceGram == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(FormatUnits(a, *t.Decimals), 64)
	if err != nil {
		return 0, false
	}
	tax := 0
	if t.Check.SellTaxBps != nil {
		tax = *t.Check.SellTaxBps
	}
	deep, err := strconv.ParseFloat(string(t.GramLiquidityNano), 64)
	all := n * *t.PriceGram * (1 - float64(tax)/10_000)
	if deep /= 1e9; err != nil || all <= 0 || deep <= 0 {
		return 0, true
	}
	return all / (1 + all/deep), true
}
