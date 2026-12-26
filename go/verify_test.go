package oneshot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/pepegunlab/1shot/go/internal/recorded"
)

func record(t testing.TB) *recorded.Builds {
	t.Helper()
	b, err := recorded.Load("..")
	if err != nil {
		t.Skip("the recorded builds are not here: they live beside the libraries, not in this module")
	}
	return b
}

func cases(t testing.TB) []recorded.Case { t.Helper(); return record(t).Cases }

// quoteFor is the quote a person saw before a recorded build.
func quoteFor(c *recorded.Case) *Quote {
	nine, cut := 9, int(c.Ask.CutBps)
	fees := []Amount{"0", "0"}
	for i, f := range c.Ask.Fees {
		fees[i] = Amount(f.Nano)
	}
	coin, gram := AssetInfo{Asset: c.Ask.Master, Symbol: "X", Decimals: &nine, Check: &TokenCheck{Verdict: "ok", BuyTaxBps: &cut}}, AssetInfo{Asset: GRAM, Symbol: "GRAM", Decimals: &nine}
	q := &Quote{QuoteID: "q", Side: Side(c.Ask.Side), Wallet: c.Ask.Wallet, From: gram, To: coin, AmountIn: Amount(c.Ask.AmountIn), AmountOut: Amount(c.Quote.AmountOut), MinAmountOut: Amount(c.Quote.MinAmountOut), SlippageBps: int(c.Ask.SlippageBps), Fees: Fees{PlatformFeeNano: fees[0], PartnerFeeNano: fees[1]}}
	if q.Side == SideSell {
		q.From, q.To = coin, gram
	}
	return q
}

func transactionOf(t testing.TB, raw json.RawMessage) *Build {
	t.Helper()
	b := new(Build)
	if err := json.Unmarshal(raw, &b.Transaction); err != nil {
		t.Fatal(err)
	}
	return b
}

func paramsFor(t testing.TB, c *recorded.Case) VerifyParams {
	p := VerifyParams{Quote: quoteFor(c), Build: transactionOf(t, c.Request), MaxMessages: c.Ask.MaxMessages, Now: time.Unix(c.Ask.Now, 0), Reads: answers{c}}
	if len(c.Ask.Fees) > 1 {
		p.PartnerFeeTo = c.Ask.Fees[1].To
	}
	return p
}

func TestVerifyWithTheQuotesOwnNumbers(t *testing.T) {
	honest, altered := 0, 0
	for _, c := range cases(t) {
		p := paramsFor(t, &c)
		v, err := Verify(ctx, p)
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if honest++; len(v.Legs) != len(c.Expect.Legs) || v.GasNano != Amount(c.Expect.GasNano) || v.Legs[0].QueryID != c.Expect.Legs[0].QueryID || v.Transaction.From != c.Ask.Wallet || len(v.Transaction.Messages) != len(p.Build.Transaction.Messages) {
			t.Errorf("%s: %+v", c.Name, v)
		}
		for _, a := range c.Altered {
			p.Build, p.Quote.PriceImpactBps = transactionOf(t, a.Request), int(a.ImpactBps)
			v, err := Verify(ctx, p)
			if a.Name == "the fee to another address" && p.PartnerFeeTo == "" || a.Name == "our fee to the partner" {
				// the service's fee is known by its size, not by its address: whoever gets it, it is what the quote named (a partner's is known by both)
				if err != nil {
					t.Errorf("%s: %s: %v", c.Name, a.Name, err)
				}
			} else if codeOf(err) != CodeUnverified || v != nil {
				t.Errorf("%s: %s: %v", c.Name, a.Name, err)
			} else {
				altered++
			}
		}
	}
	if honest < 101 || altered < 3552 {
		t.Errorf("%d real builds pass and %d altered ones are refused: there should be 101 and 3552", honest, altered)
	}
}

// The numbers of a quote alone: messages that do just what these say are refused all the same when they do not hold together, or when a fee is more than its part of what the person is shown.
func TestTheNumbersOfAQuoteAlone(t *testing.T) {
	b := record(t)
	by := map[string]*recorded.Case{}
	for i := range b.Cases {
		by[b.Cases[i].Name] = &b.Cases[i]
	}
	sound, refused, fees := 0, 0, 0
	for _, x := range b.Quotes {
		c, why := by[x.Case], ""
		p := paramsFor(t, c)
		p.Build = transactionOf(t, x.Request)
		all := map[string]json.RawMessage{}
		text, _ := json.Marshal(p.Quote)
		_ = json.Unmarshal(text, &all)
		for k, v := range x.Quote {
			all[k] = v
		}
		text, _ = json.Marshal(all)
		if p.Quote = new(Quote); json.Unmarshal(text, p.Quote) != nil { // (numbers that are none do not even become a Quote)
			why = "the quote does not hold together"
		} else if v, err := Verify(ctx, p); err != nil {
			var e *Error
			if !errors.As(err, &e) || e.Code != CodeUnverified || v != nil {
				t.Errorf("%s: %s: %v", x.Case, x.Name, err)
				continue
			}
			why, _ = e.Details["why"].(string)
		}
		if (why == "") != (x.Why == "") || !strings.HasPrefix(why, x.Why) {
			t.Errorf("%s: %s: %q, not %q", x.Case, x.Name, why, x.Why)
		}
		if why == "" {
			sound++
		} else if refused++; strings.Contains(why, "fee") {
			fees++
		}
	}
	if refused < 800 || fees < 288 || sound < 659 {
		t.Errorf("%d refused, %d of them for the fee, %d pass: there should be more", refused, fees, sound)
	}
}

// How far the parts of a split may stand apart is the impact of the quote the person saw, and not a basis point more.
func TestHowFarThePartsMayStandApart(t *testing.T) {
	n := 0
	for _, c := range cases(t) {
		for _, a := range c.Also {
			n++
			p, told := paramsFor(t, &c), int(a.ImpactBps)
			p.Build = transactionOf(t, a.Request)
			for impact, fine := range map[int]bool{told: true, 10_000: true, told - 1: false, 0: false, 10_001: false, -1: false} {
				p.Quote.PriceImpactBps = impact
				if v, err := Verify(ctx, p); fine != (err == nil) || !fine && (codeOf(err) != CodeUnverified || v != nil) {
					t.Errorf("%s, told of %d: %v", c.Name, impact, err)
				}
			}
		}
	}
	if n < 12 {
		t.Errorf("%d splits, there should be 12", n)
	}
}

func TestWhatWasNotAgreed(t *testing.T) {
	x := one()
	x.recorded(t)
	twice := new(big.Int).Lsh(recorded.Number(x.minOut), 1)
	in := recorded.Number(x.amountIn)
	for what, change := range map[string]func(*VerifyParams){
		"twice the least amount":          func(p *VerifyParams) { p.Quote.MinAmountOut = AmountOf(twice) },
		"a fee of a tenth":                func(p *VerifyParams) { p.Quote.Fees.PlatformFeeNano = AmountOf(new(big.Int).Quo(in, big.NewInt(10))) },
		"a fee below nothing":             func(p *VerifyParams) { p.Quote.Fees.PlatformFeeNano = "-1" },
		"another wallet":                  func(p *VerifyParams) { p.Wallet = testWallet },
		"a wallet that is none":           func(p *VerifyParams) { p.Wallet = "me" },
		"after its time":                  func(p *VerifyParams) { p.Now = time.Unix(p.Build.Transaction.ValidUntil+1, 0) },
		"a unit less agreed":              func(p *VerifyParams) { p.Quote.AmountIn = AmountOf(new(big.Int).Sub(in, big.NewInt(1))) },
		"a side that is none":             func(p *VerifyParams) { p.Quote.Side = "both" },
		"a coin that is none":             func(p *VerifyParams) { p.Quote.To.Asset = "PEPE" },
		"no least amount":                 func(p *VerifyParams) { p.Quote.MinAmountOut = "" },
		"more messages than it signs":     func(p *VerifyParams) { p.MaxMessages = len(p.Build.Transaction.Messages) - 1 },
		"no messages":                     func(p *VerifyParams) { p.Build = &Build{} },
		"a partner's fee nobody named":    func(p *VerifyParams) { p.Quote.Fees.PartnerFeeNano = "1000" },
		"a partner's fee of two per cent": func(p *VerifyParams) { p.Quote.Fees.PartnerFeeNano = AmountOf(new(big.Int).Quo(in, big.NewInt(50))) },
	} {
		p := paramsFor(t, x.Case)
		change(&p)
		v, err := Verify(ctx, p)
		if codeOf(err) != CodeUnverified || errors.Is(err, ErrUnread) || v != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, p := range []VerifyParams{{}, {Quote: quoteFor(x.Case)}, {Build: &Build{}}} {
		if _, err := Verify(ctx, p); codeOf(err) != CodeInvalidRequest {
			t.Error(err)
		}
	}
}

// Verify alone has no limit but the check's own when nobody says how many messages the wallet signs; Swap takes four then, as the service does.
func TestHowManyMessagesWhenNobodySays(t *testing.T) {
	n := 0
	for _, c := range cases(t) {
		p := paramsFor(t, &c)
		if len(p.Build.Transaction.Messages) <= 4 {
			continue
		}
		n++
		p.MaxMessages = 0
		if _, err := Verify(ctx, p); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		q, _ := json.Marshal(p.Quote)
		b := buildOf(object{"transaction": c.Request, "wallet": object{"address": c.Ask.Wallet}, "side": c.Ask.Side, "amountIn": c.Ask.AmountIn, "minAmountOut": p.Quote.MinAmountOut})
		for most, code := range map[int]Code{0: CodeUnverified, 255: ""} {
			shot := script{quotes: []reply{ok(string(q))}, builds: []reply{ok(b)}}.serve(t).client()
			shot.now = func() time.Time { return p.Now }
			s := swapOf(nil)
			s.To, s.Amount, s.Address, s.SlippageBps, s.MaxMessages, s.SkipVerify, s.Reads = c.Ask.Master, Amount(c.Ask.AmountIn), c.Ask.Wallet, int(c.Ask.SlippageBps), most, false, p.Reads
			if _, err := shot.Swap(ctx, s); codeOf(err) != code {
				t.Errorf("%s with %d: %v", c.Name, most, err)
			}
		}
	}
	if n == 0 {
		t.Error("no recorded build has more than four messages")
	}
}

func TestAPartnersFeeOnlyToTheAddressNamed(t *testing.T) {
	for _, c := range cases(t) {
		if len(c.Ask.Fees) != 2 {
			continue
		}
		for to, fine := range map[string]bool{"": false, c.Ask.Fees[1].To: true, "0:" + strings.Repeat("e5", 32): false} {
			p := paramsFor(t, &c)
			p.PartnerFeeTo = to
			if _, err := Verify(ctx, p); (err == nil) != fine {
				t.Errorf("%s, to %q: %v", c.Name, to, err)
			}
		}
	}
}

// half answers some questions and fails on others.
type half struct {
	answers
	fails func(what string) error
}

func (h half) Account(ctx context.Context, a string) (*Account, error) {
	if err := h.fails("account"); err != nil {
		return nil, err
	}
	return h.answers.Account(ctx, a)
}
func (h half) WalletOf(ctx context.Context, m, o string) (string, error) {
	if err := h.fails("wallet"); err != nil {
		return "", err
	}
	return h.answers.WalletOf(ctx, m, o)
}

func TestAReadThatFailsIsARefusal(t *testing.T) {
	broken := errors.New("a disk that is full")
	for _, c := range cases(t) {
		for _, x := range []struct {
			err    error
			unread bool
		}{{fmt.Errorf("%w: silence", ErrUnread), true}, {broken, false}} {
			for _, what := range []string{"account", "wallet"} {
				asked := false
				p := paramsFor(t, &c)
				p.Reads = half{answers{&c}, func(w string) error {
					if w == what {
						asked = true
						return x.err
					}
					return nil
				}}
				_, err := Verify(ctx, p)
				if asked && (codeOf(err) != CodeUnverified || errors.Is(err, ErrUnread) != x.unread || !errors.Is(err, x.err)) || !asked && err != nil {
					t.Errorf("%s: %v", c.Name, err)
				}
			}
		}
	}
	x := one()
	x.recorded(t)
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	p := paramsFor(t, x.Case)
	p.Reads = half{answers{x.Case}, func(string) error { return stopped.Err() }}
	if _, err := Verify(stopped, p); codeOf(err) != CodeAborted {
		t.Errorf("stopped: %v", err)
	}
	// Reads of somebody's own that break down are a refusal too, not the end of his program
	p.Reads = half{answers{x.Case}, func(string) error { panic("nil map") }}
	if _, err := Verify(ctx, p); codeOf(err) != CodeUnverified {
		t.Errorf("a panic in the caller's Reads: %v", err)
	}
}
