package stream

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
)

const (
	key  = "p1s_sk_SSSS"
	coin = "0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208"
)

type object = map[string]any

func quote(id, amount string) object {
	return object{"quoteId": id, "side": "buy", "wallet": nil, "from": object{"asset": "native"}, "to": object{"asset": coin}, "amountIn": amount, "amountOut": "9", "minAmountOut": "8", "slippageBps": 100, "fees": object{"platformFeeNano": "10000000", "partnerFeeNano": "0"}, "warnings": []any{}}
}

var trade = oneshot.QuoteParams{From: oneshot.GRAM, To: "EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE", Amount: "1000"}

// peer is the service's end of a stream: enough of a WebSocket to tell a story.
type peer struct {
	net.Conn
	in *bufio.Reader
}

func (p *peer) frame(first byte, data []byte) {
	b := []byte{first}
	switch n := len(data); {
	case n < 126:
		b = append(b, byte(n))
	case n < 1<<16:
		b = binary.BigEndian.AppendUint16(append(b, 126), uint16(n))
	default:
		b = binary.BigEndian.AppendUint64(append(b, 127), uint64(n))
	}
	_, _ = p.Write(append(b, data...))
}

func (p *peer) say(v any) {
	b, _ := json.Marshal(v)
	p.frame(0x80|opText, b)
}

// hear gives the next frame of the library; its text when it is one.
func (p *peer) hear() (op byte, data []byte, err error) {
	head := make([]byte, 2)
	if _, err = io.ReadFull(p.in, head); err != nil {
		return 0, nil, err
	}
	if head[1]&0x80 == 0 {
		return 0, nil, errors.New("a frame of a client that is not masked")
	}
	n := int(head[1] & 0x7f)
	if n == 126 {
		size := make([]byte, 2)
		_, _ = io.ReadFull(p.in, size)
		n = int(binary.BigEndian.Uint16(size))
	}
	mask, data := make([]byte, 4), make([]byte, n)
	_, _ = io.ReadFull(p.in, mask)
	_, err = io.ReadFull(p.in, data)
	for i := range data {
		data[i] ^= mask[i%4]
	}
	return head[0], data, err
}

func (p *peer) asked(t *testing.T) object {
	_, b, err := p.hear()
	var v object
	if err != nil || json.Unmarshal(b, &v) != nil {
		t.Errorf("no question but %q (%v)", b, err)
	}
	return v
}

// service tells a story on each stream, and answers plain requests besides. story nil: there is no stream.
type service struct {
	*httptest.Server
	mu    sync.Mutex
	heads []http.Header
	plain int
}

func serve(t *testing.T, story func(p *peer, n int), answer func(n int) (int, any)) *service {
	s := new(service)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if r.URL.Path != "/v1/stream" {
			s.plain++
			n := s.plain
			s.mu.Unlock()
			status, body := 200, any(quote("http", r.URL.Query().Get("amount")))
			if answer != nil {
				status, body = answer(n)
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(body)
			return
		}
		s.heads = append(s.heads, r.Header)
		n := len(s.heads)
		s.mu.Unlock()
		if story == nil {
			w.WriteHeader(403)
			return
		}
		accept := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(accept[:]))
		story(&peer{conn, rw.Reader}, n)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *service) counts() (streams, plain int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.heads), s.plain
}

func (s *service) shot() *oneshot.Client {
	return oneshot.New(key, oneshot.WithBaseURL(s.URL), oneshot.WithRetries(0))
}

// begin watches with waits a test can live with.
func begin(t *testing.T, ctx context.Context, s *service, o Options, change func(*Watcher)) *Watcher {
	w := prepare(s.shot(), trade, o)
	w.wait = func(d time.Duration) time.Duration { return d / 100 }
	if change != nil {
		change(w)
	}
	w.start(ctx)
	t.Cleanup(w.Close)
	return w
}

func next(t *testing.T, w *Watcher) Live {
	t.Helper()
	select {
	case l, ok := <-w.Quotes():
		if !ok {
			t.Fatal("the watch is over")
		}
		return l
	case <-time.After(10 * time.Second):
		t.Fatal("no quote")
	}
	panic("never")
}

func TestAWatchAnUpdateAndWhatDoesNotBelong(t *testing.T) {
	asked, pong := make(chan object, 2), make(chan string, 1)
	s := serve(t, func(p *peer, _ int) {
		asked <- p.asked(t)
		p.say(object{"type": "quote", "id": 0, "n": 1, "quote": quote("ws1", "1000"), "venues": object{"side": "buy", "venues": []any{object{"dex": "dedust", "status": "ok"}}}, "book": object{"maxParts": 3}})
		p.frame(0x80|opPing, []byte("are you there"))
		_, b, _ := p.hear()
		pong <- string(b)
		asked <- p.asked(t)
		p.say(object{"type": "quote", "id": 0, "n": 2, "quote": quote("old", "1000")})
		p.say(object{"type": "quote", "id": 1, "n": 1, "quote": quote("lie", "1000")})
		p.say(object{"type": "still", "id": 1, "n": 1, "blockTime": 5})
		p.say(object{"type": "a new kind", "id": 1})
		p.frame(0x80|opText, []byte("no JSON"))
		p.say(object{"type": "error", "id": 1, "error": object{"code": "no_market", "message": "x"}, "retryAfterMs": nil})
		p.say(object{"type": "error", "id": 1, "error": object{"code": "unavailable", "message": "x", "details": object{"reason": "busy"}}, "retryAfterMs": 1500})
		b, _ = json.Marshal(object{"type": "quote", "id": 1, "n": 1, "quote": quote("ws2", "77"), "more": strings.Repeat("x", 70_000)})
		p.frame(opText, b[:100]) // (in three pieces, one of them long, a ping between them)
		p.frame(0x80|opPing, nil)
		p.frame(opMore, b[100:66_000])
		p.frame(0x80|opMore, b[66_000:])
		_, _, _ = p.hear()
		_, _, _ = p.hear()
	}, nil)
	var errs []string
	var still []int64
	w := begin(t, context.Background(), s, Options{OnError: func(e *oneshot.Error, again time.Duration) {
		errs = append(errs, fmt.Sprint(e.Code, " ", e.Reason, " ", again))
	}, OnStill: func(b int64) { still = append(still, b) }}, nil)
	a := next(t, w)
	if a.Quote.QuoteID != "ws1" || a.N != 1 || a.Venues == nil || a.Venues.Venues[0].Dex != oneshot.DexDeDust || a.Book == nil || a.Book.MaxParts != 3 || !w.Live() || len(a.Quote.RawJSON()) == 0 {
		t.Errorf("%+v", a)
	}
	if got := <-pong; got != "are you there" {
		t.Errorf("a ping is answered with %q", got)
	}
	p := trade
	p.Amount, p.Wallet, p.Exclude, p.Direct, p.SlippageBps, p.MaxMessages = "77", "", []oneshot.Dex{oneshot.DexMoonCX}, true, 100, 255
	if err := w.Update(p); err != nil {
		t.Error(err)
	}
	if b := next(t, w); b.Quote.QuoteID != "ws2" || b.N != 1 || b.Venues != nil || b.Book != nil {
		t.Errorf("%+v", b)
	}
	if first, want := <-asked, (object{"type": "watch", "id": 0.0, "from": "native", "to": trade.To, "amount": "1000", "slippageBps": 100.0, "maxMessages": 4.0}); !reflect.DeepEqual(first, want) {
		t.Errorf("asked %v", first)
	}
	if second, want := <-asked, (object{"type": "watch", "id": 1.0, "from": "native", "to": trade.To, "amount": "77", "slippageBps": 100.0, "maxMessages": 255.0, "exclude": []any{"moon"}, "direct": true}); !reflect.DeepEqual(second, want) {
		t.Errorf("asked %v", second)
	}
	w.Close()
	if want := []string{"bad_response  0s", "no_market  0s", "unavailable busy 1.5s"}; !reflect.DeepEqual(errs, want) || !reflect.DeepEqual(still, []int64{5}) {
		t.Error(errs, still)
	}
	if got := s.heads[0].Get("Authorization"); got != "Bearer "+key || s.heads[0].Get("Origin") != "" {
		t.Errorf("opened with %q", got)
	}
	if _, more := <-w.Quotes(); more || w.Live() || w.Err() != nil {
		t.Error("closed, and it goes on: ", w.Err())
	}
	if err := w.Update(p); !errors.Is(err, oneshot.CodeClosed) {
		t.Error("another trade for a watch that is over: ", err)
	}
	w.Close()
}

// The quotes go on by plain requests, and a new stream takes over. (Each step waits until the one before has been read: an unread quote gives way to a newer one.)
func TestLostAndFound(t *testing.T) {
	one, two := make(chan struct{}), make(chan struct{})
	s := serve(t, func(p *peer, n int) {
		p.asked(t)
		if n > 1 {
			<-two
		}
		p.say(object{"type": "quote", "id": 0, "n": 1, "quote": quote(fmt.Sprint("ws", n), "1000")})
		if n > 1 {
			_, _, _ = p.hear()
		}
		<-one // (and hangs up)
	}, nil)
	w := begin(t, context.Background(), s, Options{}, nil)
	if l := next(t, w); l.Quote.QuoteID != "ws1" {
		t.Error(l.Quote.QuoteID)
	}
	close(one)
	if l := next(t, w); l.Quote.QuoteID != "http" || l.Venues != nil {
		t.Error(l.Quote.QuoteID)
	}
	close(two)
	l := next(t, w)
	for l.Quote.QuoteID == "http" {
		l = next(t, w)
	}
	if l.Quote.QuoteID != "ws2" || !w.Live() {
		t.Error(l.Quote.QuoteID)
	}
}

func TestNoStreamAtAll(t *testing.T) {
	read := make(chan struct{})
	s := serve(t, nil, func(n int) (int, any) {
		if n == 2 {
			<-read
			return 503, object{"error": object{"code": "unavailable", "message": "later"}}
		}
		if n == 3 {
			return 200, quote("a lie", "7")
		}
		return 200, quote(fmt.Sprint("p", n), "1000")
	})
	errs := make(chan string, 2)
	w := begin(t, context.Background(), s, Options{Every: 5 * time.Millisecond, OnError: func(e *oneshot.Error, again time.Duration) { errs <- fmt.Sprint(e.Code, " ", again) }}, nil)
	a := next(t, w)
	close(read)
	b := next(t, w)
	if a.Quote.QuoteID != "p1" || b.Quote.QuoteID < "p4" || a.Venues != nil || a.N != 1 || b.N <= a.N || w.Live() {
		t.Errorf("%+v %+v", a, b)
	}
	if one, two := <-errs, <-errs; one != "unavailable 5ms" || two != "bad_response 0s" {
		t.Error(one, two)
	}
}

// news is a quote for the usual trade: what it gives, and for how long it holds.
func news(id, out string, holds int64, more object) object {
	q := quote(id, "1000")
	q["amountOut"], q["expiresAt"], q["blockTime"], q["gramUsd"] = out, time.Now().Unix()+holds, 7, 3.4
	for k, v := range more {
		q[k] = v
	}
	return q
}

// Without a stream every answer has another id. A quote is given on when a number in it is another, or when the last one is about to end; else the last one still holds.
func TestOnlyWhatIsNewIsGivenOn(t *testing.T) {
	read := make(chan struct{})
	s := serve(t, nil, func(n int) (int, any) {
		switch n {
		case 1:
			return 200, news("p1", "9", 1000, nil)
		case 2:
			<-read
			return 200, news("p2", "9", 1000, object{"gramUsd": 3.5, "blockTime": 8})
		case 3:
			return 200, news("p3", "10", 5, nil)
		case 4:
			<-read
		}
		return 200, news(fmt.Sprint("p", n), "10", 1000, object{"blockTime": nil})
	})
	still := make(chan int64, 100)
	w := begin(t, context.Background(), s, Options{Every: time.Millisecond, OnStill: func(b int64) {
		select {
		case still <- b:
		default:
		}
	}}, func(w *Watcher) { w.p.From = "TON" })
	for i, id := range []string{"p1", "p3", "p4"} {
		if l := next(t, w); l.Quote.QuoteID != id || l.N != i+1 {
			t.Errorf("%s, the quote %d, and not %s", l.Quote.QuoteID, l.N, id)
		}
		if i < 2 {
			read <- struct{}{}
		}
	}
	if one, two := <-still, <-still; one != 8 || two != 0 {
		t.Error(one, two)
	}
	select {
	case l := <-w.Quotes():
		t.Errorf("nothing new, and %s is given", l.Quote.QuoteID)
	default:
	}
}

// The quotes to one trade are counted over a lost connection too, and what has been told is not told again after it.
func TestTheCountGoesOn(t *testing.T) {
	read := make(chan struct{})
	s := serve(t, func(p *peer, n int) {
		if x := p.asked(t); x["from"] != "native" {
			t.Error(x)
		}
		if n == 1 {
			p.say(object{"type": "quote", "id": 0, "n": 1, "quote": news("ws1", "9", 1000, nil), "venues": object{"side": "buy", "blockTime": 7}})
			<-read
			return
		}
		p.say(object{"type": "quote", "id": 0, "n": 1, "quote": news("ws2", "9", 1000, nil), "venues": object{"side": "buy", "blockTime": 9}})
		p.say(object{"type": "quote", "id": 0, "n": 2, "quote": news("ws3", "9", 1000, nil), "venues": object{"side": "buy", "blockTime": 9, "amountIn": "5"}})
		_, _, _ = p.hear()
	}, func(int) (int, any) { return 200, news("http", "9", 1000, nil) })
	w := prepare(s.shot(), oneshot.QuoteParams{From: "Gram", To: trade.To, Amount: trade.Amount}, Options{})
	w.wait = func(d time.Duration) time.Duration { return d / 100 }
	w.start(context.Background())
	defer w.Close()
	if l := next(t, w); l.Quote.QuoteID != "ws1" || l.N != 1 {
		t.Error(l)
	}
	close(read)
	if l := next(t, w); l.Quote.QuoteID != "ws3" || l.N != 2 { // (one exchange gives another number)
		t.Error(l.Quote.QuoteID, l.N)
	}
}

func TestASlowReaderGetsTheNewest(t *testing.T) {
	said := make(chan struct{})
	s := serve(t, func(p *peer, _ int) {
		p.asked(t)
		for n := 1; n <= 50; n++ {
			p.say(object{"type": "quote", "id": 0, "n": n, "quote": quote(fmt.Sprint("q", n), "1000")})
		}
		p.say(object{"type": "still", "id": 0, "n": 50})
		_, _, _ = p.hear()
	}, nil)
	w := begin(t, context.Background(), s, Options{OnStill: func(int64) { close(said) }}, nil)
	<-said
	if l := next(t, w); l.N != 50 || l.Quote.QuoteID != "q50" {
		t.Errorf("%d %s", l.N, l.Quote.QuoteID)
	}
	select {
	case l := <-w.Quotes():
		t.Errorf("there is a backlog: %d", l.N)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestAStreamThatFallsSilentIsGone(t *testing.T) {
	s := serve(t, func(p *peer, n int) {
		p.asked(t)
		if n == 1 {
			p.say(object{"type": "bye", "reason": "restart"})
			_, _, _ = p.hear() // (says no more, and does not hang up)
			return
		}
		p.say(object{"type": "quote", "id": 0, "n": 1, "quote": quote("again", "1000")})
		_, _, _ = p.hear()
	}, func(int) (int, any) { return 503, nil })
	w := begin(t, context.Background(), s, Options{Silence: 30 * time.Millisecond}, nil)
	if l := next(t, w); l.Quote.QuoteID != "again" {
		t.Errorf("%+v", l.Quote)
	}
}

// An answer that stays so for a trade is the service's last word on it: silence after it is none, and nothing is asked again, neither way, before there is another trade.
func TestTheLastWordOnATrade(t *testing.T) {
	const silence = 400 * time.Millisecond
	last := object{"type": "error", "id": 0, "error": object{"code": "no_market", "message": "x"}, "retryAfterMs": nil}
	another := func(amount oneshot.Amount) oneshot.QuoteParams {
		p := trade
		p.Amount = amount
		return p
	}
	// watched gives a watch that has just heard the last word, and what it hears from then on
	watched := func(t *testing.T, s *service) (*Watcher, chan string) {
		errs := make(chan string, 100)
		w := begin(t, context.Background(), s, Options{Silence: silence, Every: 5 * time.Millisecond, OnError: func(e *oneshot.Error, again time.Duration) { errs <- fmt.Sprint(e.Code, " ", again) }}, nil)
		select {
		case e := <-errs:
			if e != "no_market 0s" {
				t.Error(e)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no last word")
		}
		return w, errs
	}
	is := func(t *testing.T, w *Watcher, id string) {
		t.Helper()
		if l := next(t, w); l.Quote.QuoteID != id {
			t.Errorf("%s, not %s", l.Quote.QuoteID, id)
		}
	}
	quiet := func(t *testing.T, w *Watcher, s *service, errs chan string) {
		t.Helper()
		if streams, plain := s.counts(); streams != 1 || plain != 0 || !w.Live() || len(errs) != 0 {
			t.Errorf("%d streams, %d plain requests, live %v, %d more errors", streams, plain, w.Live(), len(errs))
		}
	}
	silent := func(p *peer) {
		for {
			if _, _, err := p.hear(); err != nil {
				return
			}
		}
	}
	for what, story := range map[string]func(t *testing.T){
		"on the stream": func(t *testing.T) {
			s := serve(t, func(p *peer, n int) {
				if n == 1 {
					p.asked(t)
					p.say(last)
					p.asked(t)
					p.say(object{"type": "quote", "id": 1, "n": 1, "quote": quote("after", "77")})
				}
				silent(p)
			}, nil)
			w, errs := watched(t, s)
			time.Sleep(2 * silence)
			quiet(t, w, s, errs)
			_ = w.Update(another("77"))
			is(t, w, "after")
			is(t, w, "http") // (and now silence is silence again)
		},
		"a quote after all": func(t *testing.T) {
			s := serve(t, func(p *peer, n int) {
				if n == 1 {
					p.asked(t)
					p.say(last)
					time.Sleep(2 * silence)
					p.say(object{"type": "quote", "id": 0, "n": 1, "quote": quote("late", "1000")})
				}
				silent(p)
			}, nil)
			w, _ := watched(t, s)
			is(t, w, "late") // (no plain request before it: its answer would have been here first)
			is(t, w, "http")
		},
		"a new stream asks once more by itself": func(t *testing.T) {
			s := serve(t, func(p *peer, n int) {
				if p.asked(t); n < 3 {
					p.say(last)
					return // (hangs up)
				}
				p.say(object{"type": "quote", "id": 0, "n": 1, "quote": quote("again", "1000")})
				silent(p)
			}, nil)
			w, errs := watched(t, s)
			is(t, w, "again")
			if streams, plain := s.counts(); streams != 3 || plain != 0 || len(errs) != 1 {
				t.Errorf("%d streams, %d plain requests, %d more errors", streams, plain, len(errs))
			}
		},
		"another trade at once, from the function that hears it": func(t *testing.T) {
			s := serve(t, func(p *peer, _ int) {
				p.asked(t)
				p.say(last)
				p.asked(t)
				p.say(object{"type": "quote", "id": 1, "n": 1, "quote": quote("after", "77")})
				silent(p)
			}, nil)
			var w *Watcher
			begin(t, context.Background(), s, Options{OnError: func(*oneshot.Error, time.Duration) { _ = w.Update(another("77")) }}, func(x *Watcher) { w = x })
			is(t, w, "after")
		},
		"without a stream": func(t *testing.T) {
			s := serve(t, nil, func(n int) (int, any) {
				if n == 1 {
					return 422, object{"error": object{"code": "no_market", "message": "nobody trades it"}}
				}
				return 200, quote("after", "77")
			})
			w, errs := watched(t, s)
			for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
				if streams, plain := s.counts(); plain != 1 || len(errs) != 0 || time.Now().After(end) {
					t.Fatalf("%d streams tried, %d plain requests, %d more errors", streams, plain, len(errs))
				} else if streams >= 4 {
					break
				}
			}
			_ = w.Update(another("77"))
			is(t, w, "after")
		},
		"a trade that is none": func(t *testing.T) { // (told to whoever names it: nothing is sent, nothing is changed)
			asked := make(chan object, 3)
			s := serve(t, func(p *peer, _ int) {
				asked <- p.asked(t)
				p.say(last)
				asked <- p.asked(t)
				p.say(object{"type": "quote", "id": 1, "n": 1, "quote": quote("fine", "5")})
				silent(p)
			}, nil)
			w, errs := watched(t, s)
			bad := another("5")
			bad.Wallet = "x"
			for _, p := range []oneshot.QuoteParams{another("0"), another("1.5"), another(""), bad} {
				if err := w.Update(p); !errors.Is(err, oneshot.CodeInvalidRequest) {
					t.Error(p, err)
				}
			}
			quiet(t, w, s, errs)
			_ = w.Update(another("5"))
			is(t, w, "fine")
			if one, two := <-asked, <-asked; one["type"] != "watch" || two["amount"] != "5" || len(errs) != 0 {
				t.Error(one, two, len(errs))
			}
		},
	} {
		t.Run(what, func(t *testing.T) { t.Parallel(); story(t) })
	}
}

// A trade that cannot be one is told to whoever names it, and no watch begins.
func TestATradeThatCannotBeOne(t *testing.T) {
	s := serve(t, nil, nil)
	for _, change := range []func(*oneshot.QuoteParams){func(p *oneshot.QuoteParams) { p.Amount = oneshot.MustParseGram("0") }, func(p *oneshot.QuoteParams) { p.Amount = "" }, func(p *oneshot.QuoteParams) { p.Wallet = "UQ" }} {
		p := trade
		change(&p)
		if w, err := Watch(context.Background(), s.shot(), p, Options{}); w != nil || !errors.Is(err, oneshot.CodeInvalidRequest) {
			t.Error(p, err)
		}
	}
	if streams, plain := s.counts(); streams+plain != 0 {
		t.Error("it was asked all the same")
	}
}

// Whatever ends a watch besides Close closes its channel, and Err says why: a mistake in one of the caller's own functions, and without OnError the last word on a trade.
func TestWhateverEndsIt(t *testing.T) {
	last := object{"type": "error", "id": 0, "error": object{"code": "no_market", "message": "x"}, "retryAfterMs": nil}
	boom := func() { panic("my own mistake") }
	for what, x := range map[string]struct {
		says []object
		o    Options
		code oneshot.Code
		text string
	}{
		"OnError":          {[]object{last, last}, Options{OnError: func(*oneshot.Error, time.Duration) { boom() }}, oneshot.CodeAborted, "OnError panicked: my own mistake"},
		"OnStill":          {[]object{{"type": "still", "id": 0, "n": 1}, last}, Options{OnStill: func(int64) { boom() }, OnError: func(*oneshot.Error, time.Duration) {}}, oneshot.CodeAborted, "OnStill panicked: my own mistake"},
		"nobody hears it":  {[]object{last}, Options{}, oneshot.CodeNoMarket, "x"},
		"not the last one": {[]object{{"type": "error", "id": 0, "error": object{"code": "unavailable", "message": "later"}, "retryAfterMs": 1000}, last}, Options{}, oneshot.CodeNoMarket, "x"},
	} {
		s := serve(t, func(p *peer, _ int) {
			p.asked(t)
			for _, m := range x.says {
				p.say(m)
			}
			_, _, _ = p.hear()
		}, nil)
		w := begin(t, context.Background(), s, x.o, nil)
		over := time.After(10 * time.Second)
		select {
		case l, more := <-w.Quotes():
			if err := w.Err(); more || !errors.Is(err, x.code) || !strings.Contains(err.Error(), x.text) || w.Live() {
				t.Errorf("%s: %+v, %v", what, l, err)
			}
		case <-over:
			t.Fatalf("%s: it waits for ever", what)
		}
		if err := w.Update(trade); !errors.Is(err, oneshot.CodeClosed) || !errors.Is(errors.Unwrap(err), x.code) {
			t.Errorf("%s: another trade: %v", what, err)
		}
		if err := w.Err(); x.code == oneshot.CodeAborted && !strings.Contains(err.Error(), "stream_test.go") {
			t.Errorf("%s: where was it? %v", what, err)
		}
	}
	// … and without a stream: a key that is off
	s := serve(t, nil, func(int) (int, any) { return 401, object{"error": object{"code": "unauthorized", "message": "no key"}} })
	w := begin(t, context.Background(), s, Options{}, nil)
	if _, more := <-w.Quotes(); more || !errors.Is(w.Err(), oneshot.CodeUnauthorized) {
		t.Error(w.Err())
	}
}

func TestFramesOfAnotherForm(t *testing.T) {
	for what, bad := range map[string]func(p *peer){
		"a masked one":                func(p *peer) { _, _ = p.Write([]byte{0x81, 0x81, 1, 2, 3, 4, 5}) },
		"a bit nobody knows":          func(p *peer) { p.frame(0xc1, []byte("{}")) },
		"a kind nobody knows":         func(p *peer) { p.frame(0x83, []byte("{}")) },
		"a ping that is too long":     func(p *peer) { p.frame(0x89, make([]byte, 200)) },
		"a message without an end":    func(p *peer) { _, _ = p.Write([]byte{0x81, 127, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}) },
		"one that is cut":             func(p *peer) { _, _ = p.Write([]byte{0x81, 50, 'x'}) },
		"good-bye":                    func(p *peer) { p.frame(0x88, []byte{3, 0xe8}) },
		"a good-bye in more than one": func(p *peer) { p.frame(0x08, []byte{3, 0xe8}) },
	} {
		s := serve(t, func(p *peer, n int) {
			p.asked(t)
			if n == 1 {
				bad(p)
				return
			}
			p.say(object{"type": "quote", "id": 0, "n": 7, "quote": quote("again", "1000")})
			_, _, _ = p.hear()
		}, func(int) (int, any) { return 503, nil })
		w := begin(t, context.Background(), s, Options{}, nil)
		if l := next(t, w); l.N != 1 { // (the library's own count)
			t.Errorf("%s: %+v", what, l)
		}
		if n, _ := s.counts(); n != 2 {
			t.Errorf("%s: %d streams", what, n)
		}
		w.Close()
	}
}

// Whatever a watch is doing when it is over, nothing of it is left behind.
func TestNothingIsLeftBehind(t *testing.T) {
	hang := make(chan struct{})
	stories := map[string]*service{
		"a stream that lives": serve(t, func(p *peer, _ int) { p.asked(t); _, _, _ = p.hear() }, nil),
		"no stream":           serve(t, nil, nil),
		"no answer":           serve(t, nil, func(int) (int, any) { <-hang; return 200, quote("late", "1000") }),
	}
	defer close(hang)
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()
	for what, s := range stories {
		for _, byContext := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			w, err := Watch(ctx, s.shot(), trade, Options{})
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(50 * time.Millisecond)
			start := time.Now()
			if byContext {
				cancel()
				for range w.Quotes() {
				}
			}
			if err := w.Err(); byContext != errors.Is(err, context.Canceled) || byContext != errors.Is(err, oneshot.CodeAborted) {
				t.Errorf("%s, by its context %v: %v", what, byContext, err)
			}
			w.Close()
			cancel()
			if d := time.Since(start); d > time.Second {
				t.Errorf("%s: closed after %v", what, d)
			}
		}
	}
	http.DefaultTransport.(*http.Transport).CloseIdleConnections()
	left := 0
	for i := 0; i < 100; i++ {
		if left = runtime.NumGoroutine() - before; left <= 4 { // (the made-up service holds its two silent answers)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	b := make([]byte, 1<<18)
	if text := string(b[:runtime.Stack(b, true)]); strings.Contains(text, "stream.(*Watcher)") || strings.Contains(text, "stream.(*socket)") {
		t.Errorf("%d more goroutines, some of a watch:\n%s", left, text)
	}
}

// The service's own stream, when it is there: ONESHOT_DOOR holds what the service on this machine said of itself.
func TestTheServicesOwnStream(t *testing.T) {
	var door struct{ URL, Key, Coin string }
	if json.Unmarshal([]byte(os.Getenv("ONESHOT_DOOR")), &door) != nil {
		t.Skip("no service on this machine: ONESHOT_DOOR")
	}
	p := oneshot.QuoteParams{From: oneshot.GRAM, To: door.Coin, Amount: "11000000000"} // (a trade nobody else watches while the tests run)
	w, err := Watch(context.Background(), oneshot.New(door.Key, oneshot.WithBaseURL(door.URL)), p, Options{OnError: func(e *oneshot.Error, _ time.Duration) { t.Error(e) }})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	a := next(t, w)
	if !w.Live() || a.Quote.AmountIn != "11000000000" || a.Venues == nil || len(a.Venues.Venues) != 6 || a.Book == nil {
		t.Errorf("%+v", a)
	}
	p.Amount = "12000000000"
	_ = w.Update(p)
	if b := next(t, w); b.Quote.AmountIn != "12000000000" || b.N != 1 {
		t.Errorf("%+v", b)
	}
}
