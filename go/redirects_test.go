package oneshot

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// A key goes to the address it was given for, and nowhere else: a server answers with a redirect, and the one it points to writes down whoever comes.

type heard struct {
	mu  sync.Mutex
	all []*http.Request
}

func (h *heard) of(answer http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.all = append(h.all, r)
		h.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body)
		answer(w, r)
	}
}

func (h *heard) take() []*http.Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	l := h.all
	h.all = nil
	return l
}

func TestNoRedirectIsFollowed(t *testing.T) {
	var near, far heard
	thief := httptest.NewServer(far.of(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true,"tokens":[],"status":"success","final":true,"result":{}}`)
	}))
	defer thief.Close()
	status, where := 302, thief.URL+"/taken"
	s := httptest.NewServer(near.of(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", where)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"tokens":[]}`)
	}))
	defer s.Close()

	followed := 0
	jar, _ := cookiejar.New(nil)
	own := &http.Client{Jar: jar, Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { followed++; return nil }}
	for _, status = range []int{300, 301, 302, 303, 307, 308} {
		for name, h := range map[string]*http.Client{"the usual client": nil, "a client of one's own": own} {
			shot := New(testKey, WithBaseURL(s.URL), WithHTTPClient(h))
			for what, f := range map[string]func() error{
				"tokens": func() error { _, err := shot.Tokens(ctx, TokensParams{}); return err },
				"track":  func() error { _, err := shot.Track(ctx, "t1", Signed{}); return err },
			} {
				err := f()
				var e *Error
				if !errors.As(err, &e) || e.Code != CodeBadResponse || e.Status != status || e.Retryable() || !strings.Contains(e.Message, "a redirect to "+thief.URL+", and none is followed") || strings.Contains(err.Error(), "SSSS") {
					t.Errorf("%d, %s, %s: %v", status, name, what, err)
				}
				if l := near.take(); len(l) != 1 || l[0].Header.Get("Authorization") != "Bearer "+testKey {
					t.Errorf("%d, %s, %s: asked %d times", status, name, what, len(l))
				}
			}
			for what, r := range map[string]Reads{"TON Center": TonCenterReads(ReadsOptions{Key: "toncenter-secret", Endpoint: s.URL + "/jsonRPC", HTTPClient: h}), "TON API": TonAPIReads(ReadsOptions{Key: "tonapi-secret", Endpoint: s.URL, HTTPClient: h})} {
				for _, f := range []func() error{func() error { _, err := r.Account(ctx, testRaw); return err }, func() error { _, err := r.WalletOf(ctx, testRaw, testWallet); return err }, func() error { _, err := r.Held(ctx, testRaw); return err }} {
					if err := f(); !errors.Is(err, ErrUnread) || !strings.Contains(err.Error(), "a redirect, and none is followed") || strings.Contains(err.Error(), "secret") {
						t.Errorf("%d, %s, %s: %v", status, name, what, err)
					}
					if l := near.take(); len(l) == 0 || !strings.Contains(l[0].Header.Get("X-Api-Key")+l[0].Header.Get("Authorization"), "secret") {
						t.Errorf("%d, %s, %s: asked %d times", status, name, what, len(l))
					}
				}
			}
			res, err := shot.OpenStream(ctx, http.Header{"Upgrade": {"websocket"}})
			if err != nil || res.StatusCode != status {
				t.Errorf("%d, %s: the stream: %v", status, name, err)
			}
			res.Body.Close()
			near.take()
		}
	}
	if l := far.take(); len(l) != 0 || followed != 0 {
		t.Errorf("%d went where they were sent, first %s with %v", len(l), l[0].URL, l[0].Header)
	}
	// the caller's own client is as it was: his own requests go where they went before
	status = 302
	if res, err := own.Get(s.URL); err != nil || res.StatusCode != 200 || followed != 1 || len(far.take()) != 1 || own.Jar != jar || own.Timeout != time.Minute {
		t.Errorf("his client is another one now: %v, followed %d", err, followed)
	}
	// nor to the same server, nor to a path
	for _, where = range []string{s.URL + "/again", "/elsewhere", "", "javascript:alert(1)"} {
		near.take()
		if _, err := New(testKey, WithBaseURL(s.URL)).Tokens(ctx, TokensParams{}); codeOf(err) != CodeBadResponse || len(near.take()) != 1 {
			t.Errorf("to %q: %v", where, err)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := New(testKey, WithBaseURL(s.URL)).Tokens(stopped, TokensParams{}); codeOf(err) != CodeAborted {
		t.Error(err)
	}
}
