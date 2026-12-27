package oneshot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Every field of every recorded answer of the service is in the models, with a type that fits, and nothing is lost on the way back.
func TestRecordedAnswers(t *testing.T) {
	b, err := os.ReadFile("../fixtures/answers.json")
	if err != nil {
		t.Skip("the recorded answers are not here: they live beside the libraries, not in this module")
	}
	var all map[string]struct {
		Status int
		Answer json.RawMessage
	}
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	models := map[string]func() any{
		"health": func() any { return new(Health) }, "token": func() any { return new(Token) }, "tokens": func() any { return new(TokenPage) }, "pools": func() any { return new(PoolPage) }, "venues": func() any { return new(Venues) },
		"balances": func() any { return new(Balances) }, "latest": func() any { return new(LatestSwaps) }, "quote": func() any { return new(Quote) }, "build": func() any { return new(Build) }, "track": func() any { return new(Track) },
		"unlock": func() any { return new(Unlock) }, "me": func() any { return new(Me) }, "stats": func() any { return new(Stats) }, "coins": func() any { return new(Coins) }, "coin": func() any { return new(CoinPage) },
	}
	good, refused := 0, 0
	for name, x := range all {
		if x.Status != 200 {
			s := serve(t, func(call, int) reply { return reply{status: x.Status, body: string(x.Answer)} })
			_, err := s.client(WithRetries(0)).Tokens(ctx, TokensParams{})
			var said struct{ Error struct{ Code Code } }
			_ = json.Unmarshal(x.Answer, &said)
			if refused++; codeOf(err) != said.Error.Code || said.Error.Code == "" {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		kind, _, _ := strings.Cut(name, "_")
		if models[kind] == nil {
			t.Errorf("%s: an answer of a kind nobody knows", name)
			continue
		}
		v := models[kind]()
		d := json.NewDecoder(bytes.NewReader(x.Answer))
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		good++
		back, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var want, got any
		_ = json.Unmarshal(x.Answer, &want)
		_ = json.Unmarshal(back, &got)
		for _, d := range differences("", want, got) {
			t.Errorf("%s%s", name, d)
		}
	}
	if good < 30 || refused < 9 {
		t.Errorf("%d answers and %d refusals: there should be more", good, refused)
	}
}

// differences of two pieces of JSON. A text that is null in one is empty in the other; what is null or empty may be left out.
func differences(at string, want, got any) (l []string) {
	switch w := want.(type) {
	case map[string]any:
		g, _ := got.(map[string]any)
		for k, v := range w {
			if _, there := g[k]; !there && v != nil {
				l = append(l, at+"."+k+" is lost")
			} else if there {
				l = append(l, differences(at+"."+k, v, g[k])...)
			}
		}
		for k, v := range g {
			if _, there := w[k]; !there && v != nil && v != "" {
				l = append(l, fmt.Sprintf("%s.%s was not there: %v", at, k, v))
			}
		}
	case []any:
		g, _ := got.([]any)
		if len(g) != len(w) {
			return []string{at + ": another length"}
		}
		for i := range w {
			l = append(l, differences(fmt.Sprint(at, "[", i, "]"), w[i], g[i])...)
		}
	case nil:
		if got != nil && got != "" {
			l = append(l, fmt.Sprintf("%s is null, not %v", at, got))
		}
	default:
		if !reflect.DeepEqual(want, got) {
			l = append(l, fmt.Sprintf("%s: %v, not %v", at, got, want))
		}
	}
	return l
}

func TestWhatIsNotKnownYetIsKept(t *testing.T) {
	s := script{quotes: []reply{ok(quoteOf(object{"mood": "good", "route": object{"kind": "teleport", "legs": []any{object{"dex": "newdex", "magic": 1}}}, "warnings": []string{"a new one"}}))}, tracks: []reply{ok(trackOf("half_way", object{"final": false}))}}.serve(t)
	p := swapOf(nil)
	q, err := s.client().Quote(ctx, QuoteParams{From: GRAM, To: p.To, Amount: p.Amount, Wallet: p.Address, SlippageBps: p.SlippageBps})
	if err != nil {
		t.Fatal(err)
	}
	var more struct{ Mood string }
	if err := json.Unmarshal(q.RawJSON(), &more); err != nil || more.Mood != "good" || q.Route.Kind != "teleport" || q.Route.Legs[0].Dex != "newdex" || q.Warnings[0] != "a new one" {
		t.Errorf("%+v %+v %v", more, q.Route, err)
	}
	if r, err := s.client().Track(ctx, "t", Signed{}); err != nil || r.Status != "half_way" || r.Final {
		t.Errorf("%+v %v", r, err)
	}
}

// A transaction is handed over as it came, whatever is in it; what this version does not know is refused by the check.
func TestATransactionIsHandedOverUnchanged(t *testing.T) {
	for _, text := range []string{
		`{"messages":[{"address":"EQ","amount":"5","payload":"te6=","stateInit":"te6="}],"network":"-239","validUntil":5}`,
		`{"from":"0:11","messages":[{"address":"EQ","amount":"5","extraCurrency":{"100":"1"}}],"network":"-239","validUntil":5}`,
		`{"from":null,"messages":[{"AMOUNT":"6","address":"EQ","amount":"5","stateInit":""}],"network":"-239","validUntil":5}`,
		`{"colour":"red","messages":[],"validUntil":5}`,
	} {
		var x Transaction
		if err := json.Unmarshal([]byte(text), &x); err != nil {
			t.Fatal(err)
		}
		if b, err := json.Marshal(x); err != nil || string(b) != text {
			t.Errorf("%s\nis handed over as\n%s (%v)", text, b, err)
		}
	}
	// made in Go it has TonConnect's own names too, however it is written: by itself, by its address, inside something else
	tx := Transaction{ValidUntil: 5, From: "0:11", Network: "-239", Messages: []Message{{Address: "EQ", Amount: "5", Payload: "te6="}, {Address: "UQ", Amount: "6", StateInit: "te6="}}}
	const want = `{"from":"0:11","messages":[{"address":"EQ","amount":"5","payload":"te6="},{"address":"UQ","amount":"6","stateInit":"te6="}],"network":"-239","validUntil":5}`
	for _, v := range []struct {
		v    any
		want string
	}{{tx, want}, {&tx, want}, {map[string]any{"transaction": tx}, `{"transaction":` + want + `}`}, {struct{ T *Transaction }{&tx}, `{"T":` + want + `}`}} {
		if b, err := json.Marshal(v.v); err != nil || string(b) != v.want {
			t.Errorf("%s (%v)", b, err)
		}
	}
	x := one()
	x.recorded(t)
	var honest map[string]any
	for what, change := range map[string]func(tx, first object){
		"a field more":                func(tx, _ object) { tx["colour"] = "red" },
		"no wallet, and it says so":   func(tx, _ object) { tx["from"] = nil },
		"a field more in a message":   func(_, m object) { m["extraCurrency"] = object{} },
		"a state init that is empty":  func(_, m object) { m["stateInit"] = "" },
		"an amount written twice":     func(_, m object) { m["Amount"] = m["amount"] },
		"an amount that is no text":   func(_, m object) { m["amount"] = nil },
		"a payload that is not there": func(_, m object) { m["payload"] = nil },
	} {
		if err := json.Unmarshal(x.Request, &honest); err != nil {
			t.Fatal(err)
		}
		change(honest, honest["messages"].([]any)[0].(map[string]any))
		b, _ := json.Marshal(honest)
		p := paramsFor(t, x.Case)
		p.Build = transactionOf(t, b)
		if _, err := Verify(ctx, p); codeOf(err) != CodeUnverified {
			t.Errorf("%s: %v", what, err)
		}
	}
}
