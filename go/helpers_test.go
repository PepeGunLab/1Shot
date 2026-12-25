package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pepegunlab/1shot/go/internal/recorded"
)

const (
	testKey  = "p1s_sk_SSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSSS"
	testCoin = "EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE"
	testRaw  = "0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208"
)

var testWallet = "0:" + strings.Repeat("11", 32)

// call is a question as the made-up service heard it.
type call struct {
	method, path string
	query        url.Values
	header       http.Header
	body         map[string]any
}

// kind is the last word of its path: quote, build, track …
func (c call) kind() string { return c.path[strings.LastIndex(c.path, "/")+1:] }

// reply is an answer: any body that can be written as JSON, a string as it is. lost: the connection breaks. silent: nobody answers.
type reply struct {
	status       int
	body         any
	header       map[string]string
	lost, silent bool
}

func ok(body any) reply { return reply{status: 200, body: body} }

func refuse(status int, code Code, details map[string]any, header map[string]string) reply {
	e := map[string]any{"code": code, "message": code, "requestId": "r_1"}
	if details != nil {
		e["details"] = details
	}
	return reply{status: status, body: map[string]any{"error": e}, header: header}
}

// service is a made-up one that answers by a function, and keeps what it was asked.
type service struct {
	*httptest.Server
	mu    sync.Mutex
	calls []call
}

func serve(t testing.TB, answer func(c call, n int) reply) *service {
	s := new(service)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := call{method: r.Method, path: r.URL.EscapedPath(), query: r.URL.Query(), header: r.Header}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			if err := json.Unmarshal(b, &c.body); err != nil {
				t.Errorf("a body that is no JSON: %s", b)
			}
		}
		s.mu.Lock()
		s.calls = append(s.calls, c)
		n := len(s.calls)
		s.mu.Unlock()
		a := answer(c, n)
		if a.silent {
			<-r.Context().Done()
			return
		}
		if a.lost {
			panic(http.ErrAbortHandler)
		}
		for k, v := range a.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(a.status)
		if text, is := a.body.(string); is {
			_, _ = io.WriteString(w, text)
		} else {
			_ = json.NewEncoder(w).Encode(a.body)
		}
	}))
	s.Config.SetKeepAlivesEnabled(false) // (else net/http by itself asks again on a line it had used before)
	s.Start()
	t.Cleanup(s.Close)
	return s
}

func (s *service) asked() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]call(nil), s.calls...)
}

// paths are the kinds of what was asked, in a row.
func (s *service) paths() string {
	var l []string
	for _, c := range s.asked() {
		l = append(l, c.kind())
	}
	return strings.Join(l, ",")
}

// client asks this service, and does not really wait between two questions: a pause moves its clock on, and those that wait side by side move it once, not one after another.
func (s *service) client(o ...Option) *Client {
	c := New("", append([]Option{WithBaseURL(s.URL)}, o...)...)
	var ahead atomic.Int64
	c.now = func() time.Time { return time.Now().Add(time.Duration(ahead.Load())) }
	c.pause = func(ctx context.Context, d time.Duration) error {
		was := ahead.Load()
		for to := was + int64(d); was < to && !ahead.CompareAndSwap(was, to); was = ahead.Load() {
		}
		return ctx.Err()
	}
	c.listen = func(ctx context.Context, _ time.Duration) error { <-ctx.Done(); return ctx.Err() } // (a wallet has all the time it wants)
	return c
}

// script is a service that answers each kind of question by a list, the last one again and again.
type script struct{ quotes, builds, tracks []reply }

func (x script) serve(t testing.TB) *service {
	var mu sync.Mutex
	n := map[string]int{}
	return serve(t, func(c call, _ int) reply {
		mu.Lock()
		defer mu.Unlock()
		k := c.kind()
		l := map[string][]reply{"quote": x.quotes, "build": x.builds, "track": x.tracks}[k]
		if l == nil {
			l = map[string][]reply{"quote": {ok(quoteOf(nil))}, "build": {ok(buildOf(nil))}, "track": {ok(trackOf(StatusSuccess, nil))}}[k]
		}
		i := min(n[k], len(l)-1)
		n[k]++
		return l[i]
	})
}

// story is one recorded build, a purchase with one fee, and the clock it lives by. Without the record a plain one stands in its place.
type story struct {
	*recorded.Case
	amountIn, minOut, wallet, master, fee string
	slippage, messages                    int
	now                                   int64
	request                               any
}

var one = sync.OnceValue(func() story {
	b, err := recorded.Load("..")
	if err != nil {
		return story{amountIn: "1000", minOut: "900", wallet: testWallet, master: testRaw, fee: "10000000", slippage: 100, messages: 4, now: 1_800_000_000, request: map[string]any{"validUntil": 1_800_000_100, "network": "-239", "messages": []any{}}}
	}
	for i := range b.Cases {
		if c := &b.Cases[i]; c.Ask.Side == "buy" && len(c.Ask.Fees) == 1 && c.Ask.CutBps == 0 {
			return story{c, c.Ask.AmountIn, c.Ask.MinOut, c.Ask.Wallet, c.Ask.Master, c.Ask.Fees[0].Nano, int(c.Ask.SlippageBps), c.Ask.MaxMessages, c.Ask.Now, c.Request}
		}
	}
	panic("no purchase in the record")
})

func (s story) recorded(t testing.TB) {
	t.Helper()
	if s.Case == nil {
		t.Skip("the recorded builds are not here: they live beside the libraries, not in this module")
	}
}

// object is a piece of JSON.
type object = map[string]any

func with(m, o object) object {
	for k, v := range o {
		m[k] = v
	}
	return m
}

func quoteOf(o object) object {
	s := one()
	return with(object{
		"quoteId": "q1", "expiresAt": s.now + 30, "side": "buy", "wallet": s.wallet, "from": object{"asset": GRAM, "symbol": "GRAM", "decimals": 9}, "to": object{"asset": s.master, "symbol": "X", "decimals": 9},
		"amountIn": s.amountIn, "amountOut": s.minOut, "minAmountOut": s.minOut, "slippageBps": s.slippage, "priceImpactBps": 1, "route": object{"kind": "single", "legs": []any{}}, "defaultPool": nil, "savedNano": nil,
		"fees": object{"platformFeeNano": s.fee, "partnerFeeNano": "0", "how": "separate-message"}, "gramUsd": nil, "mustAccept": []string{}, "warnings": []string{},
	}, o)
}

func buildOf(o object) object {
	s := one()
	return with(object{"quoteId": "q1", "buildId": "b1", "trackId": "t1", "wallet": object{"address": s.wallet, "friendly": "UQ"}, "side": "buy", "amountIn": s.amountIn, "amountOut": s.minOut, "minAmountOut": s.minOut, "transaction": s.request}, o)
}

func trackOf(status Status, o object) object {
	s := one()
	t := object{"status": status, "final": status != StatusPending, "received": []any{}, "returned": []any{}, "legs": []any{object{"queryId": "1", "dex": "dedust", "status": status}}, "txHash": nil, "validUntil": s.now + 100, "updatedAt": s.now}
	if status != StatusPending {
		t["txHash"] = "aa"
	}
	if status == StatusSuccess {
		t["received"] = []any{object{"asset": s.master, "symbol": "X", "decimals": 9, "amount": "7", "exact": true}}
	}
	return with(t, o)
}

// swapOf is a swap of the story: not checked, signed by a wallet that keeps what it was shown.
func swapOf(signed *[]Transaction) SwapParams {
	s := one()
	return SwapParams{From: GRAM, To: s.master, Amount: Amount(s.amountIn), Address: s.wallet, SlippageBps: s.slippage, MaxMessages: s.messages, SkipVerify: true, Sign: func(_ context.Context, tx Transaction) (Signed, error) {
		if signed != nil {
			*signed = append(*signed, tx)
		}
		return Signed{BOC: "te6signed"}, nil
	}}
}

func codeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err != nil {
		return "not an *Error: " + Code(err.Error())
	}
	return ""
}

// answers is the chain as the record has it.
type answers struct{ c *recorded.Case }

func (a answers) Account(_ context.Context, address string) (*Account, error) {
	x, err := a.c.Account(address)
	if err != nil || x == nil {
		return nil, err
	}
	return &Account{Code: x.Code, Data: x.Data, Balance: x.Balance}, nil
}
func (a answers) WalletOf(_ context.Context, m, o string) (string, error) { return a.c.WalletOf(m, o) }
func (a answers) Held(_ context.Context, w string) (*big.Int, error)      { return a.c.Held(w) }

// deaf is a chain nobody answers about.
type deaf struct{}

func (deaf) Account(context.Context, string) (*Account, error)        { return nil, ErrUnread }
func (deaf) WalletOf(context.Context, string, string) (string, error) { return "", ErrUnread }
func (deaf) Held(context.Context, string) (*big.Int, error)           { return nil, ErrUnread }

// pauseFor really waits.
func pauseFor(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
