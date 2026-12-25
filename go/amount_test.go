package oneshot

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"
)

func TestParseUnits(t *testing.T) {
	for _, x := range []struct {
		text     string
		decimals int
		want     Amount
	}{{"12.5", 9, "12500000000"}, {"0.000000001", 9, "1"}, {"1.50", 6, "1500000"}, {"5", 0, "5"}, {"5.", 9, "5000000000"}, {"007", 0, "7"}, {" 10 ", 9, "10000000000"}, {"0", 9, "0"}, {"0.0", 2, "0"}, {"1.000", 0, "1"}} {
		if got, err := ParseUnits(x.text, x.decimals); err != nil || got != x.want {
			t.Errorf("%q with %d decimals: %q %v, not %q", x.text, x.decimals, got, err, x.want)
		}
	}
	for _, x := range []struct {
		text     string
		decimals int
	}{{"1.0000000001", 9}, {"1e9", 9}, {"-1", 9}, {"+1", 9}, {"", 9}, {".", 9}, {".5", 9}, {"1,5", 9}, {"1.2.3", 9}, {"0x10", 9}, {"1 000", 9}, {"١", 9}, {"1", -1}, {"1", 256}} {
		if got, err := ParseUnits(x.text, x.decimals); !errors.Is(err, CodeInvalidRequest) || got != "" {
			t.Errorf("%q with %d decimals is taken as %q (%v)", x.text, x.decimals, got, err)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("MustParseUnits takes anything")
		}
	}()
	MustParseUnits("ten", 9)
}

func TestFormatUnits(t *testing.T) {
	for _, x := range []struct {
		units    Amount
		decimals int
		digits   []int
		want     string
	}{
		{"12500000000", 9, nil, "12.5"}, {"1", 9, nil, "0.000000001"}, {"-1500000", 6, nil, "-1.5"}, {"5", 0, nil, "5"}, {"0", 9, nil, "0"}, {"10000000000", 9, nil, "10"},
		{"123456789", 9, []int{2}, "0.12"}, {"-1", 9, []int{2}, "0"}, {"1999999999", 9, []int{0}, "1"}, {"1999999999", 9, []int{-3}, "1"}, {"1500000000", 9, []int{20}, "1.5"},
		{"", 9, nil, ""}, {"1.5", 9, nil, ""}, {"ten", 9, nil, ""}, {"--1", 9, nil, ""}, {"5", 300, nil, ""},
	} {
		if got := FormatUnits(x.units, x.decimals, x.digits...); got != x.want {
			t.Errorf("%q with %d decimals %v: %q, not %q", x.units, x.decimals, x.digits, got, x.want)
		}
	}
}

func TestAmount(t *testing.T) {
	if n := Amount("12").Int(); n.Cmp(big.NewInt(12)) != 0 || AmountOf(n.Lsh(n, 100)) != "15211807202738752817960438464512" {
		t.Error("a number and back")
	}
	for _, a := range []Amount{"", "1.5", "0x1", "-"} {
		if a.Int() != nil {
			t.Errorf("%q is a number", a)
		}
	}
	var x struct{ A, B, C Amount }
	if err := json.Unmarshal([]byte(`{"A": "7", "B": null}`), &x); err != nil || x.A != "7" || x.B != "" || x.C != "" {
		t.Errorf("%+v %v", x, err)
	}
	if b, err := json.Marshal(x); err != nil || string(b) != `{"A":"7","B":null,"C":null}` {
		t.Errorf("%s %v", b, err)
	}
	for _, bad := range []string{`{"A": 7}`, `{"A": 1.5}`, `{"A": "1.5"}`, `{"A": "-1"}`, `{"A": ""}`, `{"A": "12345678901234567890123456789012345678901"}`, `{"A": true}`} {
		if json.Unmarshal([]byte(bad), &x) == nil {
			t.Errorf("%s is taken", bad)
		}
	}
}

func TestText(t *testing.T) {
	nine := 9
	coin := AssetInfo{Asset: testRaw, Symbol: "DUST", Decimals: &nine}
	for _, x := range []struct {
		of     Coin
		n      Amount
		digits []int
		want   string
	}{
		{coin, "4123456789012", nil, "4 123.45 DUST"}, {coin, "4123456789012", []int{6}, "4 123.456789 DUST"}, {coin, "4123456789012", []int{-1}, "4 123 DUST"}, {coin, "-4123456789012", nil, "-4 123.45 DUST"}, {coin, "-1", []int{2}, "0 DUST"}, {coin, "", nil, ""}, {coin, "ten", nil, ""},
		{AssetInfo{Asset: GRAM}, "1500000000", nil, "1.5 GRAM"}, {AssetInfo{Symbol: "DUST"}, "41", nil, "41 units of DUST"}, {AssetInfo{}, "41", nil, "41 units of ?"}, {AssetInfo{Asset: "coin"}, "41", nil, "41 units of coin"},
		{AssetInfo{Asset: testRaw}, "41", nil, "41 units of EQBl…CALE"}, {Received{Asset: testRaw, Decimals: &nine}, "1", nil, "0.000000001 EQBl…CALE"},
		{Token{Address: testRaw, Friendly: testCoin}, "7", nil, "7 units of EQBl…CALE"}, {&Token{Symbol: "X", Decimals: &nine}, "1234567890123456", nil, "1 234 567.89 X"}, {Stop{Asset: testRaw, Symbol: "USD₮", Decimals: &nine}, "6950000000", nil, "6.95 USD₮"},
	} {
		if !strings.Contains(x.want, "units of") { // (a number and its coin stay on one line)
			x.want = strings.ReplaceAll(x.want, " ", "\u00a0")
		}
		if got := FormatAmount(x.n, x.of, x.digits...); got != x.want {
			t.Errorf("%q, not %q", got, x.want)
		}
	}
	if got := coin.Text("1500000000") + (Token{Symbol: "T", Decimals: &nine}).Text("1500000000", 0) + (Stop{Symbol: "S", Decimals: &nine}).Text("5") + (Received{Asset: GRAM, Amount: "2000000000"}).Text(); got != "1.5\u00a0DUST1\u00a0T0.000000005\u00a0S2\u00a0GRAM" {
		t.Errorf("%q", got)
	}
}

func TestGram(t *testing.T) {
	if a, err := ParseGram("12.5"); err != nil || a != "12500000000" || MustParseGram("0.000000001") != "1" || FormatGram(a) != "12.5" || FormatGram("1234567890", 2) != "1.23" {
		t.Error(a, err)
	}
	if _, err := ParseGram("0.0000000001"); codeOf(err) != CodeInvalidRequest {
		t.Error(err)
	}
	defer func() {
		if recover() == nil {
			t.Error("a number that is none")
		}
	}()
	MustParseGram("ten")
}
