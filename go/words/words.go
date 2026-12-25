// Package words has sentences for people, in English and in Russian: what to tell them of a quote before they agree to it, of an error, of how a swap ended.
//
//	words.Explain(quote, "ru") // every risk and every warning, a sentence each; none when there is nothing to know
//	words.Explain(quote, "ru", before) // … and first of all how the price has changed since the quote before it
//	words.Explain(err, "ru")   // Самый маленький обмен здесь 0.1 GRAM.
//	words.Explain(res, "ru")   // Готово: 1 208.4 NOT.
//
// What nobody has words for comes back as it is, never as nothing. Names of coins are strangers' words: they stand in a sentence as [oneshot.NameOf] has them.
package words

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/internal/wire"
)

// The sentences are the same in the libraries for every language.
//
//go:embed words.json
var file []byte

// forms of one sentence: the first one with all its numbers in it, the last one with none.
type forms []string

func (f *forms) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, (*[]string)(f)) == nil {
		return nil
	}
	*f = make(forms, 1)
	return json.Unmarshal(b, &(*f)[0])
}

type sentences map[string]map[string]forms // by what they are about, and by language

var all = sync.OnceValue(func() (w struct{ Risks, Warnings, Errors, Ends sentences }) {
	if err := json.Unmarshal(file, &w); err != nil {
		panic(fmt.Sprintf("words: words.json: %v", err))
	}
	return w
})

// Explain tells in sentences what x is to a person: of a [oneshot.Quote] or a [oneshot.Build] every risk and every warning, of an error what went wrong, of a [oneshot.SwapResult] or a [oneshot.Track] how it ended, of a bare word of
// the API (a [oneshot.Code], a [oneshot.Status], a warning) what it means. x may be a pointer or not. lang is "ru" for Russian, "ru-RU" too; everything else is English.
//
// Of an error it also says whether anything was sent: after the wallet was asked, a swap may have gone out ([oneshot.Error.TrackID]).
//
// before is the quote a person saw last, the second one [oneshot.SwapParams].Confirm gets: then the first sentence says how the price has changed since. nil says nothing.
func Explain(x any, lang string, before ...*oneshot.Quote) []string {
	if strings.HasPrefix(strings.ToLower(lang), "ru") {
		lang = "ru"
	} else {
		lang = "en"
	}
	var last *oneshot.Quote
	if len(before) > 0 {
		last = before[0]
	}
	switch x := x.(type) {
	case nil:
		return nil
	case string:
		return []string{word(x, lang)}
	case oneshot.Code:
		return []string{word(string(x), lang)}
	case oneshot.Status:
		return []string{word(string(x), lang)}
	case *oneshot.Quote:
		return quote(x, lang, last)
	case oneshot.Quote:
		return quote(&x, lang, last)
	case *oneshot.Build:
		return build(x, lang)
	case oneshot.Build:
		return build(&x, lang)
	case *oneshot.Track:
		return []string{end(x, x.Received, x.SignError, "note:gross", lang)}
	case oneshot.Track:
		return []string{end(&x, x.Received, x.SignError, "note:gross", lang)}
	case *oneshot.SwapResult:
		return []string{result(x, lang)}
	case oneshot.SwapResult:
		return []string{result(&x, lang)}
	case error:
		return []string{failure(x, lang)}
	}
	return []string{fmt.Sprint(x)}
}

type values map[string]string // "" for one that is not known

var hole = regexp.MustCompile(`\{(\w+)\}`)

// say gives the first of these there are words for, in its first form whose numbers are all known; "" when there is none.
func (s sentences) say(lang string, v values, keys ...string) string {
	for _, k := range keys {
		for _, f := range s[k][lang] {
			known := true
			text := hole.ReplaceAllStringFunc(f, func(h string) string {
				n := v[h[1:len(h)-1]]
				known = known && n != ""
				return n
			})
			if known {
				return text
			}
		}
	}
	return ""
}

func or(texts ...string) string {
	for _, s := range texts {
		if s != "" {
			return s
		}
	}
	return ""
}

func word(s, lang string) string {
	w := all()
	return or(w.Risks.say(lang, nil, s), w.Warnings.say(lang, nil, s), w.Errors.say(lang, nil, s), w.Ends.say(lang, nil, s), s)
}

func percent(bps int) string { return strconv.FormatFloat(float64(bps)/100, 'f', -1, 64) + "%" }

// since is what is different from the quote a person saw last.
func since(q, before *oneshot.Quote, lang string) (out []string) {
	w := all().Warnings
	if q.AmountOut != before.AmountOut || q.MinAmountOut != before.MinAmountOut {
		v := values{"now": oneshot.FormatAmount(q.AmountOut, q.To), "was": oneshot.FormatAmount(before.AmountOut, before.To)}
		if v["now"] == v["was"] {
			v = nil
		}
		out = append(out, w.say(lang, v, "price_changed"))
	}
	if wire.Further(q.PriceImpactBps, before.PriceImpactBps) {
		out = append(out, w.say(lang, values{"impact": percent(q.PriceImpactBps), "impact_was": percent(before.PriceImpactBps)}, "impact_changed"))
	}
	return out
}

func quote(q *oneshot.Quote, lang string, before *oneshot.Quote) []string {
	coin := q.To
	if q.Side == oneshot.SideSell {
		coin = q.From
	}
	v := values{"in": oneshot.FormatAmount(q.AmountIn, q.From), "to": wire.Fit(q.To.Symbol), "slippage": percent(q.SlippageBps), "impact": percent(q.PriceImpactBps)}
	cut := ""
	if l := q.Launch; l != nil {
		v["most"], cut = oneshot.FormatAmount(l.PerWallet, q.To), l.Cut
	}
	if c := coin.Check; c != nil && c.BuyTaxBps != nil && c.SellTaxBps != nil {
		v["buy"], v["sell"] = percent(*c.BuyTaxBps), percent(*c.SellTaxBps)
	}
	var out []string
	if before != nil {
		out = since(q, before, lang)
	}
	if coin.Imitates != nil {
		v["original"] = wire.Fit(coin.Imitates.Symbol)
		out = append(out, all().Risks.say(lang, v, "imitates"))
	}
	if coin.Check != nil && coin.Check.Verdict == "unknown" { // (nobody has looked: an empty list would say that there is nothing to know)
		out = append(out, all().Risks.say(lang, nil, "unchecked"))
	}
	return append(out, warnings(append(slices.Clone(q.MustAccept), q.Warnings...), q.Route, q.Side, cut, v, lang)...)
}

func build(b *oneshot.Build, lang string) []string {
	return warnings(b.Warnings, b.Route, b.Side, "", values{"impact": percent(b.PriceImpactBps)}, lang)
}

// warnings are said once each, in their order.
func warnings(list []string, r oneshot.Route, side oneshot.Side, cut string, v values, lang string) (out []string) {
	for _, l := range r.Legs {
		if s := l.Stop; s != nil {
			v["hub"], v["stop"] = wire.Fit(s.Symbol), oneshot.FormatAmount(s.MinAmount, *s)
			break
		}
	}
	w := all()
	for i, x := range list {
		if slices.Contains(list[:i], x) {
			continue
		}
		why := x
		if x == oneshot.WarnAmountClamped && cut != "" {
			why = x + ":" + cut
		}
		out = append(out, or(w.Risks.say(lang, v, x+":"+string(side), x), w.Warnings.say(lang, v, why, x), x))
	}
	return out
}

func failure(err error, lang string) string {
	w := all().Errors
	var e *oneshot.Error
	if !errors.As(err, &e) {
		var c oneshot.Code
		if errors.As(err, &c) {
			return word(string(c), lang)
		}
		return w.say(lang, nil, "?")
	}
	if e.TrackID() != "" {
		return w.say(lang, nil, "after")
	}
	text := func(name string) string { s, _ := e.Details[name].(string); return s }
	gram := func(name string) string {
		return oneshot.FormatAmount(oneshot.Amount(text(name)), oneshot.AssetInfo{Asset: oneshot.GRAM})
	}
	v := values{"min": gram("minNano"), "max": gram("maxNano"), "need": gram("requiredNano"), "have": gram("balanceNano"), "text": wire.Word(text("text")), "close": names(e.Details["close"])}
	if q := e.Quote(); q != nil {
		v["least"], v["impact"] = oneshot.FormatAmount(q.MinAmountOut, q.To), percent(q.PriceImpactBps)
	}
	return w.say(lang, v, string(e.Code)+":"+or(e.Reason, text("reason")), string(e.Code), "?:none")
}

// names in a row, as this library lists them and as an answer of the API has them.
func names(x any) string {
	var s []string
	switch l := x.(type) {
	case []string:
		s = slices.Clone(l)
	case []any:
		for _, n := range l {
			s = append(s, fmt.Sprint(n))
		}
	}
	for i := range s {
		s[i] = oneshot.NameOf(oneshot.AssetInfo{Symbol: s[i]})
	}
	return strings.Join(s, ", ")
}

func result(r *oneshot.SwapResult, lang string) string {
	t := r.Track
	if t == nil {
		t = &oneshot.Track{Status: r.Status, Returned: r.Returned}
	}
	return end(t, r.Net, r.SignError, "note:net", lang)
}

// end: how it ended. late is what the wallet failed with, note what to say of the GRAM of a sale: a result knows the fees, a track does not, and the two numbers differ.
func end(t *oneshot.Track, got []oneshot.Received, late error, note, lang string) string {
	key := string(t.Status)
	switch {
	case t.Status == oneshot.StatusRefunded && slices.ContainsFunc(t.Legs, func(l oneshot.TrackLeg) bool { return l.Reason == "graduated" }):
		key += ":graduated"
	case t.Status == oneshot.StatusUnknown || t.Status == oneshot.StatusPending:
		if key += ":none"; t.TxHash != "" {
			key = string(t.Status) + ":sent"
		}
	case t.Status == oneshot.StatusExpired && errors.Is(late, oneshot.CodeSendFailed):
		key += ":send_failed"
	case t.Status == oneshot.StatusExpired && late != nil:
		key += ":error"
	}
	came := sum(got)
	s := or(all().Ends.say(lang, values{"got": came, "back": sum(t.Returned)}, key, string(t.Status)), string(t.Status))
	if came != "" && (t.Status == oneshot.StatusSuccess || t.Status == oneshot.StatusPartial) && slices.ContainsFunc(got, func(r oneshot.Received) bool { return r.Asset == oneshot.GRAM }) {
		s += " " + all().Ends.say(lang, nil, note)
	}
	return s
}

func sum(l []oneshot.Received) string {
	s := make([]string, len(l))
	for i, r := range l {
		if s[i] = r.Text(); s[i] == "" {
			return "" // (nobody told it)
		} else if !r.Exact {
			s[i] = "≈ " + s[i]
		}
	}
	return strings.Join(s, " + ")
}
