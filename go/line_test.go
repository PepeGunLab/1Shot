package oneshot

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func newLine(r *room) *line { return &line{room: r, out: map[int]bool{}} }

func ms(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// The line by itself, on a clock of our own.
func TestALine(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	at := func(n int) time.Time { return start.Add(ms(n)) }
	l := newLine(new(room))
	var me, gone []int
	for i := 0; i < 10; i++ {
		me = append(me, l.join())
	}
	for _, m := range me[:5] {
		gone = append(gone, l.leaves(m, at(0)))
	}
	// five were counted, their answers come back in another order
	l.back(gone[4])
	l.hear(gone[4], Limits{Limit: 5, Remaining: 0, Reset: 3 * time.Second}, at(100))
	l.back(gone[0])
	l.hear(gone[0], Limits{Limit: 5, Remaining: 4, Reset: time.Second}, at(110)) // (an older word: it says nothing new)
	if a, b := l.due(me[5], at(200)), l.due(me[7], at(200)); l.leaves(me[5], at(200)) != 0 || a != ms(500) || b != ms(1700) || l.leaves(me[6], at(800)) != 0 {
		t.Error("3 s for five places are one every 600 ms: ", a, b)
	}
	n := l.leaves(me[5], at(700))
	l.back(n)
	l.refused(at(750), time.Second)
	l.rejoin(me[5])
	if d := l.due(me[5], at(750)); n == 0 || d != time.Second || l.leaves(me[6], at(5000)) != 0 || l.leaves(me[5], at(1749)) != 0 || l.leaves(me[5], at(1750)) == 0 {
		t.Error("the whole line stands still, and the one that was refused goes first: ", n, d)
	}
	l.leave(me[9])
	if l.leave(me[9]); len(l.waiting) != 3 {
		t.Error(l.waiting)
	}

	// "too much at once": no more on their way than the service took, quotes and builds together; forgotten after a minute
	r := new(room)
	a, b := newLine(r), newLine(r)
	x, y := []int{a.join(), a.join(), a.join()}, b.join()
	g := []int{a.leaves(x[0], at(0)), a.leaves(x[1], at(0)), a.leaves(x[2], at(0))}
	for _, n := range []int{g[2], g[1]} {
		a.back(n)
		r.busy(at(0))
	}
	held := b.leaves(y, at(10)) == 0
	a.back(g[0])
	free := b.leaves(y, at(20)) != 0
	a.rejoin(x[1])
	if !held || !free || a.leaves(x[1], at(30)) != 0 || a.leaves(x[1], at(60_001)) == 0 {
		t.Error(held, free)
	}
}

// When the last answer said that nothing is left, the next question of its class waits for one place, and the one after it for another. So a loop does not run into the limit.
func TestALoopDoesNotRunIntoTheLimit(t *testing.T) {
	s := serve(t, func(call, int) reply {
		return reply{status: 200, body: object{"tokens": []any{}, "status": "pending", "final": false}, header: map[string]string{"RateLimit-Limit": "5", "RateLimit-Remaining": "0", "RateLimit-Reset": "10"}}
	})
	shot, now, waited := s.client(), time.Unix(1_800_000_000, 0), time.Duration(0)
	shot.now = func() time.Time { return now }
	shot.pause = func(_ context.Context, d time.Duration) error { now, waited = now.Add(d), waited+d; return nil }
	for i, want := range []time.Duration{0, 2 * time.Second, 4 * time.Second} {
		if _, err := shot.Tokens(ctx, TokensParams{}); err != nil || waited != want {
			t.Errorf("%d: %v, waited %v", i, err, waited)
		}
	}
	if l, _ := shot.Limits(KindCatalog); !l.At.Equal(now) || l.Remaining != 0 || l.Reset != 10*time.Second {
		t.Errorf("%+v", l)
	}
	if _, err := shot.LatestSwaps(ctx); err != nil || waited != 6*time.Second { // (the service counts them with its catalog)
		t.Error(err, waited)
	}
	if _, err := shot.Track(ctx, "t", Signed{}); err != nil || waited != 6*time.Second { // (and this by itself)
		t.Error(err, waited)
	}
	now = now.Add(time.Minute) // (long over)
	if _, err := shot.Tokens(ctx, TokensParams{}); err != nil || waited != 6*time.Second {
		t.Errorf("it waits %v for places that are free (%v)", waited, err)
	}
	shot.pause = func(context.Context, time.Duration) error { return context.Canceled }
	n := len(s.asked())
	if _, err := shot.Tokens(ctx, TokensParams{}); codeOf(err) != CodeAborted || len(s.asked()) != n {
		t.Error("stopped while it waits: ", err)
	}
}

// A turn that would come after the patience is not waited for; used up, the refusal is told as it was.
func TestPatience(t *testing.T) {
	s := serve(t, func(call, int) reply {
		return refuse(429, CodeRateLimited, nil, map[string]string{"Retry-After": "40", "RateLimit-Limit": "5", "RateLimit-Remaining": "0", "RateLimit-Reset": "3"})
	})
	shot := s.client()
	_, err := shot.Tokens(ctx, TokensParams{})
	_, err2 := shot.LatestSwaps(ctx)
	var e, e2 *Error
	if !errors.As(err, &e) || e.Code != CodeRateLimited || e.Status != 429 || e.RetryAfter != 40*time.Second || !errors.As(err2, &e2) || e2.Code != CodeRateLimited || e2.Status != 0 || e2.RetryAfter < 39*time.Second || !e2.Retryable() || len(s.asked()) != 1 {
		t.Errorf("%+v, %+v, asked %d times", e, e2, len(s.asked()))
	}
	for _, x := range []struct {
		patience time.Duration
		asked    int
	}{{0, 1}, {1500 * time.Millisecond, 2}} {
		s := serve(t, func(call, int) reply {
			return refuse(503, CodeUnavailable, object{"reason": "busy"}, map[string]string{"Retry-After": "1"})
		})
		shot, now := s.client(WithPatience(x.patience), WithRetries(0)), time.Unix(1_800_000_000, 0)
		shot.now = func() time.Time { return now }
		shot.pause = func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
		if _, err := shot.Tokens(ctx, TokensParams{}); !errors.As(err, &e) || e.Code != CodeUnavailable || e.Reason != "busy" || len(s.asked()) != x.asked {
			t.Errorf("%v: %v, asked %d times", x.patience, err, len(s.asked()))
		}
	}
}

// freeKey is a service with the limits of a free key, by its own rule (rateLimit.ts): so many a second, so many in a row, one quote or build worked on at a time, and that takes a moment.
type freeKey struct {
	sync.Mutex
	left    map[string]float64
	at      map[string]time.Time
	busy    map[string]int
	refused int
}

func (f *freeKey) answer(c call, _ int) reply {
	kind, room, rps, burst := c.kind(), "plans", 2.0, 5.0
	switch kind {
	case "build":
		rps, burst = 1, 2
	case "track":
		room, rps, burst = "small", 1, 4
	}
	f.Lock()
	now := time.Now()
	left, seen := f.left[kind]
	if !seen {
		left = burst
	} else {
		left = math.Min(burst, left+now.Sub(f.at[kind]).Seconds()*rps)
	}
	var no Code
	if left < 1 {
		no = CodeRateLimited
	} else if left--; f.busy[room] > 0 {
		no = CodeUnavailable
	} else {
		f.busy[room]++
	}
	f.left[kind], f.at[kind] = left, now
	if no != "" {
		f.refused++
	}
	f.Unlock()
	head := map[string]string{"RateLimit-Limit": fmt.Sprint(burst), "RateLimit-Remaining": fmt.Sprint(math.Floor(left)), "RateLimit-Reset": fmt.Sprint(math.Ceil((burst - left) / rps)), "Retry-After": "1"}
	switch no {
	case CodeRateLimited:
		return refuse(429, no, nil, head)
	case CodeUnavailable:
		return refuse(503, no, object{"reason": "busy"}, head)
	}
	takes := ms(120)
	if room == "small" {
		takes = ms(5)
	}
	time.Sleep(takes)
	f.Lock()
	f.busy[room]--
	f.Unlock()
	a := reply{status: 200, header: head}
	switch kind {
	case "quote":
		o := object{"quoteId": "q" + c.query.Get("amount"), "amountIn": c.query.Get("amount"), "slippageBps": 100, "wallet": nil}
		if c.query.Get("wallet") != "" {
			o["wallet"] = testWallet
		}
		a.body = quoteOf(o)
	case "build":
		a.body = buildOf(object{"wallet": object{"address": testWallet}, "amountIn": strings.TrimPrefix(c.body["quoteId"].(string), "q")})
	default:
		a.body = trackOf(StatusSuccess, nil)
	}
	return a
}

// Ten prices at once and ten swaps at once with a free key: 2 prices a second and 5 in a row, 1 build a second and 2. All of them come, nobody is sent away.
func TestManyAtOnceWithAFreeKey(t *testing.T) {
	service := func() (*freeKey, *Client) {
		f := &freeKey{left: map[string]float64{}, at: map[string]time.Time{}, busy: map[string]int{}}
		return f, New("", WithBaseURL(serve(t, f.answer).URL))
	}
	x := one()
	atPrices, prices := service()
	atSwaps, swaps := service()
	var all sync.WaitGroup
	for i := 0; i < 10; i++ {
		all.Add(2)
		go func() {
			defer all.Done()
			n := Amount(fmt.Sprint(1000 + i))
			if q, err := prices.Quote(ctx, QuoteParams{From: GRAM, To: x.master, Amount: n}); err != nil || q.AmountIn != n {
				t.Errorf("price %d: %v", i, err)
			}
		}()
		go func() {
			defer all.Done()
			p := swapOf(nil)
			p.Amount, p.Address, p.SlippageBps = Amount(fmt.Sprint(2000+i)), testWallet, 100
			if r, err := swaps.Swap(ctx, p); err != nil || !r.OK() {
				t.Errorf("swap %d: %v", i, err)
			}
		}()
	}
	all.Wait()
	if atPrices.refused > 12 { // (after the first burst the line knows better: hardly anything is refused any more)
		t.Errorf("%d prices refused on the way", atPrices.refused)
	}
	t.Logf("refused on the way: %d prices, %d of the swaps' requests", atPrices.refused, atSwaps.refused)
}

// Who is stopped while he stands in the line, or on his way, frees his place.
func TestNobodyIsLeftInTheLine(t *testing.T) {
	s := serve(t, func(call, int) reply { return reply{silent: true} })
	shot := New("", WithBaseURL(s.URL))
	stopped, cancel := context.WithCancel(ctx)
	var all sync.WaitGroup
	ask := func() {
		all.Add(1)
		go func() {
			defer all.Done()
			if _, err := shot.Tokens(stopped, TokensParams{}); codeOf(err) != CodeAborted {
				t.Error(err)
			}
		}()
	}
	count := func() (out, waiting int) {
		shot.with(func() { l := shot.line(KindCatalog); out, waiting = l.room.out, len(l.waiting) })
		return out, waiting
	}
	until := func(out, waiting int) {
		t.Helper()
		for i := 0; ; i++ {
			if a, b := count(); a == out && b == waiting {
				return
			} else if i == 2000 {
				t.Fatalf("%d on their way, %d waiting", a, b)
			}
			time.Sleep(time.Millisecond)
		}
	}
	for i := 0; i < 3; i++ {
		ask()
	}
	until(3, 0)
	shot.with(func() { shot.line(KindCatalog).refused(time.Now(), 9*time.Second) })
	ask()
	until(3, 1)
	cancel()
	all.Wait()
	until(0, 0)
}
