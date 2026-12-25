package check

import (
	"context"
	"math/big"
	"strconv"
	"strings"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// launch is a coin that has no pool yet.
type launch struct {
	pad string // "x1000", "stonks", "moon", "blum", "topblast2", "meridian"
	// open: it still sells. before: its code holds the least amount of a sale against the price before the launchpad's share.
	open, before bool
	// beside: it is sold by a contract that is not the coin itself: which coin, that contract's own wallet of it, and how many of them must be in it now (Meridian: what is not sold yet, with what its pool will
	// get; nil for the others).
	coin, wallet string
	rest         *big.Int
}

var nobodys = "0:" + strings.Repeat("0", 64)

// launchOf proves a coin on its launchpad as a pool is proven: the code is a known one, and the address follows from that code and the coin's first state: every counter at nothing (x1000), what one of Stonks' own
// factories gives a coin before it gives it a launch, or the three things moon.cx's factory names in it. So what the account says of the launch was paid in, not written in.
//
// A coin of Blum's was born with the second of its launch in it, which nobody knows any more: there the state itself is the proof. Its settings are Blum's own to the last one, its books say what the curve holds with
// so many coins out, and that GRAM is there: then it is as good as one of Blum's making, whoever made it.
//
// A contract beside its coin (TopBlast V2, Meridian) is proven at its own address, at: from its launcher, the maker, GRAM and a number, or from the terms Meridian's factory gave it, all else at nothing. Only that
// launcher, that factory can start it, and with that word it learns its coin and its own wallet of it.
//
// nil: no such launch.
func (k *constants) launchOf(at string, a *Account) *launch {
	code := a.Code.HexHash()
	if launcher, is := k.TB2Codes[code]; is {
		return k.topblast2(at, a, launcher)
	}
	if before, is := k.StonksCodes[code]; is {
		return k.stonks(at, a, before)
	}
	switch {
	case code == k.MeridianCode:
		return k.meridian(at, a)
	case k.MoonCurves[code]:
		return k.moonLaunch(at, a)
	case k.BlumCodes[code]:
		return k.blum(a)
	case k.X1000Codes[code]:
		return k.x1000(at, a)
	}
	return nil
}

func (k *constants) x1000(at string, a *Account) *launch {
	s := a.Data.Read()
	about := s.Ref()
	var terms *cell.Cell
	if s.Refs() > 0 {
		terms = s.Ref()
	}
	made, moved, fee, over := s.Bit(), s.Bit(), s.Uint(16), s.Bit()
	coins, grams, sale := s.Coins(), s.Coins(), s.Coins()
	s.Coins()
	sold, supply := s.Coins(), s.Coins()
	s.Coins()
	var share uint64
	if terms != nil { // (Groypad's code knows no platform: no terms, no share, one count of fees)
		s.Coins()
		share = s.Uint(16)
	}
	s.End()
	born := supply
	for _, n := range supplies {
		if n.Cmp(supply) >= 0 {
			born = n
			break
		}
	}
	first := new(cell.Builder).Uint(0, 2).Uint(fee, 16).Uint(0, 1).Coins(coins).Coins(grams).Coins(sale).Uint(0, 8).Coins(born)
	if terms != nil {
		first.Uint(0, 8).Uint(share, 16).Ref(about).Ref(terms)
	} else {
		first.Uint(0, 4).Ref(about)
	}
	// its factory deploys with a split depth of eight, and puts the first byte of the address itself
	own := new(cell.Builder).Uint(0b1010000110, 10).Ref(a.Code).Ref(first.Cell()).Cell().HexHash()
	if !strings.HasPrefix(at, "0:") || own[2:] != at[4:] {
		return nil
	}
	return &launch{pad: "x1000", open: made && !moved && !over && sold.Cmp(sale) < 0}
}

func (k *constants) stonks(at string, a *Account, before bool) *launch {
	s := a.Data.Read()
	s.Coins()
	s.Addr()
	s.Bit()
	about, wallet := s.Ref(), s.Ref()
	proven := false
	for _, f := range k.StonksFactories {
		proven = proven || cell.AddressOf(a.Code, new(cell.Builder).Coins(supplies[0]).Addr(f).Uint(0, 1).Ref(about).Ref(wallet).Cell()) == at
	}
	if !proven {
		return nil
	}
	l := &launch{pad: "stonks", before: before}
	if s.Refs() > 0 {
		t := s.Ref().Read()
		sells, goal, raised := t.Bit(), t.Coins(), t.Coins()
		l.open = sells && raised.Cmp(goal) < 0
	}
	return l
}

func (k *constants) moonLaunch(at string, a *Account) *launch {
	s := a.Data.Read()
	factory, maker, salt, state, terms := s.Addr(), s.Addr(), s.Uint(64), s.Uint(2), s.Ref().Read()
	s.Ref()
	s.Ref()
	s.End()
	terms.Ref()
	wallet := terms.Ref()
	terms.Ref()
	terms.End()
	if factory != k.MoonLauncher || maker == none || wallet.HexHash() != k.MoonWallet || cell.AddressOf(a.Code, new(cell.Builder).Addr(factory).Addr(maker).Uint(salt, 64).Cell()) != at {
		return nil
	}
	return &launch{pad: "moon", open: state == 1}
}

func (k *constants) blum(a *Account) *launch {
	s := a.Data.Read()
	sold, state := s.Coins(), s.Uint(2)
	s.Ref()
	wallet, books, own := s.Ref(), s.Ref().Read(), s.Ref().Read()
	s.End()
	goal := books.Coins()
	books.Skip(32)
	held := books.Coins()
	books.End()
	deployer := own.Addr()
	own.Addr()
	flag, purse, fee, fee2, listing := own.Bit(), own.Addr(), own.Uint(16), own.Uint(16), own.Coins()
	own.Maybe()
	place := own.Ref().Read()
	own.End()
	router, till := place.Addr(), place.Addr()
	place.End()
	listed, known := k.BlumLists[router]
	if wallet.HexHash() != k.BlumWallet || goal.Cmp(blumGoal) != 0 || !k.BlumDeployers[deployer] || flag || purse != k.BlumPurse || fee != 100 || fee2 != 100 || listing.Cmp(big.NewInt(50_000_000_000)) != 0 || !known || listed != till {
		return nil
	}
	if state != 0 { // (listed: its books are closed, and the coins of the pool are out as well)
		return &launch{pad: "blum"}
	}
	if sold.Cmp(blumSale) > 0 {
		return nil
	}
	due := blumHolds(sold)
	if over := new(big.Int).Sub(held, due); over.Sign() < 0 || over.Cmp(blumDust) > 0 || a.Balance == nil || a.Balance.Cmp(held) < 0 {
		return nil
	}
	return &launch{pad: "blum", open: sold.Cmp(blumSale) < 0}
}

// Blum's: how many coins it sells, the GRAM it sells them for, and its curve's two constants, every division rounded down; and how far its books may stand above what the curve holds, for every trade leaves a few
// billionths behind.
var (
	blumSale, blumGoal, blumDust = big.NewInt(800_000_000_000_000_000), big.NewInt(1_500_000_000_000), big.NewInt(1_000_000)
	e9, e18                      = ten(9), ten(18)
	blumT2                       = div(mul(div(mul(big.NewInt(444444444444444444), mul(blumGoal, e9)), e18), mul(blumSale, e9)), e18)
	blumT3                       = div(mul(big.NewInt(333333333333333333), mul(blumSale, e9)), e18)
)

func mul(x, y *big.Int) *big.Int  { return new(big.Int).Mul(x, y) }
func div(x, y *big.Int) *big.Int  { return new(big.Int).Quo(x, y) }
func plus(x, y *big.Int) *big.Int { return new(big.Int).Add(x, y) }

// blumHolds is what Blum's curve holds with so many coins out: what they would all bring back, without its fee.
func blumHolds(sold *big.Int) *big.Int {
	left, out := mul(new(big.Int).Sub(blumSale, sold), e9), mul(sold, e9)
	x := div(mul(out, div(mul(blumT2, e18), plus(blumT3, left))), e18)
	return div(div(mul(x, e18), plus(plus(blumT3, out), left)), e9)
}

func (k *constants) topblast2(at string, a *Account, launcher string) *launch {
	s := a.Data.Read()
	made, maker, paid, salt, own := s.Addr(), s.Addr(), s.Addr(), s.Uint(64), s.Ref().Read()
	s.End()
	own.Addr()
	coin, again, place := own.Addr(), own.Addr(), own.Ref().Read()
	own.End()
	wallet := place.Addr()
	place.Addr()
	place.Addr()
	now := place.Ref().Read()
	raised, most := now.Coins(), now.Coins()
	now.Coins()
	now.Coins()
	now.Coins()
	if made != launcher || again != launcher || paid != nobodys || coin == none || wallet == none || cell.AddressOf(a.Code, new(cell.Builder).Addr(made).Addr(maker).Addr(paid).Uint(salt, 64).Cell()) != at {
		return nil
	}
	return &launch{pad: "topblast2", open: !now.Bit() && raised.Cmp(most) < 0, coin: coin, wallet: wallet}
}

func (k *constants) meridian(at string, a *Account) *launch {
	s := a.Data.Read()
	state, sold := s.Uint(8), s.Coins()
	s.Coins()
	wallet, coin, terms, fees, pool := s.Addr(), s.Addr(), s.Ref(), s.Ref(), s.Ref()
	t := terms.Read()
	s.End()
	t.Coins()
	sale, forPool, who := t.Coins(), t.Coins(), t.Ref().Read()
	who.Addr()
	if who.Addr() != k.MeridianFactory || coin == none || wallet == none || cell.AddressOf(a.Code, new(cell.Builder).Uint(0, 20).Ref(terms).Ref(fees).Ref(pool).Cell()) != at {
		return nil
	}
	return &launch{pad: "meridian", open: state == 2 && sold.Cmp(sale) < 0, coin: coin, wallet: wallet, rest: plus(new(big.Int).Sub(sale, sold), forPool)}
}

// madeBy: a coin of TopBlast V2's was made by the contract that sells it, and born with that address in it. Its own address follows from its account as it is and from that one contract, no other.
func madeBy(master string, coin *Account, at string) bool {
	s := coin.Data.Read()
	s.Coins()
	s.Addr()
	about, wallet := s.Ref(), s.Ref()
	s.End()
	return cell.AddressOf(coin.Code, new(cell.Builder).Uint(0, 4).Addr(at).Ref(about).Ref(wallet).Cell()) == master
}

// madeOnce: all of a coin of Meridian's was made once, and nobody is left who could make more.
func (k *constants) madeOnce(coin *Account) bool {
	s := coin.Data.Read()
	s.Coins()
	return coin.Code.HexHash() == k.MeridianCoin && s.Addr() == none
}

// What a trade is called: a purchase, a sale.
var launchOps = map[string][2]uint64{"x1000": {0x94826557, 0xb7459e2c}, "stonks": {0xcc1a97ae, 0xcc1a97af}, "moon": {0x29d1f1c1, 0x595f07bc}, "blum": {0xaf750d34, 0x742b36d8}}

const (
	opTB2Buy, opTB2Sell           = 0x42555921, 0x53454c4c
	opMeridianBuy, opMeridianSell = 0x19a8dab7, 0x5e11da7a

	otherLaunch = "not a launch of this launchpad's own making"
	launchOver  = "the launch is over"
)

func isLaunchSale(op uint64) bool {
	for _, x := range launchOps {
		if op == x[1] {
			return true
		}
	}
	return false
}

// launched reads a trade with the coin's own contract, still selling: a purchase is told to it, a sale to the person's own wallet of the coin.
func (c *checker) launched(op uint64, s *cell.Slice, query uint64, to string, value *big.Int) shape {
	coin := c.ask.Master
	l := c.launchOf(coin, c.account(coin))
	need(l != nil && l.coin == "", otherLaunch)
	need(l.open, launchOver)
	x := shape{exchange: "launchpad", venue: "curve-" + l.pad, query: query, runs: []string{coin}}
	if c.ask.Sell {
		need(op == launchOps[l.pad][1], otherOp)
		x.runs = []string{to, coin}
	} else {
		need(op == launchOps[l.pad][0], otherOp)
	}
	// moon.cx and Blum are not told what a purchase spends: all that came, less what their contract keeps for its work
	if kept := map[string]int64{"moon": c.MoonWork, "blum": c.BlumWork}[l.pad]; c.buys() && kept > 0 {
		x.in = new(big.Int).Sub(value, big.NewInt(kept))
	} else {
		x.in = s.Coins()
	}
	if l.pad == "moon" && c.ask.Sell { // (a sale is a burn that says so and names its least amount; without that word the coins would be gone for nothing)
		c.mine(s.Addr())
		word := s.Maybe()
		need(word != nil, "a burn, not a sale")
		w := word.Read()
		need(w.Uint(32) == 0xb97a94b7, "a burn, not a sale")
		x.min = w.Coins()
		w.End()
	} else {
		if l.pad == "stonks" && c.ask.Sell {
			c.mine(s.Addr())
		}
		x.min = s.Coins()
		switch l.pad {
		case "x1000":
			c.mine(s.Addr())
			need(s.Uint(2) == 0, own)
		case "blum":
			if c.buys() {
				c.mine(s.Addr())
			}
			nothing(s.Maybe())
		}
	}
	s.End()
	if l.before && c.ask.Sell { // (what arrives is the launchpad's share less)
		share := times(x.min, c.StonksFeeBps)
		x.min = new(big.Int).Sub(x.min, share.Quo(share, big.NewInt(10_000)))
	}
	return x
}

// beside reads a trade with a contract that sells the coin beside it (TopBlast V2, Meridian). Its address comes with the message and is worth nothing until it is proven, from both sides:
//
//   - the contract: its address follows from the launchpad's code and the terms that launch was born with, it still sells, it names this coin, and its wallet of it is the one the coin names
//   - the coin: TopBlast V2: its own address follows from that contract's and from no other. Meridian: nobody can make more of it, and every coin that is not sold yet lies in that contract's wallet
//
// paid is the message's GRAM, or the coins sent.
func (c *checker) beside(op uint64, s *cell.Slice, query uint64, at string, paid *big.Int) shape {
	coin, pad := c.ask.Master, "meridian"
	if op == opTB2Buy || op == opTB2Sell {
		pad = "topblast2"
	}
	l := c.launchOf(at, c.account(at))
	wallet, made := c.walletOf(coin, at), c.account(coin)
	need(l != nil && l.pad == pad && l.coin == coin && l.wallet == wallet, otherLaunch)
	const others = "a launch that is not this coin's"
	if pad == "topblast2" {
		need(madeBy(coin, made, at), others)
	} else {
		need(c.madeOnce(made), others)
		held, err := c.reads.Held(c.ctx, wallet)
		unread(err)
		need(held != nil && held.Cmp(l.rest) >= 0, others)
	}
	need(l.open, launchOver)
	ops := map[string][2]uint64{"topblast2": {opTB2Buy, opTB2Sell}, "meridian": {opMeridianBuy, opMeridianSell}}[pad]
	need(op == ops[0] && c.buys() || op == ops[1] && c.ask.Sell, otherOp)
	x := shape{exchange: "launchpad", venue: "curve-" + pad, in: paid, query: query, runs: []string{at, coin}}
	switch {
	case pad == "topblast2" && c.ask.Sell: // (its word for a sale repeats the message's number)
		need(s.Uint(64) == query, "another number in it")
	case pad == "topblast2": // (it is not told what a purchase spends either)
		x.in = new(big.Int).Sub(paid, big.NewInt(c.TB2Work))
	case c.buys():
		x.in = s.Coins()
	}
	x.min = s.Coins()
	if pad == "meridian" {
		c.mine(s.Addr())
		nothing(s.Maybe())
		nothing(s.Maybe())
	}
	s.End()
	return x
}

// Unlocked is a request that opens a wallet with coins from Blum's launchpad, and passed.
type Unlocked struct {
	Message Message
	// At is the wallet it opens.
	At      string
	Gas     *big.Int
	QueryID uint64
}

// Unlock checks such a request. The coins Blum's curve gave somebody can be passed on to nobody, an exchange neither, until their owner says once that they may, and that only after the coin is listed. So it has to be
// exactly one message, to the person's own wallet of the coin, which holds coins and is still locked, with the known GRAM along, the one known operation in it and a number, nothing else.
//
// Of the ask only Wallet, Master and Now are looked at.
func Unlock(ctx context.Context, q Request, ask Ask, reads Reads) (res *Unlocked, err error) {
	defer told(&err)
	defer cell.Catch(&err)
	c := newChecker(ctx, ask, reads)
	need(isRaw(ask.Wallet) && isRaw(ask.Master) && ask.Wallet != ask.Master, "asked wrongly")
	c.envelope(q)
	need(len(q.Messages) == 1, "the number of messages")
	m := q.Messages[0]
	need(!m.Unknown && m.Payload != "", "a message of another form")
	at, op := c.lock()
	need(at != "", "there is nothing to unlock")
	to, bounce := cell.Friendly(m.Address)
	s := payloadOf(m.Payload).Read()
	need(to == at && bounce, "not the visitor's own wallet of the coin")
	need(m.Amount == strconv.FormatInt(c.UnlockGas, 10), "another amount")
	need(s.Uint(32) == op, otherOp)
	query := s.Uint(64)
	s.End()
	return &Unlocked{Message: m, At: at, Gas: big.NewInt(c.UnlockGas), QueryID: query}, nil
}

// lock looks at the person's own wallet of the coin: where it is and the operation that opens it; "" when there is nothing to open.
func (c *checker) lock() (at string, op uint64) {
	master := c.look(c.ask.Master)
	if master == nil {
		return "", 0
	}
	first := master.Code.HexHash() == c.BlumFirst
	if !first && !c.BlumCodes[master.Code.HexHash()] {
		return "", 0
	}
	s := master.Data.Read()
	s.Coins()
	listed, code := false, c.BlumWallet
	if op = 0xf0fd50bb; first {
		code, op = c.BlumFirstWallet, 0x9d65e47a
		s.Addr()
		s.Ref()
		s.Ref()
		s.Skip(32)
		s.Coins()
		s.Coins()
		s.Addr()
		t := s.Ref().Read()
		t.Coins()
		t.Coins()
		t.Addr()
		t.Addr()
		t.Skip(32)
		listed = !t.Bit()
	} else {
		listed = s.Uint(2) == 2
	}
	if !listed {
		return "", 0
	}
	at = c.named(c.ask.Master, c.ask.Wallet)
	if at == "" {
		return "", 0
	}
	w := c.look(at)
	if w == nil || w.Code.HexHash() != code {
		return "", 0
	}
	x := w.Data.Read()
	var state uint64
	if first {
		state = x.Uint(4)
	}
	held, owner, coin, open := x.Coins(), x.Addr(), x.Addr(), state == 1
	if !first {
		open = x.Bit()
	}
	x.End()
	need(owner == c.ask.Wallet && coin == c.ask.Master, "not the visitor's own wallet of the coin")
	if open || held.Sign() <= 0 {
		return "", 0
	}
	return at, op
}
