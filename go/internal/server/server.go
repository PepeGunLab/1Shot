// Package server asks servers of others about the chain and hands them messages for it: TON Center's API v2, which Orbs' gateway speaks too, and TON API.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Server is one of them.
type Server struct {
	url     string
	header  func(http.Header) // (the key stays in here: printing a Server does not find it)
	http    *http.Client
	timeout time.Duration
	line    *line
}

// Options say how to ask it. All of them may be left out.
type Options struct {
	// Header and Key: where this server wants its key, and the key.
	Header, Key string
	HTTPClient  *http.Client
	Timeout     time.Duration
	// Slow: a public server without a key takes one question a second. All who ask it in this program stand in one line.
	Slow bool
}

// New makes one. at is its address: of TON Center's API that of jsonRPC.
func New(at string, o Options) *Server {
	s := &Server{url: strings.TrimRight(at, "/"), http: o.HTTPClient, timeout: o.Timeout, header: func(h http.Header) {
		if o.Key != "" {
			h.Set(o.Header, o.Key)
		}
	}}
	if s.timeout <= 0 {
		s.timeout = 6 * time.Second
	}
	if o.Slow {
		l, _ := lines.LoadOrStore(s.url, new(line))
		s.line = l.(*line)
	}
	return s
}

// Do sends a request and follows no redirect: a key goes to the address it was given for, and nowhere else. The caller's client is used as it is, and left as it is; nil is http.DefaultClient.
func Do(h *http.Client, q *http.Request) (*http.Response, error) {
	if h == nil {
		h = http.DefaultClient
	}
	x := *h
	x.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if InBrowser() { // (there the browser itself would follow)
		q.Header["js.fetch:redirect"] = []string{"manual"}
	}
	return x.Do(q)
}

// Redirects says whether an answer is one. (A browser tells of it with the status 0 and nothing else.)
func Redirects(r *http.Response) bool {
	return r.StatusCode == 0 || r.StatusCode >= 300 && r.StatusCode < 400
}

// InBrowser: this program is a page's, or that of a page's worker (Go compiled to WebAssembly). See browser_js.go.
var InBrowser = func() bool { return false }

// ErrForm: the answer is not one of this API.
var ErrForm = errors.New("an answer of another form")

// Get asks at a path.
func (s *Server) Get(ctx context.Context, path string, to any) error {
	return s.do(ctx, http.MethodGet, s.url+path, nil, to)
}

// Call calls a method by JSON-RPC, and reads its result.
func (s *Server) Call(ctx context.Context, method string, params, result any) error {
	var x struct {
		OK     *bool           `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	body, err := json.Marshal(map[string]any{"id": 1, "jsonrpc": "2.0", "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := s.do(ctx, http.MethodPost, s.url, body, &x); err != nil {
		return err
	}
	if x.OK != nil && !*x.OK {
		return errors.New(said("refused", x.Error))
	}
	if len(x.Result) == 0 || string(x.Result) == "null" {
		return ErrForm
	}
	if result == nil {
		return nil
	}
	if json.Unmarshal(x.Result, result) != nil {
		return ErrForm
	}
	return nil
}

func (s *Server) do(ctx context.Context, method, at string, body []byte, to any) error {
	if err := s.line.wait(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, method, at, bytes.NewReader(body))
	if err != nil {
		return errors.New("no address to ask at")
	}
	q.Header.Set("Accept", "application/json")
	q.Header.Set("User-Agent", "pepegun-1shot-go")
	if body != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	s.header(q.Header)
	res, err := Do(s.http, q)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return err
	}
	if Redirects(res) {
		return errors.New("a redirect, and none is followed")
	}
	if res.StatusCode != http.StatusOK {
		var x struct {
			Error  json.RawMessage `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(b, &x); len(x.Error) == 0 {
			x.Error = x.Result
		}
		return errors.New(said(fmt.Sprint("answer ", res.StatusCode), x.Error))
	}
	if json.Unmarshal(b, to) != nil {
		return ErrForm
	}
	return nil
}

// said puts a server's own words behind what happened: one line, not too long.
func said(what string, words json.RawMessage) string {
	var s string
	if json.Unmarshal(words, &s) != nil {
		s = string(words)
	}
	if s = strings.Join(strings.Fields(s), " "); s != "" {
		what += ": " + s[:min(len(s), 200)]
	}
	return strings.ToValidUTF8(what, "")
}

// Gap is what the public servers want between two questions of those who have no key. (A test makes it shorter.)
var Gap = 1100 * time.Millisecond

var lines sync.Map // address → *line

// line is a queue: who comes waits until those before have had their second.
type line struct {
	mu   sync.Mutex
	free time.Time
}

func (l *line) wait(ctx context.Context) error {
	if l == nil {
		return ctx.Err()
	}
	l.mu.Lock()
	now := time.Now()
	at := now
	if l.free.After(now) {
		at = l.free
	}
	l.free = at.Add(Gap)
	l.mu.Unlock()
	return Pause(ctx, at.Sub(now))
}

// Pause waits, and stops waiting the moment the context is over.
func Pause(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil || d <= 0 {
		return err
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run is the answer of a get-method at TON Center.
type Run struct {
	Exit  *int    `json:"exit_code"`
	Stack [][]any `json:"stack"`
	// Block is where it was run.
	Block struct {
		Seqno int64 `json:"seqno"`
	} `json:"block_id"`
}

// ErrNothing: the server answered that there is no such thing.
var ErrNothing = errors.New("nothing there")

// Ran judges how a get-method ended. 0 and 1 are fine, 11 is a contract's way to say that it knows no such question. Any other end says that this server could not run it, which says nothing about the contract.
func Ran(exit *int) error {
	switch {
	case exit == nil:
		return ErrForm
	case *exit == 0 || *exit == 1:
		return nil
	case *exit == 11:
		return ErrNothing
	}
	return fmt.Errorf("could not be run: %d", *exit)
}

// Run runs a get-method of a contract at TON Center.
func (s *Server) Run(ctx context.Context, address, method string, stack []any) (*Run, error) {
	x := new(Run)
	err := s.Call(ctx, "runGetMethod", map[string]any{"address": address, "method": method, "stack": stack}, x)
	if err == nil {
		err = Ran(x.Exit)
	}
	return x, err
}

// Number is the i-th thing on the stack, as a number's text ("0x1f").
func (r *Run) Number(i int) (string, bool) {
	if i >= len(r.Stack) || len(r.Stack[i]) < 2 || r.Stack[i][0] != "num" {
		return "", false
	}
	s, ok := r.Stack[i][1].(string)
	return s, ok
}

// Number reads a whole number as these servers write it: "0x1f", or "31".
func Number(text string) (*big.Int, error) {
	digits, base, most := text, 10, 80
	if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
		digits, base, most = text[2:], 16, 64
	}
	if digits == "" || len(digits) > most || strings.ContainsAny(digits, "+-_") {
		return nil, ErrForm
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return nil, ErrForm
	}
	return n, nil
}

// Bag is the i-th thing on the stack, as a bag of cells in base64.
func (r *Run) Bag(i int) (string, bool) {
	if i >= len(r.Stack) || len(r.Stack[i]) < 2 {
		return "", false
	}
	m, _ := r.Stack[i][1].(map[string]any)
	s, ok := m["bytes"].(string)
	return s, ok
}
