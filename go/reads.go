package oneshot

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/server"
)

// ReadsOptions say how a server is asked. All of them may be left out.
type ReadsOptions struct {
	// Key is that server's API key (TON API calls it a token). Without one it is asked once a second at the most.
	Key string
	// Endpoint is another address that speaks the same API: for [TonCenterReads] that of its jsonRPC, for [TonAPIReads] the server's.
	Endpoint string
	// HTTPClient is http.DefaultClient when left out.
	HTTPClient *http.Client
	// Timeout is for one question to one server; 6 seconds when left out.
	Timeout time.Duration
}

const (
	toncenterAt = "https://toncenter.com/api/v2/jsonRPC"
	tonapiAt    = "https://tonapi.io"
	orbsAt      = "https://ton.access.orbs.network/route/1/mainnet/toncenter-api-v2/jsonRPC"
)

var sharedReads = sync.OnceValue(func() Reads { return newPublicReads(ReadsOptions{}) })

// PublicReads asks three public servers in turn, none of them the service's: Orbs' gateway, TON Center, TON API. The next one is asked when the one before failed, says nothing for a while, or says that there is
// nothing; it takes two to say that. No key is needed. Good for a program of one person; a service with many swaps does better with a key of its own: [TonCenterReads], [TonAPIReads]. Of the options only
// HTTPClient and Timeout are used.
func PublicReads(o ReadsOptions) Reads {
	if o == (ReadsOptions{}) {
		return sharedReads()
	}
	return newPublicReads(ReadsOptions{HTTPClient: o.HTTPClient, Timeout: o.Timeout})
}

func newPublicReads(o ReadsOptions) Reads {
	center, api := &tonCenter{Server: o.center()}, &tonAPI{o.api()}
	gateway := &tonCenter{Server: server.New(orbsAt, server.Options{HTTPClient: o.HTTPClient, Timeout: o.Timeout}), height: &height{of: []source{api, center}, turn: make(chan struct{}, 1)}}
	return &inTurn{sources: []source{gateway, center, api}}
}

// TonCenterReads asks TON Center with a key of your own, or any server that speaks its API v2. Keep what it gives: it remembers for a while whose wallet is whose.
func TonCenterReads(o ReadsOptions) Reads {
	return &inTurn{sources: []source{&tonCenter{Server: o.center()}}}
}

// TonAPIReads asks TON API with a token of your own. Keep what it gives: it remembers for a while whose wallet is whose.
func TonAPIReads(o ReadsOptions) Reads { return &inTurn{sources: []source{&tonAPI{o.api()}}} }

func (o ReadsOptions) center() *server.Server {
	at := toncenterAt
	if o.Endpoint != "" {
		at = o.Endpoint
	}
	return server.New(at, server.Options{Header: "X-API-Key", Key: o.Key, HTTPClient: o.HTTPClient, Timeout: o.Timeout, Slow: o.Key == "" && o.Endpoint == ""})
}

func (o ReadsOptions) api() *server.Server {
	at, key := tonapiAt, ""
	if o.Endpoint != "" {
		at = o.Endpoint
	}
	if o.Key != "" {
		key = "Bearer " + o.Key
	}
	return server.New(at, server.Options{Header: "Authorization", Key: key, HTTPClient: o.HTTPClient, Timeout: o.Timeout, Slow: o.Key == "" && o.Endpoint == ""})
}

// source is one server. Each question gives server.ErrNothing when there is nothing, and any other error when it could not be told.
type source interface {
	Account(ctx context.Context, address string) (*Account, error)
	WalletOf(ctx context.Context, master, owner string) (string, error)
	Held(ctx context.Context, wallet string) (*big.Int, error)
	head(ctx context.Context) (int64, error)
}

// accountOf is what a server says of an account. "active" has code and data; the other states it knows have none; any other word is no answer.
func accountOf(state, code, data, balance string, decode func(string) ([]byte, error)) (*Account, error) {
	switch state {
	case "uninit", "uninitialized", "nonexist", "frozen":
		return nil, server.ErrNothing
	case "active":
		c, err := decode(code)
		d, err2 := decode(data)
		if err == nil && err2 == nil {
			_, err = cell.ParseAny(c)
			_, err2 = cell.ParseAny(d)
		}
		if err == nil && err2 == nil {
			n, _ := amountOf(balance) // (nil when it is not told: most launches and pools do not need it)
			return &Account{Code: c, Data: d, Balance: n}, nil
		}
	}
	return nil, server.ErrForm
}

func amountOf(text string) (*big.Int, error) {
	return server.Number(text)
}

// addressIn reads the address a bag of cells begins with.
func addressIn(text string, decode func(string) ([]byte, error)) (raw string, err error) {
	defer cell.Catch(&err)
	b, err := decode(text)
	if err != nil {
		return "", server.ErrForm
	}
	root, err := cell.ParseAny(b)
	if err != nil {
		return "", server.ErrForm
	}
	if raw = root.Read().Addr(); raw == "" {
		return "", server.ErrNothing
	}
	return raw, nil
}

// tonCenter speaks the second version of TON Center's API: its own server does, and Orbs' gateway.
type tonCenter struct {
	*server.Server
	height *height // nil: it is believed about where the network is
}

func (s *tonCenter) Account(ctx context.Context, address string) (*Account, error) {
	var x struct {
		State, Code, Data string
		Balance           json.RawMessage       // (a text there, a number at TON API)
		Block             struct{ Seqno int64 } `json:"block_id"`
	}
	if err := s.Call(ctx, "getAddressInformation", map[string]any{"address": address}, &x); err != nil {
		return nil, err
	}
	if err := s.height.near(ctx, x.Block.Seqno); err != nil {
		return nil, err
	}
	return accountOf(x.State, x.Code, x.Data, strings.Trim(string(x.Balance), `"`), base64.StdEncoding.DecodeString)
}

func (s *tonCenter) WalletOf(ctx context.Context, master, owner string) (string, error) {
	bag, err := addressBag(owner)
	if err != nil {
		return "", err
	}
	x, err := s.Run(ctx, master, "get_wallet_address", []any{[]any{"tvm.Slice", bag}})
	if err != nil {
		return "", err
	}
	text, ok := x.Bag(0)
	if !ok {
		return "", server.ErrForm
	}
	return addressIn(text, base64.StdEncoding.DecodeString)
}

// addressBag is a bag of one cell with an address in it.
func addressBag(raw string) (text string, err error) {
	defer cell.Catch(&err)
	return base64.StdEncoding.EncodeToString(new(cell.Builder).Addr(raw).Cell().BoC()), nil
}

func (s *tonCenter) Held(ctx context.Context, wallet string) (*big.Int, error) {
	x, err := s.Run(ctx, wallet, "get_wallet_data", []any{})
	if err != nil {
		return nil, err
	}
	if err := s.height.near(ctx, x.Block.Seqno); err != nil {
		return nil, err
	}
	text, ok := x.Number(0)
	if !ok {
		return nil, server.ErrForm
	}
	return amountOf(text)
}

func (s *tonCenter) head(ctx context.Context) (int64, error) {
	var x struct{ Last struct{ Seqno int64 } }
	err := s.Call(ctx, "getMasterchainInfo", map[string]any{}, &x)
	return x.Last.Seqno, err
}

type tonAPI struct{ *server.Server }

func (s *tonAPI) contract(address string) string {
	return "/v2/blockchain/accounts/" + url.PathEscape(address)
}

func (s *tonAPI) Account(ctx context.Context, address string) (*Account, error) {
	var x struct {
		Status, Code, Data string
		Balance            json.RawMessage
	}
	if err := s.Get(ctx, s.contract(address), &x); err != nil {
		return nil, err
	}
	return accountOf(x.Status, x.Code, x.Data, strings.Trim(string(x.Balance), `"`), hex.DecodeString)
}

type tonAPIRun struct {
	Exit  *int                         `json:"exit_code"`
	Stack []struct{ Cell, Num string } `json:"stack"`
}

func (s *tonAPI) run(ctx context.Context, address, method string) (*tonAPIRun, error) {
	x := new(tonAPIRun)
	err := s.Get(ctx, s.contract(address)+"/methods/"+method, x)
	if err == nil {
		err = server.Ran(x.Exit)
	}
	if err == nil && len(x.Stack) == 0 {
		err = server.ErrForm
	}
	return x, err
}

func (s *tonAPI) WalletOf(ctx context.Context, master, owner string) (string, error) {
	x, err := s.run(ctx, master, "get_wallet_address?args="+url.QueryEscape(owner))
	if err != nil {
		return "", err
	}
	return addressIn(x.Stack[0].Cell, hex.DecodeString)
}

func (s *tonAPI) Held(ctx context.Context, wallet string) (*big.Int, error) {
	x, err := s.run(ctx, wallet, "get_wallet_data")
	if err != nil {
		return nil, err
	}
	return amountOf(x.Stack[0].Num)
}

func (s *tonAPI) head(ctx context.Context) (int64, error) {
	var x struct{ Seqno int64 }
	err := s.Get(ctx, "/v2/blockchain/masterchain-head", &x)
	return x.Seqno, err
}

// height is where the network is, by somebody else's word: a gateway answers for another network now and then, or stands still.
type height struct {
	of   []source
	turn chan struct{} // one asks, the others wait for what it learns

	n  int64
	at time.Time
}

const (
	heightLasts = 5 * time.Minute
	heightSlack = 1000 // blocks of the masterchain
	blockTime   = 200 * time.Millisecond
)

// near: an answer made at this block is one of now, and of this network.
func (h *height) near(ctx context.Context, seqno int64) error {
	if h == nil {
		return nil
	}
	select {
	case h.turn <- struct{}{}:
		defer func() { <-h.turn }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if h.n == 0 || time.Since(h.at) > heightLasts {
		n, err := first(ctx, h.of, 1, func(ctx context.Context, s source) (int64, error) {
			n, err := s.head(ctx)
			if err == nil && n < 10_000_000 {
				err = server.ErrForm
			}
			return n, err
		})
		if err == nil {
			h.n, h.at = n, time.Now()
		} else if h.n == 0 { // (an older one is still a word on it)
			return fmt.Errorf("nobody says where the network is: %w", err)
		}
	}
	if seqno < h.n-heightSlack || seqno > h.n+heightSlack+int64(time.Since(h.at)/blockTime) {
		return errors.New("a server of another network, or far behind")
	}
	return nil
}

// silence is how long a server may say nothing before the next one is asked too. (A test makes it longer or shorter.)
var silence = 700 * time.Millisecond

// first asks one server after another until one answers. The next one is asked when the one before failed, said that there is nothing, or says nothing for a while; `enough` of them have to say that there is nothing
// before it is believed. When it returns, the questions still open are stopped.
func first[T any](ctx context.Context, order []source, enough int, ask func(context.Context, source) (T, error)) (T, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		by  source
		v   T
		err error
	}
	answers := make(chan answer, len(order)) // (room for all: nobody is left waiting to be heard)
	var none T
	var last error
	nothing := map[source]bool{}
	for asked, open := 0, 0; ; { // each turn is an answer that does not help, or silence: time for the next server
		if asked < len(order) {
			s := order[asked]
			asked, open = asked+1, open+1
			go func() {
				v, err := ask(ctx, s)
				answers <- answer{s, v, err}
			}()
		} else if open == 0 {
			if errors.Is(last, server.ErrNothing) {
				last = errors.New("only one server says that there is nothing")
			}
			return none, last
		}
		t := time.NewTimer(silence)
		if asked == len(order) {
			t.Stop() // nobody is left to ask: the answers are waited for
		}
		var a answer
		select {
		case a = <-answers:
		case <-t.C:
		case <-ctx.Done():
		}
		t.Stop()
		switch {
		case ctx.Err() != nil:
			return none, ctx.Err()
		case a.by == nil:
			continue
		case a.err == nil:
			return a.v, nil
		case errors.Is(a.err, server.ErrNothing):
			if nothing[a.by] = true; len(nothing) >= enough {
				return none, server.ErrNothing
			}
		}
		last, open = a.err, open-1
	}
}

// inTurn asks several servers the same questions. Whose wallet is whose is asked once in ten minutes: only a coin whose own code is changed names another one.
type inTurn struct {
	sources []source
	turn    atomic.Uint32

	mu      sync.Mutex
	wallets map[[2]string]named
}

type named struct {
	wallet string
	at     time.Time
}

// namedLasts is how long that is remembered. (A test makes it shorter.)
var namedLasts = 10 * time.Minute

// order: the first server first, the others in turn, and the first once more at the end. With several of them it takes two to say that there is nothing; of one its own word is taken.
func (r *inTurn) order() ([]source, int) {
	if len(r.sources) == 1 {
		return []source{r.sources[0], r.sources[0]}, 1
	}
	rest := r.sources[1:]
	k := int(r.turn.Add(1)-1) % len(rest)
	l := append([]source{r.sources[0]}, rest[k:]...)
	return append(append(l, rest[:k]...), r.sources[0]), 2
}

func unread(err error) error { return fmt.Errorf("%w: %w", ErrUnread, err) }

func (r *inTurn) Account(ctx context.Context, address string) (*Account, error) {
	order, enough := r.order()
	x, err := first(ctx, order, enough, func(ctx context.Context, s source) (*Account, error) { return s.Account(ctx, address) })
	if errors.Is(err, server.ErrNothing) {
		return nil, nil
	} else if err != nil {
		return nil, unread(err)
	}
	return x, nil
}

func (r *inTurn) WalletOf(ctx context.Context, master, owner string) (string, error) {
	k := [2]string{master, owner}
	r.mu.Lock()
	known := r.wallets[k]
	r.mu.Unlock()
	if known.wallet != "" && time.Since(known.at) < namedLasts {
		return known.wallet, nil
	}
	since := time.Now()
	order, enough := r.order()
	w, err := first(ctx, order, enough, func(ctx context.Context, s source) (string, error) { return s.WalletOf(ctx, master, owner) })
	if errors.Is(err, server.ErrNothing) {
		return "", nil
	} else if err != nil {
		return "", unread(err)
	}
	r.mu.Lock()
	if len(r.wallets) > 5_000 || r.wallets == nil {
		r.wallets = map[[2]string]named{}
	}
	r.wallets[k] = named{w, since}
	r.mu.Unlock()
	return w, nil
}

func (r *inTurn) Held(ctx context.Context, wallet string) (*big.Int, error) {
	order, enough := r.order()
	n, err := first(ctx, order, enough, func(ctx context.Context, s source) (*big.Int, error) { return s.Held(ctx, wallet) })
	if err != nil {
		return nil, unread(err)
	}
	return n, nil
}
