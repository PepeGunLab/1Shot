// Package check reads the very request a wallet is about to sign, byte by byte, against what a person agreed to.
//
// Nothing the request's author says about it is believed: what is needed is computed from the constants of this package or asked of the chain through Reads. Every message must be one of the shapes known here,
// whole: any other contract, operation, field, reference or left-over bit is a refusal. Of each swap message:
//
//   - where to: an exchange's own contract, an address that follows from the exchange's own rules, or a pool proven from its account: a known code, an address that follows from that code and its first state, the
//     right coins, the coin's own wallet. A coin that has no pool yet: the contract that sells it, its own or its launchpad's, proven the same way and still selling
//   - what goes in: the parts add up to exactly the amount agreed; the GRAM on top is enough for the exchange's work and not more than that work can need
//   - what comes: the least each part asks of the exchange stands in the message and adds up to what was agreed; no part stays far behind its share
//   - to whom: the result, a refund and the change go to the person's own wallet; no referral, no payload for anybody else
//   - a route through another coin: only through the pinned pools, with steps that can be filled
//   - until when: the request ends before the messages' own deadlines
//
// and after them exactly the agreed fee messages. The answer carries the messages made anew of the checked parts alone: those are to be signed. A failed read is a refusal.
//
// The same check runs in the libraries for other languages; the recorded builds beside them judge all of them alike.
package check

import (
	"context"
	"errors"
	"math/big"
	"strings"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// Request is a transaction as a wallet is asked for it.
type Request struct {
	ValidUntil    int64
	From, Network string
	Messages      []Message
	// Unknown: there is a field nobody knows.
	Unknown bool
}

// Message is one message of a Request.
type Message struct {
	Address, Amount, Payload string
	// Unknown: there is a state init, or a field nobody knows.
	Unknown bool
}

// Ask is what the person agreed to.
type Ask struct {
	Sell bool
	// Wallet is the person's, "0:<hex>"; Master the coin's, which may live in the masterchain.
	Wallet, Master string
	// AmountIn is what leaves, exactly. MinOut is the least the exchanges must be asked for, all parts together, before the fees.
	AmountIn, MinOut *big.Int
	// CutBps is what the coin itself keeps of a purchase, as the person was told: MinOut is what arrives after it.
	CutBps int64
	// ImpactBps is how much less the swap gives, for its own size, than the pools' prices of the moment, as the person was told; 0 when not told. So far may the parts of an honest split stay apart.
	ImpactBps   int64
	SlippageBps int64
	// Fees are the fee messages that must end the request, in this order.
	Fees        []Fee
	MaxMessages int
	Now         int64
}

// Fee is one fee message: to whom ("0:<hex>") and how much.
type Fee struct {
	To   string
	Nano *big.Int
}

// Account is a contract's code and data, and its GRAM; nil when that was not told. Only a launch of Blum's cannot be proven without it.
type Account struct {
	Code, Data *cell.Cell
	Balance    *big.Int
}

// Reads is what the check asks of the chain. An error says that it could not be told, which is a refusal.
type Reads interface {
	// Account is an active contract now; nil: none there.
	Account(ctx context.Context, address string) (*Account, error)
	// WalletOf is the coin's own word on whose wallet is whose; "": it names none.
	WalletOf(ctx context.Context, master, owner string) (string, error)
	// Held is what a coin's wallet holds.
	Held(ctx context.Context, wallet string) (*big.Int, error)
}

// Leg is one part of the swap as its message says it.
type Leg struct {
	Exchange, Venue string
	// Pool is "" where the exchange's router finds it by itself; Hub is the coin a route goes through.
	Pool, Hub           string
	AmountIn, Min, Gas  *big.Int
	QueryID, DeadlineAt uint64
}

// Result is a request that passed.
type Result struct {
	// Messages are the checked parts alone.
	Messages []Message
	Legs     []Leg
	// Gas is the GRAM on top of the swap.
	Gas *big.Int
	// Accounts are the contracts that must be able to run for it.
	Accounts []string
}

// Check checks a request: see the head of this package.
func Check(ctx context.Context, q Request, ask Ask, reads Reads) (res *Result, err error) {
	defer told(&err)
	defer cell.Catch(&err)
	return newChecker(ctx, ask, reads).check(q), nil
}

// told puts it plainly when a cell could not be read.
func told(err *error) {
	var r *cell.Refusal
	if errors.As(*err, &r) && strings.HasPrefix(r.Why, "cell: ") {
		r.Why = "could not be checked: " + r.Why
	}
}

func newChecker(ctx context.Context, ask Ask, reads Reads) *checker {
	return &checker{constants: known(), ctx: ctx, ask: ask, reads: reads, accounts: map[string]*Account{}, wallets: map[[2]string]string{}}
}

type checker struct {
	*constants
	ctx   context.Context
	ask   Ask
	reads Reads
	// each question is asked once
	accounts map[string]*Account
	wallets  map[[2]string]string
}

func (c *checker) check(q Request) *Result {
	ask := c.ask
	fine := isRaw(ask.Wallet) && (isRaw(ask.Master) || strings.HasPrefix(ask.Master, "-1:") && isRaw("0:"+ask.Master[3:])) && ask.Wallet != ask.Master && ask.AmountIn.Sign() > 0 && ask.MinOut.Sign() > 0 &&
		ask.SlippageBps >= 1 && ask.SlippageBps <= 10_000 && ask.CutBps >= 0 && ask.CutBps < 10_000 && ask.ImpactBps >= 0 && ask.ImpactBps <= 10_000
	for _, f := range ask.Fees {
		fine = fine && isRaw(f.To) && f.To != ask.Wallet && f.Nano.Sign() > 0
	}
	need(fine, "asked wrongly")
	c.envelope(q)
	swaps := len(q.Messages) - len(ask.Fees)
	need(swaps > 0 && len(q.Messages) <= min(ask.MaxMessages, 16), "the number of messages")

	res := &Result{Gas: new(big.Int)}
	in, least, runs := new(big.Int), new(big.Int), map[string]bool{}
	for _, m := range q.Messages[:swaps] {
		value := nanoOf(m)
		to, bounce := cell.Friendly(m.Address)
		need(m.Payload != "", "a message without a payload")
		body := payloadOf(m.Payload)
		need(bounce, "GRAM that would not come back from an empty address")
		var x shape
		over := value // the GRAM on top of the swap
		if ask.Sell {
			x = c.sold(to, value, body)
		} else {
			x = c.bought(to, value, body)
			over = new(big.Int).Sub(value, x.in)
		}
		most, kind := c.MaxGas, x.venue
		if x.hub != nil {
			kind = "route-" + x.hub.kind
			if x.hub.kind == hubSTONfi {
				most = c.MaxGasTwo
			}
		}
		need(x.min.Sign() > 0, "no least amount")
		need(x.in.Sign() > 0 && over.Sign() > 0 && over.Cmp(big.NewInt(most)) <= 0, "an amount that does not add up")
		work, ok := c.Carry[kind]
		if x.carry != nil {
			work, ok = *x.carry, true
		}
		need(ok, "an unknown kind of swap")
		forWork, needed := over, work.buy
		if ask.Sell {
			forWork, needed = x.fwd, work.sale
		}
		if x.along != nil {
			forWork = new(big.Int).Sub(forWork, x.along)
		}
		need(enough(forWork, needed), "too little GRAM for the exchange's work")
		need(x.deadline == 0 || x.deadline >= uint64(q.ValidUntil+c.DeadlineMarginS), "it could be signed after its own deadline")
		for _, l := range res.Legs {
			need(l.QueryID != x.query, "the same number twice")
		}
		leg := Leg{Exchange: x.exchange, Venue: x.venue, Pool: x.pool, AmountIn: x.in, Min: x.min, Gas: over, QueryID: x.query, DeadlineAt: x.deadline}
		if x.hub != nil {
			c.canArrive(x)
			leg.Hub = x.hub.coin
		}
		in.Add(in, x.in)
		least.Add(least, x.min)
		res.Gas.Add(res.Gas, over)
		for _, a := range x.runs {
			if !runs[a] {
				runs[a] = true
				res.Accounts = append(res.Accounts, a)
			}
		}
		res.Legs = append(res.Legs, leg)
		res.Messages = append(res.Messages, Message{Address: m.Address, Amount: m.Amount, Payload: m.Payload})
	}
	need(in.Cmp(ask.AmountIn) == 0, "another amount than agreed")
	want := ask.MinOut // what the exchanges have to give, before the coin keeps its cut
	if !ask.Sell && ask.CutBps > 0 {
		whole, left := big.NewInt(10_000), big.NewInt(10_001-ask.CutBps) // (one basis point of room: the cut is told in whole ones)
		least, want = div(mul(least, left), whole), div(mul(want, whole), left)
	}
	need(least.Cmp(ask.MinOut) >= 0, "less could come back than agreed")
	// Each part fills or comes back by itself. If only their sum were looked at, all of it could be asked in the smallest part, which then comes back, and one unit in the largest, whose price somebody moves. No part
	// gives more than its pool's price of the moment: when the whole stays behind the best of these prices by some per cent, what the poorer parts lack is no more than that.
	behind := new(big.Int)
	for _, l := range res.Legs {
		if short := div(mul(want, l.AmountIn), in); short.Cmp(l.Min) > 0 {
			behind.Add(behind, short.Sub(short, l.Min))
		}
	}
	need(mul(behind, big.NewInt(10_000)).Cmp(mul(want, big.NewInt(max(c.ApartBps, ask.ImpactBps)))) <= 0, "a part asks for less than its share")
	for _, l := range res.Legs {
		need(l.Exchange != "launchpad" || len(res.Legs) == 1, "a launch traded in several messages")
	}
	for i, f := range ask.Fees {
		const other = "another fee than agreed"
		m := q.Messages[swaps+i]
		value := nanoOf(m)
		to, _ := cell.Friendly(m.Address)
		need(value.Cmp(f.Nano) == 0 && to == f.To && m.Payload != "", other)
		s := payloadOf(m.Payload).Read() // a text, nothing else
		need(s.Uint(32) == 0 && s.Left() > 0 && s.Left() <= 800 && s.Left()%8 == 0 && s.Refs() == 0, other)
		res.Messages = append(res.Messages, Message{Address: m.Address, Amount: m.Amount, Payload: m.Payload})
	}
	return res
}

// envelope: what stands around the messages.
func (c *checker) envelope(q Request) {
	need(!q.Unknown, "an unknown field")
	need(q.From == "" || q.From == c.ask.Wallet, "another wallet")
	need(q.Network == "-239", "another network")
	need(q.ValidUntil > c.ask.Now && q.ValidUntil <= c.ask.Now+c.MaxLifeS, "the time it is valid")
}

func nanoOf(m Message) *big.Int {
	v, ok := new(big.Int), !m.Unknown && len(m.Amount) >= 1 && len(m.Amount) <= 20 && m.Amount[0] != '0' && strings.Trim(m.Amount, "0123456789") == ""
	if ok {
		_, ok = v.SetString(m.Amount, 10)
	}
	need(ok, "a message of another form")
	return v
}

func payloadOf(s string) *cell.Cell {
	c, err := cell.Parse(s)
	if err != nil {
		panic(err)
	}
	return c
}

// isRaw: "0:" and 64 small hex digits.
func isRaw(a string) bool {
	return len(a) == 66 && a[:2] == "0:" && strings.Trim(a[2:], "0123456789abcdef") == ""
}

// account is a contract that has to be there.
func (c *checker) account(a string) *Account {
	x := c.look(a)
	need(x != nil, "a contract that is not there")
	return x
}

// look asks for a contract; nil when there is none.
func (c *checker) look(a string) *Account {
	x, asked := c.accounts[a]
	if !asked {
		var err error
		x, err = c.reads.Account(c.ctx, a)
		unread(err)
		c.accounts[a] = x
	}
	return x
}

// walletOf is an owner's wallet of a coin, which the coin has to name.
func (c *checker) walletOf(coin, owner string) string {
	w := c.named(coin, owner)
	need(isRaw(w), "the coin does not name its wallet")
	return w
}

func (c *checker) named(coin, owner string) string {
	k := [2]string{coin, owner}
	w, asked := c.wallets[k]
	if !asked {
		var err error
		w, err = c.reads.WalletOf(c.ctx, coin, owner)
		unread(err)
		c.wallets[k] = w
	}
	return w
}

func unread(err error) {
	if err != nil {
		panic(&cell.Refusal{Why: "could not be checked: " + err.Error(), Err: err})
	}
}

// mine: the result, a refund and the change belong to the person.
func (c *checker) mine(to string) { need(to == c.ask.Wallet, "somebody else would be paid") }

const (
	own  = "a referral or a payload of its own"
	none = "" // no address
	gram = "" // GRAM among the coins of a pool
)

// need refuses when something is not as it has to be: see package cell.
func need(ok bool, why string) { cell.Need(ok, why) }
func refuse(why string)        { cell.Need(false, why) }

func nobody(a string)                    { need(a == none, own) }
func nothing(x *cell.Cell)               { need(x == nil, own) }
func times(x *big.Int, n int64) *big.Int { return new(big.Int).Mul(x, big.NewInt(n)) }
