package oneshot

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/wire"
)

// Health says whether the service answers. It needs no key.
func (c *Client) Health(ctx context.Context) (*Health, error) {
	return ask[Health](ctx, c, request{kind: KindHealth, method: "GET", path: "/v1/health"})
}

// TokensParams filter [Client.Tokens]. All of them may be left out.
type TokensParams struct {
	Search string // a ticker, a name or a part of it, an address in any form, a link with one
	Limit  int    // 1 to 100; 50 otherwise
	Cursor string // TokenPage.NextCursor of the page before
}

// Tokens gives a page of the coins that have a market, the deepest first.
func (c *Client) Tokens(ctx context.Context, p TokensParams) (*TokenPage, error) {
	var q params
	q.add("search", p.Search)
	q.number("limit", p.Limit)
	q.add("cursor", p.Cursor)
	page, err := ask[TokenPage](ctx, c, request{kind: KindCatalog, method: "GET", path: "/v1/tokens", query: q.String()})
	if err == nil && page.Tokens == nil {
		return nil, notTheAPIs("its tokens")
	}
	return page, err
}

// notTheAPIs: an answer without what has to be in it.
func notTheAPIs(what string) error {
	return &Error{Code: CodeBadResponse, Status: http.StatusOK, Message: "an answer that is not the API's: " + what}
}

// TokensByAddress gives the coins at these addresses: a wallet's coins with their prices in one question ([WorthGram] says what a balance is worth). Find each by its Address: they come in the service's own order,
// and one that is not among them has no market that a swap could use. As many as you like: they are asked by the hundred. No addresses, no coins.
func (c *Client) TokensByAddress(ctx context.Context, addresses []string) (*TokenPage, error) {
	all := &TokenPage{Tokens: []Token{}}
	for len(addresses) > 0 {
		n := min(len(addresses), 100)
		var q params
		q.add("addresses", strings.Join(addresses[:n], ","))
		page, err := ask[TokenPage](ctx, c, request{kind: KindCatalog, method: "GET", path: "/v1/tokens", query: q.String()})
		if err != nil {
			return nil, err
		}
		if page.Tokens == nil {
			return nil, notTheAPIs("its tokens")
		}
		if addresses = addresses[n:]; len(addresses) == 0 && len(all.Tokens) == 0 {
			return page, nil // (one question, one answer: as it came)
		}
		all.Tokens, all.GramUSD = append(all.Tokens, page.Tokens...), page.GramUSD
	}
	return all, nil
}

// Token gives one coin by its address, in any form.
func (c *Client) Token(ctx context.Context, address string) (*Token, error) {
	t, err := ask[Token](ctx, c, request{kind: KindCatalog, method: "GET", path: "/v1/tokens/{address}", at: "/v1/tokens/" + url.PathEscape(address)})
	if err == nil && t.Address == "" {
		return nil, notTheAPIs("its address")
	}
	return t, err
}

// FindToken gives the coin a person names: the one with exactly this ticker, the deepest of them when there are several, or the one at this address. Upper and lower case are alike, ₮ is T, and a leading $ is left out.
// "GRAM" and "TON" are the network's own coin: its Address is [GRAM], and goes into [QuoteParams] like any other. (There are coins with these tickers. They are fakes, and found by their address alone.)
//
// A ticker that is only like it is never taken: the error is unknown_token then, and Details["close"] and its message name the coins that come near. And a ticker proves nothing, anybody may give his coin any name:
// show a person what it is by [Token.Friendly], and look at [Token.Imitates] and [Token.Check].
func (c *Client) FindToken(ctx context.Context, text string) (*Token, error) {
	want := ticker(text)
	if strings.TrimFunc(text, func(r rune) bool { return r == '$' || unicode.IsSpace(r) }) == "" {
		return nil, &Error{Code: CodeInvalidRequest, Message: "which coin? A ticker or an address", Details: map[string]any{"field": "text"}}
	}
	text = strings.TrimSpace(text)
	near := []string{}
	none := func() error {
		m := "there is no coin " + wire.Word(text)
		for i, s := range near { // (strangers' words: fit for a sentence)
			if i == 0 {
				m += "; near it: "
			} else {
				m += ", "
			}
			m += NameOf(AssetInfo{Symbol: s})
		}
		return &Error{Code: CodeUnknownToken, Message: m, Details: map[string]any{"text": text, "close": near}}
	}
	if _, err := cell.Raw(text); err == nil {
		t, err := c.Token(ctx, text)
		if errors.Is(err, CodeNotFound) {
			err = none()
		}
		return t, err
	}
	if wire.Asset(want) == GRAM {
		nine, buy, sell, one := GramDecimals, 0, 0, 1.0
		return &Token{Address: GRAM, Friendly: GRAM, Symbol: "GRAM", Name: "GRAM", Decimals: &nine, PriceGram: &one, SymbolRank: 1, SymbolCount: 1, Check: TokenCheck{Verdict: "ok", BuyTaxBps: &buy, SellTaxBps: &sell}}, nil
	}
	page, err := c.Tokens(ctx, TokensParams{Search: strings.TrimPrefix(text, "$"), Limit: 20})
	if err != nil {
		return nil, err
	}
	for i := range page.Tokens { // (the very ticker comes first, and the deepest of them before the others)
		t := &page.Tokens[i]
		if ticker(t.Symbol) == want {
			return t, nil
		}
		if len(near) < 5 && t.Symbol != "" && !slices.Contains(near, t.Symbol) {
			near = append(near, t.Symbol)
		}
	}
	return nil, none()
}

// ticker is a name as it is compared.
func ticker(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(strings.TrimSpace(s), "$"), "₮", "T"))
}

// PoolsParams filter [Client.Pools]. All of them may be left out.
type PoolsParams struct {
	Token  string // only pools with this coin
	Dex    Dex    // only pools of this exchange
	Limit  int    // 1 to 100; 50 otherwise
	Cursor string // PoolPage.NextCursor of the page before
}

// Pools gives a page of pools with what they hold and what they keep, the deepest first.
func (c *Client) Pools(ctx context.Context, p PoolsParams) (*PoolPage, error) {
	var q params
	q.add("token", p.Token)
	q.add("dex", string(p.Dex))
	q.number("limit", p.Limit)
	q.add("cursor", p.Cursor)
	page, err := ask[PoolPage](ctx, c, request{kind: KindCatalog, method: "GET", path: "/v1/pools", query: q.String()})
	if err == nil && page.Pools == nil {
		return nil, notTheAPIs("its pools")
	}
	return page, err
}

// QuoteParams is a trade: From, To and Amount have to be there, the rest may be left out.
type QuoteParams struct {
	From   string // what is paid: GRAM ("GRAM" and "TON" will do) or a coin's address, in any form
	To     string // what is received; exactly one of the two is GRAM
	Amount Amount // exactly this much is paid
	// SlippageBps is how far the price may run away before the exchange returns what was paid, in hundredths of a per cent: 100 is 1 %, and what it is when left out.
	SlippageBps int
	// Wallet is who will sign, in any form of the address. Without it the quote is only for showing: nothing can be built from it.
	Wallet string
	// Exclude names exchanges the route must not use. Direct: no way through another coin.
	Exclude []Dex
	Direct  bool
	// MaxMessages is how many messages the wallet signs at once: 4 for v4 (and when left out), 255 for W5. More of them allow more exchanges at once. TonConnect tells it as SendTransaction.maxMessages.
	MaxMessages int
}

const defaultSlippage = 100

// Validate says what is wrong with a trade before anything is asked: an amount that is none (a typed "0"), a wallet that is no address. [Client.Quote] and the package stream do it by themselves.
func (p QuoteParams) Validate() error {
	if !p.Amount.spendable() {
		return &Error{Code: CodeInvalidRequest, Message: fmt.Sprintf("an amount is a whole number of the smallest unit above zero, not %.60q: use ParseUnits", string(p.Amount)), Details: map[string]any{"field": "amount"}}
	}
	if p.Wallet != "" {
		return walletIs(p.Wallet)
	}
	return nil
}

// walletIs: the address of a wallet, in any form. (The address itself is in no text of an error.)
func walletIs(address string) error {
	why := "the wallet's address is not one of TON's main network"
	if _, err := cell.Raw(address); err == nil {
		return nil
	} else if address == "" {
		why = "whose wallet? Its address is empty"
	}
	return &Error{Code: CodeInvalidRequest, Message: why, Details: map[string]any{"field": "wallet"}}
}

func (p QuoteParams) query() (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	exclude := make([]string, len(p.Exclude))
	for i, d := range p.Exclude {
		exclude[i] = string(d)
	}
	var q params
	q.add("from", wire.Asset(p.From))
	q.add("to", wire.Asset(p.To))
	q.add("amount", string(p.Amount))
	q.number("slippageBps", p.SlippageBps)
	q.add("wallet", p.Wallet)
	q.add("exclude", strings.Join(exclude, ","))
	if p.Direct {
		q.add("direct", "true")
	}
	q.number("maxMessages", p.MaxMessages)
	return q.String(), nil
}

// Quote finds the best way for this very amount, over all exchanges at once. With a wallet it can be built from for about half a minute.
//
// The answer is held against the question: one for another coin, another wallet, another slippage or more than the amount asked is bad_response and never comes out of here. The price itself is the service's word;
// [SwapParams.MinAmountOut] and [SwapParams.Confirm] are for judging it.
func (c *Client) Quote(ctx context.Context, p QuoteParams) (*Quote, error) {
	query, err := p.query()
	if err != nil {
		return nil, err
	}
	q, err := ask[Quote](ctx, c, request{kind: KindQuote, method: "GET", path: "/v1/quote", query: query})
	if err != nil {
		return nil, err
	}
	if err := p.Check(q); err != nil {
		return nil, err
	}
	return q, nil
}

// Check says whether q is an answer to p: the same coins, the same wallet, the same slippage, not more than the amount asked, and less only where the quote says so. [Client.Quote] does it by itself; it is here
// for quotes that came another way, from a stream or from a page of yours.
func (p QuoteParams) Check(q *Quote) error {
	other := func(what string) error {
		return &Error{Code: CodeBadResponse, Status: http.StatusOK, Message: "the quote is not the one asked for: " + what, Details: map[string]any{"quote": q}}
	}
	from, to, side := wire.Asset(p.From), wire.Asset(p.To), SideSell
	if from == GRAM {
		side = SideBuy
	}
	if q.Side != side || !sameAsset(q.From.Asset, from) || !sameAsset(q.To.Asset, to) {
		return other("another coin")
	}
	if p.Wallet != "" && !sameAddress(q.Wallet, p.Wallet) {
		return other("another wallet")
	}
	slippage := p.SlippageBps
	if slippage == 0 {
		slippage = defaultSlippage
	}
	if q.SlippageBps != slippage {
		return other("another slippage")
	}
	for _, a := range []Amount{q.AmountIn, q.AmountOut, q.MinAmountOut, q.Fees.PlatformFeeNano, q.Fees.PartnerFeeNano} {
		if n := a.Int(); n == nil || n.Sign() < 0 { // (one that was not told, too)
			return other("an amount that is no whole number")
		}
	}
	in, asked := q.AmountIn.Int(), p.Amount.Int()
	switch {
	case asked == nil || in.Sign() == 0:
		return other("another amount")
	case in.Cmp(asked) > 0:
		return other("more than the amount asked")
	case in.Cmp(asked) < 0 && !slices.Contains(q.Warnings, WarnAmountClamped):
		return other("another amount")
	}
	return nil
}

// sameAddress: two forms of one address.
func sameAddress(a, b string) bool {
	x, err := cell.Raw(a)
	y, err2 := cell.Raw(b)
	return err == nil && err2 == nil && x == y
}

func sameAsset(a, b string) bool {
	if a == GRAM || b == GRAM {
		return a == b
	}
	return sameAddress(a, b)
}

// VenuesParams is a trade to compare. MaxMessages is as in [QuoteParams].
type VenuesParams struct {
	From, To    string
	Amount      Amount
	MaxMessages int
}

// Venues gives what each exchange's best single pool gives for the same trade, beside the route.
func (c *Client) Venues(ctx context.Context, p VenuesParams) (*Venues, error) {
	query, err := QuoteParams{From: p.From, To: p.To, Amount: p.Amount, MaxMessages: p.MaxMessages}.query()
	if err != nil {
		return nil, err
	}
	return ask[Venues](ctx, c, request{kind: KindVenues, method: "GET", path: "/v1/venues", query: query})
}

// BuildParams say more about a build. All of them may be left out.
type BuildParams struct {
	Wallet   string        // who will sign; the quote's wallet when left out
	ValidFor time.Duration // how long the wallet has for it, 30 seconds to 10 minutes; 2 minutes when left out
	Accept   []string      // Quote.MustAccept, once a person has accepted it
}

// Build makes the transaction for a quote. It never promises less than the quote did: if the price has gone past that, the answer is quote_moved and a new quote is needed. The same quote gives the same build.
//
// A quote that was kept as its id alone will do: Build(ctx, &Quote{QuoteID: id}, BuildParams{Wallet: wallet}).
//
// The transaction is not proven yet: [Verify] does that, and [Client.Swap] by itself.
func (c *Client) Build(ctx context.Context, q *Quote, p BuildParams) (*Build, error) {
	if q == nil || q.QuoteID == "" {
		return nil, unbuildable(q)
	}
	wallet := p.Wallet
	if wallet == "" {
		wallet = q.Wallet
	}
	if err := walletIs(wallet); err != nil {
		return nil, err
	}
	b, err := ask[Build](ctx, c, request{kind: KindBuild, method: "POST", path: "/v1/swap/build", body: struct {
		QuoteID         string   `json:"quoteId"`
		Wallet          string   `json:"wallet"`
		ValidForSeconds int      `json:"validForSeconds,omitempty"`
		Accept          []string `json:"accept,omitempty"`
	}{q.QuoteID, wallet, int(math.Ceil(p.ValidFor.Seconds())), p.Accept}})
	if err != nil {
		return nil, err
	}
	if b.TrackID == "" || !b.Transaction.signable() {
		return nil, notTheAPIs("its trackId, or its transaction")
	}
	other := ""
	if !sameAddress(b.Wallet.Address, wallet) {
		other = "another wallet"
	} else if q.Side != "" && (b.Side != q.Side || b.AmountIn != q.AmountIn) {
		other = "another trade"
	} else if least, agreed := b.MinAmountOut.Int(), q.MinAmountOut.Int(); agreed != nil && (least == nil || least.Cmp(agreed) < 0) {
		other = "less is promised"
	}
	if other != "" {
		return nil, &Error{Code: CodeBadResponse, Status: http.StatusOK, Message: "the build is not the quote's: " + other}
	}
	return b, nil
}

// unbuildable: a quote nothing can be built from, and why.
func unbuildable(q *Quote) error {
	switch {
	case q == nil:
		return &Error{Code: CodeInvalidRequest, Message: "a build of which quote?", Details: map[string]any{"field": "quote"}}
	case q.Wallet == "":
		return &Error{Code: CodeNotBuildable, Message: "this quote was made without a wallet: ask again with Wallet", Details: map[string]any{"quote": q}}
	}
	return &Error{Code: CodeNotBuildable, Message: "this coin is only shown yet: its trades are not built here", Details: map[string]any{"quote": q}}
}

// Signed is what a wallet gave back, if it did: the BoC of the signed message (TonConnect's boc), or its hash. Neither is needed to find a swap; with one of them a wallet whose transaction ran but sent nothing is
// told at once instead of at the deadline.
type Signed struct {
	BOC  string
	Hash string
}

// Track says what has become of a swap, as the chain tells it now. [Client.Wait] asks until the end.
func (c *Client) Track(ctx context.Context, trackID string, signed Signed) (*Track, error) {
	if signed.BOC != "" {
		signed.Hash = ""
	}
	return ask[Track](ctx, c, request{kind: KindTrack, method: "POST", path: "/v1/swap/track", body: struct {
		TrackID     string `json:"trackId"`
		ExternalBOC string `json:"externalBoc,omitempty"`
		MessageHash string `json:"messageHash,omitempty"`
	}{trackID, signed.BOC, signed.Hash}})
}

// UnlockTransaction gives only the transaction [Client.Unlock] signs. It is not proven yet: [VerifyUnlock] does that.
func (c *Client) UnlockTransaction(ctx context.Context, wallet, token string) (*Unlock, error) {
	if err := walletIs(wallet); err != nil {
		return nil, err
	}
	u, err := ask[Unlock](ctx, c, request{kind: KindBuild, method: "POST", path: "/v1/swap/unlock", body: struct {
		Wallet string `json:"wallet"`
		Token  string `json:"token"`
	}{wallet, wire.Asset(token)}})
	if err == nil && u.Locked && (u.TrackID == "" || !u.Transaction.signable()) {
		return nil, notTheAPIs("locked, and nothing to open it with")
	}
	return u, err
}

// Me tells about your own key: how often it may ask, which fees its swaps carry, how much it has asked today.
func (c *Client) Me(ctx context.Context) (*Me, error) {
	return ask[Me](ctx, c, request{kind: KindCatalog, method: "GET", path: "/v1/me"})
}

// Balances reads up to five balances of a wallet from the chain now. The answer has them under the very texts they were asked with; an empty one could not be read, which is not zero.
func (c *Client) Balances(ctx context.Context, wallet string, assets ...string) (Balances, error) {
	if err := walletIs(wallet); err != nil {
		return nil, err
	}
	var list []string
	for _, a := range assets {
		if a = escape(wire.Asset(a)); !slices.Contains(list, a) {
			list = append(list, a)
		}
	}
	b, err := ask[Balances](ctx, c, request{kind: KindBalances, method: "GET", path: "/v1/wallets/{address}/balances", at: "/v1/wallets/" + url.PathEscape(wallet) + "/balances", query: "?assets=" + strings.Join(list, ",")})
	if err != nil {
		return nil, err
	}
	all := *b
	if n, told := all[GRAM]; told { // (under the name it was asked by)
		if !slices.Contains(assets, GRAM) {
			delete(all, GRAM)
		}
		for _, a := range assets {
			if wire.Asset(a) == GRAM {
				all[a] = n
			}
		}
	}
	return all, nil
}

// LatestSwaps gives a few of the latest swaps of others: rounded, their time to the minute, without a wallet or a transaction.
func (c *Client) LatestSwaps(ctx context.Context) (*LatestSwaps, error) {
	return ask[LatestSwaps](ctx, c, request{kind: KindLatest, method: "GET", path: "/v1/swaps/latest"})
}

// Stats says how much people trade through PepeGun: by day, by exchange and by the way of trading, what pepegun.app/stats shows. It needs no key.
func (c *Client) Stats(ctx context.Context) (*Stats, error) {
	return ask[Stats](ctx, c, request{kind: KindStats, method: "GET", path: "/v1/stats"})
}

// Coins lists every coin with a page of its own on pepegun.app, the deepest first. It needs no key.
func (c *Client) Coins(ctx context.Context) (*Coins, error) {
	return ask[Coins](ctx, c, request{kind: KindCoins, method: "GET", path: "/v1/coins"})
}

// Coin gives what stands on the page of a coin: its price, its highest, a chart, its pools, its links. It is named as in the address of its page (pepegun.app/token/{name}) or by its contract's address;
// a coin without a page is not_found. It needs no key.
func (c *Client) Coin(ctx context.Context, name string) (*CoinPage, error) {
	if name = strings.TrimSpace(name); name == "" {
		return nil, &Error{Code: CodeInvalidRequest, Message: "which coin? Its name on pepegun.app, or its address", Details: map[string]any{"field": "name"}}
	}
	p, err := ask[CoinPage](ctx, c, request{kind: KindCoins, method: "GET", path: "/v1/coins/{name}", at: "/v1/coins/" + url.PathEscape(name)})
	if err == nil && (p.Name == "" || p.Raw == "") {
		return nil, notTheAPIs("its name or its contract")
	}
	return p, err
}

// Decimals says how many decimals a coin has. It is asked once for each coin and remembered.
func (c *Client) Decimals(ctx context.Context, asset string) (int, error) {
	if asset = wire.Asset(asset); asset == GRAM {
		return GramDecimals, nil
	}
	c.mu.Lock()
	d, ok := c.decimals[asset]
	c.mu.Unlock()
	if ok {
		return d, nil
	}
	t, err := c.Token(ctx, asset)
	if err != nil {
		return 0, err
	}
	if t.Decimals == nil {
		return 0, &Error{Code: CodeNotFound, Message: "nobody knows how many decimals this coin has: say the amount in its smallest unit", Details: map[string]any{"asset": asset}}
	}
	c.mu.Lock()
	c.decimals[asset] = *t.Decimals
	c.mu.Unlock()
	return *t.Decimals, nil
}

// Amount puts a person's number of any coin into its smallest unit: [ParseUnits] with the coin's own decimals.
//
// They are the service's word, and no check can prove them. A program that always trades the same coin does better to keep its decimals itself.
func (c *Client) Amount(ctx context.Context, asset, number string) (Amount, error) {
	d, err := c.Decimals(ctx, asset)
	if err != nil {
		return "", err
	}
	return ParseUnits(number, d)
}
