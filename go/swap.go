package oneshot

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/pepegunlab/1shot/go/internal/wire"
)

// Wallet signs what [Client.Swap] has proven. The package tonwallet has one for a key of your own; any type with these three methods will do.
type Wallet interface {
	// Address is the wallet's, in any form.
	Address() string
	// MaxMessages is how many messages it signs at once: 4 for v4, 255 for W5.
	MaxMessages() int
	// Sign hands a transaction to the wallet: see [SignFunc].
	Sign(ctx context.Context, tx Transaction) (Signed, error)
}

// SignFunc hands a transaction to a wallet, and gives back what the wallet gave if it gave something: a BoC, a hash. The zero Signed is fine.
//
// It is called once, in a goroutine of its own, and may take as long as a person does. A wallet that says nothing may have sent all the same (it was closed, the line was lost), so after ten seconds the chain is asked
// beside it. When the swap is found there, or its time is over, ctx ends: return then, nobody listens any more.
//
// For a wallet behind TonConnect write tx as JSON and give it to sendTransaction. When the wallet says no, return [CodeRejected] or an error that wraps it: nothing was sent, and Swap is over. The words wallets
// use for a no are understood too ("Reject request", "User declined the transaction", "Cancelled by the user").
//
// Any other error is not a no. A phone may have signed and lost the way back, so Swap asks the chain, and does not give your error back as its own: it stands beside the end, [SwapResult.SignError]. The one exception
// is an *[Error]: it says that nothing was signed, and ends the swap at once, unless its code is send_failed.
type SignFunc func(ctx context.Context, tx Transaction) (Signed, error)

// SwapParams is a whole swap. From, To, Amount and who signs have to be there: a Wallet, or an Address with Sign. The rest may be left out.
type SwapParams struct {
	From   string // what is paid: GRAM or a coin's address, in any form
	To     string // what is received; exactly one of the two is GRAM
	Amount Amount // exactly this much is paid: MustParseGram("10")

	// Wallet signs by itself: see the package tonwallet.
	Wallet Wallet
	// Address and Sign are for a wallet that is somebody else's: its address, and how a transaction gets there.
	Address string
	Sign    SignFunc

	// SlippageBps, Exclude and Direct are as in [QuoteParams], ValidFor as in [BuildParams]. MaxMessages is as in [QuoteParams]; a Wallet knows its own.
	SlippageBps int
	Exclude     []Dex
	Direct      bool
	MaxMessages int
	ValidFor    time.Duration

	// Confirm sees every quote before anything is built from it. It says yes or no, and names the risks of [Quote.MustAccept] a person has accepted: a bare yes does not accept them. before is the quote it saw last,
	// when the price has got worse since, and nil the first time: say what is different, words.Explain(q, lang, before) has the sentences, for the same screen again looks like the same price. Without Confirm the
	// first quote is taken as agreed to; a worse one is never taken silently, it is price_moved.
	Confirm func(ctx context.Context, q, before *Quote) (yes bool, accept []string)
	// MinAmountOut is the least you agree to, whatever the quote promises. The price of a quote is the service's word: if you have a price of your own, hold it here.
	MinAmountOut Amount
	// MaxImpactBps is the most this swap may move the price, in hundredths of a per cent, as the quote names it ([Quote.PriceImpactBps]); above it the swap ends with high_impact and nothing is built. When left out it
	// is 1500 (15 %), or, with Confirm, no limit: a person sees the number.
	MaxImpactBps int
	// Accept names risks accepted beforehand: RiskHoneypot, RiskMinimumNotKept.
	Accept []string

	// Reads is who is asked about the chain while the transaction is checked; [PublicReads] when left out. SkipVerify leaves the whole check out: then nothing is proven, and the service is believed.
	Reads      Reads
	SkipVerify bool
	// PartnerFeeTo is the address your key's own fee is paid to, if it has one. A partner's fee to an address nobody named is refused.
	PartnerFeeTo string

	// BeforeSign is called when the transaction is ready and nothing is signed yet. It is the place to keep b.TrackID, with which [Client.Wait] goes on after your program was started anew. An error from it ends the swap.
	BeforeSign func(ctx context.Context, q *Quote, b *Build) error
	// OnStatus hears every change once from the signature on, and the end. A swap is on its way when there is a TxHash: pending without one may as well be a wallet that nobody has opened.
	OnStatus func(*Track)
	// OnSignError hears at once when Sign failed, but not with a no (the wallet's window was closed, its line was lost): the swap may have gone out all the same, so the chain is asked until the transaction's time is
	// over, two minutes as a rule.
	OnSignError func(error)
}

// SwapResult is how a swap ended.
type SwapResult struct {
	// Status: only StatusSuccess is everything as asked. The others are ends too, not errors: look at Received and Returned.
	Status   Status
	Received []Received // what arrived in the wallet
	Returned []Received // what was paid and came back
	// Net is what the swap brought: Received, and on a sale less both fees, which leave the wallet as messages of their own. The network's cost is not taken off: Quote.Transaction.NetworkFeeNano is about how much.
	Net    []Received
	TxHash string // the wallet's transaction, hex; "" when there was none
	// SignError is what Sign failed with, when that was no "no": the wallet's own error. nil: it did not fail. With StatusExpired it is why nothing was sent.
	SignError error
	Quote     *Quote
	Build     *Build
	Track     *Track
}

// OK: everything arrived as asked.
func (r *SwapResult) OK() bool { return r.Status == StatusSuccess }

// Swap does the whole way: a quote, your word on it, the transaction, a check of every message of it against the chain, the wallet's signature, and the end as the chain tells it. It returns when the swap is over.
//
//	res, err := shot.Swap(ctx, oneshot.SwapParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: mine})
//
// An end is not an error: a swap that came back, or arrived in part, is a result with its Status. An error says what prevented it, by its [Code]:
//
//   - not_buildable: the coin is only shown yet
//   - declined: Confirm said no
//   - risk_not_accepted: a risk of the quote was not accepted by its name
//   - price_moved: a new quote promises less than what was agreed to, or a quote less than MinAmountOut
//   - high_impact: a quote moves the price more than MaxImpactBps
//   - unverified: the transaction could not be proven, and the wallet has not seen it. errors.Is(err, ErrUnread) says that it is only because nobody could be asked
//   - rejected: the wallet said no
//   - aborted: ctx is over
//   - track_lost: the end could not be learnt
//
// and whatever the service refuses, or your own Confirm and BeforeSign bring about. Look at [Error.TrackID] first: when it is there, the wallet was asked before the error came, and the swap may have gone out. Go on with [Client.Wait] then, never
// swap again before you know. Without it nothing was sent.
//
// How long it takes: a quote and a build some seconds, in a crowd up to the client's patience each ([WithPatience]); the wallet as long as the transaction lives, two minutes unless ValidFor says otherwise, then the end
// is told some seconds later; a swap that went out mostly less than a minute. Cancel ctx to stop earlier: only the waiting stops, what was signed goes on.
func (c *Client) Swap(ctx context.Context, p SwapParams) (*SwapResult, error) {
	if err := whoSigns(p.Wallet, &p.Address, &p.Sign); err != nil {
		return nil, err
	}
	if p.Wallet != nil && p.MaxMessages == 0 {
		p.MaxMessages = p.Wallet.MaxMessages()
	}
	least := p.MinAmountOut.Int()
	if least == nil && p.MinAmountOut != "" {
		return nil, &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("MinAmountOut is no whole number: %.60q", string(p.MinAmountOut)), Details: map[string]any{"field": "minAmountOut"}}
	}
	if p.MaxImpactBps < 0 {
		return nil, &Error{Code: CodeInvalidRequest, Message: "MaxImpactBps is below zero", Details: map[string]any{"field": "maxImpactBps"}}
	}
	if p.MaxImpactBps == 0 && p.Confirm == nil {
		p.MaxImpactBps = 1_500 // (nobody looks at the number)
	}
	ask := QuoteParams{From: p.From, To: p.To, Amount: p.Amount, SlippageBps: p.SlippageBps, Wallet: p.Address, Exclude: p.Exclude, Direct: p.Direct, MaxMessages: p.MaxMessages}
	accepted := slices.Clone(p.Accept)
	var seen *Quote // the one the person saw last
	about := func(code Code, q *Quote, format string, a ...any) *Error {
		return &Error{Code: code, Message: fmt.Sprintf(format, a...), Details: map[string]any{"quote": q}}
	}
	risks := func(q *Quote) error {
		var open []string
		for _, r := range q.MustAccept {
			if !slices.Contains(accepted, r) {
				open = append(open, r)
			}
		}
		if open == nil {
			return nil
		}
		e := about(CodeRiskNotAccepted, q, "a person has to accept this first: %s", strings.Join(open, ", "))
		e.Details["mustAccept"] = open
		return e
	}
	fits := func(q *Quote) error { // (every quote, and before a person is asked)
		if q.QuoteID == "" {
			return unbuildable(q)
		}
		if q.MinAmountOut.Int().Sign() == 0 {
			return about(CodeAmountTooSmall, q, "the least this swap promises is nothing: take more, or a smaller slippage")
		}
		if odd := unsound(q, len(q.Route.Legs)); odd != "" {
			e := about(CodeBadResponse, q, "the quote does not hold together: %s", odd)
			e.Status = http.StatusOK
			return e
		}
		if p.MaxImpactBps > 0 && q.PriceImpactBps > p.MaxImpactBps {
			e := about(CodeHighImpact, q, "this swap would move the price by %g %%, more than %g %%: take less, or name MaxImpactBps if it is meant", float64(q.PriceImpactBps)/100, float64(p.MaxImpactBps)/100)
			e.Details["maxImpactBps"] = p.MaxImpactBps
			return e
		}
		return nil
	}
	agree := func(q *Quote) error {
		if least != nil && q.MinAmountOut.Int().Cmp(least) < 0 {
			return about(CodePriceMoved, q, "the least this swap promises is below your MinAmountOut")
		}
		if p.Confirm != nil {
			yes, accept := p.Confirm(ctx, q, seen)
			if err := ctx.Err(); err != nil {
				return aborted(err, "")
			}
			if !yes {
				return about(CodeDeclined, q, "not confirmed")
			}
			accepted, seen = append(accepted, accept...), q
		}
		return risks(q)
	}

	quote, err := c.Quote(ctx, ask)
	if err != nil {
		return nil, err
	}
	if err := fits(quote); err != nil {
		return nil, err
	}
	if err := agree(quote); err != nil {
		return nil, err
	}
	// What was agreed to: it never gets worse silently. The price impact counts too, where a person is asked: Verify lets the parts of a split stand as far apart as the quote says.
	floor := quote.MinAmountOut.Int()
	var build *Build
	for again := 0; ; again++ {
		build, err = c.Build(ctx, quote, BuildParams{Wallet: p.Address, ValidFor: p.ValidFor, Accept: quote.MustAccept})
		if err == nil {
			break
		}
		var e *Error
		if !errors.As(err, &e) || !e.Requote() || again >= 3 {
			return nil, err
		}
		if e.RetryAfter > 0 { // (it says so when the chain has to move on first)
			if err := c.pause(ctx, min(e.RetryAfter, 2*time.Second)); err != nil {
				return nil, aborted(err, "")
			}
		}
		if quote, err = c.Quote(ctx, ask); err != nil {
			return nil, err
		}
		if err := fits(quote); err != nil {
			return nil, err
		}
		switch now := quote.MinAmountOut.Int(); {
		case now.Cmp(floor) >= 0 && (p.Confirm == nil || !wire.Further(quote.PriceImpactBps, seen.PriceImpactBps)):
			err = risks(quote)
		case p.Confirm != nil:
			err, floor = agree(quote), now
		default:
			moved := about(CodePriceMoved, quote, "the price moved: a new quote promises less than the first one")
			moved.Err = e
			err = moved
		}
		if err != nil {
			return nil, err
		}
	}

	tx := build.Transaction
	if !p.SkipVerify {
		most := p.MaxMessages
		if most == 0 { // (what the service takes when it is not told)
			most = 4
		}
		v, err := Verify(ctx, VerifyParams{Quote: quote, Build: build, Wallet: p.Address, MaxMessages: most, PartnerFeeTo: p.PartnerFeeTo, Reads: p.Reads, Now: c.now()})
		if err != nil {
			return nil, err
		}
		tx = v.Transaction
	}
	if p.BeforeSign != nil {
		if err := p.BeforeSign(ctx, quote, build); err != nil {
			return nil, err
		}
	}
	t, late, err := c.finish(ctx, build.TrackID, tx, p.Sign, p.OnStatus, p.OnSignError)
	if err != nil {
		return nil, err
	}
	return &SwapResult{Status: t.Status, Received: t.Received, Returned: t.Returned, Net: kept(t.Received, quote), TxHash: t.TxHash, SignError: late, Quote: quote, Build: build, Track: t}, nil
}

// kept is what a swap brought: what arrived, on a sale less the fees, and never less than nothing.
func kept(received []Received, q *Quote) []Received {
	if q.Side != SideSell {
		return received
	}
	fees, all := new(big.Int), slices.Clone(received)
	for _, a := range []Amount{q.Fees.PlatformFeeNano, q.Fees.PartnerFeeNano} {
		if n := a.Int(); n != nil {
			fees.Add(fees, n)
		}
	}
	for i := range all {
		n := all[i].Amount.Int()
		if all[i].Asset != GRAM || n == nil {
			continue
		}
		taken := fees
		if n.Cmp(fees) < 0 {
			taken = n
		}
		all[i].Amount, fees = AmountOf(new(big.Int).Sub(n, taken)), new(big.Int).Sub(fees, taken)
	}
	return all
}

// whoSigns: a wallet that signs by itself brings its address and its signature.
func whoSigns(w Wallet, address *string, sign *SignFunc) error {
	if w != nil {
		if *address = w.Address(); *sign == nil {
			*sign = w.Sign
		}
	}
	if *sign == nil {
		return &Error{Code: CodeInvalidRequest, Message: "who signs? A Wallet, or an Address with Sign", Details: map[string]any{"field": "sign"}}
	}
	return walletIs(*address)
}

// finish is the wallet's signature, and what became of it. What Sign failed with is never the error: it stands beside the end.
func (c *Client) finish(ctx context.Context, trackID string, tx Transaction, sign SignFunc, onStatus func(*Track), onSignError func(error)) (t *Track, late, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, aborted(err, "")
	}
	f := c.follow(trackID, tx.ValidUntil, onStatus)
	said, t, err := f.signature(ctx, tx, sign)
	switch {
	case err != nil:
		return nil, nil, err
	case t != nil && t.Final:
		return t, nil, nil
	case t != nil:
		t, err = f.wait(ctx, Signed{}, 0)
		return t, nil, err
	}
	if late = said.err; late != nil {
		var e *Error
		if errors.As(late, &e) && e.Code != CodeSendFailed { // (this library's own word: nothing was signed)
			return nil, nil, late
		}
		if e == nil && rejection(late) {
			return nil, nil, &Error{Code: CodeRejected, Message: "the wallet said no: nothing was sent", Err: late}
		}
		if e != nil && said.BOC == "" { // (a wallet with a key of its own signed, and only the network's answer is missing: what it signed helps to find it)
			said.BOC, _ = e.Details["boc"].(string)
		}
		if onSignError != nil {
			onSignError(late)
		}
	}
	t, err = f.wait(ctx, said.Signed, 0)
	return t, late, err
}

// rejection: a wallet's no, in the words of the wallets' libraries. An error of the network is none, whatever its words: "context canceled", "request canceled" and HTTP/2's CANCEL say that nobody knows what
// happened. Nor is a server's: "external message rejected by transaction" also comes when the same message has already gone through.
func rejection(err error) bool {
	if errors.Is(err, CodeRejected) {
		return true
	}
	var n net.Error
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &n) {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, word := range []string{"external message", "exitcode", "exit code"} {
		if strings.Contains(s, word) {
			return false
		}
	}
	return strings.Contains(s, "reject") || strings.Contains(s, "declin") || strings.Contains(s, "cancel") && strings.Contains(s, "user")
}
