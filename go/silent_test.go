package oneshot

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// silent is a wallet that says nothing until its context is over, and says then that it is.
func silent(over chan<- error) SignFunc {
	return func(ctx context.Context, _ Transaction) (Signed, error) {
		<-ctx.Done()
		over <- ctx.Err()
		return Signed{BOC: "too late"}, nil
	}
}

// beside gives a client on whose clock nothing lasts, and what it waited beside the wallet.
func beside(s *service, now int64) (*Client, *[]time.Duration) {
	shot, clock, waited := s.client(), time.Unix(now, 0), new([]time.Duration)
	shot.now = func() time.Time { return clock }
	shot.listen = func(ctx context.Context, d time.Duration) error {
		if ctx.Err() == nil {
			clock = clock.Add(d)
			*waited = append(*waited, d)
		}
		return ctx.Err()
	}
	return shot, waited
}

// then is a clock that stands at the hour of the story.
func then() time.Time { return time.Unix(one().now, 0) }

func told(l []*Track) string {
	var s []string
	for _, t := range l {
		s = append(s, strings.TrimSpace(string(t.Status)+" "+t.TxHash))
	}
	return strings.Join(s, ", ")
}

// A wallet that was closed, or lost its line, may have sent all the same. The chain is asked beside it.
func TestAWalletThatSaysNothing(t *testing.T) {
	pending, found := ok(trackOf(StatusPending, nil)), ok(trackOf(StatusPending, object{"txHash": "aa"}))
	s := script{tracks: []reply{pending, refuse(503, CodeUnavailable, nil, nil), pending, found, found, ok(trackOf(StatusSuccess, nil))}}.serve(t)
	shot, waited := beside(s, one().now)
	shot.retries = 0
	over, heard := make(chan error, 1), []*Track{}
	p := swapOf(nil)
	p.Sign, p.OnStatus = silent(over), func(t *Track) { heard = append(heard, t) }
	r, err := shot.Swap(ctx, p)
	if err != nil || !r.OK() || !errors.Is(<-over, context.Canceled) {
		t.Fatal(r, err)
	}
	if want := []time.Duration{10 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second}; !reflect.DeepEqual(*waited, want) {
		t.Errorf("waited %v", *waited)
	}
	if got := told(heard); got != "pending aa, success aa" { // (that it is not on the chain yet is no news while a person looks at the wallet)
		t.Error(got)
	}
	for _, c := range s.asked()[2:] {
		if c.body["trackId"] != "t1" || len(c.body) != 1 {
			t.Errorf("asked with a word the wallet has not given: %v", c.body)
		}
	}
	// found at its end already: nothing more is asked
	s = script{tracks: []reply{ok(trackOf(StatusPartial, nil))}}.serve(t)
	shot, _ = beside(s, one().now)
	if r, err = shot.Swap(ctx, p); err != nil || r.Status != StatusPartial || <-over == nil || s.paths() != "quote,build,track" {
		t.Error(r, err, s.paths())
	}
	// its time is over: that is an end, and no error
	s = script{tracks: []reply{pending, ok(trackOf(StatusExpired, object{"txHash": nil}))}}.serve(t)
	shot, _ = beside(s, one().now)
	if r, err = shot.Swap(ctx, p); err != nil || r.Status != StatusExpired || r.OK() || <-over == nil {
		t.Error(r, err)
	}
	// an unlock goes the same way
	s = serve(t, func(c call, n int) reply {
		switch {
		case c.kind() == "unlock":
			return ok(object{"locked": true, "transaction": one().request, "trackId": "u1"})
		case n < 3:
			return pending
		}
		return ok(trackOf(StatusSuccess, nil))
	})
	shot, _ = beside(s, one().now)
	x, err := shot.Unlock(ctx, UnlockParams{Token: testCoin, Address: testWallet, SkipVerify: true, Sign: silent(over)})
	if err != nil || x.Status != StatusSuccess || <-over == nil || s.paths() != "unlock,track,track" || s.asked()[2].body["trackId"] != "u1" {
		t.Error(x, err, s.paths())
	}
}

// Nothing may be asked about the chain: only the wallet is waited for, as long as the swap can live, and then a while.
func TestNobodyToAskBesideTheWallet(t *testing.T) {
	shut := refuse(403, CodeForbidden, nil, nil)
	s := script{tracks: []reply{shut}}.serve(t)
	shot, waited := beside(s, one().now)
	over := make(chan error, 1)
	p := swapOf(nil)
	p.Sign = silent(over)
	_, err := shot.Swap(ctx, p)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeTrackLost || e.TrackID() != "t1" || !errors.Is(e.Err, CodeForbidden) || <-over == nil {
		t.Error(err)
	}
	if took := time.Duration(len(*waited)) * 5 * time.Second; took < 15*time.Minute || took > 40*time.Minute {
		t.Errorf("given up after %v", took)
	}
	// the wallet speaks after all, and the service answers again
	var once sync.Once
	asked := make(chan struct{})
	s = serve(t, func(c call, _ int) reply {
		switch c.kind() {
		case "quote":
			return ok(quoteOf(nil))
		case "build":
			return ok(buildOf(nil))
		}
		if c.body["externalBoc"] != "at last" {
			once.Do(func() { close(asked) })
			return shut
		}
		return ok(trackOf(StatusSuccess, nil))
	})
	shot, _ = beside(s, one().now)
	shot.now = then
	p.Sign = func(context.Context, Transaction) (Signed, error) { <-asked; return Signed{BOC: "at last"}, nil }
	if r, err := shot.Swap(ctx, p); err != nil || !r.OK() {
		t.Error(r, err)
	}
	// … or says no: nothing was sent, and there is no swap to ask for
	s = script{tracks: []reply{ok(trackOf(StatusPending, nil))}}.serve(t)
	shot, _ = beside(s, one().now)
	shot.now = then
	p.Sign = func(context.Context, Transaction) (Signed, error) {
		for len(s.asked()) < 4 {
			time.Sleep(time.Millisecond)
		}
		return Signed{}, CodeRejected
	}
	if _, err := shot.Swap(ctx, p); !errors.As(err, &e) || e.Code != CodeRejected || e.TrackID() != "" {
		t.Error(err)
	}
}

// Whatever the wallet does, a caller who stops is let go at once, and knows what to ask for later.
func TestStoppedBesideTheWallet(t *testing.T) {
	s := script{}.serve(t)
	stopped, cancel := context.WithCancel(ctx)
	deaf := make(chan struct{})
	p := swapOf(nil)
	p.Sign = func(context.Context, Transaction) (Signed, error) { cancel(); <-deaf; return Signed{}, nil }
	_, err := s.client().Swap(stopped, p)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeAborted || e.TrackID() != "t1" || !errors.Is(err, context.Canceled) || s.paths() != "quote,build" {
		t.Error(err, s.paths())
	}
	close(deaf)
	// a wallet that stops with it says the same
	stopped, cancel = context.WithCancel(ctx)
	p.Sign = func(ctx context.Context, _ Transaction) (Signed, error) {
		cancel()
		return Signed{}, &Error{Code: CodeAborted, Err: ctx.Err()}
	}
	if _, err = s.client().Swap(stopped, p); !errors.As(err, &e) || e.Code != CodeAborted || e.TrackID() != "t1" {
		t.Error(err)
	}
	http := s.Client().Transport.(interface{ CloseIdleConnections() })
	http.CloseIdleConnections()
	b := make([]byte, 1<<18)
	for i := 0; ; i++ {
		text := string(b[:runtime.Stack(b, true)])
		if !strings.Contains(text, ").signature") {
			break
		} else if i == 100 {
			t.Fatalf("a wallet's goroutine is left behind\n%s", text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A mistake in Sign comes out where Swap was called, and is not a word of the wallet.
func TestSignThatBreaks(t *testing.T) {
	p := swapOf(nil)
	p.Sign = func(context.Context, Transaction) (Signed, error) { panic("my own mistake") }
	func() {
		defer func() {
			if r := fmt.Sprint(recover()); !strings.Contains(r, "Sign panicked: my own mistake") || !strings.Contains(r, "silent_test.go") {
				t.Errorf("%.300s", r)
			}
		}()
		_, err := script{}.serve(t).client().Swap(ctx, p)
		t.Error("it is hidden: ", err)
	}()
	// one that leaves without a word is not a no: the chain is asked
	p.Sign = func(context.Context, Transaction) (Signed, error) { runtime.Goexit(); return Signed{}, nil }
	if r, err := (script{}).serve(t).client().Swap(ctx, p); err != nil || !r.OK() {
		t.Error(r, err)
	}
	if r, err := (script{tracks: []reply{ok(trackOf(StatusExpired, nil))}}).serve(t).client().Swap(ctx, p); err != nil || r.Status != StatusExpired || r.SignError == nil || r.SignError.Error() != "the wallet's Sign ended without a word" {
		t.Error(r, err)
	}
}

// After the wallet was asked, every error says which swap it is about; before, and when nothing was sent, none does.
func TestWhichSwapAnErrorIsAbout(t *testing.T) {
	for _, code := range []Code{CodeInvalidRequest, CodeUnauthorized, CodeForbidden, CodeNotFound, CodeNotImplemented} {
		s := script{tracks: []reply{refuse(400, code, object{"field": "x"}, nil)}}.serve(t)
		shot := s.client()
		shot.now = then
		_, err := shot.Swap(ctx, swapOf(nil))
		_, err2 := s.client().Wait(ctx, "t5", WaitParams{})
		var e, e2 *Error
		if !errors.As(err, &e) || e.Code != code || e.TrackID() != "t1" || e.Details["field"] != "x" || e.RequestID != "r_1" || !errors.As(err2, &e2) || e2.Code != code || e2.TrackID() != "t5" {
			t.Errorf("%s: %+v, %+v", code, e, e2)
		}
	}
	for _, x := range []struct {
		sign error
		end  Status
		code Code
	}{{CodeRejected, StatusSuccess, CodeRejected}, {&Error{Code: CodeSendFailed, Details: map[string]any{"boc": "te6mine"}}, StatusExpired, ""}, {&Error{Code: CodeNetworkError}, StatusSuccess, CodeNetworkError}} {
		s := script{tracks: []reply{ok(trackOf(x.end, nil))}}.serve(t)
		p := swapOf(nil)
		p.Sign = func(context.Context, Transaction) (Signed, error) { return Signed{}, x.sign }
		r, err := s.client().Swap(ctx, p)
		var e *Error
		if x.code == "" {
			if a := s.asked(); err != nil || r.Status != StatusExpired || !errors.Is(r.SignError, CodeSendFailed) || a[2].body["externalBoc"] != "te6mine" { // (what a wallet of one's own has signed helps to find it)
				t.Error(r, err, a)
			}
		} else if !errors.As(err, &e) || e.Code != x.code || e.TrackID() != "" {
			t.Errorf("%v: %v", x.sign, err)
		}
	}
}

// What the wallet has more of now: on a sale less the fees, which left it by themselves.
func TestNet(t *testing.T) {
	gram := func(n Amount) Received { return Received{Asset: GRAM, Symbol: "GRAM", Amount: n} }
	coin := Received{Asset: testRaw, Symbol: "X", Amount: "70"}
	fees := Fees{PlatformFeeNano: "10", PartnerFeeNano: "5"}
	for what, x := range map[string]struct {
		q         Quote
		got, want []Received
	}{
		"a purchase":                   {Quote{Side: SideBuy, Fees: fees}, []Received{coin, gram("40")}, []Received{coin, gram("40")}},
		"a sale":                       {Quote{Side: SideSell, Fees: fees}, []Received{gram("40")}, []Received{gram("25")}},
		"a sale that hardly pays them": {Quote{Side: SideSell, Fees: fees}, []Received{gram("12"), gram("4")}, []Received{gram("0"), gram("1")}},
		"a sale that ended half way":   {Quote{Side: SideSell, Fees: fees}, []Received{coin}, []Received{coin}},
		"nothing":                      {Quote{Side: SideSell, Fees: fees}, nil, nil},
		"an amount nobody told":        {Quote{Side: SideSell, Fees: Fees{PlatformFeeNano: "10"}}, []Received{gram("")}, []Received{gram("")}},
	} {
		was := fmt.Sprint(x.got)
		if n := kept(x.got, &x.q); !reflect.DeepEqual(n, x.want) || fmt.Sprint(x.got) != was {
			t.Errorf("%s: %+v", what, n)
		}
	}
	r, err := (script{}).serve(t).client().Swap(ctx, swapOf(nil))
	if err != nil || !reflect.DeepEqual(r.Net, r.Received) || len(r.Net) != 1 {
		t.Error(r, err)
	}
}
