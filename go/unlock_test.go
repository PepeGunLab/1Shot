package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/pepegunlab/1shot/go/internal/recorded"
)

// unlockOf is a service that has a locked wallet, and says how the unlock ended.
func unlockOf(t *testing.T, answer any, end Status) *service {
	return serve(t, func(c call, _ int) reply {
		if c.kind() == "unlock" {
			return ok(answer)
		}
		return ok(trackOf(end, object{"received": []any{}}))
	})
}

func TestBlumsCoinsAreUnlockedFirst(t *testing.T) {
	for _, c := range record(t).Unlocks {
		locked := object{"locked": true, "transaction": c.Request, "trackId": "u1"}
		try := func(s *service, change func(*UnlockParams)) (*Track, []Transaction, error) {
			var signed []Transaction
			p := UnlockParams{Token: c.Ask.Master, Address: c.Ask.Wallet, Reads: answers{&c}, Sign: func(_ context.Context, tx Transaction) (Signed, error) {
				signed = append(signed, tx)
				return Signed{BOC: "te6"}, nil
			}}
			if change != nil {
				change(&p)
			}
			shot := s.client()
			shot.now = func() time.Time { return time.Unix(c.Ask.Now, 0) }
			r, err := shot.Unlock(ctx, p)
			return r, signed, err
		}
		s := unlockOf(t, locked, StatusSuccess)
		var seen []Status
		r, signed, err := try(s, func(p *UnlockParams) { p.OnStatus = func(t *Track) { seen = append(seen, t.Status) } })
		if err != nil || r == nil || r.Status != StatusSuccess || r.TxHash != "aa" || len(signed) != 1 || s.paths() != "unlock,track" || !reflect.DeepEqual(seen, []Status{StatusSuccess}) {
			t.Fatalf("%s: %+v %v, %d signed, %s", c.Name, r, err, len(signed), s.paths())
		}
		if a := s.asked(); !reflect.DeepEqual(a[0].body, map[string]any{"wallet": c.Ask.Wallet, "token": c.Ask.Master}) || a[1].body["trackId"] != "u1" || a[1].body["externalBoc"] != "te6" {
			t.Error(a[0].body, a[1].body)
		}
		var want Transaction
		if err := json.Unmarshal(c.Request, &want); err != nil || !reflect.DeepEqual(signed[0], want) {
			t.Errorf("%s: signed is another transaction", c.Name)
		}
		// nothing locked: nothing signed, and the coins can be sold
		s = unlockOf(t, object{"locked": false, "transaction": nil, "trackId": nil}, StatusSuccess)
		if r, signed, err = try(s, nil); err != nil || r != nil || signed != nil || s.paths() != "unlock" {
			t.Errorf("%s: %+v %v", c.Name, r, err)
		}
		// an end that is not success is a result, and the coins are still locked
		if r, _, err = try(unlockOf(t, locked, StatusFailed), nil); err != nil || r == nil || r.Status != StatusFailed {
			t.Errorf("%s: %+v %v", c.Name, r, err)
		}
		// what is not that one word is not signed
		for _, a := range c.Altered {
			if a.Ask != (struct {
				Wallet string `json:"wallet"`
				Master string `json:"master"`
			}{}) || a.Wallets != nil {
				continue
			}
			want := CodeUnverified
			if a.Name == "no message" {
				want = CodeBadResponse // (it is not even the form of a transaction)
			}
			if _, signed, err = try(unlockOf(t, object{"locked": true, "transaction": a.Request, "trackId": "u1"}, StatusSuccess), nil); codeOf(err) != want || signed != nil {
				t.Errorf("%s: %s: %v, %d signed", c.Name, a.Name, err, len(signed))
			}
		}
		if _, signed, err = try(unlockOf(t, locked, StatusSuccess), func(p *UnlockParams) { p.Reads = deaf{} }); !errors.Is(err, ErrUnread) || signed != nil {
			t.Errorf("%s: nobody to ask: %v", c.Name, err)
		}
		for what, change := range map[string]func(*UnlockParams){"nobody signs": func(p *UnlockParams) { p.Sign = nil }, "no address": func(p *UnlockParams) { p.Address = "" }} {
			if _, _, err = try(unlockOf(t, locked, StatusSuccess), change); codeOf(err) != CodeInvalidRequest {
				t.Errorf("%s: %v", what, err)
			}
		}
		if _, _, err = try(unlockOf(t, object{"locked": true, "transaction": nil, "trackId": nil}, StatusSuccess), nil); codeOf(err) != CodeBadResponse {
			t.Errorf("locked, and nothing to open it with: %v", err)
		}
		w := &own{address: c.Ask.Wallet}
		if r, _, err = try(unlockOf(t, locked, StatusSuccess), func(p *UnlockParams) { p.Wallet, p.Address, p.Sign, p.SkipVerify = w, "", nil, true }); err != nil || r == nil || r.Status != StatusSuccess || w.signed != 1 {
			t.Errorf("a wallet goes in by itself: %+v %v", r, err)
		}
	}
	if _, err := VerifyUnlock(ctx, VerifyUnlockParams{Wallet: "me", Token: testCoin, Reads: answers{new(recorded.Case)}}); codeOf(err) != CodeUnverified {
		t.Errorf("a wallet that is none: %v", err)
	}
}

func TestAboutOnesOwnKey(t *testing.T) {
	a := object{"limit": 5, "windowSeconds": 2.5}
	limits := object{"atOnce": 1}
	for _, k := range []string{"quote", "venues", "build", "track", "balances", "catalog", "newCoin"} {
		limits[k] = a
	}
	s := serve(t, func(call, int) reply {
		return ok(object{"kind": "free", "limits": limits, "fee": object{"platformBps": 10, "platformMinNano": "10000000", "partnerBps": 0, "partnerFeeTo": nil}, "used": object{"today": 3}})
	})
	m, err := s.client().Me(ctx)
	if err != nil || m.Kind != "free" || m.Limits.Quote.Limit != 5 || m.Limits.NewCoin.WindowSeconds != 2.5 || m.Limits.AtOnce != 1 || m.Fee.PlatformMinNano != "10000000" || m.Fee.PartnerFeeTo != "" || m.Used.Today != 3 || s.asked()[0].path != "/v1/me" {
		t.Errorf("%+v %v", m, err)
	}
}
