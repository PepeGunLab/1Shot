// Package wire is how the packages of this library share what is no business of its users.
package wire

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// Keep puts an answer's own text beside what was read of it (oneshot sets it): see Quote.RawJSON.
var Keep func(answer any, text json.RawMessage)

// Some reads a part of an answer that need not be what it should: what cannot be read is nothing.
func Some[T any](b json.RawMessage) (v T) {
	var x T
	if json.Unmarshal(b, &x) != nil {
		return v
	}
	return x
}

// Asset knows the names people have for the network's own coin; everything else stays as it is.
func Asset(name string) string {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "GRAM", "TON", "TONCOIN", "NATIVE":
		return "native"
	}
	return name
}

// Further: a swap moves the price a per cent further than the quote before it, and more than three in all (basis points). Somebody has to have seen that.
func Further(now, before int) bool { return now > max(300, before+100) }

// unseen is what nobody sees: control characters, marks that turn the writing direction, zero-width and other invisible ones. (The very same list in the libraries for every language.)
var unseen = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x0000, 0x0008, 1}, {0x000e, 0x001f, 1}, {0x007f, 0x0084, 1}, {0x0086, 0x009f, 1}, {0x00ad, 0x00ad, 1}, {0x034f, 0x034f, 1}, {0x061c, 0x061c, 1}, {0x115f, 0x1160, 1}, {0x17b4, 0x17b5, 1}, {0x180b, 0x180f, 1},
		{0x200b, 0x200f, 1}, {0x202a, 0x202e, 1}, {0x2060, 0x206f, 1}, {0x3164, 0x3164, 1}, {0xfeff, 0xfeff, 1}, {0xffa0, 0xffa0, 1}, {0xfff0, 0xfffb, 1},
	},
	R32:         []unicode.Range32{{0x1bca0, 0x1bca3, 1}, {0x1d173, 0x1d17a, 1}, {0xe0000, 0xe0fff, 1}},
	LatinOffset: 5,
}

var spaces = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x0009, 0x000d, 1}, {0x0020, 0x0020, 1}, {0x0085, 0x0085, 1}, {0x00a0, 0x00a0, 1}, {0x1680, 0x1680, 1}, {0x2000, 0x200a, 1}, {0x2028, 0x2029, 1}, {0x202f, 0x202f, 1}, {0x205f, 0x205f, 1}, {0x3000, 0x3000, 1},
	},
	LatinOffset: 4,
}

// Fit makes a name fit for a sentence. Whoever makes a coin gives it any ticker, one with a line of its own in it too: one line, nothing hidden, 24 characters at the most.
func Fit(name string) string {
	s := strings.Join(strings.FieldsFunc(strings.Map(func(r rune) rune {
		if unicode.Is(unseen, r) {
			return -1
		}
		return r
	}, name), func(r rune) bool { return unicode.Is(spaces, r) }), " ")
	if l := []rune(s); len(l) > 24 {
		return strings.TrimRight(string(l[:23]), " ") + "…"
	}
	return s
}

// Ends are the two ends of an address, as people know it.
func Ends(address string) string {
	if len(address) > 12 {
		return address[:4] + "…" + address[len(address)-4:]
	}
	return address
}

// Word is what somebody typed, for a sentence: an address by its ends, anything else as Fit has it.
func Word(text string) string {
	raw, err := cell.Raw(text)
	if err != nil {
		return Fit(text)
	}
	if text = strings.TrimSpace(text); strings.Contains(text, ":") {
		text = cell.Contract(raw)
	}
	return Ends(text)
}
