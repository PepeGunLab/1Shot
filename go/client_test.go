package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var ctx = context.Background()

func TestEveryCallAsTheContractHasIt(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		said := map[string]string{"RateLimit-Limit": "20", "RateLimit-Remaining": "19", "RateLimit-Reset": "1", "X-Request-Id": "r_9"}
		q := c.query
		switch c.kind() {
		case "quote":
			slippage := 100
			_, _ = fmt.Sscan(q.Get("slippageBps"), &slippage)
			o := object{"to": object{"asset": testRaw, "symbol": "X", "decimals": 9}, "amountIn": q.Get("amount"), "slippageBps": slippage, "wallet": nil}
			if q.Get("wallet") != "" {
				o["wallet"] = testWallet
			}
			return reply{200, quoteOf(o), said, false, false}
		case "build":
			return ok(buildOf(object{"wallet": object{"address": c.body["wallet"], "friendly": "UQ"}}))
		case "track":
			return ok(trackOf(StatusPending, nil))
		case "balances":
			return ok(object{GRAM: "12500000000", testCoin: nil})
		}
		return ok(object{"status": "ok", "tokens": []any{}, "pools": []any{}, "address": testRaw})
	})
	var seen []ResponseInfo
	shot := New(testKey, WithBaseURL(s.URL+"/"), WithOnResponse(func(r ResponseInfo) { seen = append(seen, r) }))
	do := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Error(err)
		}
	}
	do(shot.Health(ctx))
	do(shot.Tokens(ctx, TokensParams{Search: "$PEPE & co", Limit: 5}))
	do(shot.Token(ctx, testCoin))
	do(shot.Pools(ctx, PoolsParams{Token: testCoin, Dex: DexDeDust}))
	do(shot.Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: "10000000000", SlippageBps: 50, Wallet: testWallet, Exclude: []Dex{DexMoonCX, DexTONCO}, Direct: true, MaxMessages: 255}))
	do(shot.Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: "1"}))
	do(shot.Venues(ctx, VenuesParams{From: GRAM, To: testCoin, Amount: "5"}))
	do(shot.Build(ctx, &Quote{QuoteID: "q2.x"}, BuildParams{Wallet: testWallet, ValidFor: 60 * time.Second, Accept: []string{RiskHoneypot}}))
	do(shot.Build(ctx, &Quote{QuoteID: "q2.y", Wallet: testWallet}, BuildParams{}))
	do(shot.Track(ctx, "t1.x", Signed{}))
	do(shot.Track(ctx, "t1.x", Signed{BOC: "te6=", Hash: "ab"}))
	do(shot.Track(ctx, "t1.x", Signed{Hash: "ab"}))
	b, err := shot.Balances(ctx, testWallet, GRAM, testCoin)
	if do(b, err); b[GRAM] != "12500000000" || b[testCoin] != "" || len(b) != 2 {
		t.Error(b)
	}
	do(shot.LatestSwaps(ctx))
	var asked []string
	for _, c := range s.asked() {
		line := c.method + " " + c.path
		for _, k := range []string{"search", "from", "to", "amount", "slippageBps", "wallet", "exclude", "direct", "maxMessages", "token", "dex", "limit", "assets"} {
			if v, there := c.query[k]; there {
				line += " " + k + "=" + strings.Join(v, "|")
			}
		}
		if c.body != nil {
			body, _ := json.Marshal(c.body)
			line += " " + string(body)
		}
		asked = append(asked, line)
	}
	want := []string{
		"GET /v1/health", "GET /v1/tokens search=$PEPE & co limit=5", "GET /v1/tokens/" + testCoin, "GET /v1/pools token=" + testCoin + " dex=dedust",
		"GET /v1/quote from=native to=" + testCoin + " amount=10000000000 slippageBps=50 wallet=" + testWallet + " exclude=moon,tonco direct=true maxMessages=255",
		"GET /v1/quote from=native to=" + testCoin + " amount=1", "GET /v1/venues from=native to=" + testCoin + " amount=5",
		`POST /v1/swap/build {"accept":["honeypot"],"quoteId":"q2.x","validForSeconds":60,"wallet":"` + testWallet + `"}`, `POST /v1/swap/build {"quoteId":"q2.y","wallet":"` + testWallet + `"}`,
		`POST /v1/swap/track {"trackId":"t1.x"}`, `POST /v1/swap/track {"externalBoc":"te6=","trackId":"t1.x"}`, `POST /v1/swap/track {"messageHash":"ab","trackId":"t1.x"}`,
		"GET /v1/wallets/" + testWallet + "/balances assets=native," + testCoin, "GET /v1/swaps/latest",
	}
	if !reflect.DeepEqual(asked, want) {
		t.Errorf("asked\n%s\nnot\n%s", strings.Join(asked, "\n"), strings.Join(want, "\n"))
	}
	for i, c := range s.asked() {
		if key := c.header.Get("Authorization"); i == 0 && key != "" || i > 0 && key != "Bearer "+testKey {
			t.Errorf("%s with the key %q", c.path, key)
		}
		if agent := c.header.Get("User-Agent"); agent != "pepegun-1shot-go/"+Version {
			t.Error(agent)
		}
	}
	if l, told := shot.Limits(KindQuote); !told || l.Limit != 20 || l.Remaining != 19 || l.Reset != time.Second || time.Since(l.At) > time.Minute {
		t.Errorf("the allowance: %+v", l)
	}
	if _, told := shot.Limits(KindBuild); told {
		t.Error("an allowance nobody told")
	}
	if r := seen[4]; len(seen) != 14 || r.Kind != KindQuote || r.RequestID != "r_9" || r.Status != 200 || r.Path != "/v1/quote" || r.Limits == nil || r.Limits.Remaining != 19 {
		t.Errorf("%d answers told, %+v", len(seen), r)
	}
	if text := fmt.Sprintf("%+v", seen); strings.Contains(text, strings.Repeat("1", 20)) || strings.Contains(text, "SSSS") || // (twenty: how long an answer took may well have five of them)
		seen[12].Path != "/v1/wallets/{address}/balances" {
		t.Error("a wallet or a key in what the metrics hear")
	}
}

func TestTheKeyIsInNoText(t *testing.T) {
	s := serve(t, func(call, int) reply { return reply{lost: true} })
	shot := New(testKey, WithBaseURL(s.URL), WithRetries(0))
	_, err := shot.Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: "1", Wallet: testWallet})
	if codeOf(err) != CodeNetworkError {
		t.Fatal(err)
	}
	texts := []string{err.Error(), fmt.Sprintf("%+v %#v", err, err)}
	for e := err; e != nil; e = errors.Unwrap(e) {
		texts = append(texts, e.Error())
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%d", "%x", "%q"} {
		texts = append(texts, fmt.Sprintf(verb, shot))
	}
	b, _ := json.Marshal(shot)
	texts = append(texts, string(b))
	for _, x := range texts {
		// (long enough that no port of the test's own server can look like them: in hex 56550 has "5353" in it)
		if strings.Contains(x, "SSSS") || strings.Contains(x, strings.Repeat("53", 6)) || strings.Contains(x, "83 83 83") || strings.Contains(x, strings.Repeat("1", 8)) {
			t.Errorf("a key or a wallet in %q", x)
		}
	}
	if text := shot.String(); text != "oneshot.Client("+s.URL+", p1s_sk_…)" {
		t.Error(text)
	}
}

func TestAmountsAreJudgedBeforeAnythingIsAsked(t *testing.T) {
	s := script{}.serve(t)
	for _, a := range []Amount{"", "0", "000", "1.5", "-1", "1e9", "ten", "12345678901234567890123456789012345678901"} {
		if _, err := s.client().Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: a}); codeOf(err) != CodeInvalidRequest {
			t.Errorf("%q: %v", a, err)
		}
		if _, err := s.client().Venues(ctx, VenuesParams{From: GRAM, To: testCoin, Amount: a}); codeOf(err) != CodeInvalidRequest {
			t.Errorf("%q: %v", a, err)
		}
	}
	// a wallet that is no address: refused by its name, and never as a fault of the coin. The address is not repeated
	shot := s.client()
	for _, w := range []string{"", "x", testCoin[:47] + "F", "kQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCLlO"} {
		_, b := shot.Build(ctx, &Quote{QuoteID: "q"}, BuildParams{Wallet: w})
		_, u := shot.UnlockTransaction(ctx, w, testCoin)
		_, u2 := shot.Unlock(ctx, UnlockParams{Token: testCoin, Address: w, Sign: func(context.Context, Transaction) (Signed, error) { return Signed{}, nil }})
		_, m := shot.Balances(ctx, w, GRAM)
		_, q := shot.Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: "1", Wallet: w + map[bool]string{true: " "}[w == ""]}) // (left out, it is a quote for showing)
		for _, err := range []error{b, u, u2, m, q} {
			var e *Error
			if !errors.As(err, &e) || e.Code != CodeInvalidRequest || e.Details["field"] != "wallet" || strings.Contains(e.Error(), "SCALF") {
				t.Errorf("%q: %v", w, err)
			}
		}
	}
	if len(s.asked()) != 0 {
		t.Error("it was asked all the same")
	}
}

func TestDecimals(t *testing.T) {
	s := serve(t, func(c call, n int) reply {
		if n > 1 {
			return ok(object{"address": testWallet, "decimals": nil})
		}
		return ok(object{"address": testRaw, "decimals": 6})
	})
	shot := s.client()
	for _, x := range []struct {
		asset, text string
		want        Amount
	}{{testCoin, "1.5", "1500000"}, {testCoin, "2", "2000000"}, {GRAM, "2", "2000000000"}} {
		if got, err := shot.Amount(ctx, x.asset, x.text); err != nil || got != x.want {
			t.Errorf("%s of %s: %s %v", x.text, x.asset, got, err)
		}
	}
	if len(s.asked()) != 1 {
		t.Errorf("asked %d times", len(s.asked()))
	}
	if _, err := shot.Amount(ctx, testWallet, "1"); codeOf(err) != CodeNotFound {
		t.Errorf("a coin whose decimals nobody knows: %v", err)
	}
}

// The names people have for the network's own coin are understood wherever a coin is asked for.
func TestGramByItsNames(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		switch c.kind() {
		case "quote":
			return ok(quoteOf(object{"slippageBps": 100}))
		case "balances":
			return ok(object{"native": "5", testCoin: nil})
		}
		return ok(object{"locked": false})
	})
	shot, x := s.client(), one()
	if _, err := shot.Quote(ctx, QuoteParams{From: "gram", To: x.master, Amount: Amount(x.amountIn), Wallet: x.wallet}); err != nil {
		t.Error(err)
	}
	if _, err := shot.Quote(ctx, QuoteParams{From: x.master, To: " TON ", Amount: Amount(x.amountIn)}); codeOf(err) != CodeBadResponse { // (a sale was asked for)
		t.Error(err)
	}
	if _, err := shot.Venues(ctx, VenuesParams{From: "Toncoin", To: x.master, Amount: "1"}); err != nil {
		t.Error(err)
	}
	b, err := shot.Balances(ctx, testWallet, "TON", testCoin, "Gram")
	if err != nil || len(b) != 3 || b["TON"] != "5" || b["Gram"] != "5" || b[testCoin] != "" {
		t.Errorf("under the names they were asked by: %v %v", b, err)
	}
	if b, err = shot.Balances(ctx, testWallet, "native", "gram"); err != nil || b[GRAM] != "5" || b["gram"] != "5" {
		t.Error(b, err)
	}
	if _, err := shot.UnlockTransaction(ctx, testWallet, "ton"); err != nil {
		t.Error(err)
	}
	a := s.asked()
	if a[0].query.Get("from") != GRAM || a[1].query.Get("to") != GRAM || a[2].query.Get("from") != GRAM || a[3].query.Get("assets") != GRAM+","+testCoin || a[4].query.Get("assets") != GRAM || a[5].body["token"] != GRAM {
		t.Errorf("%+v", a)
	}
	if n, err := shot.Amount(ctx, "Ton", "1.5"); err != nil || n != "1500000000" || len(s.asked()) != len(a) {
		t.Error(n, err)
	}
}

// One coin a person means, or none: never one that is only like it.
func TestFindToken(t *testing.T) {
	coin := func(symbol, address string) object {
		return object{"symbol": symbol, "address": address, "friendly": "EQ" + address}
	}
	list := []any{coin("USD₮", "1"), coin("usdt", "2"), coin("USDTX", "3"), coin("", "4"), coin("JUSDT", "5"), coin("JUSDT", "6"), coin("A", "7"), coin("B", "8"), coin("C", "9")}
	s := serve(t, func(c call, _ int) reply {
		switch c.kind() {
		case testCoin:
			return ok(coin("SCALE", testRaw))
		case testRaw:
			return refuse(404, CodeNotFound, nil, nil)
		}
		if c.query.Get("search") == "nothing" {
			list = []any{}
		}
		return ok(object{"tokens": list})
	})
	shot := s.client()
	for _, text := range []string{"usdt", "$USDT", " usd₮ ", "$usd₮"} {
		if x, err := shot.FindToken(ctx, text); err != nil || x.Address != "1" {
			t.Errorf("%q: %+v %v", text, x, err)
		}
	}
	if a := s.asked(); len(a) != 4 || a[1].query.Get("search") != "USDT" || a[1].query.Get("limit") != "20" {
		t.Errorf("%+v", a)
	}
	if x, err := shot.FindToken(ctx, " "+testCoin); err != nil || x.Address != testRaw || len(x.RawJSON()) == 0 {
		t.Error(x, err)
	}
	var e *Error
	if x, err := shot.FindToken(ctx, "usd"); x != nil || !errors.As(err, &e) || e.Code != CodeUnknownToken || e.Details["text"] != "usd" || !reflect.DeepEqual(e.Details["close"], []string{"USD₮", "usdt", "USDTX", "JUSDT", "A"}) || !strings.HasSuffix(e.Message, "there is no coin usd; near it: USD₮, usdt, USDTX, JUSDT, A") {
		t.Error(x, err)
	}
	for _, text := range []string{testRaw, "nothing"} {
		if x, err := shot.FindToken(ctx, text); x != nil || !errors.As(err, &e) || e.Code != CodeUnknownToken || !reflect.DeepEqual(e.Details["close"], []string{}) {
			t.Errorf("%s: %v %v", text, x, err)
		}
	}
	// GRAM is found without a question: the coins that have its name are fakes
	n := len(s.asked())
	for _, text := range []string{"ton", "$GRAM", "Toncoin"} {
		if x, err := shot.FindToken(ctx, text); err != nil || x.Address != GRAM || x.Symbol != "GRAM" || *x.Decimals != 9 || x.Check.Verdict != "ok" || *x.Check.BuyTaxBps != 0 || x.SymbolRank != 1 || x.Launch != nil {
			t.Errorf("%s: %+v %v", text, x, err)
		}
	}
	for _, text := range []string{"", " ", "$"} {
		if _, err := shot.FindToken(ctx, text); codeOf(err) != CodeInvalidRequest {
			t.Errorf("%q: %v", text, err)
		}
	}
	if len(s.asked()) != n {
		t.Error("it was asked all the same")
	}
}

// A build that did not pass the service's last check: the same again is no use, a new quote is.
func TestWhatOnlyANewQuoteMends(t *testing.T) {
	failed := refuse(503, CodeUnavailable, object{"reason": "build-check"}, map[string]string{"Retry-After": "3"})
	s := script{builds: []reply{failed, ok(buildOf(nil))}}.serve(t)
	_, err := s.client().Build(ctx, &Quote{QuoteID: "q"}, BuildParams{Wallet: testWallet})
	var e *Error
	if !errors.As(err, &e) || !e.Requote() || e.Retryable() || len(s.asked()) != 1 {
		t.Errorf("%v, asked %d times", err, len(s.asked()))
	}
	s = script{builds: []reply{failed, ok(buildOf(nil))}}.serve(t)
	shot, waited := s.client(), []time.Duration{}
	shot.pause = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	if r, err := shot.Swap(ctx, swapOf(nil)); err != nil || !r.OK() || s.paths() != "quote,build,quote,build,track" || !reflect.DeepEqual(waited, []time.Duration{2 * time.Second}) {
		t.Error(err, s.paths(), waited)
	}
	if e := (&Error{Code: CodeUnavailable, Reason: "busy"}); e.Requote() || !e.Retryable() {
		t.Error("the same again helps when it was busy")
	}
}

// What nothing can be built from says why.
func TestAQuoteForShowing(t *testing.T) {
	s := script{}.serve(t)
	for what, x := range map[string]struct {
		q    *Quote
		code Code
		says string
	}{
		"no quote":             {nil, CodeInvalidRequest, "a build of which quote?"},
		"without a wallet":     {&Quote{}, CodeNotBuildable, "this quote was made without a wallet: ask again with Wallet"},
		"a coin only shown":    {&Quote{Wallet: testWallet}, CodeNotBuildable, "this coin is only shown yet: its trades are not built here"},
		"its id, and no owner": {&Quote{QuoteID: "q"}, CodeInvalidRequest, "whose wallet? Its address is empty"},
	} {
		if _, err := s.client().Build(ctx, x.q, BuildParams{}); codeOf(err) != x.code || err.Error() != "oneshot: "+string(x.code)+": "+x.says {
			t.Errorf("%s: %v", what, err)
		}
	}
	if s.paths() != "" {
		t.Error("it was asked all the same")
	}
}

func TestAskingAgain(t *testing.T) {
	s := serve(t, func(_ call, n int) reply {
		switch n {
		case 1:
			return refuse(429, CodeRateLimited, nil, map[string]string{"Retry-After": "0"})
		case 2:
			return reply{lost: true}
		}
		return ok(object{"tokens": []any{}})
	})
	var waited []time.Duration
	shot := s.client()
	shot.pause = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	if _, err := shot.Tokens(ctx, TokensParams{}); err != nil || len(s.asked()) != 3 || !reflect.DeepEqual(waited, []time.Duration{300 * time.Millisecond}) { // (a refusal whose wait is over is no failed try)
		t.Errorf("%v, asked %d times, waited %v", err, len(s.asked()), waited)
	}

	s, waited = serve(t, func(call, int) reply {
		return refuse(503, CodeUnavailable, object{"reason": "later"}, map[string]string{"Retry-After": "60"})
	}), nil
	shot = s.client(WithRetries(1))
	shot.pause = func(_ context.Context, d time.Duration) error { waited = append(waited, d); return nil }
	_, err := shot.Tokens(ctx, TokensParams{})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeUnavailable || e.Reason != "later" || e.Status != 503 || e.RetryAfter != time.Minute || e.RequestID != "r_1" || !e.Retryable() || e.Requote() || len(s.asked()) != 2 || !reflect.DeepEqual(waited, []time.Duration{5 * time.Second}) {
		t.Errorf("%+v, asked %d times, waited %v", e, len(s.asked()), waited)
	}
	if err.Error() != "oneshot: unavailable (later) [r_1]" || !errors.Is(err, CodeUnavailable) || errors.Is(err, CodeInternal) {
		t.Error(err)
	}

	s = serve(t, func(call, int) reply { return refuse(409, CodeQuoteMoved, object{"amountOut": "5"}, nil) })
	_, err = s.client().Build(ctx, &Quote{QuoteID: "q"}, BuildParams{Wallet: testWallet})
	if !errors.As(err, &e) || e.Code != CodeQuoteMoved || !e.Requote() || e.Retryable() || e.Details["amountOut"] != "5" || len(s.asked()) != 1 {
		t.Errorf("what asking again does not mend: %+v, asked %d times", e, len(s.asked()))
	}

	for what, x := range map[string]struct {
		reply reply
		code  Code
	}{
		"a proxy's page": {reply{status: 502, body: "<html>"}, CodeUnavailable}, "a proxy's refusal": {reply{status: 429, body: ""}, CodeRateLimited}, "another server": {reply{status: 404, body: "not found"}, CodeBadResponse},
		"null": {ok("null"), CodeBadResponse}, "a list": {ok("[]"), CodeBadResponse}, "nothing": {ok(""), CodeBadResponse}, "half an answer": {ok(`{"tokens": [`), CodeBadResponse},
		"a number for a text": {ok(object{"tokens": []any{object{"gramLiquidityNano": 5}}}), CodeBadResponse}, "a broken line": {reply{lost: true}, CodeNetworkError},
	} {
		s := serve(t, func(call, int) reply { return x.reply })
		if _, err := s.client(WithRetries(0), WithPatience(0)).Tokens(ctx, TokensParams{}); codeOf(err) != x.code {
			t.Errorf("%s: %v", what, err)
		}
	}
	gone := script{}.serve(t)
	gone.Close()
	if _, err := New("", WithBaseURL(gone.URL), WithRetries(0)).Health(ctx); codeOf(err) != CodeNetworkError {
		t.Error("nobody is there: ", err)
	}
	if _, err := New("", WithBaseURL("::"), WithRetries(0)).Health(ctx); codeOf(err) != CodeInvalidRequest {
		t.Error(err)
	}
}

func TestSilenceAndTheContext(t *testing.T) {
	s := serve(t, func(call, int) reply { return reply{silent: true} })
	var none ResponseInfo
	if _, err := s.client(WithRetries(0), WithTimeout(30*time.Millisecond), WithOnResponse(func(r ResponseInfo) { none = r })).Tokens(ctx, TokensParams{}); codeOf(err) != CodeNetworkError || !strings.Contains(err.Error(), "no answer within 30ms") {
		t.Error(err)
	}
	if none.Status != 0 || none.Took < 20*time.Millisecond {
		t.Errorf("%+v", none)
	}
	stopped, cancel := context.WithCancel(ctx)
	silent := serve(t, func(call, int) reply { return reply{silent: true} })
	go func() { // (stopped when it has been asked, however long that takes)
		for len(silent.asked()) == 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	if _, err := silent.client().Tokens(stopped, TokensParams{}); codeOf(err) != CodeAborted || !errors.Is(err, context.Canceled) || len(silent.asked()) != 1 {
		t.Errorf("stopped while it was asked: %v", err)
	}
	if _, err := silent.client().Tokens(stopped, TokensParams{}); codeOf(err) != CodeAborted || len(silent.asked()) != 1 {
		t.Errorf("stopped before: %v", err)
	}
	s = serve(t, func(call, int) reply { return refuse(503, CodeUnavailable, nil, map[string]string{"Retry-After": "3"}) })
	short, cancel2 := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel2()
	begin := time.Now()
	if _, err := New("", WithBaseURL(s.URL)).Tokens(short, TokensParams{}); codeOf(err) != CodeAborted || !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) > 2*time.Second {
		t.Errorf("stopped while it waited to ask again: %v after %v", err, time.Since(begin))
	}
}

// Everything after a quote stands on it, the check of the transaction too. So it has to be the answer to the question.
func TestAnAnswerHasToFitItsQuestion(t *testing.T) {
	x, other := one(), "0:"+strings.Repeat("77", 32)
	ask := QuoteParams{From: GRAM, To: x.master, Amount: Amount(x.amountIn), Wallet: x.wallet, SlippageBps: x.slippage}
	more := AmountOf(Amount(x.amountIn).Int().Add(Amount(x.amountIn).Int(), Amount("1").Int()))
	for _, lie := range []struct {
		o    object
		what string
	}{
		{object{"to": object{"asset": other}}, "another coin"}, {object{"to": object{"asset": GRAM}}, "another coin"}, {object{"side": "sell"}, "another coin"}, {object{"from": object{"asset": other}}, "another coin"},
		{object{"wallet": other}, "another wallet"}, {object{"wallet": nil}, "another wallet"}, {object{"slippageBps": x.slippage + 1}, "another slippage"}, {object{"amountIn": more}, "more than the amount asked"},
		{object{"amountIn": "900"}, "another amount"}, {object{"amountIn": "0", "warnings": []string{WarnAmountClamped}}, "another amount"}, {object{"amountIn": nil}, "an amount that is no whole number"}, {object{"amountOut": nil}, "an amount that is no whole number"}, {object{"minAmountOut": nil}, "an amount that is no whole number"}, {object{"fees": nil}, "an amount that is no whole number"},
	} {
		s := script{quotes: []reply{ok(quoteOf(lie.o))}}.serve(t)
		_, err := s.client().Quote(ctx, ask)
		if codeOf(err) != CodeBadResponse || !strings.HasSuffix(err.Error(), ": "+lie.what) {
			t.Errorf("%v: %v", lie.o, err)
		}
	}
	s := script{quotes: []reply{ok(quoteOf(object{"amountIn": "900", "warnings": []string{WarnAmountClamped}}))}}.serve(t)
	if q, err := s.client().Quote(ctx, ask); err != nil || q.AmountIn != "900" {
		t.Errorf("less, and it says so: %v", err)
	}
	if ask.SlippageBps = 0; x.slippage != 100 {
		if _, err := (script{}).serve(t).client().Quote(ctx, ask); codeOf(err) != CodeBadResponse {
			t.Errorf("the slippage nobody asked for: %v", err)
		}
	}
	// … and so everything that goes the whole way: nothing is signed
	for what, change := range map[string]func(*SwapParams){
		"another coin": func(p *SwapParams) { p.To = other }, "a hundredth of the amount": func(p *SwapParams) { p.Amount = "1000" }, "another slippage": func(p *SwapParams) { p.SlippageBps = 1 }, "another wallet": func(p *SwapParams) { p.Address = testWallet },
	} {
		var signed []Transaction
		p := swapOf(&signed)
		change(&p)
		if _, err := (script{}).serve(t).client().Swap(ctx, p); codeOf(err) != CodeBadResponse || signed != nil {
			t.Errorf("%s: %v, %d signed", what, err, len(signed))
		}
	}
	for _, o := range []object{{"wallet": object{"address": testWallet}}, {"side": "sell"}, {"amountIn": "1"}, {"minAmountOut": "1"}, {"minAmountOut": nil}} {
		var signed []Transaction
		if _, err := (script{builds: []reply{ok(buildOf(o))}}).serve(t).client().Swap(ctx, swapOf(&signed)); codeOf(err) != CodeBadResponse || signed != nil {
			t.Errorf("a build with %v: %v, %d signed", o, err, len(signed))
		}
	}
}

func TestAddressesInAnyForm(t *testing.T) {
	for _, same := range [][2]string{{testCoin, testRaw}, {testRaw, strings.ToUpper(testRaw)}, {"UQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCF8B", testRaw}, {" " + testCoin + " ", testCoin}} {
		if !sameAddress(same[0], same[1]) {
			t.Errorf("%q is not %q", same[0], same[1])
		}
	}
	for _, none := range []string{"", GRAM, "0:11", "1:" + strings.Repeat("11", 32), testCoin[:47] + "F", testCoin[:47], "kQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCLlO"} {
		if sameAddress(none, none) {
			t.Errorf("%q is an address", none)
		}
	}
}

// Many goroutines with one client: nothing is mixed up (and the race detector is silent), and as long as there are places nobody waits for another.
func TestManyAtOnce(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		if c.kind() == "quote" {
			return reply{200, quoteOf(object{"to": object{"asset": testRaw}, "amountIn": c.query.Get("amount"), "amountOut": c.query.Get("amount"), "slippageBps": 100, "wallet": nil}), map[string]string{"RateLimit-Limit": "1000", "RateLimit-Remaining": "999", "RateLimit-Reset": "1"}, false, false}
		}
		return ok(object{"address": testRaw, "decimals": 6})
	})
	shot := New("", WithBaseURL(s.URL)) // (on the real clock: one that is moved on by whoever waits runs away from those whose answers are still on their way)
	var waited atomic.Int64
	shot.pause = func(ctx context.Context, d time.Duration) error { waited.Add(1); return pauseFor(ctx, d) }
	var all sync.WaitGroup
	for i := 1; i <= 40; i++ {
		all.Add(1)
		go func() {
			defer all.Done()
			q, err := shot.Quote(ctx, QuoteParams{From: GRAM, To: testCoin, Amount: Amount(fmt.Sprint(i))})
			if err != nil || q.AmountOut != Amount(fmt.Sprint(i)) {
				t.Errorf("%d: %v", i, err)
			}
			if a, err := shot.Amount(ctx, testCoin, "1"); err != nil || a != "1000000" {
				t.Error(a, err)
			}
			shot.Limits(KindQuote)
			_ = shot.String()
		}()
	}
	all.Wait()
	if n := waited.Load(); n > 0 {
		t.Errorf("%d waits, and every place was free", n)
	}
}

func TestTokensByAddress(t *testing.T) {
	s := serve(t, func(c call, _ int) reply {
		list, asked := []any{}, strings.Split(c.query.Get("addresses"), ",")
		for _, a := range asked {
			if a != "a7" {
				list = append(list, object{"address": a})
			}
		}
		return ok(object{"tokens": list, "nextCursor": nil, "gramUsd": len(asked)})
	})
	shot := s.client()
	var none []string // (a wallet without coins: this must never ask for the coins of the whole market)
	if p, err := shot.TokensByAddress(ctx, none); err != nil || p.Tokens == nil || len(p.Tokens) != 0 || len(s.asked()) != 0 {
		t.Errorf("%+v %v, asked %d times", p, err, len(s.asked()))
	}
	if p, err := shot.TokensByAddress(ctx, []string{"a1", "a7", "a3"}); err != nil || len(p.Tokens) != 2 || p.Tokens[1].Address != "a3" || *p.GramUSD != 3 || len(p.RawJSON()) == 0 {
		t.Errorf("%+v %v", p, err)
	}
	many := make([]string, 250)
	for i := range many {
		many[i] = fmt.Sprint("a", i)
	}
	if p, err := shot.TokensByAddress(ctx, many); err != nil || len(p.Tokens) != 249 || p.Tokens[248].Address != "a249" || *p.GramUSD != 50 || many[0] != "a0" {
		t.Errorf("%d coins, %v", len(p.Tokens), err)
	}
	var sizes []int
	for _, c := range s.asked() {
		if len(c.query) != 1 {
			t.Errorf("asked with more than the addresses: %v", c.query)
		}
		sizes = append(sizes, len(strings.Split(c.query.Get("addresses"), ",")))
	}
	if !reflect.DeepEqual(sizes, []int{3, 100, 100, 50}) {
		t.Error(sizes)
	}
	if p, err := serve(t, func(call, int) reply { return refuse(400, CodeInvalidRequest, nil, nil) }).client().TokensByAddress(ctx, []string{"x"}); p != nil || codeOf(err) != CodeInvalidRequest {
		t.Error(p, err)
	}
}

func TestOwnHTTPClient(t *testing.T) {
	s := script{}.serve(t)
	n := 0
	h := &http.Client{Transport: through(func(r *http.Request) (*http.Response, error) { n++; return http.DefaultTransport.RoundTrip(r) })}
	if _, err := New("", WithBaseURL(s.URL), WithHTTPClient(h), WithHTTPClient(nil)).Track(ctx, "t", Signed{}); err != nil || n != 1 {
		t.Errorf("%v, %d requests through it", err, n)
	}
}

type through func(*http.Request) (*http.Response, error)

func (f through) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWhatIsOpenToEverybody(t *testing.T) {
	b, err := os.ReadFile("../fixtures/answers.json")
	if err != nil {
		t.Skip("the recorded answers are not here: they live beside the libraries, not in this module")
	}
	var all map[string]struct{ Answer any }
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	s := serve(t, func(c call, _ int) reply {
		name := map[string]string{"/v1/stats": "stats", "/v1/coins": "coins"}[c.path]
		if name == "" {
			name = "coin"
		}
		return ok(all[name].Answer)
	})
	var seen []string
	shot := New(testKey, WithBaseURL(s.URL), WithOnResponse(func(r ResponseInfo) { seen = append(seen, string(r.Kind)+" "+r.Path) }))
	stats, err1 := shot.Stats(ctx)
	coins, err2 := shot.Coins(ctx)
	coin, err3 := shot.Coin(ctx, " jury ")
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	var asked []string
	for _, c := range s.asked() {
		if asked = append(asked, c.method+" "+c.path); c.header.Get("Authorization") != "" {
			t.Errorf("%s with the key", c.path)
		}
	}
	if want := []string{"GET /v1/stats", "GET /v1/coins", "GET /v1/coins/jury"}; !reflect.DeepEqual(asked, want) {
		t.Error(asked)
	}
	if want := []string{"stats /v1/stats", "coins /v1/coins", "coins /v1/coins/{name}"}; !reflect.DeepEqual(seen, want) {
		t.Error(seen)
	}
	if v := stats.Views.All; stats.Views.Bot.All.Swaps == 0 || len(v.Days) == 0 || len(v.Venues) < 2 || v.Venues[0].Name == "" || v.Venues[0].Gram < v.Venues[1].Gram {
		t.Errorf("%+v", v)
	}
	if g := coins.Coins[0]; g.Name != "gram" || g.Address != "" {
		t.Errorf("%+v", g)
	}
	if coin.Symbol != "JURY" || coin.Decimals == nil || *coin.Decimals != 9 || coin.Check.Verdict != "ok" || !strings.HasPrefix(coin.Raw, "-1:") || len(coin.Pools) == 0 || len(coin.Chart.H) == 0 {
		t.Errorf("%+v", coin)
	}
	if text := FormatAmount(coin.Supply, coin); text != "2\u00a0000\u00a0000\u00a0JURY" {
		t.Errorf("%q", text)
	}
	if _, err := shot.Coin(ctx, " "); codeOf(err) != CodeInvalidRequest {
		t.Error(err)
	}
	if _, err := serve(t, func(call, int) reply { return ok(object{"symbol": "X"}) }).client().Coin(ctx, "x"); codeOf(err) != CodeBadResponse {
		t.Error(err)
	}
}
