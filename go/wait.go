package oneshot

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"
)

// WaitParams say more about waiting. All of them may be left out.
type WaitParams struct {
	Signed Signed // what the wallet gave back
	// Every is how often to ask; 2 seconds when left out.
	Every time.Duration
	// OnStatus hears every change once, and the end.
	OnStatus func(*Track)
}

// patience is how long after a swap's own deadline the service may stay silent before waiting is given up (seconds).
const patience = 900

// Wait asks what has become of a swap until its end. It is for a swap that was signed elsewhere, and for one signed before your program was started anew: the [Build.TrackID] is all it needs.
//
// It lives through lost connections and a service that is started anew, and gives up fifteen minutes after the swap's own deadline (track_lost). To stop earlier, cancel the context: the error is aborted then, and the
// swap goes on without you. Every error has the swap in it, [Error.TrackID]: ask again with that, and do not swap again before you know.
func (c *Client) Wait(ctx context.Context, trackID string, p WaitParams) (*Track, error) {
	if trackID == "" {
		return nil, &Error{Code: CodeInvalidRequest, Message: "which swap? Its trackId is empty", Details: map[string]any{"field": "trackId"}}
	}
	return c.follow(trackID, c.now().Unix()+600, p.OnStatus).wait(ctx, p.Signed, p.Every)
}

// follower is one swap on its way to its end. Whoever asks for it, every change is told once.
type follower struct {
	*Client
	trackID  string
	until    int64 // when asking is given up, unix seconds
	last     string
	onStatus func(*Track)
}

func (c *Client) follow(trackID string, validUntil int64, onStatus func(*Track)) *follower {
	return &follower{Client: c, trackID: trackID, until: validUntil + patience, onStatus: onStatus}
}

// hear takes an answer and tells what is new in it.
func (f *follower) hear(t *Track) {
	f.until = max(f.until, min(t.ValidUntil, f.now().Unix()+86_400)+patience)
	now := fmt.Sprint(t.Status, t.Final, t.TxHash)
	for _, l := range t.Legs {
		now += "|" + string(l.Status)
	}
	if now != f.last && f.onStatus != nil {
		f.onStatus(t)
	}
	f.last = now
}

// lost is the error when it has been asked long enough; cause is the last one.
func (f *follower) lost(cause error) error {
	if f.now().Unix() <= f.until {
		return nil
	}
	return &Error{Code: CodeTrackLost, Message: "the end of this swap could not be learnt: look in the wallet", Details: map[string]any{"trackId": f.trackID}, Err: cause}
}

func (f *follower) wait(ctx context.Context, signed Signed, every time.Duration) (*Track, error) {
	if every <= 0 {
		every = 2 * time.Second
	}
	none := signed == Signed{}
	bare, useless := none, none // without the wallet's answer: this time, from now on
	for {
		word := signed
		if bare {
			word = Signed{}
		}
		t, err := f.Track(ctx, f.trackID, word)
		if err == nil {
			bare = useless
			if f.hear(t); t.Final {
				return t, nil
			}
		} else {
			var e *Error
			if !errors.As(err, &e) {
				return nil, err
			}
			unreadable := false
			switch e.Code {
			case CodeAborted:
				return nil, aborted(e.Err, f.trackID)
			case CodeUnauthorized, CodeForbidden, CodeNotFound, CodeNotImplemented: // waiting does not mend these
				return nil, e.with(f.trackID)
			case CodeInvalidRequest:
				if bare {
					return nil, e.with(f.trackID)
				}
				unreadable = true
			}
			// the wallet's answer may be one the service cannot read, or fails on: the swap's own numbers find it as well
			useless = useless || unreadable
			bare = useless || !bare
			if err := f.lost(err); err != nil {
				return nil, err
			}
			if unreadable {
				continue
			}
		}
		if err := f.pause(ctx, every); err != nil {
			return nil, aborted(err, f.trackID)
		}
	}
}

// How long a wallet may say nothing before the chain is asked beside it, and how often then.
const (
	silentFor   = 10 * time.Second
	silentEvery = 5 * time.Second
)

// word is what a wallet said.
type word struct {
	Signed
	err    error
	panics string // Sign did
}

// signature asks the wallet, and when it says nothing for a while the chain beside it: a wallet that was closed, or lost the line to here, may have sent all the same. Whoever speaks first counts. A track says that the
// swap was found on the chain, or that its time is over: then nobody listens to the wallet any more, and its context is cancelled.
func (f *follower) signature(ctx context.Context, tx Transaction, sign SignFunc) (*word, *Track, error) {
	own, stop := context.WithCancel(ctx)
	defer stop()
	silent, spoken := context.WithCancel(ctx) // over when the wallet has spoken
	defer spoken()
	said := make(chan word, 1)
	go func() {
		defer spoken()
		w := word{err: errors.New("the wallet's Sign ended without a word")}
		defer func() {
			if p := recover(); p != nil { // (it is the caller's: it goes on where Swap was called)
				w.panics = fmt.Sprintf("oneshot: Sign panicked: %v\n\n%s", p, debug.Stack())
			}
			said <- w
		}()
		w.Signed, w.err = sign(own, tx)
	}()
	for rest := silentFor; f.listen(silent, rest) == nil; rest = silentEvery {
		t, err := f.Track(silent, f.trackID, Signed{})
		if err == nil && (t.Final || t.TxHash != "") {
			f.hear(t)
			return nil, t, nil
		}
		// (a service that cannot be asked, or a swap that is not on the chain yet: the wallet still has time)
		if err := f.lost(err); err != nil && silent.Err() == nil {
			return nil, nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, aborted(err, f.trackID)
	}
	w := <-said
	if w.panics != "" {
		panic(w.panics)
	}
	return &w, nil, nil
}
