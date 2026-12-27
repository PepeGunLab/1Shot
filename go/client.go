package oneshot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pepegunlab/1shot/go/internal/server"
	"github.com/pepegunlab/1shot/go/internal/wire"
)

// Version is this library's.
const Version = "1.1.0"

// BaseURL is where the API lives.
const BaseURL = "https://api.pepegun.app"

// Client speaks to the 1Shot API. Make one with [New] and keep it: it may be used from many goroutines at once, holds nothing open by itself and needs no closing.
//
// Every call takes a context first and stops with it. Asking again is always safe: nothing here moves a coin without the wallet's signature.
type Client struct {
	base       string
	key        func() string // a closure: printing the client, whatever the verb, does not find what is in it
	http       *http.Client
	timeout    time.Duration
	retries    int
	maxWait    time.Duration
	patience   time.Duration
	onResponse func(ResponseInfo)
	now        func() time.Time
	pause      func(context.Context, time.Duration) error
	listen     func(context.Context, time.Duration) error // to a wallet: a pause as well, and apart from it for the tests

	mu       sync.Mutex
	limits   map[Kind]Limits
	lines    map[Kind]*line
	rooms    map[string]*room
	decimals map[string]int
}

// Option changes something about a new [Client].
type Option func(*Client)

// WithBaseURL sends the requests elsewhere: to a proxy of your own, to a test's server.
func WithBaseURL(address string) Option {
	return func(c *Client) { c.base = strings.TrimRight(address, "/") }
}

// WithHTTPClient sets the HTTP client; http.DefaultClient otherwise. Its own Timeout, if it has one, holds beside [WithTimeout]. Whatever it does otherwise, here no redirect is followed: a key goes to the address it
// was given for, and nowhere else.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithTimeout is how long one attempt may take; 10 seconds otherwise, 0 for no limit. How long all of them may take together is the context's to say.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithRetries is how many times a request is asked again when no connection came about, or when the service cannot answer now (503); 2 otherwise, 0 for never.
func WithRetries(n int) Option { return func(c *Client) { c.retries = max(0, n) } }

// WithMaxWait is the longest wait before that, whatever the service asks for; 5 seconds otherwise.
func WithMaxWait(d time.Duration) Option { return func(c *Client) { c.maxWait = d } }

// WithPatience is how long one request may stand in the line of its kind when the key's limit is used up: many at once wait for each other instead of failing. A turn that would come later is not waited for, the
// answer is rate_limited at once. 30 seconds otherwise, 0 for no waiting.
func WithPatience(d time.Duration) Option { return func(c *Client) { c.patience = max(0, d) } }

// WithOnResponse hears of every answer, for metrics of your own. It is called from the goroutine of the request, so it should be quick.
func WithOnResponse(f func(ResponseInfo)) Option { return func(c *Client) { c.onResponse = f } }

// New makes a client. The key ("p1s_sk_…") comes from the service; without one only [Client.Health] answers. Keep it on your server: whoever has it asks in your name.
func New(apiKey string, options ...Option) *Client {
	c := &Client{
		base: BaseURL, key: func() string { return apiKey }, http: http.DefaultClient, timeout: 10 * time.Second, retries: 2, maxWait: 5 * time.Second, patience: 30 * time.Second,
		now: time.Now, pause: server.Pause, listen: server.Pause, limits: map[Kind]Limits{}, lines: map[Kind]*line{}, rooms: map[string]*room{}, decimals: map[string]int{},
	}
	for _, o := range options {
		o(c)
	}
	return c
}

// String names the client for a log, without the key.
func (c *Client) String() string {
	key := "no key"
	if k := c.key(); k != "" {
		key = k[:min(7, len(k)/2)] + "…"
	}
	return "oneshot.Client(" + c.base + ", " + key + ")"
}

// Kind is a class of requests: each has an allowance of its own.
type Kind string

const (
	KindHealth   Kind = "health"
	KindCatalog  Kind = "catalog" // coins and pools
	KindQuote    Kind = "quote"
	KindVenues   Kind = "venues"
	KindBuild    Kind = "build"
	KindTrack    Kind = "track"
	KindBalances Kind = "balances"
	KindLatest   Kind = "latest"
	KindStats    Kind = "stats"
	KindCoins    Kind = "coins"
)

// Limits is what the service said of a key's allowance: Limit requests at once, Remaining of them left at the time At, all of them again when Reset has passed since.
type Limits struct {
	Limit, Remaining int
	Reset            time.Duration
	At               time.Time
}

// ResponseInfo tells of one answer, or that none came (Status 0). There is no key and no wallet in it.
type ResponseInfo struct {
	Kind      Kind
	Method    string
	Path      string // as the API describes it: "/v1/wallets/{address}/balances"
	Status    int
	Took      time.Duration
	Attempt   int // 0, then 1, 2 … when it was asked again
	RequestID string
	Limits    *Limits // nil when the answer did not say
}

// Limits is the allowance for a class of requests as the last answer of that class told it; false when none has yet.
func (c *Client) Limits(k Kind) (Limits, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.limits[k]
	return l, ok
}

// OpenStream asks for the stream of quotes with the headers given, and gives the answer as it came. It is here for the package stream, which does the rest.
func (c *Client) OpenStream(ctx context.Context, header http.Header) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/v1/stream", nil)
	if err != nil {
		return nil, &Error{Code: CodeInvalidRequest, Message: "no address to ask at: look at the base URL"}
	}
	q.Header = header.Clone()
	if err := c.sign(q); err != nil {
		return nil, err
	}
	h := *c.http
	h.Timeout = 0 // (it would hold for the whole life of the stream; the context holds for its opening)
	res, err := server.Do(&h, q)
	if err != nil {
		return nil, &Error{Code: CodeNetworkError, Message: "no connection: " + inner(err).Error(), Err: inner(err)}
	}
	return res, nil
}

// sign says who asks.
func (c *Client) sign(q *http.Request) *Error {
	k := c.key()
	if !server.InBrowser() { // (a page's requests carry the browser's own name)
		q.Header.Set("User-Agent", "pepegun-1shot-go/"+Version)
	} else if strings.HasPrefix(k, "p1s_sk_") {
		return &Error{Code: CodeUnsafeKey, Message: "a secret key (p1s_sk_…) in a browser is everybody's key: use a publishable one (p1s_pk_…), or ask from your server"}
	}
	if k != "" {
		q.Header.Set("Authorization", "Bearer "+k)
	}
	return nil
}

// inner is what went wrong with a request, without its address: in that stands the wallet.
func inner(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// request is one question to the API. path is what the caller's metrics see, at the address itself.
type request struct {
	kind             Kind
	method, path, at string
	query            string
	body             any
}

// ask does the whole of one call: asks, asks again where that may help, and reads the answer.
func ask[T any](ctx context.Context, c *Client, r request) (*T, error) {
	var body []byte
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return nil, &Error{Code: CodeInvalidRequest, Message: err.Error(), Err: err}
		}
		body = b
	}
	if err := ctx.Err(); err != nil {
		return nil, aborted(err, "")
	}
	since := c.now()
	c.mu.Lock()
	l := c.line(r.kind)
	me := l.join()
	n := l.leaves(me, since) // (in the same breath: of many that come together, none waits for one that has only just come)
	c.mu.Unlock()
	defer c.with(func() { l.leave(me) })
	failed := 0
	var refusal *Error
	for attempt := 0; ; attempt++ {
		if n == 0 {
			var e *Error
			if n, e = c.turn(ctx, l, me, since, refusal); e != nil {
				return nil, e
			}
		}
		b, id, e := c.once(ctx, r, body, attempt, l, n)
		if e == nil {
			v := new(T)
			if err := json.Unmarshal(b, v); err != nil {
				return nil, &Error{Code: CodeBadResponse, Status: http.StatusOK, RequestID: id, Message: "an answer that is not the API's: " + err.Error(), Err: err}
			}
			wire.Keep(v, b)
			return v, nil
		}
		if busy := e.Code == CodeUnavailable && e.Reason == "busy"; busy || e.Code == CodeRateLimited { // (too many: the line waits, and this one goes first when it moves again)
			wait := e.RetryAfter
			if !e.waitTold {
				wait = time.Second
			}
			refusal = e
			c.with(func() {
				if l.refused(c.now(), wait); busy {
					l.room.busy(c.now())
				}
			})
		} else {
			if !e.Retryable() || failed >= c.retries {
				return nil, e
			}
			wait := e.RetryAfter
			if !e.waitTold {
				wait = 300 * time.Millisecond << min(failed, 10)
			}
			if err := c.pause(ctx, min(wait, c.maxWait)); err != nil {
				return nil, aborted(err, "")
			}
			failed++
		}
		n = 0
		c.with(func() { l.rejoin(me) })
	}
}

// with does something under the client's lock.
func (c *Client) with(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
}

// line is where requests of a kind stand, with the room it shares with others: quotes, tables and builds are worked on in the same few places, the service's small questions in others. (Under the lock.)
func (c *Client) line(k Kind) *line {
	if k == KindLatest { // (the service counts them with its catalog)
		k = KindCatalog
	}
	in := "small"
	switch k {
	case KindQuote, KindVenues, KindBuild:
		in = "plans"
	case KindHealth, KindStats, KindCoins: // (counted by the address they come from)
		in = string(k)
	}
	if c.rooms[in] == nil {
		c.rooms[in] = new(room)
	}
	if c.lines[k] == nil {
		c.lines[k] = &line{room: c.rooms[in], out: map[int]bool{}}
	}
	return c.lines[k]
}

// turn waits until it is its turn in the line. One that would come later than the client's patience lasts is told so now: by the refusal it has had, if there was one.
func (c *Client) turn(ctx context.Context, l *line, me int, since time.Time, refusal *Error) (int, *Error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, aborted(err, "")
		}
		now := c.now()
		c.mu.Lock()
		n := l.leaves(me, now)
		var due, tick time.Duration
		if n == 0 {
			due, tick = l.due(me, now), l.tick(me)
		}
		c.mu.Unlock()
		switch {
		case n > 0:
			return n, nil
		case now.Add(due).Sub(since) <= c.patience:
			if err := c.pause(ctx, max(due, tick)); err != nil {
				return 0, aborted(err, "")
			}
		case refusal != nil:
			return 0, refusal
		default:
			in := max(1, (due+time.Second-1)/time.Second)
			return 0, &Error{Code: CodeRateLimited, Message: fmt.Sprintf("too many requests at once for this key: the turn of this one would come in %d s", in), RetryAfter: in * time.Second, waitTold: true}
		}
	}
}

const mostBytes = 16 << 20

// once asks once: the answer and the request's id, or what went wrong. n is its number on the way in the line.
func (c *Client) once(ctx context.Context, r request, body []byte, attempt int, l *line, n int) ([]byte, string, *Error) {
	defer c.with(func() { l.back(n) })
	one, cancel := ctx, context.CancelFunc(func() {})
	if c.timeout > 0 {
		one, cancel = context.WithTimeout(ctx, c.timeout)
	}
	defer cancel()
	at := r.at
	if at == "" {
		at = r.path
	}
	var from io.Reader
	if body != nil {
		from = bytes.NewReader(body)
	}
	q, err := http.NewRequestWithContext(one, r.method, c.base+at+r.query, from)
	if err != nil {
		return nil, "", &Error{Code: CodeInvalidRequest, Message: "no address to ask at: look at the base URL"}
	}
	q.Header.Set("Accept", "application/json")
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if err := c.sign(q); err != nil {
		return nil, "", err
	}
	if r.kind == KindHealth || r.kind == KindStats || r.kind == KindCoins { // (open to everybody: asked without a key)
		q.Header.Del("Authorization")
	}
	info, start := ResponseInfo{Kind: r.kind, Method: r.method, Path: r.path, Attempt: attempt}, time.Now()
	tell := func() {
		if info.Took = time.Since(start); c.onResponse != nil {
			c.onResponse(info)
		}
	}
	res, err := server.Do(c.http, q)
	var b []byte
	if err == nil {
		b, err = io.ReadAll(io.LimitReader(res.Body, mostBytes+1))
		res.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", aborted(ctx.Err(), "")
		}
		tell()
		err = inner(err)
		e := &Error{Code: CodeNetworkError, Message: "no connection: " + err.Error(), Err: err}
		if one.Err() != nil {
			e.Message = fmt.Sprintf("no answer within %v", c.timeout)
		}
		return nil, "", e
	}
	number := func(name string) (int, bool) {
		n, err := strconv.ParseUint(res.Header.Get(name), 10, 31)
		return int(n), err == nil
	}
	limit, ok1 := number("RateLimit-Limit")
	remaining, ok2 := number("RateLimit-Remaining")
	reset, ok3 := number("RateLimit-Reset")
	if ok1 && ok2 && ok3 {
		info.Limits = &Limits{limit, remaining, time.Duration(reset) * time.Second, c.now()}
		c.with(func() {
			c.limits[r.kind] = *info.Limits
			l.hear(n, *info.Limits, info.Limits.At)
		})
	}
	info.Status, info.RequestID = res.StatusCode, res.Header.Get("X-Request-Id")
	tell()

	e := &Error{Code: CodeBadResponse, Status: res.StatusCode, RequestID: info.RequestID}
	if server.Redirects(res) {
		e.Message = "the address answers with a redirect" + origin(res.Header.Get("Location")) + ", and none is followed, so that a key stays where it was sent: look at the base URL"
		return nil, "", e
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if t := bytes.TrimLeft(b, " \t\r\n"); len(b) > mostBytes || len(t) == 0 || t[0] != '{' {
			e.Message = "an answer that is not the API's"
			return nil, "", e
		}
		return b, info.RequestID, nil
	}
	if s, ok := number("Retry-After"); ok {
		e.RetryAfter, e.waitTold = time.Duration(s)*time.Second, true
	}
	var x struct {
		Error struct{ Code, Message, RequestID, Details json.RawMessage }
	}
	_ = json.Unmarshal(b, &x) // (each part is read by itself: what a code means does not hang on the others)
	code := wire.Some[Code](x.Error.Code)
	if code == "" {
		switch {
		case res.StatusCode == http.StatusTooManyRequests:
			e.Code = CodeRateLimited
		case res.StatusCode >= 502 && res.StatusCode <= 504:
			e.Code = CodeUnavailable
		}
		e.Message = fmt.Sprintf("HTTP %d, and not from the API itself", res.StatusCode)
		return nil, "", e
	}
	e.Code = code
	if e.Message, e.Details = wire.Some[string](x.Error.Message), wire.Some[map[string]any](x.Error.Details); e.Message == "" {
		e.Message = string(e.Code)
	}
	e.Reason, _ = e.Details["reason"].(string)
	if id := wire.Some[string](x.Error.RequestID); id != "" {
		e.RequestID = id
	}
	return nil, "", e
}

// origin is where a redirect points to, as far as a person has to know it: in whose hands a key would be then.
func origin(location string) string {
	u, err := url.Parse(location)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return ""
	}
	return " to " + u.Scheme + "://" + u.Host
}

// aborted: the caller's context is over.
func aborted(cause error, trackID string) *Error {
	e := &Error{Code: CodeAborted, Message: "stopped by the caller: " + cause.Error(), Err: cause}
	if trackID != "" {
		e.Details = map[string]any{"trackId": trackID}
	}
	return e
}

// params writes a query, in the order given, without what is empty.
type params []string

func (p *params) add(name, value string) {
	if value != "" {
		*p = append(*p, name+"="+escape(value))
	}
}

func (p *params) number(name string, n int) {
	if n != 0 {
		p.add(name, strconv.Itoa(n))
	}
}

func (p params) String() string {
	if len(p) == 0 {
		return ""
	}
	return "?" + strings.Join(p, "&")
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
