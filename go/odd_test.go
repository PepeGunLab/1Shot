package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// Answers that are not what the contract says, in every place of them: told as bad_response, or as another *Error, and never as a panic; and once a wallet has signed, nothing hides which swap it was, or how it ended.

type mutant struct {
	at  string
	now any
	x   any
}

type gone struct{}

var odd = []any{gone{}, nil, 0, -1, 1.5, "", "x", "-1", "1e3", true, []any{}, object{}, []any{nil}, []any{5}, object{"a": nil}}

// mutants are the same answer with one place of it changed, every place in its turn.
func mutants(x any, at ...string) []mutant {
	var l []mutant
	if len(at) > 0 {
		for _, o := range odd {
			l = append(l, mutant{strings.Join(at, "."), o, o})
		}
	}
	switch x := x.(type) {
	case object:
		var names []string
		for k := range x {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			for _, m := range mutants(x[k], append(slices.Clone(at), k)...) {
				all := object{}
				for n, v := range x {
					all[n] = v
				}
				if all[k] = m.x; m.x == any(gone{}) {
					delete(all, k)
				}
				l = append(l, mutant{m.at, m.now, all})
			}
		}
	case []any:
		for i := range x {
			for _, m := range mutants(x[i], append(slices.Clone(at), fmt.Sprint(i))...) {
				all := slices.Clone(x)
				if all[i] = m.x; m.x == any(gone{}) {
					all = slices.Delete(all, i, i+1)
				}
				l = append(l, mutant{m.at, m.now, all})
			}
		}
	}
	return l
}

// plain is a made-up answer as JSON has it.
func plain(o object) object {
	b, _ := json.Marshal(o)
	x := object{}
	_ = json.Unmarshal(b, &x)
	return x
}

var (
	oddLeg   = object{"dex": "stonfi", "venue": "stonfi-v2", "pool": testRaw, "amountIn": "3", "amountOut": "4", "minAmountOut": "3", "priceImpactBps": 5, "stop": object{"asset": testRaw, "symbol": "USD₮", "decimals": 6, "minAmount": "3", "expectedAmount": "4"}}
	oddQuote = func() object {
		return plain(quoteOf(object{"mustAccept": []string{RiskHoneypot}, "warnings": []string{WarnTaxed}, "savedNano": "7", "gramUsd": 1.2, "route": object{"kind": "split", "legs": []any{oddLeg, oddLeg}}}))
	}
	oddBuild = func() object {
		return plain(buildOf(object{"transaction": object{"validUntil": one().now + 100, "from": testWallet, "network": "-239", "messages": []any{object{"address": "EQ", "amount": "5", "payload": "te6"}, object{"address": "EQ", "amount": "6"}}}}))
	}
	oddTrack = func() object {
		back := object{"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "7", "exact": true}
		return plain(trackOf(StatusRefunded, object{"received": []any{back}, "returned": []any{back}, "legs": []any{object{"queryId": "1", "dex": "moon", "status": "refunded", "reason": "graduated", "received": back}, object{"queryId": "2", "dex": "stonfi", "status": "success", "received": nil}}}))
	}
)

// calm: an error that is none of this library's is a mistake here, and a panic is one everywhere.
func calm(t *testing.T, what string, m mutant, f func() error) (code Code) {
	t.Helper()
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("%s %s = %v: panic: %v", what, m.at, m.now, p)
		}
	}()
	err := f()
	var e *Error
	if err != nil && !errors.As(err, &e) {
		t.Errorf("%s %s = %v: %v", what, m.at, m.now, err)
	}
	return codeOf(err)
}

func TestOddAnswers(t *testing.T) {
	var now any
	s := serve(t, func(call, int) reply { return ok(now) })
	shot := New("", WithBaseURL(s.URL), WithRetries(0))
	first := func(_ any, err error) error { return err }
	coin := object{"address": testRaw, "friendly": testCoin, "symbol": "X", "name": "X", "decimals": 9, "gramLiquidityNano": "5", "poolCount": 1, "check": object{"verdict": "ok"}, "symbolRank": 1, "symbolCount": 1}
	n, codes := 0, map[Code]int{}
	for _, c := range []struct {
		what string
		body object
		ask  func() error
	}{
		{"quote", oddQuote(), func() error {
			p := swapOf(nil)
			q, err := shot.Quote(ctx, QuoteParams{From: p.From, To: p.To, Amount: p.Amount, Wallet: p.Address, SlippageBps: p.SlippageBps})
			if err == nil {
				_, _ = unsound(q, 1), q.To.Text(q.AmountOut)+q.From.Text(q.AmountIn)
			}
			return err
		}},
		{"tokens", object{"tokens": []any{coin}, "nextCursor": nil, "gramUsd": 1}, func() error {
			return errors.Join(first(shot.Tokens(ctx, TokensParams{})), first(shot.TokensByAddress(ctx, []string{testRaw})), first(shot.FindToken(ctx, "X")))
		}},
		{"token", coin, func() error {
			x, err := shot.FindToken(ctx, testCoin)
			if err == nil {
				WorthGram("5", x)
				_ = x.Text("5")
			}
			return err
		}},
		{"pools", object{"pools": []any{object{"address": testRaw, "dex": "moon", "assets": []any{nil, testRaw}, "reserves": []any{"1", "2"}}}, "nextCursor": nil}, func() error { return first(shot.Pools(ctx, PoolsParams{})) }},
		{"balances", object{GRAM: "5", testCoin: nil}, func() error { return first(shot.Balances(ctx, testWallet, GRAM, testCoin)) }},
		{"build", oddBuild(), func() error { return first(shot.Build(ctx, &Quote{QuoteID: "q1"}, BuildParams{Wallet: one().wallet})) }},
		{"unlock", object{"locked": true, "trackId": "t1", "transaction": oddBuild()["transaction"]}, func() error { return first(shot.UnlockTransaction(ctx, testWallet, testCoin)) }},
		{"track", oddTrack(), func() error { return first(shot.Track(ctx, "t1", Signed{})) }},
	} {
		all := mutants(plain(c.body))
		for _, x := range []any{nil, 5, "x", []any{}, []any{5}, true, object{}} {
			all = append(all, mutant{"", x, x})
		}
		for _, m := range all {
			now = m.x
			code := calm(t, c.what, m, c.ask)
			n, codes[code] = n+1, codes[code]+1
			if !slices.Contains([]Code{"", CodeBadResponse, CodeUnknownToken, CodeNotFound}, code) {
				t.Errorf("%s %s = %v: %s", c.what, m.at, m.now, code)
			}
		}
	}
	if n < 2000 || codes[CodeBadResponse] < 1000 || codes[""] < 300 {
		t.Errorf("%d answers: %v", n, codes)
	}
}

// The errors of the service that are not in its form: an error all the same, and what the code means does not hang on the rest.
func TestOddErrors(t *testing.T) {
	var now any
	status := 0
	s := serve(t, func(call, int) reply { return reply{status: status, body: now} })
	shot, n := New("", WithBaseURL(s.URL), WithRetries(0), WithPatience(0)), 0
	for _, status = range []int{400, 409, 500, 503} {
		for _, m := range mutants(plain(object{"error": object{"code": "quote_moved", "message": "m", "details": object{"reason": "later", "field": "x"}, "requestId": "r"}})) {
			now = m.x
			_, err := shot.Tokens(ctx, TokensParams{})
			n++
			var e *Error
			if !errors.As(err, &e) || e.Code == "" || e.Status != status || strings.HasPrefix(m.at, "error.") && !strings.HasPrefix(m.at, "error.code") && e.Code != CodeQuoteMoved {
				t.Errorf("%d %s = %v: %v", status, m.at, m.now, err)
			}
		}
	}
	if n < 300 {
		t.Error(n)
	}
}

// The whole way, with one odd place in the quote, the build or the track.
func TestOddSwaps(t *testing.T) {
	n, ends := 0, 0
	for what, body := range map[string]object{"quote": oddQuote(), "build": oddBuild(), "track": oddTrack()} {
		var now any
		tracks := 0
		s := serve(t, func(c call, _ int) reply {
			switch k := c.kind(); {
			case k == what && (k != "track" || tracks == 0):
				if k == "track" {
					tracks++
				}
				return ok(now)
			case k == "quote":
				return ok(oddQuote())
			case k == "build":
				return ok(oddBuild())
			}
			return ok(oddTrack())
		})
		for _, m := range mutants(body) {
			now, tracks = m.x, 0
			var signed []Transaction
			p := swapOf(&signed)
			p.Accept, p.MaxImpactBps = []string{RiskHoneypot}, math.MaxInt32
			var r *SwapResult
			var err error
			calm(t, what, m, func() error { r, err = s.client(WithRetries(0)).Swap(ctx, p); return err })
			n++
			var e *Error
			switch {
			case err == nil && r != nil:
				if ends++; r.Status != StatusRefunded && m.at != "status" {
					t.Errorf("%s %s = %v: %s", what, m.at, m.now, r.Status)
				}
			case errors.As(err, &e) && len(signed) > 0 && e.TrackID() != "t1" && (what != "build" || e.TrackID() == ""):
				t.Errorf("%s %s = %v: signed, and %v", what, m.at, m.now, err)
			}
			for _, tx := range signed {
				if !tx.signable() {
					t.Errorf("%s %s = %v: a wallet is asked for no transaction", what, m.at, m.now)
				}
			}
		}
	}
	if n < 1500 || ends < 500 {
		t.Errorf("%d swaps, %d of them to their end", n, ends)
	}
}

// Of a track what cannot be read is left out, and the end is told with all the rest.
func TestATrackAsFarAsItCanBeRead(t *testing.T) {
	x := new(Track)
	if err := json.Unmarshal([]byte(`{"status":"refunded","final":true,"received":[{"asset":"native","amount":"1.5"},{"asset":"native","symbol":5,"decimals":"x","amount":"2000000000"},null,7,{"asset":"a","decimals":300,"amount":"1","exact":false}],"returned":null,"legs":"none","txHash":5,"validUntil":"9","updatedAt":null}`), x); err != nil {
		t.Fatal(err)
	}
	if len(x.Received) != 2 || x.Received[0].Amount != "2000000000" || x.Received[0].Symbol != "" || x.Received[0].Decimals != nil || !x.Received[0].Exact || x.Received[1].Decimals != nil || x.Received[1].Exact || len(x.Returned) != 0 || len(x.Legs) != 0 || x.TxHash != "" || x.ValidUntil != 0 {
		t.Errorf("%+v", x)
	}
	for _, none := range []string{`{}`, `{"status":"success"}`, `{"final":true}`, `{"status":5,"final":true}`, `{"status":"","final":true}`, `{"status":"success","final":"yes"}`, `{"status":"success","final":null}`} {
		if err := json.Unmarshal([]byte(none), new(Track)); err == nil {
			t.Error(none)
		}
	}
	// (written out and read again it is the same)
	b, _ := json.Marshal(x)
	y := new(Track)
	if err := json.Unmarshal(b, y); err != nil || fmt.Sprintf("%+v", x) != fmt.Sprintf("%+v", y) {
		t.Errorf("%+v %v", y, err)
	}
}

// Quotes that do not hold together, from a service that lies: nothing is built of them, with Confirm or without.
func TestQuotesThatDoNotHoldTogether(t *testing.T) {
	out := new(big.Int).Quo(new(big.Int).Mul(Amount(one().minOut).Int(), big.NewInt(100)), big.NewInt(97))
	times := func(n, of int64) Amount {
		return AmountOf(new(big.Int).Quo(new(big.Int).Mul(out, big.NewInt(n)), big.NewInt(of)))
	}
	for _, x := range []struct {
		o    object
		code Code
		says string
	}{
		{object{"minAmountOut": times(9, 10)}, CodeBadResponse, "less than its slippage allows"}, {object{"minAmountOut": times(11, 10)}, CodeBadResponse, "more than it expects"}, {object{"minAmountOut": "0"}, CodeAmountTooSmall, "nothing"}, {object{"slippageBps": 9999}, CodeBadResponse, "another slippage"}, {object{}, "", ""},
	} {
		for _, person := range []bool{false, true} {
			s := script{quotes: []reply{ok(quoteOf(with(object{"amountOut": AmountOf(out), "slippageBps": 300}, x.o)))}}.serve(t)
			var signed []Transaction
			p := swapOf(&signed)
			if p.SlippageBps = 300; person {
				p.Confirm = func(context.Context, *Quote, *Quote) (bool, []string) { return true, nil }
			}
			_, err := s.client().Swap(ctx, p)
			if codeOf(err) != x.code || x.code != "" && (signed != nil || s.paths() != "quote" || !strings.Contains(err.Error(), x.says)) {
				t.Errorf("%v: %v, %s", x.o, err, s.paths())
			}
		}
	}
}

func TestNothingButSigns(t *testing.T) {
	s := serve(t, func(call, int) reply { return ok(object{"tokens": []any{}}) })
	for _, text := range []string{"", " ", "$", "$$", " $$$ ", "$ $", "\u00a0$"} {
		if x, err := s.client().FindToken(ctx, text); x != nil || codeOf(err) != CodeInvalidRequest {
			t.Errorf("%q: %v", text, err)
		}
	}
	if len(s.asked()) != 0 {
		t.Error("it was asked all the same")
	}
}

func TestAmountsWithoutEnd(t *testing.T) {
	for _, text := range []string{strings.Repeat("9", 1_000_000), "0." + strings.Repeat("0", 1_000_000), "1" + strings.Repeat("0", 400)} {
		if a, err := ParseUnits(text, 9); a != "" || codeOf(err) != CodeInvalidRequest || len(err.Error()) > 200 {
			t.Errorf("%.20s…: %.200v", text, err)
		}
	}
	if a, err := ParseUnits("0."+strings.Repeat("0", 254)+"1", 255); a != "1" {
		t.Error(a, err)
	}
}

// A wait for no swap at all is no wait.
func TestWaitingForNothing(t *testing.T) {
	s := serve(t, func(call, int) reply { return ok(oddTrack()) })
	begin := time.Now()
	if _, err := s.client().Wait(ctx, "", WaitParams{}); codeOf(err) != CodeInvalidRequest || len(s.asked()) != 0 || time.Since(begin) > time.Second {
		t.Error(err)
	}
}
