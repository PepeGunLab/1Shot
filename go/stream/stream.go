// Package stream gives quotes that live: the same trade quoted again whenever the chain moves it, at most once a second.
//
//	w, err := stream.Watch(ctx, shot, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("100")}, stream.Options{})
//	if err != nil {
//		return err // a trade that cannot be one: a typed "0", an address that is none
//	}
//	defer w.Close()
//	for live := range w.Quotes() {
//		fmt.Println(live.Quote.To.Text(live.Quote.AmountOut))
//	}
//	return w.Err() // why it is over: a key that is off, an unknown coin, the context's end
//
// A lost connection is opened again after a second or two, longer each time up to half a minute. Meanwhile, and where there is no stream at all, the same quotes come from plain requests.
package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/internal/wire"
)

// Live is one quote of a watch. Each is complete: it replaces the one before.
type Live struct {
	Quote *oneshot.Quote
	// Venues is what each exchange alone gives, and Book the plain pools behind it. Both are nil when the quote came from a plain request.
	Venues *oneshot.Venues
	Book   *oneshot.Book
	// N is the how manieth quote to this trade it is, from 1 on, over lost connections too.
	N int
}

// Options say more about a watch. All of them may be left out. The functions are called from the watch's own goroutine, so they should be quick. A panic in one of them ends the watch, and [Watcher.Err] has it.
type Options struct {
	// OnStill hears that nothing has changed: the last quote is what the chain gives at this block too (unix seconds, 0 when it is not known). So does a plain request whose answer has no other number in it, while the
	// last quote can still be built from.
	OnStill func(blockTime int64)
	// OnError hears what the service refuses, and what was lost. again is how soon the trade is quoted anew by itself. 0 says that the answer stays so for this trade (a key that is off, an unknown coin, an amount too
	// small): nothing is asked again before [Watcher.Update]. It is 0 with the code bad_response too, for a quote that is not the one asked for, and there the watch goes on.
	//
	// Without this function such a last word ends the watch: the channel is closed and [Watcher.Err] has it, for nobody else would hear it.
	OnError func(err *oneshot.Error, again time.Duration)
	// Every is how often to ask while there is no stream; 10 seconds when left out.
	Every time.Duration
	// Silence is how long the service may say nothing on the stream before it is asked by plain requests again; it speaks every three seconds. 10 seconds when left out.
	Silence time.Duration
}

// Watcher is a watch that goes on until it is closed or its context is over.
type Watcher struct {
	shot *oneshot.Client
	o    Options
	stop context.CancelFunc
	done chan struct{}
	live atomic.Bool

	quotes  chan Live     // room for one: the newest
	changed chan struct{} // there is another trade

	mu    sync.Mutex
	p     oneshot.QuoteParams
	id    int64
	n     int
	given *Live // the last one to this trade
	// last: what was said of this trade stays so (an unknown coin, an amount too small). The service says nothing more about it, so silence is none, and nothing is asked again before there is another trade. Only a
	// new stream asks once more by itself.
	last bool
	// over: closed, or ended by itself; err is why, when that was not Close.
	over bool
	err  error

	wait func(time.Duration) time.Duration
}

// Watch begins to watch a trade. One that cannot be a trade (an amount of nothing, a wallet that is no address) is an error at once, and nothing is watched. The quotes are held against the question as
// [oneshot.Client.Quote] does it; one for another trade goes to OnError.
func Watch(ctx context.Context, shot *oneshot.Client, p oneshot.QuoteParams, o Options) (*Watcher, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	w := prepare(shot, p, o)
	w.start(ctx)
	return w, nil
}

func prepare(shot *oneshot.Client, p oneshot.QuoteParams, o Options) *Watcher {
	if o.Every <= 0 {
		o.Every = 10 * time.Second
	}
	if o.Silence <= 0 {
		o.Silence = 10 * time.Second
	}
	return &Watcher{
		shot: shot, o: o, p: named(p), done: make(chan struct{}), quotes: make(chan Live, 1), changed: make(chan struct{}, 1),
		wait: func(d time.Duration) time.Duration { return d + time.Duration(rand.Int63n(int64(d))) },
	}
}

func (w *Watcher) start(ctx context.Context) {
	ctx, w.stop = context.WithCancel(ctx)
	go w.run(ctx)
}

// Quotes gives the quotes as they come. A slow reader gets the newest one, not a backlog. The channel is closed when the watch is over: ask [Watcher.Err] why.
func (w *Watcher) Quotes() <-chan Live { return w.quotes }

// Err is why the watch is over, once the channel of [Watcher.Quotes] is closed; nil after [Watcher.Close]. It is an *oneshot.Error: aborted when the context has ended or a function of [Options] has panicked, and
// without [Options.OnError] the service's last word on the trade.
func (w *Watcher) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// end is the end of the watch, and why; the first one counts.
func (w *Watcher) end(why error) {
	w.mu.Lock()
	if !w.over {
		w.over, w.err = true, why
		select {
		case <-w.quotes: // (what nobody has read is over with it)
		default:
		}
	}
	w.mu.Unlock()
	w.stop()
}

// call is one of the caller's functions. A mistake in it must not end the whole program from a goroutine nobody stands around.
func (w *Watcher) call(name string, f func()) {
	w.mu.Lock()
	over := w.over
	w.mu.Unlock()
	if over {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			w.end(&oneshot.Error{Code: oneshot.CodeAborted, Message: fmt.Sprintf("%s panicked: %v\n\n%s", name, p, debug.Stack())})
		}
	}()
	f()
}

// Live says whether the quotes come from the stream now, and not from plain requests.
func (w *Watcher) Live() bool { return w.live.Load() }

// Update watches another trade from now on: another amount, coin, slippage. The answers to the one before are dropped, also one that is waiting to be read. It may be called from the functions of [Options] too.
//
// One that cannot be a trade is an error, and nothing is changed: the watch goes on with the last good one. When the watch is over the error is closed.
func (w *Watcher) Update(p oneshot.QuoteParams) error {
	if err := p.Validate(); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.over {
		return &oneshot.Error{Code: oneshot.CodeClosed, Message: "this watch is over: start another one", Err: w.err}
	}
	w.p, w.id, w.n, w.given, w.last = named(p), w.id+1, 0, nil, false
	select {
	case <-w.quotes:
	default:
	}
	select {
	case w.changed <- struct{}{}:
	default:
	}
	return nil
}

// Close ends the watch, and returns when nothing of it is left behind. It may be called more than once, but not from the functions of [Options].
func (w *Watcher) Close() {
	w.end(nil)
	<-w.done
}

func (w *Watcher) trade() (oneshot.QuoteParams, int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.p, w.id
}

// next is the trade to ask for now, and whether the last word on it has been said. Nobody has to be woken for it any more.
func (w *Watcher) next() (p oneshot.QuoteParams, id int64, last bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.changed:
	default:
	}
	return w.p, w.id, w.last
}

// settle: whether what was said of a trade is the last word on it.
func (w *Watcher) settle(id int64, last bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id == w.id {
		w.last = last
	}
}

func (w *Watcher) settled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.last
}

// named puts the network's own coin under the name the API has for it.
func named(p oneshot.QuoteParams) oneshot.QuoteParams {
	p.From, p.To = wire.Asset(p.From), wire.Asset(p.To)
	return p
}

// give puts a quote where it is read, unless there is another trade by now, or the last one says the same and still holds.
func (w *Watcher) give(id int64, l Live) {
	p, now := w.trade()
	if id != now {
		return
	}
	if err := p.Check(l.Quote); err != nil {
		w.tell(id, err, 0)
		return
	}
	if w.put(id, l) {
		return
	}
	block := int64(0)
	if l.Quote.BlockTime != nil {
		block = *l.Quote.BlockTime
	}
	w.still(block)
}

func (w *Watcher) still(block int64) {
	if w.o.OnStill != nil {
		w.call("OnStill", func() { w.o.OnStill(block) })
	}
}

// put says false when the last quote still holds.
func (w *Watcher) put(id int64, l Live) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if id != w.id || w.over {
		return true
	}
	w.last = false
	if g := w.given; g != nil && g.Quote.ExpiresAt-time.Now().Unix() > endsSoon && numbers(l.Quote.RawJSON()) == numbers(g.Quote.RawJSON()) && (l.Venues == nil || g.Venues != nil && numbers(l.Venues.RawJSON()) == numbers(g.Venues.RawJSON())) {
		return false
	}
	w.n++
	l.N, w.given = w.n, &l
	select {
	case <-w.quotes: // (nobody has read the one before)
	default:
	}
	w.quotes <- l
	return true
}

// endsSoon: a quote that ends within so many seconds is about to end.
const endsSoon = 12

// numbers is what an answer says of a trade: all of it but its id, its times, and the dollar.
func numbers(raw json.RawMessage) string {
	var all map[string]json.RawMessage
	if json.Unmarshal(raw, &all) != nil {
		return string(raw)
	}
	for _, name := range []string{"quoteId", "expiresAt", "blockTime", "gramUsd"} {
		delete(all, name)
	}
	b, _ := json.Marshal(all)
	return string(b)
}

func (w *Watcher) tell(id int64, err error, again time.Duration) {
	var e *oneshot.Error
	if _, now := w.trade(); id != now || !errors.As(err, &e) {
		return
	}
	if w.o.OnError != nil {
		w.call("OnError", func() { w.o.OnError(e, again) })
	} else if w.settled() { // (nobody else would hear it)
		w.end(e)
	}
}

func (w *Watcher) run(ctx context.Context) {
	defer close(w.done)
	defer close(w.quotes)
	defer func() {
		if err := ctx.Err(); err != nil { // (the caller's context; whatever else has ended it has said so before)
			w.end(&oneshot.Error{Code: oneshot.CodeAborted, Message: "stopped by the caller: " + err.Error(), Err: err})
		}
	}()
	for rest := time.Second; ctx.Err() == nil; {
		opened, bye := w.listen(ctx)
		if opened {
			rest = time.Second
		}
		pause := w.wait(rest)
		if bye == "restart" {
			pause = w.wait(time.Second)
		}
		rest = min(2*rest, 30*time.Second)
		w.poll(ctx, time.Now().Add(pause)) // the quotes go on by plain requests until the stream is tried again
	}
}

// listen opens the stream and hears it until it ends: whether it opened, and what the service said when it closed it.
func (w *Watcher) listen(ctx context.Context) (opened bool, bye string) {
	opening, cancel := context.WithTimeout(ctx, 10*time.Second)
	s, err := open(opening, w.shot)
	cancel()
	if err != nil {
		return false, ""
	}
	heard, over := make(chan []byte), make(chan struct{})
	var reading sync.WaitGroup
	reading.Add(1)
	go func() {
		defer reading.Done()
		defer close(heard)
		for {
			m, err := s.read()
			if err != nil {
				return
			}
			select {
			case heard <- m:
			case <-over:
				return
			}
		}
	}()
	w.live.Store(true)
	defer func() {
		w.live.Store(false)
		close(over)
		s.close()
		reading.Wait()
	}()
	if w.ask(s) != nil {
		return true, ""
	}
	for lost := false; !lost; {
		// the service speaks every three seconds: when it says nothing for ten, something is wrong, and it is asked by plain requests again. But after its last word on a trade there is nothing more to hear
		quiet := time.NewTimer(w.o.Silence)
		silent := quiet.C
		if w.settled() {
			silent = nil
		}
		select {
		case m, ok := <-heard:
			if lost = !ok; ok {
				if said := w.hear(m); said != "" {
					bye = said
				}
			}
		case <-w.changed:
			lost = w.ask(s) != nil
		case <-silent:
			lost = true
		case <-ctx.Done():
			lost = true
		}
		quiet.Stop()
	}
	return true, bye
}

// ask tells the service which trade to watch.
func (w *Watcher) ask(s *socket) error {
	p, id, _ := w.next()
	w.settle(id, false)
	if p.SlippageBps == 0 {
		p.SlippageBps = 100
	}
	if p.MaxMessages == 0 {
		p.MaxMessages = 4
	}
	b, err := json.Marshal(struct {
		Type        string         `json:"type"`
		ID          int64          `json:"id"`
		From        string         `json:"from"`
		To          string         `json:"to"`
		Amount      oneshot.Amount `json:"amount"`
		SlippageBps int            `json:"slippageBps"`
		MaxMessages int            `json:"maxMessages"`
		Exclude     []oneshot.Dex  `json:"exclude,omitempty"`
		Direct      bool           `json:"direct,omitempty"`
		Wallet      string         `json:"wallet,omitempty"`
	}{"watch", id, p.From, p.To, p.Amount, p.SlippageBps, p.MaxMessages, p.Exclude, p.Direct, p.Wallet})
	if err != nil {
		return err
	}
	return s.write(opText, b)
}

// hear takes one message of the service. What it says when it is about to close the stream is given back.
func (w *Watcher) hear(m []byte) (bye string) {
	var x struct {
		Type      string          `json:"type"`
		ID        int64           `json:"id"`
		Quote     json.RawMessage `json:"quote"`
		Venues    json.RawMessage `json:"venues"`
		Book      json.RawMessage `json:"book"`
		BlockTime json.RawMessage `json:"blockTime"`
		Reason    json.RawMessage `json:"reason"`
		Again     json.RawMessage `json:"retryAfterMs"`
		Error     json.RawMessage `json:"error"`
	}
	if json.Unmarshal(m, &x) != nil {
		return ""
	}
	if x.Type == "bye" {
		return wire.Some[string](x.Reason)
	}
	if _, now := w.trade(); x.ID != now {
		return ""
	}
	switch x.Type {
	case "quote":
		l := Live{Quote: new(oneshot.Quote), Book: wire.Some[*oneshot.Book](x.Book)}
		err := json.Unmarshal(x.Quote, l.Quote)
		wire.Keep(l.Quote, x.Quote)
		if err == nil && len(x.Venues) > 0 {
			if err = json.Unmarshal(x.Venues, &l.Venues); l.Venues != nil {
				wire.Keep(l.Venues, x.Venues)
			}
		}
		if err != nil {
			w.tell(x.ID, &oneshot.Error{Code: oneshot.CodeBadResponse, Message: "an answer that is not the API's: " + err.Error(), Err: err}, 0)
			return ""
		}
		w.give(x.ID, l)
	case "still":
		w.still(wire.Some[int64](x.BlockTime))
	case "error":
		said := wire.Some[struct{ Code, Message, RequestID, Details json.RawMessage }](x.Error)
		e := &oneshot.Error{Code: wire.Some[oneshot.Code](said.Code), Message: wire.Some[string](said.Message), RequestID: wire.Some[string](said.RequestID), Details: wire.Some[map[string]any](said.Details)}
		if e.Code == "" {
			e.Code = oneshot.CodeInternal
		}
		e.Reason, _ = e.Details["reason"].(string)
		var again time.Duration
		if ms := wire.Some[*float64](x.Again); ms != nil {
			again = max(time.Millisecond, time.Duration(min(*ms, 86_400_000))*time.Millisecond)
		}
		w.settle(x.ID, string(x.Again) == "null")
		w.tell(x.ID, e, again)
	}
	return ""
}

// poll asks by plain requests until it is time to try the stream again.
func (w *Watcher) poll(ctx context.Context, until time.Time) {
	for {
		p, id, last := w.next()
		rest := w.o.Every
		if !last {
			q, err := w.shot.Quote(ctx, p)
			var e *oneshot.Error
			switch {
			case ctx.Err() != nil:
				return
			case err == nil:
				w.give(id, Live{Quote: q})
			case errors.As(err, &e) && e.Retryable():
				rest = max(rest, e.RetryAfter)
				w.tell(id, err, rest)
			default: // (it stays so for this trade; only an answer that is not the API's, or to another question, may be a better one next time)
				w.settle(id, e == nil || e.Status >= 400 || e.Code != oneshot.CodeBadResponse)
				w.tell(id, err, 0)
			}
		}
		if w.settled() {
			rest = time.Until(until)
		}
		t := time.NewTimer(min(rest, time.Until(until)))
		select {
		case <-w.changed:
		case <-t.C:
		case <-ctx.Done():
		}
		t.Stop()
		if ctx.Err() != nil || !time.Now().Before(until) {
			return
		}
	}
}
