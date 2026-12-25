package check

import (
	"encoding/hex"
	"math/big"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

// shape is one swap message, read: what goes in, what must come out, where it runs.
type shape struct {
	exchange, venue, pool string
	in, min               *big.Int
	query, deadline       uint64
	hub                   *hub
	runs                  []string
	fwd                   *big.Int // a sale: the GRAM handed on with the coins
	carry                 *carry   // another one than its venue's
	along                 *big.Int // a route through two routers: the GRAM of it handed on to the second
}

// hub is the middle of a route: the coin, the pinned pool on its GRAM side, the pool on the coin's side, the first step's least amount.
type hub struct {
	coin, kind, gramPool, coinPool string
	min                            *big.Int
	router                         string // STON.fi: the one of the coin's pool
}

const (
	otherOp    = "an unknown operation"
	otherStep  = "an unknown kind of step"
	otherHub   = "a route through an unknown coin"
	otherOut   = "another coin would come out"
	noPayload  = "no payload"
	noPool     = "no pool"
	otherPlace = "an unknown destination"
)

// hubOf finds the coin whose pinned pool of this kind it is; the coin itself is no hub of its own.
func (c *checker) hubOf(kind, pool string) string {
	for _, h := range c.Hubs {
		for _, p := range h.pools {
			if h.coin != c.ask.Master && p[0] == kind && p[1] == pool {
				return h.coin
			}
		}
	}
	refuse(otherHub)
	return ""
}

func (c *checker) buys() bool { return !c.ask.Sell }

// dedust reads a swap in DeDust's older pools: pool, kind, least, next step; and in a cell of its own deadline, recipient, referral, payloads.
func (c *checker) dedust(s *cell.Slice, vault string, in *big.Int, query uint64) shape {
	type step struct {
		pool string
		min  *big.Int
	}
	pool := s.Addr()
	need(pool != none, noPool)
	wanted, least := s.Bit(), s.Coins()
	next, p := s.Maybe(), s.Ref().Read()
	steps := []step{{pool, least}}
	if next != nil {
		n := next.Read()
		pool = n.Addr()
		need(pool != none, noPool)
		need(!n.Bit(), otherStep)
		steps = append(steps, step{pool, n.Coins()})
		nothing(n.Maybe())
		n.End()
	}
	need(!wanted || c.ask.Sell && next == nil, otherStep)
	deadline, to := p.Uint(32), p.Addr()
	if to != none || next != nil { // (a single swap that names nobody pays the one who asked: the vault's rule)
		c.mine(to)
	}
	nobody(p.Addr())
	nothing(p.Maybe())
	nothing(p.Maybe())
	p.End()
	s.End()

	x := shape{exchange: "dedust", venue: "dedust-v2", pool: steps[0].pool, in: in, min: steps[len(steps)-1].min, query: query, deadline: deadline}
	if len(steps) == 1 {
		need(c.isDedustPool(x.pool, gram, c.ask.Master), otherCoins)
		x.runs = []string{vault, x.pool}
		return x
	}
	gramSide, coinSide := steps[0].pool, steps[1].pool
	if c.ask.Sell {
		gramSide, coinSide = coinSide, gramSide
	}
	mid := c.hubOf(hubDeDust, gramSide)
	need(c.isDedustPool(coinSide, mid, c.ask.Master), otherCoins)
	x.venue, x.runs = "route", []string{vault, gramSide, coinSide}
	x.hub = &hub{coin: mid, kind: hubDeDust, gramPool: gramSide, coinPool: coinSide, min: steps[0].min}
	return x
}

// coffee reads a swap at swap.coffee: pool, least, next step; and in a cell of its own deadline, recipient, referral, payload.
func (c *checker) coffee(s *cell.Slice, vault string, in *big.Int, query uint64) shape {
	pool := c.coffeePool(c.ask.Master)
	need("0:"+hex.EncodeToString(s.Bytes(32)) == pool, otherCoins)
	least := s.Coins()
	nothing(s.Maybe())
	p := s.Ref().Read()
	deadline := p.Uint(32)
	c.mine(p.Addr())
	nobody(p.Addr())
	nothing(p.Maybe())
	p.End()
	s.End()
	return shape{exchange: "coffee", venue: "coffee", pool: pool, in: in, min: least, query: query, deadline: deadline, runs: []string{vault, pool}}
}

// stonfiOld reads a swap at the first router of STON.fi. out: the router's wallet of what is to come out.
func (c *checker) stonfiOld(s *cell.Slice, r *router, out string, in *big.Int, query uint64) shape {
	need(s.Uint(32) == 0x25938561, otherOp)
	need(s.Addr() == out, otherOut)
	least := s.Coins()
	c.mine(s.Addr())
	need(!s.Bit(), own)
	s.End()
	return shape{exchange: "stonfi", venue: r.venue, in: in, min: least, query: query, runs: []string{r.address}}
}

// stonfiSwap is one swap of STON.fi's newer language: the refund and the change go to the person, the result to `to`, with `next` along.
type stonfiSwap struct {
	out, to          string
	deadline         uint64
	min, along, back *big.Int
	next             *cell.Cell
}

func (c *checker) stonfiSwap(s *cell.Slice) (x stonfiSwap) {
	need(s.Uint(32) == 0x6664de2a, otherOp)
	x.out = s.Addr()
	c.mine(s.Addr())
	c.mine(s.Addr())
	x.deadline = s.Uint(64)
	t := s.Ref().Read()
	x.min, x.to, x.along = t.Coins(), t.Addr(), t.Coins()
	x.next = t.Maybe()
	x.back = t.Coins()
	nothing(t.Maybe())
	t.Skip(16)
	nobody(t.Addr())
	t.End()
	s.End()
	return x
}

// stonfi reads a swap at one of STON.fi's newer routers, or a route through two of them.
func (c *checker) stonfi(s *cell.Slice, r *router, in *big.Int, query uint64) shape {
	first, coin := c.stonfiSwap(s), c.ask.Master
	x := shape{exchange: "stonfi", venue: r.venue, in: in, min: first.min, query: query, deadline: first.deadline, runs: []string{r.address}}
	if first.next == nil {
		out := r.gram
		if c.buys() {
			out = c.walletOf(coin, r.address)
		}
		need(first.out == out, otherOut)
		c.mine(first.to)
		need(first.along.Sign() == 0 && first.back.Sign() == 0, own)
		if w, ok := c.CarryCurves[r.place]; ok {
			x.carry = &w
		}
		return x
	}
	// the first swap pays another router, and tells it the second one: GRAM and the coin in the middle on the pinned router, that coin and this one on any
	mid, gramPool := "", ""
	for _, h := range c.Hubs {
		for _, p := range h.pools {
			if mid == "" && h.coin != coin && p[0] == hubSTONfi {
				mid, gramPool = h.coin, p[1]
			}
		}
	}
	need(mid != "", otherHub)
	second := c.stonfiSwap(first.next.Read())
	pinned, farAt := first.to, r.address
	if c.buys() {
		pinned, farAt = farAt, pinned
	}
	far := c.stonfiRouter(func(q *router) bool { return q.venue != "stonfi-v1" && q.address == farAt })
	need(far != nil && pinned == c.SfHubRouter, "a route through an unknown pool")
	midHere, coinHere := c.walletOf(mid, far.address), c.walletOf(coin, far.address)
	if c.buys() {
		need(first.out == c.walletOf(mid, c.SfHubRouter) && second.out == coinHere, otherOut)
	} else {
		pin := c.stonfiRouter(func(q *router) bool { return q.address == c.SfHubRouter })
		need(first.out == midHere && second.out == pin.gram, otherOut)
	}
	c.mine(second.to)
	nothing(second.next)
	upTo := func(v *big.Int, most int64) bool { return v.Cmp(big.NewInt(most)) <= 0 }
	need(upTo(first.along, c.MaxGas) && upTo(first.back, c.MaxNote) && upTo(second.along, c.MaxNote) && upTo(second.back, c.MaxNote), "an amount that does not add up")
	need(enough(first.along, c.CarryOn), "too little GRAM for the exchange's work")
	coinPool := c.stonfiPool(far.address, midHere, coinHere)
	x.venue, x.pool, x.min, x.deadline, x.along = "route", coinPool, second.min, min(first.deadline, second.deadline), first.along
	x.runs = []string{r.address, c.SfHubRouter, gramPool, coinPool}
	if c.buys() {
		x.pool, x.runs[1] = gramPool, far.address
	}
	x.hub = &hub{coin: mid, kind: hubSTONfi, gramPool: gramPool, coinPool: coinPool, min: first.min, router: far.address}
	return x
}

func (c *checker) tonco(s *cell.Slice, r *router, out string, in *big.Int, query uint64) shape {
	need(s.Uint(32) == 0xa7fb58f8, otherOp)
	need(s.Addr() == out, otherOut)
	s.Skip(160) // (the price limit: a second guard beside the least amount)
	least := s.Coins()
	c.mine(s.Addr())
	more := s.Maybe()
	if more != nil {
		t := more.Read()
		c.mine(t.Addr())
		for i := 0; i < 2; i++ {
			need(t.Coins().Sign() == 0, "a payload of its own")
			nothing(t.Maybe())
		}
		c.mine(t.Addr())
		t.End()
	}
	if r.venue == "tonco-v2" {
		need(!s.Bit(), own)
	} else {
		nothing(more)
	}
	s.End()
	return shape{exchange: "tonco", venue: r.venue, in: in, min: least, query: query, runs: []string{r.address}}
}

// dedustNew reads a swap in DeDust's constant-product pools: what is asked of them, and whom the result, a refund and the change go to.
func (c *checker) dedustNew(s *cell.Slice, at string, in *big.Int, query uint64) shape {
	w, o := s.Ref().Read(), s.Ref().Read()
	s.End()
	for i := 0; i < 2; i++ {
		c.mine(o.Addr())
		o.Coins()
		nothing(o.Maybe())
		need(!o.Bit(), "a payload of its own")
	}
	c.mine(o.Addr())
	o.End()
	need(w.Uint(32) == 0xc442500f, otherOp)
	least, deadline, next := w.Coins(), w.Uint(40), w.Maybe()
	need(!w.Bit() && !w.Bit(), own)
	w.End()
	x := shape{exchange: "dedust", venue: "dedust-cpmm-v2", pool: at, in: in, min: least, query: query, deadline: deadline, runs: []string{at}}
	here, coin := c.cpmm(at), c.ask.Master
	if next == nil {
		here.sides(gram, coin)
		return x
	}
	n := next.Read()
	then := n.Addr()
	need(then != none, noPool)
	least2, deadline2 := n.Coins(), n.Uint(40)
	nothing(n.Maybe())
	n.End()
	gramPool, coinPool := at, then
	if c.ask.Sell {
		gramPool, coinPool = then, at
	}
	mid, there := c.hubOf(hubCPMM, gramPool), c.cpmm(then)
	if c.ask.Sell {
		here, there = there, here
	}
	here.sides(gram, mid)
	there.sides(mid, coin)
	x.venue, x.min, x.deadline, x.runs = "route", least2, min(deadline, deadline2), []string{at, then}
	x.hub = &hub{coin: mid, kind: hubCPMM, gramPool: gramPool, coinPool: coinPool, min: least}
	return x
}

func (c *checker) moonSwap(s *cell.Slice, ranged bool, at string, in *big.Int, query uint64) shape {
	c.mine(s.Addr())
	x := shape{exchange: "moon", venue: "moon-cpmm", pool: at, in: in, query: query, runs: []string{at}}
	if ranged {
		x.venue = "moon-clmm"
		s.Skip(256) // (the price limit: a second guard beside the least amount)
	}
	x.min = s.Coins()
	nothing(s.Maybe())
	nothing(s.Maybe())
	s.End()
	if ranged {
		c.moonRange(at)
	} else {
		c.moon(at)
	}
	return x
}

func (c *checker) bidaskSwap(s *cell.Slice, damm bool, at string, in *big.Int, query uint64) shape {
	x := shape{exchange: "bidask", venue: "bidask-dlmm", pool: at, in: in, query: query, runs: []string{at}}
	const otherKind = "an unknown kind of swap"
	c.mine(s.Addr())
	if damm {
		x.venue = "bidask-damm"
		x.min = s.Coins()
		c.mine(s.Addr())
		need(s.Coins().Sign() == 0, otherKind)
		nothing(s.Maybe())
	} else {
		need(!s.Bit(), "a part of it could be left behind")
		x.min = s.Coins()
		need(s.Coins().Sign() == 0, otherKind)
		more := s.Maybe()
		need(more != nil, "no refund address")
		t := more.Read()
		c.mine(t.Addr())
		nobody(t.Addr())
		t.End()
	}
	nothing(s.Maybe())
	nothing(s.Maybe())
	s.End()
	c.bidask(at, damm)
	return x
}

// atPool reads a message to a pool that takes swaps by itself. ops: what a swap is called there.
func (c *checker) atPool(op uint64, cpmm uint64, s *cell.Slice, at string, in *big.Int, query uint64) shape {
	switch op {
	case cpmm:
		return c.dedustNew(s, at, in, query)
	case 0xfa45056b, 0xd151210f:
		return c.moonSwap(s, op == 0xd151210f, at, in, query)
	case 0xc09da84e, 0xdd79732c:
		return c.bidaskSwap(s, op == 0xdd79732c, at, in, query)
	}
	refuse(otherPlace)
	return shape{}
}

// bought reads a purchase: GRAM to an exchange, a pool or a launch.
func (c *checker) bought(to string, value *big.Int, body *cell.Cell) shape {
	s := body.Read()
	op, query, coin := s.Uint(32), s.Uint(64), c.ask.Master
	if to == coin {
		return c.launched(op, s, query, to, value)
	}
	if op == opTB2Buy || op == opMeridianBuy {
		return c.beside(op, s, query, to, value)
	}
	if to == c.dedustVault(gram) {
		need(op == 0xea06185d, otherOp)
		in := s.Coins()
		return c.dedust(s, to, in, query)
	}
	if to == c.coffeeVault(gram) {
		need(op == 0xc0ffee00, otherOp)
		in := s.Coins()
		return c.coffee(s, to, in, query)
	}
	r := c.stonfiRouter(func(r *router) bool { return r.gram == to })
	if r != nil && r.venue == "stonfi-v1" {
		need(op == 0x0f8a7ea5, otherOp)
		in := s.Coins()
		need(s.Addr() == r.address, "another destination")
		nobody(s.Addr())
		nothing(s.Maybe())
		s.Coins()
		need(s.Bit(), noPayload)
		p := s.Ref()
		s.End()
		out := c.walletOf(coin, r.address)
		return c.stonfiOld(p.Read(), r, out, in, query)
	}
	tonco := r == nil
	for i := range c.Tonco {
		if r == nil && c.Tonco[i].gram == to {
			r = &c.Tonco[i]
		}
	}
	if r != nil {
		need(op == 0x01f3835d, otherOp)
		in := s.Coins()
		c.mine(s.Addr())
		need(s.Bit(), noPayload)
		p := s.Ref()
		s.End()
		if !tonco {
			return c.stonfi(p.Read(), r, in, query)
		}
		out := c.walletOf(coin, r.address)
		return c.tonco(p.Read(), r, out, in, query)
	}
	in := s.Coins()
	return c.atPool(op, 0xa5a7cbf8, s, to, in, query)
}

// sold reads a sale: the coins leave from the person's own wallet of the coin, as the coin itself names it.
func (c *checker) sold(to string, value *big.Int, body *cell.Cell) (x shape) {
	coin := c.ask.Master
	need(to == c.walletOf(coin, c.ask.Wallet), "not the visitor's own wallet of the coin")
	s := body.Read()
	op := s.Uint(32)
	if isLaunchSale(op) {
		x = c.launched(op, s, s.Uint(64), to, value)
		x.fwd = value
		return x
	}
	need(op == 0x0f8a7ea5, otherOp)
	query, in, dest := s.Uint(64), s.Coins(), s.Addr()
	need(dest != none, "no destination")
	c.mine(s.Addr())
	nothing(s.Maybe())
	fwd := s.Coins()
	need(fwd.Cmp(value) < 0, "more GRAM forwarded than sent")
	need(s.Bit(), noPayload)
	p := s.Ref().Read()
	s.End()
	var tonco *router
	for i := range c.Tonco {
		if c.Tonco[i].address == dest {
			tonco = &c.Tonco[i]
		}
	}
	r := c.stonfiRouter(func(r *router) bool { return r.address == dest })
	switch {
	case r != nil && r.venue == "stonfi-v1":
		x = c.stonfiOld(p, r, r.gram, in, query)
	case r != nil:
		x = c.stonfi(p, r, in, query)
	case tonco != nil:
		x = c.tonco(p, tonco, tonco.gram, in, query)
	default:
		op := p.Uint(32)
		switch dest {
		case c.dedustVault(coin):
			need(op == 0xe3a0d482, otherOp)
			x = c.dedust(p, dest, in, query)
		case c.coffeeVault(coin):
			need(op == 0xc0ffee10, otherOp)
			x = c.coffee(p, dest, in, query)
		default:
			if op == opTB2Sell || op == opMeridianSell {
				x = c.beside(op, p, query, dest, in)
			} else {
				x = c.atPool(op, 0xcbc33949, p, dest, in, query)
			}
		}
	}
	x.runs, x.fwd = append([]string{to}, x.runs...), fwd
	return x
}
