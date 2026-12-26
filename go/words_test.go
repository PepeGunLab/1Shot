package oneshot_test

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"slices"
	"testing"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/words"
)

// What a person is told is the same in the libraries for every language, letter by letter.
func TestWordsForPeople(t *testing.T) {
	b, err := os.ReadFile("../fixtures/words.json")
	if err != nil {
		t.Skip("the recorded sentences are not here: they live beside the libraries, not in this module")
	}
	var all struct {
		Explain []struct {
			What, Name string
			In         json.RawMessage
			Quote      *oneshot.Quote
			Before     *oneshot.Quote
			SignError  *string
			EN, RU     []string
		}
		Amounts []struct {
			Units  oneshot.Amount
			Of     json.RawMessage
			Digits *int
			Text   string
		}
		Names []struct{ In, Out, Why string }
		Worth []struct {
			Units oneshot.Amount
			Coin  oneshot.Token
			Gram  *float64
			Why   string
		}
	}
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	if len(all.Explain) < 70 || len(all.Amounts) < 21 || len(all.Names) < 24 || len(all.Worth) < 12 {
		t.Errorf("%d sentences, %d amounts, %d names, %d holdings", len(all.Explain), len(all.Amounts), len(all.Names), len(all.Worth))
	}
	for _, c := range all.Worth {
		if gram, known := oneshot.WorthGram(c.Units, &c.Coin); known != (c.Gram != nil) || known && math.Abs(gram-*c.Gram) > 1e-12*math.Abs(*c.Gram) {
			t.Errorf("%s: %v %v", c.Why, gram, known)
		}
	}
	for _, c := range all.Explain {
		read := func(to any) {
			if err := json.Unmarshal(c.In, to); err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
		}
		var x any
		switch c.What {
		case "quote":
			q := new(oneshot.Quote)
			read(q)
			x = q
		case "track":
			var one oneshot.Track
			read(&one)
			x = one
		case "result":
			one := new(oneshot.Track)
			read(one)
			r := &oneshot.SwapResult{Status: one.Status, Received: one.Received, Returned: one.Returned, Net: oneshot.Kept(one.Received, c.Quote), Quote: c.Quote, Track: one}
			if c.SignError != nil && *c.SignError == "" {
				r.SignError = errors.New("x")
			} else if c.SignError != nil {
				r.SignError = &oneshot.Error{Code: oneshot.Code(*c.SignError)}
			}
			x = r
		case "code":
			var s string
			read(&s)
			x = s
		case "error":
			var e struct {
				Code    oneshot.Code
				Status  int
				Message string
				Details map[string]any
			}
			read(&e)
			if q, there := e.Details["quote"]; there {
				b, _ := json.Marshal(q)
				one := new(oneshot.Quote)
				if err := json.Unmarshal(b, one); err != nil {
					t.Fatal(err)
				}
				e.Details["quote"] = one
			}
			x = &oneshot.Error{Code: e.Code, Status: e.Status, Message: e.Message, Details: e.Details}
		default:
			t.Errorf("a new kind: %s", c.What)
			continue
		}
		for lang, want := range map[string][]string{"en": c.EN, "ru": c.RU} {
			if got := words.Explain(x, lang, c.Before); !slices.Equal(got, want) {
				t.Errorf("%s in %s:\n %q\n not\n %q", c.Name, lang, got, want)
			}
		}
	}
	// names that strangers gave their coins: one line, nothing hidden, 24 characters at the most
	for _, c := range all.Names {
		want := c.Out
		if want == "" { // (no name: the ends of its address)
			want = "EQBl…CALE"
		}
		if got := oneshot.NameOf(oneshot.AssetInfo{Asset: "0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208", Symbol: c.In}); got != want || len([]rune(got)) > 24 {
			t.Errorf("%s: %q, not %q", c.Why, got, want)
		}
	}
	if got := oneshot.NameOf(oneshot.AssetInfo{Asset: oneshot.GRAM, Symbol: "x\ny"}) + oneshot.NameOf(oneshot.AssetInfo{}); got != "GRAM?" {
		t.Error(got)
	}
	for _, c := range all.Amounts {
		of := oneshot.AssetInfo{Asset: oneshot.GRAM} // (the texts among them are names of GRAM)
		if c.Of[0] == '{' {
			of = oneshot.AssetInfo{}
			if err := json.Unmarshal(c.Of, &of); err != nil {
				t.Fatal(err)
			}
		}
		var digits []int
		if c.Digits != nil {
			digits = append(digits, *c.Digits)
		}
		if got := oneshot.FormatAmount(c.Units, of, digits...); got != c.Text {
			t.Errorf("%s of %s: %q, not %q", c.Units, c.Of, got, c.Text)
		}
	}
}
