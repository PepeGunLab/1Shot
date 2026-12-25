package oneshot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWaiting(t *testing.T) {
	s := serve(t, func(c call, n int) reply {
		if n == 1 {
			return refuse(500, CodeInternal, nil, nil)
		}
		if _, has := c.body["externalBoc"]; has {
			return refuse(400, CodeInvalidRequest, object{"field": "externalBoc"}, nil)
		}
		if n < 5 {
			return ok(trackOf(StatusPending, nil))
		}
		return ok(trackOf(StatusSuccess, nil))
	})
	r, err := s.client().Wait(ctx, "t9", WaitParams{Signed: Signed{BOC: "te6"}})
	var with []string
	for _, c := range s.asked() {
		word := "bare"
		if _, has := c.body["externalBoc"]; has {
			word = "boc"
		}
		with = append(with, word)
	}
	if err != nil || r.Status != StatusSuccess || strings.Join(with, " ") != "boc bare boc bare bare" {
		t.Errorf("a service that fails on the wallet's answer is asked without it, one that cannot read it never with it again: %v, %v", err, with)
	}
	for _, code := range []Code{CodeInvalidRequest, CodeUnauthorized, CodeForbidden, CodeNotFound, CodeNotImplemented} {
		s := script{tracks: []reply{refuse(400, code, nil, nil)}}.serve(t)
		if _, err := s.client().Wait(ctx, "x", WaitParams{}); codeOf(err) != code || len(s.asked()) != 1 {
			t.Errorf("waiting does not mend %s: %v, asked %d times", code, err, len(s.asked()))
		}
	}
}

func TestWaitingIsStopped(t *testing.T) {
	s := script{tracks: []reply{ok(trackOf(StatusPending, nil))}}.serve(t)
	stopped, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	begin := time.Now()
	_, err := New("", WithBaseURL(s.URL)).Wait(stopped, "t7", WaitParams{Every: time.Hour})
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeAborted || e.TrackID() != "t7" || !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(begin))
	}
}

// A service that never comes back: given up a quarter of an hour after the swap's own time, with the id to ask again.
func TestTheEndThatCannotBeLearnt(t *testing.T) {
	s := script{tracks: []reply{refuse(500, CodeInternal, nil, nil)}}.serve(t)
	shot, now := s.client(), time.Unix(1_800_000_000, 0)
	shot.now = func() time.Time { return now }
	shot.pause = func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
	begin := now
	_, err := shot.Wait(ctx, "t8", WaitParams{Every: time.Minute})
	var e *Error
	if took := now.Sub(begin); !errors.As(err, &e) || e.Code != CodeTrackLost || e.TrackID() != "t8" || !errors.Is(e.Err, CodeInternal) || took < 25*time.Minute || took > 27*time.Minute {
		t.Errorf("%v after %v", err, now.Sub(begin))
	}
	// what the service says of the swap's time counts from then on, but not without end
	n := 0
	s = serve(t, func(call, int) reply {
		if n++; n == 1 {
			return ok(trackOf(StatusPending, object{"validUntil": int64(1) << 62}))
		}
		return refuse(500, CodeInternal, nil, nil)
	})
	shot = s.client()
	shot.now = func() time.Time { return now }
	shot.pause = func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
	begin = now
	if _, err = shot.Wait(ctx, "t8", WaitParams{Every: time.Hour}); codeOf(err) != CodeTrackLost || now.Sub(begin) > 26*time.Hour {
		t.Errorf("%v after %v", err, now.Sub(begin))
	}
}
