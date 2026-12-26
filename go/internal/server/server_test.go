package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTheLine(t *testing.T) {
	var mu sync.Mutex
	var at []time.Time
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok": true, "result": {}}`)
	}))
	defer s.Close()
	defer func(g time.Duration) { Gap = g }(Gap)
	Gap = 100 * time.Millisecond
	ctx := context.Background()
	var all sync.WaitGroup
	begin := time.Now()
	for i := 0; i < 4; i++ { // (two servers of one address stand in one line)
		one := New(s.URL+strings.Repeat("/", i%2), Options{Slow: true})
		all.Add(1)
		go func() {
			defer all.Done()
			if err := one.Call(ctx, "x", nil, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	for i, x := range at { // (counted from the beginning: a slow machine may hear one late, and then the next one soon after it)
		if d := x.Sub(begin); d < time.Duration(i)*Gap {
			t.Errorf("question %d after %v", i, d)
		}
	}
	// who leaves the line does not wait
	Gap = time.Hour
	_ = New(s.URL+"/slow", Options{Slow: true}).Call(ctx, "x", nil, nil)
	stopped, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := New(s.URL+"/slow", Options{Slow: true}).Call(stopped, "x", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

func TestWhatAServerSays(t *testing.T) {
	status, body := 200, ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }))
	defer s.Close()
	ctx, one := context.Background(), New(s.URL, Options{})
	for _, x := range []struct {
		status     int
		body, want string
	}{
		{500, `{"ok": false, "error": "LITE_SERVER_UNKNOWN: cannot apply\n external message"}`, "answer 500: LITE_SERVER_UNKNOWN: cannot apply external message"},
		{500, `{"error": {"code": 5, "message": "no"}}`, `answer 500: {"code": 5, "message": "no"}`}, {429, `<html>`, "answer 429"}, {404, ``, "answer 404"}, {500, `{"result": "Ratelimit exceed"}`, "answer 500: Ratelimit exceed"},
		{200, `{"ok": false, "error": "refused by me"}`, "refused: refused by me"}, {200, `{"ok": true}`, ErrForm.Error()}, {200, `<html>`, ErrForm.Error()}, {200, `{"result": {"n": "x"}}`, ErrForm.Error()},
		{500, `{"error": "` + strings.Repeat("ё", 300) + `"}`, "answer 500: " + strings.Repeat("ё", 100)},
	} {
		status, body = x.status, x.body
		var to struct{ N int }
		if err := one.Call(ctx, "x", nil, &to); err == nil || err.Error() != x.want {
			t.Errorf("%d %s: %v, not %s", x.status, x.body, err, x.want)
		}
	}
	status, body = 200, `{"result": {"n": 5}}`
	var to struct{ N int }
	if err := one.Call(ctx, "x", nil, &to); err != nil || to.N != 5 {
		t.Error(to, err)
	}
	if err := New("::", Options{}).Get(ctx, "", nil); err == nil {
		t.Error("an address that is none")
	}
}

// Hex after 0x, else ten figures ("010" is ten); anything else is no answer.
func TestNumber(t *testing.T) {
	for text, want := range map[string]int64{"0x1F": 31, "0X1f": 31, "31": 31, "010": 10, "0x0": 0, "0": 0} {
		if n, err := Number(text); err != nil || n.Int64() != want {
			t.Errorf("%q: %v %v", text, n, err)
		}
	}
	for _, text := range []string{"", "0x", "-0x1", "0x-1", "-5", "+5", " 5", "5 ", "1e3", "0b11", "0o17", "1_000", "0x1_0", "5.0", "x", "٣", "0x" + strings.Repeat("f", 65), strings.Repeat("9", 81)} {
		if n, err := Number(text); err == nil {
			t.Errorf("%q: %v", text, n)
		}
	}
}
