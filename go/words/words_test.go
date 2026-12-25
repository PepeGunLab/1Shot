package words_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/words"
)

func ExampleExplain() {
	err := &oneshot.Error{Code: oneshot.CodeAmountTooSmall, Details: map[string]any{"minNano": "100000000"}}
	fmt.Println(words.Explain(err, "en")[0])
	fmt.Println(words.Explain(oneshot.StatusExpired, "ru")[0])
	// Output:
	// The smallest swap here is 0.1 GRAM.
	// Не подписано вовремя, ничего не отправлено.
}

// Whatever it is given, there is a word for a person; what they are is judged by the cases all libraries share (words_test.go of the library itself).
func TestExplain(t *testing.T) {
	quote := oneshot.Quote{Side: oneshot.SideBuy, Warnings: []string{oneshot.WarnTaxed, "a new one", oneshot.WarnTaxed}}
	track := oneshot.Track{Status: oneshot.StatusSuccess, Received: []oneshot.Received{{Symbol: "X", Amount: "", Exact: true}}}
	result := oneshot.SwapResult{Status: oneshot.StatusFailed}
	build := oneshot.Build{PriceImpactBps: 1234, Warnings: []string{oneshot.WarnHighPriceImpact, oneshot.WarnRouteChanged}}
	taxed := "This token takes a tax. It is in the numbers already."
	for _, x := range []struct {
		of   any
		lang string
		want []string
	}{
		{oneshot.StatusSuccess, "", []string{"Done."}}, {"success", "ru-RU", []string{"Готово."}}, {"success", "RU", []string{"Готово."}}, {"success", "de", []string{"Done."}}, {"constructor", "ru", []string{"constructor"}},
		{oneshot.CodeRejected, "en", []string{"Cancelled in the wallet. Nothing was sent."}}, {fmt.Errorf("mine: %w", oneshot.CodeRejected), "en", []string{"Cancelled in the wallet. Nothing was sent."}},
		{fmt.Errorf("mine: %w", &oneshot.Error{Code: oneshot.CodeAborted, Details: map[string]any{"trackId": "t"}}), "en", []string{"The swap may have gone out. Look in the wallet before trying again."}},
		{&oneshot.Error{Code: oneshot.CodeUnavailable, Reason: "graduated"}, "en", []string{"The token has just left its launchpad, its pool is opening. Try again in a few seconds."}},
		{&oneshot.Error{Code: oneshot.CodeUnknownToken, Details: map[string]any{"text": "A", "close": []string{"B", "C"}}}, "en", []string{"There is no token A. Close ones: B, C."}},
		{errors.New("x"), "en", []string{"It did not work."}}, {nil, "en", nil}, {5, "en", []string{"5"}},
		{quote, "en", []string{taxed, "a new one"}}, {&quote, "en", []string{taxed, "a new one"}}, {track, "en", []string{"Done."}}, {&track, "en", []string{"Done."}},
		{result, "en", []string{"The wallet did not send the swap. Most often there is too little GRAM in it."}}, {&result, "en", []string{"The wallet did not send the swap. Most often there is too little GRAM in it."}},
		{build, "en", []string{"This swap itself moves the price by 12.34%. A smaller amount gets a better rate.", "A better route was found since the price was shown. No less comes than was promised."}},
		{&build, "ru", []string{"Сам обмен сдвинет цену на 12.34%. На меньшую сумму курс будет лучше.", words.Explain("route_changed", "ru")[0]}},
	} {
		if got := words.Explain(x.of, x.lang); !slices.Equal(got, x.want) {
			t.Errorf("%T in %q: %q, not %q", x.of, x.lang, got, x.want)
		}
	}
}

// Every sentence stands in both languages with the same numbers in it, and has a form that needs none.
func TestTheSentences(t *testing.T) {
	b, err := os.ReadFile("words.json")
	if err != nil {
		t.Fatal(err)
	}
	if common, err := os.ReadFile("../../words/words.json"); err == nil && string(common) != string(b) {
		t.Error("words.json is not the one all libraries share: node sdk/words/copy.mjs")
	}
	var all map[string]map[string]map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	holes := func(s any) string {
		l := regexp.MustCompile(`\{\w+\}`).FindAllString(s.(string), -1)
		slices.Sort(l)
		return strings.Join(l, "")
	}
	list := func(x any) []any {
		if l, is := x.([]any); is {
			return l
		}
		return []any{x}
	}
	n := 0
	for group, words := range all {
		for name, w := range words {
			en, ru := list(w["en"]), list(w["ru"])
			fine := len(w) == 2 && len(en) == len(ru) && holes(en[len(en)-1]) == ""
			for i := range en {
				fine = fine && i < len(ru) && holes(en[i]) == holes(ru[i])
			}
			if n++; !fine {
				t.Errorf("%s.%s: %q", group, name, w)
			}
		}
	}
	if n < 70 {
		t.Errorf("%d sentences", n)
	}
}
