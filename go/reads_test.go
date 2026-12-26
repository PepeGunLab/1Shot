package oneshot

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/recorded"
	"github.com/pepegunlab/1shot/go/internal/server"
)

// chain answers as three public servers do, from one recorded build.
type chain struct {
	*httptest.Server
	c *recorded.Case

	mu    sync.Mutex
	asked map[string][]string         // by server
	head  map[string]int64            // where each says the network is
	odd   map[string]func(string) int // what a server does with a question instead: a status, or -1 for silence
	keys  http.Header
}

const (
	atOrbs   = "ton.access.orbs.network"
	atCenter = "toncenter.com"
	atAPI    = "tonapi.io"
)

func chainOf(t *testing.T, c *recorded.Case) *chain {
	gap, patience := server.Gap, silence
	server.Gap, silence = time.Millisecond, time.Minute // (a server that is slow for a moment is not one that says nothing: who tests that makes it short)
	x := &chain{c: c, asked: map[string][]string{}, head: map[string]int64{atOrbs: 114_000_000, atCenter: 114_000_010, atAPI: 114_000_020}, odd: map[string]func(string) int{}}
	x.Server = httptest.NewServer(http.HandlerFunc(x.serve))
	t.Cleanup(func() { x.Close(); server.Gap, silence = gap, patience })
	return x
}

// client brings a question for one of the public servers here.
func (x *chain) client() *http.Client {
	at, _ := url.Parse(x.URL)
	return &http.Client{Transport: through(func(r *http.Request) (*http.Response, error) {
		q := r.Clone(r.Context())
		q.Header.Set("X-Asked", r.URL.Host)
		q.URL.Scheme, q.URL.Host, q.Host = at.Scheme, at.Host, at.Host
		return http.DefaultTransport.RoundTrip(q)
	})}
}

func (x *chain) count(at string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return len(x.asked[at])
}

func (x *chain) serve(w http.ResponseWriter, r *http.Request) {
	at := r.Header.Get("X-Asked")
	var q struct {
		Method string
		Params struct {
			Address, Method string
			Stack           [][]string
		}
	}
	b, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(b, &q)
	what := q.Method + q.Params.Method
	if r.Method == http.MethodGet {
		what = r.URL.Path
	}
	x.mu.Lock()
	x.asked[at], x.keys = append(x.asked[at], what), r.Header
	odd, head := x.odd[at], x.head[at]
	x.mu.Unlock()
	if odd != nil {
		if n := odd(what); n < 0 {
			<-r.Context().Done()
			return
		} else if n > 0 {
			w.WriteHeader(n)
			_, _ = io.WriteString(w, `{"ok": false, "error": "LITE_SERVER_NOTREADY: not now"}`)
			return
		}
	}
	say := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	bag := func(address string) []byte {
		if address == "" {
			return nil
		}
		return new(cell.Builder).Addr(address).Cell().BoC()
	}
	if r.Method == http.MethodGet {
		p := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/blockchain/"), "/")
		switch {
		case p[0] == "masterchain-head":
			say(object{"seqno": head})
		case len(p) == 2:
			a, err := x.c.Account(p[1])
			if err != nil {
				w.WriteHeader(500)
			} else if a == nil {
				say(object{"status": "nonexist"})
			} else {
				say(object{"status": "active", "code": hex.EncodeToString(a.Code), "data": hex.EncodeToString(a.Data), "balance": a.Balance})
			}
		case p[3] == "get_wallet_address":
			a, err := x.c.WalletOf(p[1], r.URL.Query().Get("args"))
			if err != nil {
				w.WriteHeader(500)
			} else if a == "" {
				say(object{"exit_code": 11, "stack": []any{}})
			} else {
				say(object{"exit_code": 0, "stack": []any{object{"type": "cell", "cell": hex.EncodeToString(bag(a))}}})
			}
		default:
			n, err := x.c.Held(p[1])
			if err != nil {
				w.WriteHeader(500)
				return
			}
			say(object{"exit_code": 0, "stack": []any{object{"type": "num", "num": fmt.Sprintf("0x%x", n)}}})
		}
		return
	}
	result := func(v object) { v["block_id"] = object{"seqno": head}; say(object{"ok": true, "result": v}) }
	switch what {
	case "getMasterchainInfo":
		result(object{"last": object{"seqno": head}})
	case "getAddressInformation":
		a, err := x.c.Account(q.Params.Address)
		if err != nil {
			w.WriteHeader(500)
		} else if a == nil {
			result(object{"state": "uninitialized", "code": "", "data": "", "balance": "0"})
		} else {
			result(object{"state": "active", "code": base64.StdEncoding.EncodeToString(a.Code), "data": base64.StdEncoding.EncodeToString(a.Data), "balance": a.Balance.String()})
		}
	case "runGetMethodget_wallet_address":
		b, _ := base64.StdEncoding.DecodeString(q.Params.Stack[0][1])
		owner, err := cell.ParseAny(b)
		if err != nil {
			w.WriteHeader(422)
			return
		}
		a, err := x.c.WalletOf(q.Params.Address, owner.Read().Addr())
		if err != nil {
			w.WriteHeader(500)
		} else if a == "" {
			result(object{"exit_code": 11, "stack": []any{}})
		} else {
			result(object{"exit_code": 0, "stack": []any{[]any{"cell", object{"bytes": base64.StdEncoding.EncodeToString(bag(a))}}}})
		}
	case "runGetMethodget_wallet_data":
		n, err := x.c.Held(q.Params.Address)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		result(object{"exit_code": 0, "stack": []any{[]any{"num", fmt.Sprintf("0x%x", n)}}})
	default:
		w.WriteHeader(404)
	}
}

// caseWith finds a recorded build by a part of its name.
func caseWith(t testing.TB, name string) *recorded.Case {
	for _, c := range cases(t) {
		if strings.Contains(c.Name, name) {
			return &c
		}
	}
	t.Fatalf("no recorded build %q", name)
	return nil
}

// Whole builds are proven through each kind of server, spoken to in its own language.
func TestReadsThroughEachServer(t *testing.T) {
	for _, name := range []string{"buy JURY", "sell JURY", "buy FISH", "sell EVAA", "buy EGG", "buy L V2 ", "sell NOT ", "buy L blum ", "sell L tb33 ", "buy L moon60 "} {
		x := chainOf(t, caseWith(t, name))
		for who, reads := range map[string]Reads{
			"TON Center":       TonCenterReads(ReadsOptions{Endpoint: x.URL + "/", Key: "mine"}),
			"TON API":          TonAPIReads(ReadsOptions{Endpoint: x.URL, Key: "mine"}),
			"the public three": PublicReads(ReadsOptions{HTTPClient: x.client()}),
		} {
			p := paramsFor(t, x.c)
			p.Reads = reads
			if _, err := Verify(ctx, p); err != nil {
				t.Errorf("%s by %s: %v", x.c.Name, who, err)
			}
		}
		if x.count(atOrbs) == 0 || x.count(atCenter) != 0 {
			t.Errorf("%s: Orbs answers all, and it is asked %d times, TON Center %d", x.c.Name, x.count(atOrbs), x.count(atCenter))
		}
	}
}

func TestTheKeyGoesWhereEachServerWantsIt(t *testing.T) {
	x := chainOf(t, caseWith(t, "buy JURY"))
	for _, a := range []struct {
		reads      func(ReadsOptions) Reads
		name, want string
	}{{TonCenterReads, "X-API-Key", "mine"}, {TonAPIReads, "Authorization", "Bearer mine"}} {
		reads := a.reads(ReadsOptions{Endpoint: x.URL, Key: "mine"})
		if _, err := reads.WalletOf(ctx, x.c.Ask.Master, x.c.Ask.Wallet); err != nil && !errors.Is(err, ErrUnread) {
			t.Error(err)
		}
		if got := x.keys.Get(a.name); got != a.want {
			t.Errorf("%s: %q", a.name, got)
		}
		if text := fmt.Sprintf("%v %+v %#v", reads, reads, reads); strings.Contains(text, "mine") {
			t.Error("the key is in a text")
		}
	}
}

// pool is an account the case knows.
func (x *chain) pool() string {
	for a, v := range x.c.Reads.Accounts {
		if v != nil {
			return a
		}
	}
	return ""
}

func TestServersInTurn(t *testing.T) {
	down := func(string) int { return 503 }
	x := chainOf(t, caseWith(t, "buy JURY"))
	pool := x.pool()
	fresh := func() Reads { return newPublicReads(ReadsOptions{HTTPClient: x.client()}) }

	x.odd[atOrbs] = down
	if a, err := fresh().Account(ctx, pool); err != nil || a == nil || x.count(atOrbs) != 1 {
		t.Errorf("the first is down: %v", err)
	}
	x.odd[atOrbs], x.head[atOrbs] = nil, 106_000_000 // (it speaks of another network, or stands still)
	orbs := x.count(atOrbs)
	if a, err := fresh().Account(ctx, pool); err != nil || a == nil || x.count(atOrbs) != orbs+1 {
		t.Errorf("the first is of another network: %v", err)
	}
	x.head[atOrbs] = 114_000_000
	x.odd[atOrbs], silence = func(string) int { return -1 }, 50*time.Millisecond
	begin := time.Now()
	if a, err := fresh().Account(ctx, pool); err != nil || a == nil || time.Since(begin) < silence || time.Since(begin) > 5*time.Second { // (not when its time of 6 seconds is over)
		t.Errorf("the first says nothing: %v after %v", err, time.Since(begin))
	}
	x.odd[atOrbs], x.odd[atCenter], x.odd[atAPI] = down, down, down
	if _, err := fresh().Account(ctx, pool); !errors.Is(err, ErrUnread) || !strings.Contains(err.Error(), "answer 503: LITE_SERVER_NOTREADY: not now") {
		t.Errorf("all are down: %v", err)
	}
	if _, err := fresh().Held(ctx, pool); !errors.Is(err, ErrUnread) {
		t.Errorf("all are down: %v", err)
	}
}

func TestTwoThatSayThatThereIsNothing(t *testing.T) {
	c := caseWith(t, "buy JURY")
	nobody := "0:" + strings.Repeat("ab", 32)
	accounts := c.Reads.Accounts
	defer delete(accounts, nobody)
	accounts[nobody] = nil
	x := chainOf(t, c)
	fresh := func() Reads { return newPublicReads(ReadsOptions{HTTPClient: x.client()}) }
	if a, err := fresh().Account(ctx, nobody); err != nil || a != nil {
		t.Errorf("two of them say so: %v %v", a, err)
	}
	x.odd[atCenter], x.odd[atAPI] = func(string) int { return 500 }, func(what string) int {
		if strings.HasSuffix(what, "head") {
			return 0
		}
		return 500
	}
	if a, err := fresh().Account(ctx, nobody); !errors.Is(err, ErrUnread) || a != nil {
		t.Errorf("one alone says so, twice: %v %v", a, err)
	}
	if a, err := TonCenterReads(ReadsOptions{Endpoint: x.URL}).Account(ctx, nobody); err != nil || a != nil {
		t.Errorf("of a single server its own word is taken: %v %v", a, err)
	}
}

func TestWhoseWalletIsAskedOnce(t *testing.T) {
	x := chainOf(t, caseWith(t, "buy NOT "))
	reads := newPublicReads(ReadsOptions{HTTPClient: x.client()})
	for k, w := range x.c.Reads.Wallets {
		master, owner, _ := strings.Cut(k, "|")
		if w == nil {
			continue
		}
		before := x.count(atOrbs)
		for i := 0; i < 3; i++ {
			if got, err := reads.WalletOf(ctx, master, owner); err != nil || got != *w {
				t.Errorf("%q %v", got, err)
			}
		}
		if x.count(atOrbs) != before+1 {
			t.Errorf("asked %d times", x.count(atOrbs)-before)
		}
	}
}

func TestOddAnswersAreNoAnswers(t *testing.T) {
	var body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
	defer s.Close()
	center, api := TonCenterReads(ReadsOptions{Endpoint: s.URL}), TonAPIReads(ReadsOptions{Endpoint: s.URL})
	for _, body = range []string{
		``, `null`, `[]`, `{}`, `{"ok": false, "error": "no"}`, `{"result": null}`, `{"result": 5}`, `{"result": {"state": "active", "code": "", "data": ""}}`, `{"result": {"state": "active", "code": "te6=", "data": "!"}}`,
		`{"result": {"state": "strange"}}`, `{"status": "active", "code": "zz", "data": ""}`, `{"result": {"exit_code": -13, "stack": []}}`, `{"exit_code": -13, "stack": []}`, `{"result": {"exit_code": 0, "stack": []}}`,
		`{"result": {"exit_code": 0, "stack": [["num"]]}}`, `{"result": {"exit_code": 0, "stack": [["num", "ten"]]}}`, `{"result": {"exit_code": 0, "stack": [["num", "-0x5"]]}}`, `{"result": {"exit_code": 0, "stack": [["cell", {"bytes": "te6="}]]}}`,
		`{"result": {"exit_code": 0, "stack": [["num", 5]]}}`, `{"exit_code": 0, "stack": [{}]}`, `{"exit_code": 0, "stack": [{"num": "x", "cell": "x"}]}`,
	} {
		for who, r := range map[string]Reads{"TON Center": center, "TON API": api} {
			a, err := r.Account(ctx, testRaw)
			w, err2 := r.WalletOf(ctx, testRaw, testWallet)
			n, err3 := r.Held(ctx, testRaw)
			for _, err := range []error{err, err2, err3} {
				if !errors.Is(err, ErrUnread) || a != nil || w != "" || n != nil {
					t.Errorf("%s says %s: %v %q %v %v", who, body, a, w, n, err)
				}
			}
		}
	}
	if w, err := center.WalletOf(ctx, testRaw, "nobody"); err == nil {
		t.Errorf("an owner that is none: %q", w)
	}
}

// goroutines says how many more there are than before, when things have calmed down.
func goroutines(before int) int {
	n := 0
	for i := 0; i < 100; i++ {
		if n = runtime.NumGoroutine() - before; n <= 0 {
			return 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	return n
}

func TestStoppedReadsLeaveNothingBehind(t *testing.T) {
	x := chainOf(t, caseWith(t, "buy JURY"))
	for _, at := range []string{atOrbs, atCenter, atAPI} {
		x.odd[at] = func(string) int { return -1 }
	}
	silence = 20 * time.Millisecond
	h := x.client()
	before := runtime.NumGoroutine()
	reads := newPublicReads(ReadsOptions{HTTPClient: h})
	begin := time.Now()
	var all sync.WaitGroup
	for i := 0; i < 5; i++ {
		all.Add(1)
		go func() {
			defer all.Done()
			stopped, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
			defer cancel()
			if _, err := reads.Account(stopped, x.pool()); !errors.Is(err, context.DeadlineExceeded) {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	if time.Since(begin) > 3*time.Second {
		t.Errorf("stopped after %v", time.Since(begin))
	}
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	if n := goroutines(before); n > 0 {
		b := make([]byte, 1<<16)
		t.Errorf("%d goroutines are left behind\n%s", n, b[:runtime.Stack(b, true)])
	}
}

func TestOneSharedForAll(t *testing.T) {
	if PublicReads(ReadsOptions{}) != PublicReads(ReadsOptions{}) || PublicReads(ReadsOptions{Timeout: 1}) == PublicReads(ReadsOptions{}) {
		t.Error("the public reads remember what never changes, so they are shared")
	}
	var _ Reads = answers{}
}

// said is a server that has one word for everybody.
type said struct {
	mu     sync.Mutex
	asked  int
	wallet string
}

func (s *said) Account(context.Context, string) (*Account, error) { return nil, server.ErrNothing }
func (s *said) Held(context.Context, string) (*big.Int, error)    { return nil, server.ErrNothing }
func (s *said) head(context.Context) (int64, error)               { return 0, server.ErrNothing }
func (s *said) WalletOf(context.Context, string, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	return s.wallet, nil
}

// Whose wallet is whose is asked once, and anew after a while: a coin whose own code is changed names another one.
func TestWhoseWalletIsRememberedForAWhile(t *testing.T) {
	defer func(d time.Duration) { namedLasts = d }(namedLasts)
	if namedLasts != 10*time.Minute {
		t.Error(namedLasts)
	}
	s := &said{wallet: testRaw}
	r := &inTurn{sources: []source{s}}
	ask := func(want string, times int) {
		t.Helper()
		if w, err := r.WalletOf(ctx, testRaw, testWallet); err != nil || w != want || s.asked != times {
			t.Errorf("%s, asked %d times: %v", w, s.asked, err)
		}
	}
	ask(testRaw, 1)
	s.wallet = testWallet
	ask(testRaw, 1)
	namedLasts = 0
	ask(testWallet, 2)
	namedLasts = time.Hour
	ask(testWallet, 2)
}
