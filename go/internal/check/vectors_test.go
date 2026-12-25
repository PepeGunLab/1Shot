package check

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/recorded"
)

func load(t testing.TB) *recorded.Builds {
	t.Helper()
	b, err := recorded.Load("..", "..", "..")
	if err != nil {
		t.Skip("the recorded builds are not here: they live beside the libraries, not in this module")
	}
	return b
}

func askOf(c *recorded.Case) Ask {
	a := Ask{Sell: c.Ask.Side == "sell", Wallet: c.Ask.Wallet, Master: c.Ask.Master, AmountIn: recorded.Number(c.Ask.AmountIn), MinOut: recorded.Number(c.Ask.MinOut), CutBps: c.Ask.CutBps, SlippageBps: c.Ask.SlippageBps, MaxMessages: c.Ask.MaxMessages, Now: c.Ask.Now}
	for _, f := range c.Ask.Fees {
		a.Fees = append(a.Fees, Fee{f.To, recorded.Number(f.Nano)})
	}
	return a
}

// requestOf reads a request the way the library does: a field nobody knows is seen.
func requestOf(t testing.TB, raw json.RawMessage) Request {
	t.Helper()
	var q struct {
		ValidUntil int64                        `json:"validUntil"`
		From       string                       `json:"from"`
		Network    string                       `json:"network"`
		Messages   []map[string]json.RawMessage `json:"messages"`
	}
	var all map[string]json.RawMessage
	if json.Unmarshal(raw, &q) != nil || json.Unmarshal(raw, &all) != nil {
		t.Fatalf("a request that is none: %.200s", raw)
	}
	r := Request{ValidUntil: q.ValidUntil, From: q.From, Network: q.Network}
	for k := range all {
		r.Unknown = r.Unknown || !slices.Contains([]string{"validUntil", "from", "network", "messages"}, k)
	}
	for _, m := range q.Messages {
		var x Message
		for k, v := range m {
			to := map[string]*string{"address": &x.Address, "amount": &x.Amount, "payload": &x.Payload}[k]
			if to == nil {
				x.Unknown = true
			} else if err := json.Unmarshal(v, to); err != nil {
				t.Fatal(err)
			}
		}
		r.Messages = append(r.Messages, x)
	}
	return r
}

// answers are a case's own, and it is remembered what was asked beyond them.
type answers struct {
	*recorded.Case
	t       testing.TB
	outside []error
}

func (r *answers) told(err error) error {
	if errors.Is(err, recorded.ErrOutside) {
		r.outside = append(r.outside, err)
	}
	return err
}

func (r *answers) cell(b []byte) *cell.Cell {
	c, err := cell.ParseAny(b)
	if err != nil {
		r.t.Fatal(err)
	}
	if strict, err := cell.Parse(base64.StdEncoding.EncodeToString(b)); err != nil || strict.Hash() != c.Hash() {
		r.t.Fatalf("the two readers differ: %v", err)
	}
	if !bytes.Equal(c.BoC(), b) {
		r.t.Fatal("written again it is another bag")
	}
	return c
}

func (r *answers) Account(_ context.Context, a string) (*Account, error) {
	x, err := r.Case.Account(a)
	if err != nil || x == nil {
		return nil, r.told(err)
	}
	return &Account{r.cell(x.Code), r.cell(x.Data), x.Balance}, nil
}

func (r *answers) WalletOf(_ context.Context, m, o string) (string, error) {
	w, err := r.Case.WalletOf(m, o)
	return w, r.told(err)
}

func (r *answers) Held(_ context.Context, w string) (*big.Int, error) {
	n, err := r.Case.Held(w)
	return n, r.told(err)
}

// Every real build passes with the same legs, gas and contracts as in the other languages; every altered one is refused, and for the same reason.
func TestRecordedBuilds(t *testing.T) {
	ctx, honest, altered, apart := context.Background(), 0, 0, 0
	for _, c := range load(t).Cases {
		reads, ask, q := &answers{Case: &c, t: t}, askOf(&c), requestOf(t, c.Request)
		r, err := Check(ctx, q, ask, reads)
		if err != nil {
			t.Errorf("%s: refused: %v", c.Name, err)
			continue
		}
		honest++
		var got, want []string
		for _, l := range r.Legs {
			got = append(got, fmt.Sprintln(l.Exchange, l.Venue, l.Pool, l.Hub, l.AmountIn, l.Min, l.Gas, l.QueryID, l.DeadlineAt))
		}
		for _, l := range c.Expect.Legs {
			want = append(want, fmt.Sprintln(l.Exchange, l.Venue, l.Pool, l.Hub, l.AmountIn, l.Min, l.GasNano, l.QueryID, l.Deadline))
		}
		slices.Sort(r.Accounts)
		if !slices.Equal(got, want) || r.Gas.String() != c.Expect.GasNano || !slices.Equal(r.Accounts, c.Expect.Accounts) {
			t.Errorf("%s: other legs, gas or contracts:\n got %v %v %v\nwant %v %v %v", c.Name, got, r.Gas, r.Accounts, want, c.Expect.GasNano, c.Expect.Accounts)
		}
		if !reflect.DeepEqual(r.Messages, q.Messages) {
			t.Errorf("%s: the messages to sign are not the checked ones", c.Name)
		}
		for _, a := range c.Also { // (a split whose parts stand as far apart as the trade moves the price, and no further)
			ask.ImpactBps = a.ImpactBps
			if r, err := Check(ctx, requestOf(t, a.Request), ask, reads); err != nil || len(r.Legs) != len(c.Expect.Legs) {
				t.Errorf("%s: %s: %v", c.Name, a.Name, err)
			}
			apart++
		}
		for _, a := range c.Altered {
			ask.ImpactBps = a.ImpactBps
			r, err := Check(ctx, requestOf(t, a.Request), ask, reads)
			switch {
			case err == nil || r != nil:
				t.Errorf("%s: %s PASSES", c.Name, a.Name)
			case errors.Is(err, cell.ErrMistake):
				t.Errorf("%s: %s: %v", c.Name, a.Name, err)
			case err.Error() != a.Why && !(errors.Is(err, recorded.ErrOutside) && strings.HasPrefix(a.Why, "could not be checked: ")):
				t.Errorf("%s: %s: refused for another reason: %q, not %q", c.Name, a.Name, err, a.Why)
			default:
				altered++
			}
		}
		if len(reads.outside) > 0 {
			t.Errorf("%s: asked what the record does not hold: %v", c.Name, reads.outside)
		}
	}
	if honest < 101 || altered < 3653 || apart < 12 {
		t.Errorf("%d real builds, %d altered ones, %d splits that stand apart: there should be 101, 3653 and 12", honest, altered, apart)
	}
	t.Logf("%d real builds pass, %d altered ones are refused, %d splits stand as far apart as they may", honest, altered, apart)
}

// renamed answers some questions about wallets otherwise.
type renamed struct {
	Reads
	wallets map[string]string
}

func (r renamed) WalletOf(ctx context.Context, m, o string) (string, error) {
	if w, is := r.wallets[m+"|"+o]; is {
		return w, nil
	}
	return r.Reads.WalletOf(ctx, m, o)
}

// The same of the word that opens a wallet with coins from Blum's launchpad.
func TestRecordedUnlocks(t *testing.T) {
	ctx, honest, altered := context.Background(), 0, 0
	for _, c := range load(t).Unlocks {
		reads, ask, q := &answers{Case: &c, t: t}, Ask{Wallet: c.Ask.Wallet, Master: c.Ask.Master, Now: c.Ask.Now}, requestOf(t, c.Request)
		r, err := Unlock(ctx, q, ask, reads)
		if err != nil || r.At != c.Expect.At || r.Gas.String() != c.Expect.GasNano || fmt.Sprint(r.QueryID) != c.Expect.QueryID || r.Message != q.Messages[0] {
			t.Errorf("%s: %+v %v", c.Name, r, err)
			continue
		}
		honest++
		for _, a := range c.Altered {
			ask := ask
			if a.Ask.Wallet != "" {
				ask.Wallet = a.Ask.Wallet
			}
			if a.Ask.Master != "" {
				ask.Master = a.Ask.Master
			}
			if r, err := Unlock(ctx, requestOf(t, a.Request), ask, renamed{reads, a.Wallets}); err == nil || r != nil {
				t.Errorf("%s: %s PASSES", c.Name, a.Name)
			} else if err.Error() != a.Why {
				t.Errorf("%s: %s: refused for another reason: %q, not %q", c.Name, a.Name, err, a.Why)
			} else {
				altered++
			}
		}
		if len(reads.outside) > 0 {
			t.Errorf("%s: asked what the record does not hold: %v", c.Name, reads.outside)
		}
	}
	if honest < 2 || altered < 50 {
		t.Errorf("%d real unlocks and %d altered ones: there should be 2 and 50", honest, altered)
	}
	t.Logf("%d real unlocks pass, %d altered ones are refused", honest, altered)
}
