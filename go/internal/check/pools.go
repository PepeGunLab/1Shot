package check

import (
	"math/big"
	"strings"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// Addresses that follow from a rule: the same code and the same first state always stand at the same place.

// dedustAsset names a coin the way DeDust's factory does.
func dedustAsset(b *cell.Builder, coin string) *cell.Builder {
	if coin == gram {
		return b.Uint(0, 4)
	}
	return b.Uint(1, 4).Place(coin)
}

func (k *constants) dedustVault(coin string) string {
	return cell.AddressOf(k.DedustInit.Cell, dedustAsset(new(cell.Builder).Addr(k.DedustFactory).Uint(1, 8), coin).Cell())
}

func (k *constants) dedustPool(stable bool, x, y string) string {
	return cell.AddressOf(k.DedustInit.Cell, dedustAsset(dedustAsset(new(cell.Builder).Addr(k.DedustFactory).Uint(2, 8).Bit(stable), x), y).Cell())
}

// isDedustPool: one of the four pools two coins can have there, either kind, either order.
func (k *constants) isDedustPool(pool, x, y string) bool {
	return pool == k.dedustPool(false, x, y) || pool == k.dedustPool(false, y, x) || pool == k.dedustPool(true, x, y) || pool == k.dedustPool(true, y, x)
}

func coffeeAsset(b *cell.Builder, coin string) *cell.Builder {
	if coin == gram {
		return b.Uint(0, 2)
	}
	return b.Uint(1, 2).Place(coin)
}

func (k *constants) coffeeVault(coin string) string {
	return cell.AddressOf(k.CoffeeInit.Cell, coffeeAsset(new(cell.Builder).Addr(k.CoffeeFactory).Uint(0, 2), coin).Cell())
}

func (k *constants) coffeePool(coin string) string {
	return cell.AddressOf(k.CoffeeInit.Cell, coffeeAsset(coffeeAsset(new(cell.Builder).Addr(k.CoffeeFactory).Uint(1, 2), gram), coin).Uint(0, 4).Cell())
}

// stonfiPool is the pool of two coins on a router of STON.fi, by the router's own rule from its wallets of the two: a fee of 20 + 10 basis points, nothing paid in yet, the wallet whose cell has the larger
// hash first.
func (k *constants) stonfiPool(router, w0, w1 string) string {
	hash := func(a string) string { return new(cell.Builder).Addr(a).Cell().HexHash() }
	if hash(w0) < hash(w1) {
		w0, w1 = w1, w0
	}
	first := new(cell.Builder).Addr(router).Addr(w0).Addr(w1).Ref(k.SfLp[0].Cell).Ref(k.SfLp[1].Cell).Cell()
	return cell.AddressOf(k.SfPool.Cell, new(cell.Builder).Uint(0, 23).Uint(20, 16).Uint(10, 16).Ref(first).Cell())
}

// Pools proven from their accounts. An address that follows from a known code and an empty first state says that what the account holds now was paid in, not written in.

const (
	otherCode    = "an unknown pool code"
	otherCoins   = "a pool of other coins"
	otherAddress = "a pool at an address of its own making"
	otherWallet  = "a pool with a wallet that is not the coin's"
	otherOwner   = "a pool under an unknown controller"
	closed       = "a pool that does not trade"
)

// sides are the reserves of a pool for one who pays a coin in.
type sides struct {
	in, out *big.Int
	feeBps  uint64
}

// gives is what comes out of it now for so much paid in.
func (x sides) gives(amount *big.Int) *big.Int {
	need(x.feeBps <= 10_000, "a pool that keeps more than all")
	if x.in.Sign() <= 0 || x.out.Sign() <= 0 {
		return new(big.Int)
	}
	paid := times(amount, 10_000-int64(x.feeBps))
	all := times(x.in, 10_000)
	return new(big.Int).Quo(new(big.Int).Mul(x.out, paid), all.Add(all, paid))
}

// cpmm is a constant-product pool of DeDust: its two coins and what it holds of each, in its own order.
type cpmm struct {
	x, y   string
	rx, ry *big.Int
	fee    uint64
}

// sides are the pool's for one who pays `pays` in and wants `gets`.
func (p cpmm) sides(pays, gets string) sides {
	need(p.x == pays && p.y == gets || p.x == gets && p.y == pays, otherCoins)
	if p.x == pays {
		return sides{p.rx, p.ry, p.fee}
	}
	return sides{p.ry, p.rx, p.fee}
}

// cpmm proves such a pool.
func (c *checker) cpmm(pool string) cpmm {
	a := c.account(pool)
	need(c.CpmmCodes[a.Code.HexHash()], otherCode)
	s := a.Data.Read()
	terms := s.Ref()
	s.Ref()
	extra := s.Ref().Read()
	owner, wallets := extra.Addr(), extra.Maybe()
	need(c.CpmmControllers[owner], otherOwner)
	first := new(cell.Builder).Ref(terms).Ref(new(cell.Builder).Uint(0, 26).Cell()).Ref(new(cell.Builder).Addr(owner).Uint(0, 3).Cell()).Uint(0, 17).Cell()
	need(cell.AddressOf(a.Code, first) == pool, otherAddress)
	s.Maybe()
	need(s.Uint(2) == 2, closed)
	s.Bit()
	need(s.Bit(), closed)
	s.Coins()
	rx, ry := s.Coins(), s.Coins()
	t := terms.Read()
	x, y := t.Addr(), t.Addr()
	t.Addr()
	fee := t.Uint(16)
	for _, coin := range []string{x, y} {
		if coin == gram {
			continue
		}
		_, key, _ := strings.Cut(coin, ":")
		need(wallets != nil, otherWallet)
		w := cell.LookUp(wallets, key)
		need(w != nil, otherWallet)
		need(w.Addr() == c.walletOf(coin, pool), otherWallet)
	}
	return cpmm{x, y, rx, ry, fee}
}

// moon proves a constant-product pool of moon.cx for GRAM and the coin.
func (c *checker) moon(pool string) {
	a := c.account(pool)
	need(a.Code.HexHash() == c.MoonCode, otherCode)
	s := a.Data.Read()
	factory, gramWallet, coinWallet, fee := s.Addr(), s.Addr(), s.Addr(), s.Uint(8)
	s.Uint(8)
	s.Coins()
	s.Ref()
	s.Ref()
	s.Ref()
	masters := s.Ref()
	m := masters.Read()
	need(factory == c.MoonFactory && gramWallet == none && m.Addr() == gram && m.Addr() == c.ask.Master, otherCoins)
	at := func(fee uint64) bool {
		return cell.AddressOf(a.Code, new(cell.Builder).Addr(c.MoonFactory).Ref(masters).Uint(fee, 8).Cell()) == pool
	}
	found := at(fee) // (its owner may have changed the fee since; then it was another one)
	for f := uint64(0); f < 256 && !found; f++ {
		found = at(f)
	}
	need(found, otherAddress)
	need(coinWallet == c.walletOf(c.ask.Master, pool), otherWallet)
}

// moonRange proves a range of moon.cx: its pool is the factory's for GRAM and this coin (there is one for each step), its own address follows from that pool and its number.
func (c *checker) moonRange(pool string) {
	a := c.account(pool)
	need(a.Code.HexHash() == c.RangeCode, otherCode)
	s := a.Data.Read()
	of, number, gramWallet, coinWallet := s.Addr(), s.Uint(16), s.Addr(), s.Addr()
	found := false
	for _, step := range c.RangeSteps {
		found = found || cell.AddressOf(c.RangePool.Cell, new(cell.Builder).Addr(c.RangeFactory).Addr(gram).Addr(c.ask.Master).Uint(step, 16).Cell()) == of
	}
	need(gramWallet == none && found, otherCoins)
	found = false
	for _, code := range c.RangeBorn {
		found = found || cell.AddressOf(code.Cell, new(cell.Builder).Addr(of).Uint(number, 16).Cell()) == pool
	}
	need(found, otherAddress)
	need(coinWallet == c.walletOf(c.ask.Master, pool), otherWallet)
}

// bidask proves a pool of BidAsk by its code, its owner and what it really holds: its address does not follow from a rule.
func (c *checker) bidask(pool string, damm bool) {
	a, code, trades := c.account(pool), c.BidaskDLMM, uint64(1)
	if damm {
		code, trades = c.BidaskDAMM, 0
	}
	need(a.Code.HexHash() == code, otherCode)
	s := a.Data.Read()
	need(s.Uint(16) == trades, closed)
	claimed, t := s.Coins(), s.Ref().Read()
	need(t.Addr() == c.BidaskAdmin, otherOwner)
	if !damm {
		t.Skip(16 + 96 + 32 + 32 + 16)
	}
	w := t.Addr()
	need(w != none, otherCoins)
	need(t.Addr() == "0:"+strings.Repeat("0", 64) && w == c.walletOf(c.ask.Master, pool), otherCoins)
	held, err := c.reads.Held(c.ctx, w)
	unread(err)
	need(held != nil && held.Cmp(claimed) >= 0, "a pool that holds less than it says")
}

// sidesOf reads a pool of a route. on: the router of STON.fi it belongs to.
func (c *checker) sidesOf(kind, pool, pays, gets, on string) sides {
	if kind == hubCPMM {
		return c.cpmm(pool).sides(pays, gets)
	}
	a := c.account(pool)
	s := a.Data.Read()
	if kind == hubDeDust { // (its address was derived, or is pinned)
		t := s.Ref().Read()
		need(t.Addr() == c.DedustFactory, otherCode)
		t.Skip(8)
		need(!t.Bit(), "an unknown kind of pool")
		first := gram
		if t.Uint(4) != 0 {
			first = t.Place()
		}
		s.Skip(16)
		fee := s.Uint(16)
		s.Coins()
		r0, r1 := s.Coins(), s.Coins()
		if pays == first {
			return sides{r0, r1, fee}
		}
		return sides{r1, r0, fee}
	}
	// STON.fi: closed or not, both reserves, … the two fees, and in a cell of its own the router and its wallets of the two coins: the address was derived from these
	need(a.Code.HexHash() == c.SfPool.HexHash(), otherCode)
	need(!s.Bit(), closed)
	r0, r1 := s.Coins(), s.Coins()
	s.Coins()
	s.Coins()
	s.Coins()
	s.Addr()
	fee := s.Uint(16) + s.Uint(16)
	t := s.Ref().Read()
	s.End()
	need(t.Addr() == on, "a pool of another router")
	w0, w1 := t.Addr(), t.Addr()
	wallet := func(coin string) string {
		if coin != gram {
			return c.walletOf(coin, on)
		}
		r := c.stonfiRouter(func(r *router) bool { return r.address == on })
		need(r != nil, "a pool of another router")
		return r.gram
	}
	in, out := wallet(pays), wallet(gets)
	need(w0 == in && w1 == out || w0 == out && w1 == in, otherCoins)
	if w0 == in {
		return sides{r0, r1, fee}
	}
	return sides{r1, r0, fee}
}

func (k *constants) stonfiRouter(is func(*router) bool) *router {
	for i := range k.StonfiRouters {
		if is(&k.StonfiRouters[i]) {
			return &k.StonfiRouters[i]
		}
	}
	return nil
}

// canArrive judges the two steps of a route by the pools as they are now: the first one must not ask for far less than it gives, and the second must be able to give its own least from that. A route that would
// surely stop halfway, or that leads through a pool too small for the amount, is refused.
func (c *checker) canArrive(x shape) {
	h, coin := x.hub, c.ask.Master
	gramSide := func(pays, gets string) sides { return c.sidesOf(h.kind, h.gramPool, pays, gets, c.SfHubRouter) }
	coinSide := func(pays, gets string) sides { return c.sidesOf(h.kind, h.coinPool, pays, gets, h.router) }
	var one, two sides
	if c.ask.Sell {
		one, two = coinSide(coin, h.coin), gramSide(h.coin, gram)
	} else {
		one, two = gramSide(gram, h.coin), coinSide(h.coin, coin)
	}
	left := 10_000 - c.ask.SlippageBps - stepTolerance
	need(h.min.Sign() > 0 && (left <= 0 || times(h.min, 10_000).Cmp(times(one.gives(x.in), left)) >= 0), "the first step of the route could give far less than now")
	need(left <= 0 || times(two.gives(h.min), 10_000).Cmp(times(x.min, left)) >= 0, "the route could not arrive with what its first step may give")
}
