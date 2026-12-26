package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTheWholeWay(t *testing.T) {
	s := script{tracks: []reply{ok(trackOf(StatusPending, nil)), ok(trackOf(StatusPending, nil)), ok(trackOf(StatusSuccess, nil))}}.serve(t)
	var signed []Transaction
	var seen, order []string
	p := swapOf(&signed)
	p.ValidFor = 90 * time.Second
	p.OnStatus = func(t *Track) { seen = append(seen, string(t.Status)) }
	p.BeforeSign = func(_ context.Context, q *Quote, b *Build) error {
		order = append(order, fmt.Sprint(q.QuoteID, b.TrackID, len(signed)))
		return nil
	}
	r, err := s.client().Swap(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK() || r.TxHash != "aa" || r.Received[0].Amount != "7" || r.Quote.QuoteID != "q1" || r.Build.BuildID != "b1" || r.Track == nil || len(signed) != 1 {
		t.Errorf("%+v", r)
	}
	if s.paths() != "quote,build,track,track,track" || !reflect.DeepEqual(seen, []string{"pending", "success"}) || !reflect.DeepEqual(order, []string{"q1t10"}) {
		t.Error(s.paths(), seen, order)
	}
	if a := s.asked(); a[2].body["externalBoc"] != "te6signed" || a[2].body["trackId"] != "t1" || a[1].body["validForSeconds"] != 90.0 || a[1].body["accept"] != nil {
		t.Error(a[1].body, a[2].body)
	}
}

func TestProvenBeforeItIsSigned(t *testing.T) {
	x := one()
	x.recorded(t)
	go1 := func(reads Reads, build any) (Transaction, error) {
		var signed []Transaction
		s := script{builds: []reply{ok(buildOf(object{"transaction": build}))}}.serve(t)
		shot, p := s.client(), swapOf(&signed)
		shot.now = func() time.Time { return time.Unix(x.now, 0) }
		p.SkipVerify, p.Reads = false, reads
		_, err := shot.Swap(ctx, p)
		if (err == nil) != (len(signed) == 1) {
			t.Errorf("%d signed, and %v", len(signed), err)
		}
		if err != nil {
			return Transaction{}, err
		}
		return signed[0], nil
	}
	tx, err := go1(answers{x.Case}, x.Request)
	if err != nil {
		t.Fatal(err)
	}
	var want Transaction
	if err := json.Unmarshal(x.Request, &want); err != nil || !reflect.DeepEqual(tx.Messages, want.Messages) || tx.ValidUntil != want.ValidUntil || tx.From != x.wallet || tx.Network != "-239" {
		t.Errorf("signed is another transaction (%v)", err)
	}
	for _, a := range x.Altered[:40] {
		if _, err := go1(answers{x.Case}, a.Request); codeOf(err) != CodeUnverified {
			t.Errorf("%s: %v", a.Name, err)
		}
	}
	_, err = go1(deaf{}, x.Request)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeUnverified || !errors.Is(err, ErrUnread) || e.Details["unread"] != true {
		t.Errorf("nobody to ask: %v", err)
	}
}

func TestConfirmAndRisks(t *testing.T) {
	try := func(x script, change func(*SwapParams)) (*service, error, int) {
		s := x.serve(t)
		var signed []Transaction
		p := swapOf(&signed)
		change(&p)
		_, err := s.client().Swap(ctx, p)
		return s, err, len(signed)
	}
	s, err, n := try(script{}, func(p *SwapParams) {
		p.Confirm = func(_ context.Context, _, _ *Quote) (bool, []string) { return false, []string{RiskHoneypot} }
	})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeDeclined || n != 0 || s.paths() != "quote" || e.Quote().QuoteID != "q1" {
		t.Error(err, n, s.paths())
	}
	if s, err, n = try(script{quotes: []reply{ok(quoteOf(object{"quoteId": nil, "warnings": []string{WarnLaunchpad}}))}}, func(*SwapParams) {}); codeOf(err) != CodeNotBuildable || n != 0 || s.paths() != "quote" {
		t.Error(err, n, s.paths())
	}
	trap := script{quotes: []reply{ok(quoteOf(object{"mustAccept": []string{RiskHoneypot}}))}}
	if s, err, n = try(trap, func(*SwapParams) {}); !errors.As(err, &e) || e.Code != CodeRiskNotAccepted || !reflect.DeepEqual(e.Details["mustAccept"], []string{RiskHoneypot}) || e.Quote() == nil || n != 0 || s.paths() != "quote" {
		t.Error(err, n, s.paths())
	}
	if s, err, n = try(trap, func(p *SwapParams) { p.Accept = []string{RiskHoneypot} }); err != nil || n != 1 || fmt.Sprint(s.asked()[1].body["accept"]) != "[honeypot]" {
		t.Error(err, n, s.asked()[1].body)
	}
	if _, err, n = try(trap, func(p *SwapParams) {
		p.Confirm = func(_ context.Context, q, _ *Quote) (bool, []string) { return true, q.MustAccept }
	}); err != nil || n != 1 {
		t.Error(err, n)
	}
	if _, err, n = try(trap, func(p *SwapParams) {
		p.Confirm = func(_ context.Context, _, _ *Quote) (bool, []string) { return true, nil }
	}); codeOf(err) != CodeRiskNotAccepted || n != 0 {
		t.Error("a bare yes accepts a risk: ", err, n)
	}
	for _, x := range []struct {
		field  string
		change func(*SwapParams)
	}{
		{"sign", func(p *SwapParams) { p.Sign = nil }}, {"wallet", func(p *SwapParams) { p.Address = "" }}, {"wallet", func(p *SwapParams) { p.Address = "x" }}, {"wallet", func(p *SwapParams) { p.Address = testCoin[:47] + "F" }},
		{"wallet", func(p *SwapParams) { p.Address, p.Wallet = "", &own{} }}, {"minAmountOut", func(p *SwapParams) { p.MinAmountOut = "1.5" }}, {"amount", func(p *SwapParams) { p.Amount = "0" }},
	} {
		if s, err, _ = try(script{}, x.change); codeOf(err) != CodeInvalidRequest || !errors.As(err, &e) || e.Details["field"] != x.field || s.paths() != "" || strings.Contains(err.Error(), "SCALF") {
			t.Errorf("%s: %v %s", x.field, err, s.paths())
		}
	}
	full := errors.New("the disk is full")
	if _, err, n = try(script{}, func(p *SwapParams) {
		p.BeforeSign = func(context.Context, *Quote, *Build) error { return full }
	}); err != full || n != 0 {
		t.Errorf("BeforeSign stops it: %v, %d signed", err, n)
	}
}

func TestAPriceThatMoves(t *testing.T) {
	x := one()
	n := Amount(x.minOut).Int()
	less := object{"quoteId": "q2", "minAmountOut": AmountOf(n.Sub(n, Amount("1").Int()))}
	moved, same := refuse(409, CodeQuoteMoved, nil, nil), ok(quoteOf(object{"quoteId": "q3"}))
	first := ok(quoteOf(nil))

	s := script{quotes: []reply{first, same}, builds: []reply{refuse(410, CodeQuoteExpired, nil, nil), ok(buildOf(nil))}}.serve(t)
	if _, err := s.client().Swap(ctx, swapOf(nil)); err != nil || s.paths() != "quote,build,quote,build,track" || s.asked()[3].body["quoteId"] != "q3" {
		t.Error("one of the same worth is taken: ", err, s.paths())
	}
	var signed []Transaction
	var e *Error
	s = script{quotes: []reply{first, ok(quoteOf(less))}, builds: []reply{moved}}.serve(t)
	if _, err := s.client().Swap(ctx, swapOf(&signed)); !errors.As(err, &e) || e.Code != CodePriceMoved || !e.Requote() || e.Quote().QuoteID != "q2" || !errors.Is(e.Err, CodeQuoteMoved) || signed != nil || s.paths() != "quote,build,quote" {
		t.Error("a worse one never silently: ", err, len(signed), s.paths())
	}
	// the person is asked again, and is told of the quote they saw last: the second screen must not look like the first
	var asked []string
	p := swapOf(nil)
	p.Confirm = func(_ context.Context, q, before *Quote) (bool, []string) {
		was := "none"
		if before != nil {
			was = before.QuoteID
		}
		asked = append(asked, was+">"+q.QuoteID)
		return true, nil
	}
	s = script{quotes: []reply{first, ok(quoteOf(less)), ok(quoteOf(object{"quoteId": "q3", "amountOut": "900", "minAmountOut": "890"}))}, builds: []reply{moved, moved, ok(buildOf(object{"minAmountOut": "890"}))}}.serve(t)
	if _, err := s.client().Swap(ctx, p); err != nil || strings.Join(asked, ",") != "none>q1,q1>q2,q2>q3" {
		t.Error("the person is asked again: ", err, asked)
	}
	p = swapOf(nil)
	p.MinAmountOut = AmountOf(n.Add(n, Amount("2").Int()))
	if s = (script{}).serve(t); true {
		if _, err := s.client().Swap(ctx, p); codeOf(err) != CodePriceMoved || s.paths() != "quote" {
			t.Error("less than the caller's own least: ", err, s.paths())
		}
	}
	s = script{builds: []reply{moved}}.serve(t)
	if _, err := s.client().Swap(ctx, swapOf(nil)); codeOf(err) != CodeQuoteMoved || s.paths() != "quote,build,quote,build,quote,build,quote,build" {
		t.Error("a price that never stands still: ", err, s.paths())
	}
	s = script{quotes: []reply{first, ok(quoteOf(object{"quoteId": nil}))}, builds: []reply{moved}}.serve(t)
	if _, err := s.client().Swap(ctx, swapOf(nil)); codeOf(err) != CodeNotBuildable {
		t.Error("a coin that is only shown by now: ", err)
	}
}

// How far a swap may move the price: 15 % when nobody looks at the number, as far as a person agrees to when somebody does, and what was named in either case.
func TestTheMostItMayMoveThePrice(t *testing.T) {
	moves := func(id string, bps int) reply { return ok(quoteOf(object{"quoteId": id, "priceImpactBps": bps})) }
	for _, x := range []struct {
		impact, most int
		person, fine bool
	}{
		{1500, 0, false, true}, {1501, 0, false, false}, {4000, 5000, false, true}, {101, 100, false, false}, {100, 100, false, true},
		{6000, 0, true, true}, {301, 300, true, false}, {300, 300, true, true},
	} {
		s := script{quotes: []reply{moves("q1", x.impact)}}.serve(t)
		var signed []Transaction
		p, asked := swapOf(&signed), 0
		if p.MaxImpactBps = x.most; x.person {
			p.Confirm = func(_ context.Context, _, _ *Quote) (bool, []string) { asked++; return true, nil }
		}
		_, err := s.client().Swap(ctx, p)
		if x.fine {
			if err != nil || len(signed) != 1 || x.person && asked != 1 {
				t.Errorf("%+v: %v", x, err)
			}
			continue
		}
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeHighImpact || e.Quote().PriceImpactBps != x.impact || e.Requote() || e.Retryable() || asked != 0 || signed != nil || s.paths() != "quote" {
			t.Errorf("%+v: %v, asked %d times, %s", x, err, asked, s.paths())
		}
	}
	// a quote made anew is held to it as well, whatever it promises, and nobody is asked about it
	for _, least := range []Amount{Amount(one().minOut), "1"} {
		worse := ok(quoteOf(object{"quoteId": "q2", "priceImpactBps": 1501, "amountOut": least, "minAmountOut": least}))
		s := script{quotes: []reply{moves("q1", 1500), worse}, builds: []reply{refuse(409, CodeQuoteMoved, nil, nil)}}.serve(t)
		p, asked := swapOf(nil), 0
		p.MaxImpactBps, p.Confirm = 1500, func(_ context.Context, _, _ *Quote) (bool, []string) { asked++; return true, nil }
		var e *Error
		if _, err := s.client().Swap(ctx, p); !errors.As(err, &e) || e.Code != CodeHighImpact || e.Quote().QuoteID != "q2" || asked != 1 || s.paths() != "quote,build,quote" ||
			e.Details["maxImpactBps"] != 1500 ||
			e.Error() != "oneshot: high_impact: this swap would move the price by 15.01 %, more than 15 %: take less, or name MaxImpactBps if it is meant" {
			t.Errorf("%v, asked %d times, %s", err, asked, s.paths())
		}
	}
	p := swapOf(nil)
	p.MaxImpactBps = -1
	if s := (script{}).serve(t); true {
		if _, err := s.client().Swap(ctx, p); codeOf(err) != CodeInvalidRequest || s.paths() != "" {
			t.Error(err, s.paths())
		}
	}
}

// A quote made anew that promises no less, but moves the price a per cent further than the person saw, is shown again: Verify lets the parts of a split stand as far apart as the quote says. A little further, or
// with nobody to ask, it is not; and the parts never stand further apart than it says.
func TestAnImpactNobodyHasSeen(t *testing.T) {
	n := 0
	for _, c := range cases(t) {
		for _, a := range c.Also {
			n++
			v, told := paramsFor(t, &c), int(a.ImpactBps)
			quote := func(id string, impact int, less int64) reply {
				q := *v.Quote
				q.QuoteID, q.PriceImpactBps, q.MinAmountOut = id, impact, AmountOf(new(big.Int).Sub(q.MinAmountOut.Int(), big.NewInt(less)))
				b, _ := json.Marshal(&q)
				return ok(string(b))
			}
			build := ok(buildOf(object{"transaction": a.Request, "wallet": object{"address": c.Ask.Wallet}, "side": c.Ask.Side, "amountIn": c.Ask.AmountIn, "minAmountOut": v.Quote.MinAmountOut}))
			for _, x := range []struct {
				shown, named int
				less         int64  // it promises that much less
				says         string // what the person says to every quote, "" when nobody is asked
				asked        int
				end          Code // "": it is signed
			}{
				{100, 9000, 0, "yy", 2, ""}, {100, 9000, 0, "yn", 2, CodeDeclined}, {told, 9000, 0, "yy", 2, ""}, {100, told, 1, "yy", 2, ""}, {100, told - 1, 1, "yy", 2, CodeUnverified},
				{told - 100, told, 0, "yy", 1, ""}, {told - 100, told - 1, 0, "yy", 1, CodeUnverified}, {100, told, 0, "", 0, ""}, {100, told, 1, "", 0, CodePriceMoved},
			} {
				s := script{quotes: []reply{quote("q1", x.shown, 0), quote("q2", x.named, x.less)}, builds: []reply{refuse(409, CodeQuoteMoved, nil, nil), build}}.serve(t)
				shot, asked := s.client(), 0
				shot.now = func() time.Time { return v.Now }
				p := SwapParams{From: v.Quote.From.Asset, To: v.Quote.To.Asset, Amount: v.Quote.AmountIn, Address: c.Ask.Wallet, SlippageBps: v.Quote.SlippageBps, MaxMessages: v.MaxMessages, PartnerFeeTo: v.PartnerFeeTo, Reads: v.Reads}
				p.Sign = func(context.Context, Transaction) (Signed, error) { return Signed{}, nil }
				if x.says != "" {
					p.Confirm = func(_ context.Context, _, _ *Quote) (bool, []string) { asked++; return x.says[asked-1] == 'y', nil }
				}
				r, err := shot.Swap(ctx, p)
				if asked != x.asked || codeOf(err) != x.end || x.end == "" && (err != nil || r.Quote.QuoteID != "q2" || r.Quote.PriceImpactBps != x.named) {
					t.Errorf("%s, told of %d: shown %d, then %d: %v, asked %d times", c.Name, told, x.shown, x.named, err, asked)
				}
			}
		}
	}
	if n < 12 {
		t.Errorf("%d splits, there should be 12", n)
	}
}

// What a failed signature means: a no, nothing signed, or nobody knows.
func TestTheWalletsAnswers(t *testing.T) {
	var late error // what the result says of the wallet's own error
	try := func(sign error, end Status) (*service, error, []error) {
		s := script{tracks: []reply{ok(trackOf(end, nil))}}.serve(t)
		var heard []error
		p := swapOf(nil)
		p.Sign = func(context.Context, Transaction) (Signed, error) { return Signed{}, sign }
		p.OnSignError = func(err error) { heard = append(heard, err) }
		r, err := s.client().Swap(ctx, p)
		if late = nil; err == nil {
			if late = r.SignError; r.Status != end {
				t.Errorf("%v: %s, not %s", sign, r.Status, end)
			}
		}
		return s, err, heard
	}
	for _, no := range []error{errors.New("Reject request"), errors.New("UserRejectsError: user declined"), errors.New("User declined the transaction"), errors.New("cancelled by the user"), errors.New("User canceled"), CodeRejected, fmt.Errorf("the bridge: %w", CodeRejected)} {
		if s, err, heard := try(no, StatusSuccess); codeOf(err) != CodeRejected || !errors.Is(err, no) || s.paths() != "quote,build" || heard != nil {
			t.Errorf("%v: %v %s", no, err, s.paths())
		}
	}
	timeout := &net.OpError{Op: "read", Err: errors.New("the peer rejected it")}
	for _, lost := range []error{
		errors.New("bridge closed"), context.DeadlineExceeded, fmt.Errorf("sending: %w", context.Canceled), errors.New("stream error: stream ID 5; CANCEL; received from peer"), timeout,
		errors.New("LITE_SERVER_UNKNOWN: inbound external message rejected by transaction 9A: exitcode=33"), &Error{Code: CodeSendFailed, Message: "external message rejected by transaction"},
	} {
		for _, end := range []Status{StatusSuccess, StatusExpired} { // (it is never given back as the error: it stands beside the end, whatever that is)
			if s, err, heard := try(lost, end); err != nil || late != lost || s.paths() != "quote,build,track" || len(heard) != 1 || heard[0] != lost {
				t.Errorf("%v is not a no: %v %s, beside the end %v", lost, err, s.paths(), late)
			}
		}
	}
	for _, sure := range []error{&Error{Code: CodeNetworkError, Message: "the wallet's number could not be read"}, &Error{Code: CodeWalletMessageLimit}, fmt.Errorf("mine: %w", &Error{Code: CodeAborted})} {
		if s, err, heard := try(sure, StatusSuccess); err != sure || s.paths() != "quote,build" || heard != nil {
			t.Errorf("nothing was signed: %v %s", err, s.paths())
		}
	}
	for _, x := range []struct {
		signed Signed
		want   string
	}{{Signed{BOC: "x"}, `{"externalBoc":"x","trackId":"t1"}`}, {Signed{Hash: "y"}, `{"messageHash":"y","trackId":"t1"}`}, {Signed{}, `{"trackId":"t1"}`}} {
		s := script{}.serve(t)
		p := swapOf(nil)
		p.Sign = func(context.Context, Transaction) (Signed, error) { return x.signed, nil }
		if _, err := s.client().Swap(ctx, p); err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(s.asked()[2].body); string(b) != x.want {
			t.Errorf("%+v is told as %s", x.signed, b)
		}
	}
	s := script{tracks: []reply{ok(trackOf(StatusRefunded, object{"returned": []any{object{"asset": GRAM, "symbol": "GRAM", "decimals": 9, "amount": "9"}}}))}}.serve(t)
	if r, err := s.client().Swap(ctx, swapOf(nil)); err != nil || r.OK() || r.Status != StatusRefunded || r.Returned[0].Amount != "9" {
		t.Errorf("an end that is not success is a result: %+v %v", r, err)
	}
}

// own is a wallet that signs by itself.
type own struct {
	address string
	err     error
	signed  int
}

func (w *own) Address() string  { return w.address }
func (w *own) MaxMessages() int { return 255 }
func (w *own) Sign(context.Context, Transaction) (Signed, error) {
	w.signed++
	return Signed{BOC: "own"}, w.err
}

func TestAWalletGoesIntoSwapByItself(t *testing.T) {
	for _, x := range []struct {
		err  error
		end  Status
		code Code
	}{{nil, StatusSuccess, ""}, {&Error{Code: CodeSendFailed}, StatusSuccess, ""}, {&Error{Code: CodeSendFailed}, StatusExpired, ""}, {&Error{Code: CodeNetworkError}, StatusSuccess, CodeNetworkError}} {
		s := script{tracks: []reply{ok(trackOf(x.end, nil))}}.serve(t)
		w := &own{address: one().wallet, err: x.err}
		p := swapOf(nil)
		p.Wallet, p.Address, p.Sign, p.MaxMessages = w, "", nil, 0
		r, err := s.client().Swap(ctx, p)
		if err == nil && (r.Status != x.end || r.SignError != x.err) {
			t.Errorf("%+v: %s, and beside it %v", x, r.Status, r.SignError)
		}
		if codeOf(err) != x.code || w.signed != 1 || s.asked()[0].query.Get("maxMessages") != "255" || s.asked()[0].query.Get("wallet") != w.address {
			t.Errorf("%+v: %v, asked %v", x, err, s.asked()[0].query)
		}
		if a := s.asked(); x.code != CodeNetworkError && a[2].body["externalBoc"] != "own" {
			t.Errorf("%+v: what it signed is not told: %v", x, a[2].body)
		}
	}
}

func TestStoppedAfterTheSignature(t *testing.T) {
	s := script{tracks: []reply{ok(trackOf(StatusPending, nil))}}.serve(t)
	stopped, cancel := context.WithCancel(ctx)
	p := swapOf(nil)
	p.OnStatus = func(*Track) { cancel() }
	_, err := New("", WithBaseURL(s.URL)).Swap(stopped, p)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeAborted || !errors.Is(err, context.Canceled) || e.TrackID() != "t1" {
		t.Errorf("the id to go on with is not there: %v", err)
	}
	// … and before it: nothing is signed, and there is no id
	stopped, cancel = context.WithCancel(ctx)
	var signed []Transaction
	p = swapOf(&signed)
	p.Confirm = func(_ context.Context, _, _ *Quote) (bool, []string) { cancel(); return true, nil }
	if _, err = s.client().Swap(stopped, p); !errors.As(err, &e) || e.Code != CodeAborted || e.TrackID() != "" || signed != nil {
		t.Errorf("%v, %d signed", err, len(signed))
	}
}
