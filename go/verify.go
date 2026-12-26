package oneshot

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"time"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/check"
)

// ErrUnread says that nobody could be asked about the chain, so nothing is known. Implementations of [Reads] wrap it; errors.Is(err, ErrUnread) tells such a refusal of [Verify] from one of a transaction that is
// not what was agreed to: try again, or pass Reads of your own.
var ErrUnread = errors.New("nobody could be asked about the chain")

// Reads answers the three questions a check asks about the chain. [PublicReads], [TonCenterReads] and [TonAPIReads] are ready; one over a node of your own is three short methods.
//
// Addresses are "0:<hex>" or "-1:<hex>". An answer that is wrong can let a false transaction pass, so ask somebody else than the maker of the transaction. An error is a refusal, never a pass.
type Reads interface {
	// Account gives an active contract's code and data as they are now; nil when there is no active contract at the address.
	Account(ctx context.Context, address string) (*Account, error)
	// WalletOf asks a coin whose wallet is whose (get_wallet_address of its master); "" when it names none.
	WalletOf(ctx context.Context, master, owner string) (string, error)
	// Held says how much a coin's wallet holds (get_wallet_data).
	Held(ctx context.Context, wallet string) (*big.Int, error)
}

// Account is a contract's code and data, each a bag of cells as bytes, and its GRAM in nano. A Balance that is not told is nil; only coins on Blum's launchpad cannot be proven without it.
type Account struct {
	Code, Data []byte
	Balance    *big.Int
}

// VerifyParams is a transaction to prove, and what it has to be.
type VerifyParams struct {
	Quote *Quote // what the person agreed to
	Build *Build // the transaction made for it; only its Transaction is looked at

	// The rest may be left out.

	// Wallet is who will sign; the quote's wallet when left out.
	Wallet string
	// MaxMessages is how many messages the wallet signs at once; no limit but the check's own (16) when left out.
	MaxMessages int
	// PartnerFeeTo is the address your key's own fee is paid to, if it has one.
	PartnerFeeTo string
	// Reads is who is asked about the chain; [PublicReads] when left out.
	Reads Reads
	// Now is for a machine whose clock cannot be trusted.
	Now time.Time
}

// Verified is a transaction that was proven.
type Verified struct {
	// Transaction is the one to sign: it is made anew of the checked parts alone.
	Transaction Transaction
	Legs        []VerifiedLeg
	// GasNano is the GRAM on top of the swap; most of it comes back.
	GasNano Amount
}

// VerifiedLeg is one part of a swap as its message itself says it.
type VerifiedLeg struct {
	Exchange string // as Dex, or "launchpad"
	Venue    string
	Pool     string // "" where the exchange's router finds it by itself
	Hub      string // the coin a route goes through, "" for none
	AmountIn Amount
	Min      Amount // the least the exchange is asked for, before the fees
	GasNano  Amount
	QueryID  string
	Deadline int64 // unix seconds; 0: the message has none
}

// The service's fee: 0.1 % of the GRAM, 0.01 GRAM at the least. A partner's: one per cent at the most. One per cent of a fee is room for rounding.
const (
	feePart     = 1_000
	feeMin      = 10_000_000
	partnerPart = 100
)

// Verify proves a transaction before a wallet signs it. It reads every message byte by byte and holds it against the quote a person agreed to and against the chain, asked through servers that are not the
// service's: where each message goes, what leaves the wallet, the least that must come back and to whom, the fees, the deadline. Whatever it does not know is a refusal.
//
//	v, err := oneshot.Verify(ctx, oneshot.VerifyParams{Quote: quote, Build: build})
//	if err != nil {
//		return err // nothing was signed
//	}
//	// sign v.Transaction, not build.Transaction
//
// What it cannot prove is the price: AmountOut and MinAmountOut are the service's word, and its fee is a part of them on a sale. They are what [SwapParams.Confirm] shows a person; who sells without looking compares
// AmountOut with a price of his own. Nor does it judge how far the swap moves the price: the parts of a split may stand apart as far as the quote says, so look at [Quote.PriceImpactBps] when you call Verify yourself.
//
// [Client.Swap] does all this, and holds the impact to [SwapParams.MaxImpactBps]. The error has the [Code] unverified and says why in Details["why"].
func Verify(ctx context.Context, p VerifyParams) (*Verified, error) {
	no := func(why string, cause error) error { return unproven(ctx, why, cause, nil) }
	q := p.Quote
	if q == nil || p.Build == nil {
		return nil, &Error{Code: CodeInvalidRequest, Message: "what to prove, and against what? VerifyParams.Quote and VerifyParams.Build"}
	}
	if p.Wallet == "" {
		p.Wallet = q.Wallet
	}
	if p.MaxMessages == 0 {
		p.MaxMessages = 255
	}
	if p.Now.IsZero() {
		p.Now = time.Now()
	}
	if p.Reads == nil {
		p.Reads = PublicReads(ReadsOptions{})
	}
	wallet, err := cell.Raw(p.Wallet)
	if err != nil {
		return nil, no("whose wallet? "+err.Error(), err)
	}
	if q.Wallet != "" && !sameAddress(q.Wallet, wallet) {
		return nil, no("the quote was made for another wallet", nil)
	}
	in, out, least, ours, theirs := q.AmountIn.Int(), q.AmountOut.Int(), q.MinAmountOut.Int(), q.Fees.PlatformFeeNano.Int(), q.Fees.PartnerFeeNano.Int()
	t := &p.Build.Transaction
	parts := len(t.Messages)
	for _, fee := range []*big.Int{ours, theirs} {
		if fee != nil && fee.Sign() > 0 {
			parts--
		}
	}
	if odd := unsound(q, parts); odd != "" {
		return nil, no("the quote does not hold together: "+odd, nil)
	}
	if q.Side != SideBuy && q.Side != SideSell {
		return nil, no("the quote does not say what was agreed", nil)
	}
	ask := check.Ask{Sell: q.Side == SideSell, Wallet: wallet, AmountIn: in, MinOut: least, SlippageBps: int64(q.SlippageBps), ImpactBps: int64(q.PriceImpactBps), MaxMessages: p.MaxMessages, Now: p.Now.Unix()}
	coin := q.To
	// the GRAM of the swap: what goes in, or what the person is told will come out, before the fees. (Not what would come out by the least amount and the slippage: with a large one that is any number)
	grams := in
	if ask.Sell {
		coin = q.From
		fees := new(big.Int).Add(ours, theirs)
		ask.MinOut, grams = new(big.Int).Add(least, fees), new(big.Int).Add(out, fees)
	} else if coin.Check != nil && coin.Check.BuyTaxBps != nil {
		ask.CutBps = int64(*coin.Check.BuyTaxBps)
	}
	if ask.Master, err = cell.Raw(coin.Asset); err != nil {
		return nil, no("which coin? "+err.Error(), err)
	}
	atMost := func(part, least int64) *big.Int {
		f := new(big.Int).Quo(grams, big.NewInt(part))
		if n := big.NewInt(least); f.Cmp(n) < 0 {
			f = n
		}
		return f.Add(f, new(big.Int).Quo(f, big.NewInt(100)))
	}
	if ours.Cmp(atMost(feePart, feeMin)) > 0 {
		return nil, no("a larger fee than the service's", nil)
	}
	if theirs.Cmp(atMost(partnerPart, 0)) > 0 {
		return nil, no("a larger partner's fee than one per cent", nil)
	}
	if ours.Sign() > 0 { // (its address is the message's own word: what it may take is what was just judged)
		i := len(t.Messages) - 1
		if theirs.Sign() > 0 {
			i--
		}
		if i < 0 {
			return nil, no("no fee message", nil)
		}
		to, err := cell.Raw(t.Messages[i].Address)
		if err != nil {
			return nil, no("a fee to no address", err)
		}
		ask.Fees = append(ask.Fees, check.Fee{To: to, Nano: ours})
	}
	if theirs.Sign() > 0 {
		if p.PartnerFeeTo == "" {
			return nil, no("a partner's fee, and nobody said whose: PartnerFeeTo", nil)
		}
		to, err := cell.Raw(p.PartnerFeeTo)
		if err != nil {
			return nil, no("a partner's fee to no address: PartnerFeeTo", err)
		}
		ask.Fees = append(ask.Fees, check.Fee{To: to, Nano: theirs})
	}
	var read error
	r, err := check.Check(ctx, requestOf(t), ask, asked{p.Reads, &read})
	if err != nil {
		return nil, unproven(ctx, err.Error(), errors.Unwrap(err), read)
	}
	v := &Verified{GasNano: AmountOf(r.Gas), Transaction: madeAnew(t, wallet, r.Messages...)}
	for _, l := range r.Legs {
		v.Legs = append(v.Legs, VerifiedLeg{Exchange: l.Exchange, Venue: l.Venue, Pool: l.Pool, Hub: l.Hub, AmountIn: AmountOf(l.AmountIn), Min: AmountOf(l.Min), GasNano: AmountOf(l.Gas), QueryID: strconv.FormatUint(l.QueryID, 10), Deadline: int64(min(l.DeadlineAt, math.MaxInt64))})
	}
	return v, nil
}

// unsound: what is wrong with a quote's own numbers; "" when they hold together. The exchanges are asked for its least amount, so a small one beside a small slippage would be a guard that is not there: it is something, not
// above what is expected, and not lower than the slippage allows. On a sale the fees are looked at together with it, for the slippage is taken off before them. parts: how many the swap is made of, each rounded down by
// itself (two units of room for each, and a hundredth of a per cent of the whole).
func unsound(q *Quote, parts int) string {
	for _, a := range []Amount{q.AmountIn, q.AmountOut, q.MinAmountOut, q.Fees.PlatformFeeNano, q.Fees.PartnerFeeNano} {
		if len(a) > 40 || !whole(string(a)) {
			return "an amount that is no whole number"
		}
	}
	if q.SlippageBps < 1 || q.SlippageBps > 10_000 {
		return "a slippage that is none"
	}
	fees := new(big.Int)
	if q.Side == SideSell {
		fees.Add(q.Fees.PlatformFeeNano.Int(), q.Fees.PartnerFeeNano.Int())
	}
	out, least := new(big.Int).Add(q.AmountOut.Int(), fees), new(big.Int).Add(q.MinAmountOut.Int(), fees)
	if least.Cmp(fees) == 0 {
		return "it promises nothing"
	}
	if least.Cmp(out) > 0 {
		return "it promises more than it expects"
	}
	tenThousand := big.NewInt(10_000)
	floor := new(big.Int).Mul(out, big.NewInt(int64(10_000-q.SlippageBps)))
	floor.Quo(floor, tenThousand)
	room := new(big.Int).Quo(floor, tenThousand)
	if room.Add(room, big.NewInt(int64(2*max(1, parts)))).Add(room, least).Cmp(floor) < 0 {
		return "it promises less than its slippage allows"
	}
	return ""
}

// VerifyUnlockParams is a transaction that opens a wallet with coins from Blum's launchpad, and what it has to be. Reads and Now are as in [VerifyParams].
type VerifyUnlockParams struct {
	Wallet      string // whose coins
	Token       string // which coin
	Transaction Transaction
	Reads       Reads
	Now         time.Time
}

// VerifyUnlock is [Verify] for that transaction: exactly one message, to the person's own wallet of that coin, which is locked, with the one word that opens it and nothing else. [Client.Unlock] does this by itself.
func VerifyUnlock(ctx context.Context, p VerifyUnlockParams) (*Verified, error) {
	if p.Reads == nil {
		p.Reads = PublicReads(ReadsOptions{})
	}
	if p.Now.IsZero() {
		p.Now = time.Now()
	}
	wallet, err := cell.Raw(p.Wallet)
	coin, err2 := cell.Raw(p.Token)
	if err != nil || err2 != nil {
		return nil, unproven(ctx, "whose wallet, and which coin?", errors.Join(err, err2), nil)
	}
	var read error
	r, err := check.Unlock(ctx, requestOf(&p.Transaction), check.Ask{Wallet: wallet, Master: coin, Now: p.Now.Unix()}, asked{p.Reads, &read})
	if err != nil {
		return nil, unproven(ctx, err.Error(), errors.Unwrap(err), read)
	}
	return &Verified{Transaction: madeAnew(&p.Transaction, wallet, r.Message), GasNano: AmountOf(r.Gas)}, nil
}

// unproven: why a transaction was not proven; read is a question nobody answered, if that was it.
func unproven(ctx context.Context, why string, cause, read error) error {
	if ctx.Err() != nil {
		return aborted(ctx.Err(), "")
	}
	e := &Error{Code: CodeUnverified, Message: "the transaction is not what was agreed: " + why, Details: map[string]any{"why": why, "unread": read != nil}, Err: cause}
	if read != nil {
		e.Message, e.Err = "the transaction could not be checked, nobody answered about the chain: "+why, read
	}
	return e
}

// requestOf is a transaction as the check reads it: what this version does not know is seen.
func requestOf(t *Transaction) check.Request {
	q := check.Request{ValidUntil: t.ValidUntil, From: t.From, Network: t.Network, Unknown: len(t.extra) > 0}
	for _, m := range t.Messages {
		q.Messages = append(q.Messages, check.Message{Address: m.Address, Amount: string(m.Amount), Payload: m.Payload, Unknown: m.StateInit != "" || len(m.extra) > 0})
	}
	return q
}

// madeAnew is a transaction of the checked messages alone.
func madeAnew(t *Transaction, wallet string, messages ...check.Message) Transaction {
	n := Transaction{ValidUntil: t.ValidUntil, From: wallet, Network: t.Network}
	for _, m := range messages {
		n.Messages = append(n.Messages, Message{Address: m.Address, Amount: Amount(m.Amount), Payload: m.Payload})
	}
	return n
}

// asked puts the caller's Reads before the check: it reads the cells, and remembers whether it was only that nobody could be asked.
type asked struct {
	Reads
	unread *error
}

func (a asked) told(err error) error {
	if errors.Is(err, ErrUnread) && *a.unread == nil {
		*a.unread = err
	}
	return err
}

func (a asked) Account(ctx context.Context, address string) (*check.Account, error) {
	x, err := a.Reads.Account(ctx, address)
	if err != nil || x == nil {
		return nil, a.told(err)
	}
	code, err := cell.ParseAny(x.Code)
	if err != nil {
		return nil, fmt.Errorf("the code of %s: %w", address, err)
	}
	data, err := cell.ParseAny(x.Data)
	if err != nil {
		return nil, fmt.Errorf("the data of %s: %w", address, err)
	}
	return &check.Account{Code: code, Data: data, Balance: x.Balance}, nil
}

func (a asked) WalletOf(ctx context.Context, master, owner string) (string, error) {
	w, err := a.Reads.WalletOf(ctx, master, owner)
	return w, a.told(err)
}

func (a asked) Held(ctx context.Context, wallet string) (*big.Int, error) {
	n, err := a.Reads.Held(ctx, wallet)
	return n, a.told(err)
}
