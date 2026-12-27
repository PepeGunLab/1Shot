package oneshot

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/wire"
)

// The shapes of the API's answers.
//
// Where the API gives null, a text and an Amount are empty, and everything of which zero would mean something is a pointer: nil says that nobody knows. Lists the API may add to (exchanges, kinds of market,
// warnings, states) are plain texts with the known values as constants: let the rest pass.

// answer is in everything a [Client] gives.
type answer struct{ raw json.RawMessage }

// RawJSON is the answer as the API gave it, with the fields this version does not know yet. It is nil for what is only a part of an answer, and for what did not come from the API.
func (a answer) RawJSON() json.RawMessage { return a.raw }

func (a *answer) keep(b json.RawMessage) { a.raw = b }

func init() {
	wire.Keep = func(answer any, text json.RawMessage) {
		if a, ok := answer.(interface{ keep(json.RawMessage) }); ok {
			a.keep(text)
		}
	}
}

// Side is the direction of a swap.
type Side string

const (
	SideBuy  Side = "buy"  // GRAM for a coin
	SideSell Side = "sell" // a coin for GRAM
)

// Dex is an exchange. New ones may appear.
type Dex string

const (
	DexDeDust     Dex = "dedust"
	DexSTONfi     Dex = "stonfi"
	DexTONCO      Dex = "tonco"
	DexBidAsk     Dex = "bidask"
	DexSwapCoffee Dex = "coffee"
	DexMoonCX     Dex = "moon"
)

// Status is what has become of a swap. New ones may appear; [Track.Final] says whether it is an end.
type Status string

const (
	StatusPending  Status = "pending"  // on its way
	StatusSuccess  Status = "success"  // everything arrived
	StatusPartial  Status = "partial"  // some parts arrived, the others came back
	StatusStopped  Status = "stopped"  // the route ended at the coin in the middle: that coin is in the wallet
	StatusRefunded Status = "refunded" // the exchange returned what was paid
	StatusFailed   Status = "failed"   // the wallet's transaction ran and sent nothing
	StatusExpired  Status = "expired"  // never sent, and it cannot be any more
	StatusUnknown  Status = "unknown"  // the answer cannot be told: look at the wallet
)

// Risks a person has to accept by their names, see [Quote.MustAccept].
const (
	RiskHoneypot       = "honeypot"         // the coin cannot be sold, or not bought: the service has tried it
	RiskMinimumNotKept = "minimum_not_kept" // the coin's own wallet drops the least amount from a sale: nobody is held to MinAmountOut
)

// Warnings of a [Quote] and a [Build]. The two risks are said there as well, and new ones may appear.
const (
	WarnAmountClamped   = "amount_clamped"    // less is spent than was asked: AmountIn says how much, Launch.Cut why
	WarnMayStopAtHub    = "may_stop_at_hub"   // the route goes through another coin and may end there: see Leg.Stop
	WarnTaxed           = "taxed"             // the coin takes a cut of transfers; it is in the numbers already
	WarnHighSlippage    = "high_slippage"     // over 15 %
	WarnHighPriceImpact = "high_price_impact" // 5 % and more
	WarnImpactUnknown   = "impact_unknown"    // nobody names the price impact (a launchpad's curve): PriceImpactBps says nothing
	WarnLaunchpad       = "launchpad"         // the coin is on a launchpad whose trades are only shown yet
	WarnWalletLocked    = "wallet_locked"     // a sale of coins their owner has to unlock once first: see Client.Unlock

	// of a build alone
	WarnSlippageTightened = "slippage_tightened" // less slippage than was asked, so that it cannot give less than the quote's least amount
	WarnRouteChanged      = "route_changed"      // the quote's way was not the best any more
	WarnBalanceUnverified = "balance_unverified" // nobody could tell what the wallet holds
)

// Health says whether the service answers.
type Health struct {
	answer
	Status   string   `json:"status"` // "ok" or "degraded"
	Time     int64    `json:"time"`
	GramUSD  *float64 `json:"gramUsd"`
	ListAgeS *int     `json:"listAgeS"` // how old the service's list of pools is, seconds
}

// TokenCheck is the service's own verdict about a coin.
type TokenCheck struct {
	Verdict    string `json:"verdict"` // "ok" checked, "taxed" it keeps a part of transfers, "honeypot" a sale of it is refused, "unknown" not checked
	BuyTaxBps  *int   `json:"buyTaxBps"`
	SellTaxBps *int   `json:"sellTaxBps"`
}

// Imitated is the much deeper coin whose name another one carries. Its address is "native" when that name is GRAM's own.
type Imitated struct {
	Address string `json:"address"`
	Symbol  string `json:"symbol"`
}

// AssetInfo is one side of a swap.
type AssetInfo struct {
	Asset    string      `json:"asset"`              // GRAM, or the coin's address as "0:<hex>"
	Friendly string      `json:"friendly,omitempty"` // the address as people know it; coins only
	Symbol   string      `json:"symbol"`
	Decimals *int        `json:"decimals"`
	Imitates *Imitated   `json:"imitates,omitempty"` // it carries the name of a much deeper coin: tell a person
	Check    *TokenCheck `json:"check,omitempty"`    // coins only
	Image    string      `json:"image,omitempty"`    // its picture, as in [Token]; coins only
}

// Text writes an amount of the coin for a person: see [FormatAmount].
func (a AssetInfo) Text(n Amount, digits ...int) string { return FormatAmount(n, a, digits...) }

// Coin is what an amount is counted in: an [AssetInfo], a [Token], a [Received] or a [Stop].
type Coin interface{ coin() AssetInfo }

func (a AssetInfo) coin() AssetInfo { return a }
func (t Token) coin() AssetInfo {
	return AssetInfo{Asset: t.Address, Friendly: t.Friendly, Symbol: t.Symbol, Decimals: t.Decimals}
}
func (r Received) coin() AssetInfo {
	return AssetInfo{Asset: r.Asset, Symbol: r.Symbol, Decimals: r.Decimals}
}
func (s Stop) coin() AssetInfo {
	return AssetInfo{Asset: s.Asset, Symbol: s.Symbol, Decimals: s.Decimals}
}

// NameOf is what a person calls a coin, fit for a sentence: its ticker, on one line and at most 24 characters long, else the two ends of its address. (Symbol itself is a stranger's text: whoever makes a coin gives it
// any ticker, and anything may stand in it.)
func NameOf(of Coin) string {
	a := of.coin()
	if a.Asset == GRAM {
		return "GRAM"
	}
	if s := wire.Fit(a.Symbol); s != "" {
		return s
	}
	at := a.Friendly
	if at == "" {
		at = a.Asset
	}
	if raw, err := cell.Raw(a.Asset); a.Friendly == "" && err == nil {
		at = cell.Contract(raw)
	}
	if at == "" {
		return "?"
	}
	return wire.Ends(at)
}

// FormatAmount writes an amount of a coin for a person: "4 123.45 DUST", its thousands apart and only as many decimals as a person looks at: two from a thousand on, four from one on, below that four that say something.
// They are cut off, never rounded up. With digits it shows at most so many. (For the exact number there is [FormatUnits].)
//
// A coin without a ticker is named by the two ends of its address. When nobody knows how many decimals it has, the amount is given in its smallest units, and says so: "12500 units of EQBl…CALE". It is "" for an
// amount that was not told.
func FormatAmount(n Amount, of Coin, digits ...int) string {
	if n.Int() == nil {
		return ""
	}
	a, exact := of.coin(), ""
	if a.Asset == GRAM {
		exact = FormatGram(n)
	} else if a.Decimals != nil {
		exact = FormatUnits(n, *a.Decimals)
	}
	if exact == "" {
		return string(n) + " units of " + NameOf(a)
	}
	units, part, _ := strings.Cut(strings.TrimPrefix(exact, "-"), ".")
	most := 4
	switch {
	case len(digits) > 0:
		most = max(0, digits[0])
	case len(units) > 3:
		most = 2
	case units == "0":
		most += len(part) - len(strings.TrimLeft(part, "0"))
	}
	if part = strings.TrimRight(part[:min(len(part), most)], "0"); part != "" {
		part = "." + part
	}
	for i := len(units) - 3; i > 0; i -= 3 {
		units = units[:i] + thin + units[i:]
	}
	if n[0] == '-' && strings.Trim(units+part, "0.") != "" {
		units = "-" + units
	}
	return units + part + thin + NameOf(a)
}

// thin keeps a number and its coin on one line.
const thin = "\u00a0"

// Token is a coin with a market.
type Token struct {
	answer
	Address           string     `json:"address"`  // "0:<hex>"
	Friendly          string     `json:"friendly"` // as people know it
	Symbol            string     `json:"symbol"`
	Name              string     `json:"name"`
	Decimals          *int       `json:"decimals"`
	GramLiquidityNano Amount     `json:"gramLiquidityNano"`
	PoolCount         int        `json:"poolCount"`
	Check             TokenCheck `json:"check"`
	// PriceGram is GRAM for one whole coin by the deepest of its pools that is alive. nil: not known (a coin on its launchpad, for one). For showing: a trade asks for a quote. What a balance is worth: [WorthGram].
	PriceGram *float64 `json:"priceGram"`
	// Supply is how many there are in all, "" when it is not known. Supply / 10^Decimals × PriceGram × TokenPage.GramUSD is the value of all of them (FDV).
	Supply Amount `json:"supply"`
	// Image is the address of its picture, a square WebP of 96 pixels drawn anew by us and safe to show. "": there is none, show the first letter of the ticker.
	Image string `json:"image"`
	// SymbolRank is 1 for the deepest coin with this ticker, 2, 3 … for the others; SymbolCount says how many there are.
	SymbolRank  int          `json:"symbolRank"`
	SymbolCount int          `json:"symbolCount"`
	Imitates    *Imitated    `json:"imitates"`
	Launch      *TokenLaunch `json:"launch,omitempty"` // it is still on its launchpad and has no pool
	Flags       TokenFlags   `json:"flags"`
}

// TokenLaunch is what is known of a coin's launch. The numbers are read for one coin, by [Client.Token]; in a list they are nil.
type TokenLaunch struct {
	Launchpad  string `json:"launchpad"`
	Pad        string `json:"pad"` // the launchpad by the name people know
	SoldBps    *int   `json:"soldBps"`
	RaisedNano Amount `json:"raisedNano"`
	GoalNano   Amount `json:"goalNano"`
	FeeBps     *int   `json:"feeBps"`
}

// TokenFlags is what a coin's contract says of itself.
type TokenFlags struct {
	Mintable       *bool `json:"mintable,omitempty"`
	AdminRevoked   *bool `json:"adminRevoked,omitempty"`
	WalletStandard *bool `json:"walletStandard,omitempty"`
}

// TokenPage is a page of coins. NextCursor asks for the next one, "" is the end.
type TokenPage struct {
	answer
	Tokens     []Token  `json:"tokens"`
	NextCursor string   `json:"nextCursor"`
	GramUSD    *float64 `json:"gramUsd"`
}

// Pool is one pool of an exchange.
type Pool struct {
	Address       string   `json:"address"`
	Dex           Dex      `json:"dex"`
	Venue         string   `json:"venue"`    // the exact kind of market: "stonfi-v2", "dedust-cpmm-v2" …
	Assets        []string `json:"assets"`   // two; "" for one that is not known
	Reserves      []Amount `json:"reserves"` // of the two; nil when they are not known
	FeeBps        *int     `json:"feeBps"`
	GramDepthNano Amount   `json:"gramDepthNano"`
	Locked        *bool    `json:"locked"`
	UpdatedAt     *int64   `json:"updatedAt"`
}

// PoolPage is a page of pools. NextCursor asks for the next one, "" is the end.
type PoolPage struct {
	answer
	Pools      []Pool `json:"pools"`
	NextCursor string `json:"nextCursor"`
}

// Hop is one step of a route through another coin.
type Hop struct {
	Pool         string `json:"pool"`
	Venue        string `json:"venue"`
	AssetIn      string `json:"assetIn"`
	AssetOut     string `json:"assetOut"`
	AmountOut    Amount `json:"amountOut"`
	MinAmountOut Amount `json:"minAmountOut"`
	FeeBps       *int   `json:"feeBps"`
}

// Text writes an amount of the coin for a person: see [FormatAmount].
func (t Token) Text(n Amount, digits ...int) string { return FormatAmount(n, t, digits...) }

// Stop is where a leg through another coin may end: when the price of its second step runs away, the wallet gets that coin, at least MinAmount of it. Nothing is lost; it can be sold like any other.
type Stop struct {
	Asset          string `json:"asset"`
	Symbol         string `json:"symbol"`
	Decimals       *int   `json:"decimals"`
	MinAmount      Amount `json:"minAmount"`
	ExpectedAmount Amount `json:"expectedAmount"`
}

// Text writes an amount of the coin for a person: see [FormatAmount].
func (s Stop) Text(n Amount, digits ...int) string { return FormatAmount(n, s, digits...) }

// Leg is one part of a swap: one message of the wallet to one exchange.
type Leg struct {
	Dex            Dex    `json:"dex"`
	Venue          string `json:"venue"` // the exact kind of market, or "route" for a way through another coin
	Pool           string `json:"pool"`
	AmountIn       Amount `json:"amountIn"`
	AmountOut      Amount `json:"amountOut"`
	MinAmountOut   Amount `json:"minAmountOut"`
	PriceImpactBps int    `json:"priceImpactBps"`
	FeeBps         *int   `json:"feeBps"` // the pool's own, already in the amounts
	Hops           []Hop  `json:"hops,omitempty"`
	Stop           *Stop  `json:"stop,omitempty"`
}

// Route is the way a swap takes.
type Route struct {
	Kind                 string `json:"kind"`                 // "single", "split", "multihop", "curve"
	ExtraNetworkCostNano Amount `json:"extraNetworkCostNano"` // what it costs in network fee beyond one swap in the default pool
	Legs                 []Leg  `json:"legs"`                 // the amounts are the exchanges' own, before the fees
}

// Fees of a swap, in nanoGRAM. Each is a message of its own in the same signature, paid from the wallet's GRAM at once.
type Fees struct {
	PlatformFeeNano Amount `json:"platformFeeNano"` // the service's: 0.1 % of the GRAM, 0.01 GRAM at the least
	PartnerFeeNano  Amount `json:"partnerFeeNano"`  // your key's own, if it has one
	How             string `json:"how"`
}

// TxSummary is what a transaction will need of the wallet.
type TxSummary struct {
	MessageCount        int    `json:"messageCount"`
	AttachedNano        Amount `json:"attachedNano"`        // everything the messages carry; most of the exchanges' gas comes back
	RequiredBalanceNano Amount `json:"requiredBalanceNano"` // the GRAM the wallet must hold for it
	NetworkFeeNano      Amount `json:"networkFeeNano"`      // about what the network keeps
}

// SinglePool is one swap of the whole amount in one pool.
type SinglePool struct {
	Dex       Dex    `json:"dex"`
	Venue     string `json:"venue"`
	Pool      string `json:"pool"`
	AmountOut Amount `json:"amountOut"`
}

// Launch is a coin that has no pool yet and is traded with its launchpad's own contract.
type Launch struct {
	Pad        string `json:"pad"`     // the launchpad by the name people know
	SoldBps    int    `json:"soldBps"` // how much of the coins for sale is sold
	RaisedNano Amount `json:"raisedNano"`
	GoalNano   Amount `json:"goalNano"`
	FeeBps     int    `json:"feeBps"` // the launchpad's own, already in the amounts
	// Cut says why less is spent than asked: "end" it buys the last coins, "limit" the most one purchase may take there, "wallet" the most one wallet may buy there, less what this one has bought already.
	Cut           string `json:"cut"`
	AskedAmountIn Amount `json:"askedAmountIn"` // the amount asked, when less is spent
	Ends          bool   `json:"ends"`          // this purchase ends the launch
	// PerWallet is the most of this coin one wallet may buy on its launchpad in all, in the coin's smallest units, and WalletLeft what of it is left for the wallet of the question. "" says that there is no such
	// limit, or that it was not told.
	PerWallet  Amount `json:"perWallet"`
	WalletLeft Amount `json:"walletLeft"`
}

// Quote is the best way for one trade, and what it gives.
type Quote struct {
	answer
	// QuoteID is what a build is made from. It is "" for a quote without a wallet, and for a coin whose trades are only shown yet.
	QuoteID   string    `json:"quoteId"`
	ExpiresAt int64     `json:"expiresAt"`
	Side      Side      `json:"side"`
	Wallet    string    `json:"wallet"`
	From      AssetInfo `json:"from"`
	To        AssetInfo `json:"to"`
	// AmountIn is what will really be spent: the amount asked, or less (WarnAmountClamped).
	AmountIn Amount `json:"amountIn"`
	// AmountOut is what the wallet should receive, all fees and the coin's own tax taken off; MinAmountOut the least it receives, else the exchange returns what was paid.
	AmountOut    Amount `json:"amountOut"`
	MinAmountOut Amount `json:"minAmountOut"`
	SlippageBps  int    `json:"slippageBps"`
	// PriceImpactBps is how much less the swap gives, for its own size, than the same amount at the pools' prices of the moment; in hundredths of a per cent.
	PriceImpactBps int   `json:"priceImpactBps"`
	Route          Route `json:"route"`
	// DefaultPool is one swap in the coin's deepest pool, and SavedNano what the route brings over it, its extra network cost taken off.
	DefaultPool *SinglePool `json:"defaultPool"`
	SavedNano   Amount      `json:"savedNano"`
	Transaction TxSummary   `json:"transaction"`
	Fees        Fees        `json:"fees"`
	GramUSD     *float64    `json:"gramUsd"`
	// MustAccept are the risks a person has to accept in so many words before a build: RiskHoneypot, RiskMinimumNotKept. Pass the accepted ones on as Accept.
	MustAccept []string `json:"mustAccept"`
	Warnings   []string `json:"warnings"`
	BlockTime  *int64   `json:"blockTime"`
	Launch     *Launch  `json:"launch"`
}

// WalletRef is a wallet in both forms of its address.
type WalletRef struct {
	Address  string `json:"address"`
	Friendly string `json:"friendly"`
}

// Build is a swap ready for the wallet.
type Build struct {
	answer
	QuoteID string `json:"quoteId"`
	BuildID string `json:"buildId"`
	// TrackID is for [Client.Track] and [Client.Wait]. Keep it before the wallet signs: with it the end of the swap can be learnt after a restart too.
	TrackID             string      `json:"trackId"`
	Wallet              WalletRef   `json:"wallet"`
	Side                Side        `json:"side"`
	AmountIn            Amount      `json:"amountIn"`
	AmountOut           Amount      `json:"amountOut"`
	MinAmountOut        Amount      `json:"minAmountOut"`
	PriceImpactBps      int         `json:"priceImpactBps"`
	Route               Route       `json:"route"`
	QueryIDs            []string    `json:"queryIds"`
	Fees                Fees        `json:"fees"`
	AttachedNano        Amount      `json:"attachedNano"`
	NetworkFeeNano      Amount      `json:"networkFeeNano"`
	RequiredBalanceNano Amount      `json:"requiredBalanceNano"`
	Transaction         Transaction `json:"transaction"`
	Warnings            []string    `json:"warnings"`
}

// Transaction is what a wallet is asked to sign, exactly as TonConnect's sendTransaction takes it (its SendTransactionRequest): write it as JSON and hand it over unchanged.
type Transaction struct {
	ValidUntil int64
	From       string // the wallet, "0:<hex>"
	Network    string // "-239", the main network
	Messages   []Message

	extra fields
}

// Message is one message of a [Transaction].
type Message struct {
	Address   string // as people know it; whether it bounces stands in it
	Amount    Amount // nanoGRAM
	Payload   string // a bag of cells, base64
	StateInit string // the same

	extra fields
}

// fields a version of this library does not know. They are written out again as they came, and Verify refuses them.
type fields map[string]json.RawMessage

func (f fields) take(name string, to any) error {
	v, ok := f[name]
	if !ok {
		return nil
	}
	if s, text := to.(*string); text { // (an empty text and null are not how the API leaves something out: they stay with what is not known)
		if err := json.Unmarshal(v, s); err != nil || *s == "" {
			return err
		}
	} else if err := json.Unmarshal(v, to); err != nil {
		return err
	}
	delete(f, name)
	return nil
}

// rest is what is left when all that is known has been taken.
func (f fields) rest() fields {
	if len(f) == 0 {
		return nil
	}
	return f
}

func (f fields) with(name string, v any, given bool) fields {
	if !given {
		return f
	}
	all := make(fields, len(f)+1)
	for k, x := range f {
		all[k] = x
	}
	all[name], _ = json.Marshal(v)
	return all
}

// UnmarshalJSON reads it and keeps the fields it does not know.
func (t *Transaction) UnmarshalJSON(b []byte) error {
	var x Transaction
	err := json.Unmarshal(b, &x.extra)
	for _, f := range []struct {
		name string
		to   any
	}{{"validUntil", &x.ValidUntil}, {"from", &x.From}, {"network", &x.Network}, {"messages", &x.Messages}} {
		if err == nil {
			err = x.extra.take(f.name, f.to)
		}
	}
	if err == nil {
		x.extra = x.extra.rest()
		*t = x
	}
	return err
}

// MarshalJSON writes it for a wallet.
func (t Transaction) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.extra.with("validUntil", t.ValidUntil, true).with("from", t.From, t.From != "").with("network", t.Network, t.Network != "").with("messages", t.Messages, true))
}

// UnmarshalJSON reads it and keeps the fields it does not know.
func (m *Message) UnmarshalJSON(b []byte) error {
	var x Message
	err := json.Unmarshal(b, &x.extra)
	for _, f := range []struct {
		name string
		to   any
	}{{"address", &x.Address}, {"amount", (*string)(&x.Amount)}, {"payload", &x.Payload}, {"stateInit", &x.StateInit}} {
		if err == nil {
			err = x.extra.take(f.name, f.to)
		}
	}
	if err == nil {
		x.extra = x.extra.rest()
		*m = x
	}
	return err
}

// MarshalJSON writes it for a wallet.
func (m Message) MarshalJSON() ([]byte, error) {
	return json.Marshal(m.extra.with("address", m.Address, true).with("amount", string(m.Amount), true).with("payload", m.Payload, m.Payload != "").with("stateInit", m.StateInit, m.StateInit != ""))
}

// Received is an amount that arrived in the wallet, as the chain says.
type Received struct {
	Asset    string `json:"asset"`
	Symbol   string `json:"symbol"`
	Decimals *int   `json:"decimals"`
	Amount   Amount `json:"amount"`
	// Exact is false for GRAM that came in one sum with left-over gas: a little more than the swap's own.
	Exact bool `json:"exact"`
}

// Text writes it for a person: "4123.45 DUST" (see [FormatAmount]).
func (r Received) Text(digits ...int) string { return FormatAmount(r.Amount, r, digits...) }

// moneyOf is what came or went, as far as it can be read: one without a coin or an amount is left out, a ticker or decimals that are none are not known.
func moneyOf(all json.RawMessage) []Received {
	l := []Received{}
	for _, one := range wire.Some[[]json.RawMessage](all) {
		x := wire.Some[struct{ Asset, Symbol, Decimals, Amount, Exact json.RawMessage }](one)
		r := Received{Asset: wire.Some[string](x.Asset), Symbol: wire.Some[string](x.Symbol), Decimals: wire.Some[*int](x.Decimals), Amount: wire.Some[Amount](x.Amount), Exact: string(x.Exact) != "false"}
		if r.Decimals != nil && (*r.Decimals < 0 || *r.Decimals > 255) {
			r.Decimals = nil
		}
		if r.Asset != "" && r.Amount != "" {
			l = append(l, r)
		}
	}
	return l
}

// timeOf is a time, 0 when it is none.
func timeOf(b json.RawMessage) int64 {
	if n := wire.Some[int64](b); n > -1<<53 && n < 1<<53 {
		return n
	}
	return 0
}

// UnmarshalJSON reads what became of a swap. That is asked after a wallet has signed, so nothing in it may hide the rest: a part that cannot be read is left out, and the status, whether it is the end, and the
// transaction are told all the same. Without a status, or without a word on whether it is the end, it is no answer: it is asked again.
func (t *Track) UnmarshalJSON(b []byte) error {
	var x struct{ Status, Final, Received, Returned, Legs, TxHash, ValidUntil, UpdatedAt json.RawMessage }
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	status, final := wire.Some[Status](x.Status), wire.Some[*bool](x.Final)
	if status == "" || final == nil {
		return errors.New("it does not say what became of the swap")
	}
	*t = Track{Status: status, Final: *final, Received: moneyOf(x.Received), Returned: moneyOf(x.Returned), Legs: []TrackLeg{}, TxHash: wire.Some[string](x.TxHash), ValidUntil: timeOf(x.ValidUntil), UpdatedAt: timeOf(x.UpdatedAt)}
	for _, one := range wire.Some[[]json.RawMessage](x.Legs) {
		y := wire.Some[struct{ QueryID, Dex, Status, Reason, Received json.RawMessage }](one)
		l := TrackLeg{QueryID: wire.Some[string](y.QueryID), Dex: wire.Some[Dex](y.Dex), Status: wire.Some[Status](y.Status), Reason: wire.Some[string](y.Reason)}
		if len(y.Received) > 0 {
			if r := moneyOf(json.RawMessage("[" + string(y.Received) + "]")); len(r) == 1 {
				l.Received = &r[0]
			}
		}
		if l.Status != "" {
			t.Legs = append(t.Legs, l)
		}
	}
	return nil
}

// signable: a transaction as far as its form goes, a time, and messages with an address and an amount each.
func (t *Transaction) signable() bool {
	if t == nil || t.ValidUntil <= 0 || len(t.Messages) == 0 {
		return false
	}
	for _, m := range t.Messages {
		if m.Address == "" || m.Amount.Int() == nil || m.Amount.Int().Sign() < 0 {
			return false
		}
	}
	return true
}

// Track is what has become of a swap, as the chain tells it now.
type Track struct {
	answer
	Status Status `json:"status"`
	// Final: it will not change any more.
	Final      bool       `json:"final"`
	Received   []Received `json:"received"` // what arrived: the coin asked for, or the one a route stopped at
	Returned   []Received `json:"returned"` // what was paid and came back
	Legs       []TrackLeg `json:"legs"`
	TxHash     string     `json:"txHash"` // the wallet's own transaction, hex; "" while it is not on the chain
	ValidUntil int64      `json:"validUntil"`
	UpdatedAt  int64      `json:"updatedAt"`
	// SignError is only on what [Client.Unlock] gives back: as in [SwapResult].
	SignError error `json:"-"`
}

// TrackLeg is one part of a swap on its way.
type TrackLeg struct {
	QueryID  string    `json:"queryId"`
	Dex      Dex       `json:"dex"`
	Status   Status    `json:"status"`
	Reason   string    `json:"reason"`
	Received *Received `json:"received"`
}

// Venues is what each exchange alone gives for a trade, beside the route.
type Venues struct {
	answer
	Side        Side        `json:"side"`
	From        AssetInfo   `json:"from"`
	To          AssetInfo   `json:"to"`
	AmountIn    Amount      `json:"amountIn"`
	Venues      []VenueLine `json:"venues"`
	Route       VenueRoute  `json:"route"`
	DefaultPool *SinglePool `json:"defaultPool"`
	SavedNano   Amount      `json:"savedNano"`
	GramUSD     *float64    `json:"gramUsd"`
	Book        *Book       `json:"book"`
	BlockTime   *int64      `json:"blockTime"`
}

// VenueLine is one exchange. Status is "ok", "no_pool" it has none for this coin, "cannot_fill" none takes this amount, "unread" it could not be read for this answer.
type VenueLine struct {
	Dex    Dex        `json:"dex"`
	Status string     `json:"status"`
	Best   *VenueBest `json:"best"`
}

// VenueBest is an exchange's best single pool for the whole amount. NetAmountOut takes off what a swap there costs in network fee beyond one in the default pool; before the service's fee.
type VenueBest struct {
	Venue                string `json:"venue"`
	Pool                 string `json:"pool"`
	AmountOut            Amount `json:"amountOut"`
	ExtraNetworkCostNano Amount `json:"extraNetworkCostNano"`
	NetAmountOut         Amount `json:"netAmountOut"`
	PriceImpactBps       int    `json:"priceImpactBps"`
}

// VenueRoute is the route in the same measure.
type VenueRoute struct {
	Kind                 string `json:"kind"`
	AmountOut            Amount `json:"amountOut"`
	ExtraNetworkCostNano Amount `json:"extraNetworkCostNano"`
	NetAmountOut         Amount `json:"netAmountOut"`
}

// Book is what the plain pools of a coin hold, for a number while somebody types. Complete is false when the coin has other markets too: the real answer may be better.
type Book struct {
	Time     int64      `json:"time"`
	Side     Side       `json:"side"`
	Complete bool       `json:"complete"`
	CutPpm   int        `json:"cutPpm"`   // what the coin takes of a transfer, in millionths
	MaxParts int        `json:"maxParts"` // how many paths one transaction may use
	Paths    []BookPath `json:"paths"`
}

// BookPath is a pool, or two in a row.
type BookPath struct {
	Dex      Dex       `json:"dex"`
	Venue    string    `json:"venue"`
	Pools    []string  `json:"pools"`
	CostNano Amount    `json:"costNano"` // what it burns more of the network's fee than the first path
	PartNano Amount    `json:"partNano"` // what it burns as one more part of a split
	Hops     []BookHop `json:"hops"`
}

// BookHop is a pool's two sides for this trade: with whole numbers, rounded down at every step, x = x·(1e6−FeeInPpm)/1e6, y = Out·x/(In+x), y = y·(1e6−FeeOutPpm)/1e6.
type BookHop struct {
	In        Amount `json:"in"`
	Out       Amount `json:"out"`
	FeeInPpm  int    `json:"feeInPpm"`
	FeeOutPpm int    `json:"feeOutPpm"`
}

// Unlock is the transaction that opens a wallet with coins from Blum's launchpad: see [Client.Unlock].
type Unlock struct {
	answer
	// Locked is false when there is nothing to do; then Transaction is nil.
	Locked      bool         `json:"locked"`
	Transaction *Transaction `json:"transaction"`
	TrackID     string       `json:"trackId"`
}

// Me is what the service knows of the key that asks.
type Me struct {
	answer
	Kind string `json:"kind"` // "free", "partner", "owner", "site"
	// Scopes: what this key may ask for, "catalog", "pools", "quote", "build", "track"; anything else answers CodeForbidden with the reason "scope".
	Scopes []string  `json:"scopes"`
	Limits KeyLimits `json:"limits"`
	Fee    KeyFee    `json:"fee"`
	Used   *KeyUse   `json:"used"` // nil: not counted now
}

// Allowance is Limit requests at once; used up, all of them are back after WindowSeconds, one by one.
type Allowance struct {
	Limit         int     `json:"limit"`
	WindowSeconds float64 `json:"windowSeconds"`
}

// KeyLimits is how often a key may ask, by class of requests.
type KeyLimits struct {
	Quote    Allowance `json:"quote"`
	Venues   Allowance `json:"venues"`
	Build    Allowance `json:"build"` // builds and unlocks together
	Track    Allowance `json:"track"`
	Balances Allowance `json:"balances"`
	Catalog  Allowance `json:"catalog"`
	NewCoin  Allowance `json:"newCoin"` // quotes of coins nobody has asked about for ten minutes, within Quote
	AtOnce   int       `json:"atOnce"`  // quotes and builds worked on at the same time
}

// KeyFee is what the swaps of a key carry.
type KeyFee struct {
	PlatformBps     int    `json:"platformBps"`
	PlatformMinNano Amount `json:"platformMinNano"`
	PartnerBps      int    `json:"partnerBps"` // your own, 0: none
	// PartnerFeeTo is where yours goes. It is for your settings, not for the check of a swap: the check is there to doubt this very service.
	PartnerFeeTo string `json:"partnerFeeTo"`
}

// KeyUse is how much a key has asked: requests answered since 00:00 UTC.
type KeyUse struct {
	Today int `json:"today"`
}

// Balances are a wallet's, under the very texts they were asked with. An empty Amount could not be read now: that is not zero.
type Balances map[string]Amount

// LatestSwap is one of the latest swaps of others, rounded.
type LatestSwap struct {
	From      RoundAmount `json:"from"`
	To        RoundAmount `json:"to"`
	Asset     string      `json:"asset"` // the coin's address
	Dexes     []Dex       `json:"dexes"`
	Parts     int         `json:"parts"`
	HubSymbol string      `json:"hubSymbol"`
	SavedNano Amount      `json:"savedNano"`
	Minute    int64       `json:"minute"`
}

// RoundAmount is whole coins, two significant digits.
type RoundAmount struct {
	Symbol string  `json:"symbol"`
	Amount float64 `json:"amount"`
}

// Saved is what 1Shot has saved in all against the same swaps through one pool, extra gas taken off.
type Saved struct {
	TotalNano   Amount `json:"totalNano"`
	Swaps       int    `json:"swaps"`
	LargestNano Amount `json:"largestNano"`
	Since       int64  `json:"since"` // the day it is counted from
}

// LatestSwaps is a few of the latest swaps, the newest first.
type LatestSwaps struct {
	answer
	Swaps     []LatestSwap `json:"swaps"`
	UpdatedAt *int64       `json:"updatedAt"`
	Saved     *Saved       `json:"saved"` // nil: not known now
}

// StatsSum is what was traded in a stretch of time.
type StatsSum struct {
	Swaps   int     `json:"n"`
	Gram    float64 `json:"gram"` // the volume
	Wallets int     `json:"wallets"`
	Coins   int     `json:"coins"`
}

// StatsDay is what was traded on a day.
type StatsDay struct {
	Swaps   int
	Gram    float64 // the volume
	Wallets int
}

// StatsLine is what was traded on an exchange or a launchpad, or in one way.
type StatsLine struct {
	Name  string
	Swaps int
	Gram  float64 // the volume
}

// (a line of a table comes as a bare list)
func row(b []byte, into ...any) error {
	var l []json.RawMessage
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	if len(l) < len(into) {
		return fmt.Errorf("a line of %d where %d have to be", len(l), len(into))
	}
	for i, v := range into {
		if err := json.Unmarshal(l[i], v); err != nil {
			return err
		}
	}
	return nil
}

func (d *StatsDay) UnmarshalJSON(b []byte) error  { return row(b, &d.Swaps, &d.Gram, &d.Wallets) }
func (l *StatsLine) UnmarshalJSON(b []byte) error { return row(b, &l.Name, &l.Swaps, &l.Gram) }
func (d StatsDay) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{d.Swaps, d.Gram, d.Wallets})
}
func (l StatsLine) MarshalJSON() ([]byte, error) { return json.Marshal([]any{l.Name, l.Swaps, l.Gram}) }

// StatsView is one look at the trading: all of it, the bot's or the site's.
type StatsView struct {
	Since  string              `json:"since"` // the day of the first swap (UTC); "" when there is none
	All    StatsSum            `json:"all"`
	D30    StatsSum            `json:"d30"` // the last 30 days
	D7     StatsSum            `json:"d7"`
	D1     StatsSum            `json:"d1"`
	Days   map[string]StatsDay `json:"days"`   // by day (UTC, "2026-12-25"); one without a swap is not there
	Venues []StatsLine         `json:"venues"` // exchanges and launchpads, the largest volume first
	Ways   []StatsLine         `json:"ways"`   // how people trade in the bot: "hand", "sniper", "limit", "copy"
}

// Stats is how much people trade through PepeGun: totals only, never a wallet or a single swap.
type Stats struct {
	answer
	UpdatedAt int64    `json:"updatedAt"`
	GramUSD   *float64 `json:"gramUsd"`
	Views     struct {
		All  StatsView `json:"all"`
		Bot  StatsView `json:"bot"`  // PepeGun Bot alone
		Site StatsView `json:"site"` // 1Shot on pepegun.app alone
	} `json:"views"`
}

// CoinShort is a coin with a page of its own: pepegun.app/token/{name}. Prices are US dollars for one whole coin.
type CoinShort struct {
	Name         string   `json:"name"`    // in the address of its page; it never changes
	Address      string   `json:"address"` // "" for GRAM
	Symbol       string   `json:"symbol"`
	Title        string   `json:"title"` // its full name, when it says more than the ticker
	Image        string   `json:"image"`
	PriceUSD     *float64 `json:"priceUsd"`
	Change24h    *float64 `json:"change24h"`    // per cent; nil: nobody knows the price of a day ago
	LiquidityUSD int64    `json:"liquidityUsd"` // both sides of its pools
	FdvUSD       *int64   `json:"fdvUsd"`
	VolumeUSD    *int64   `json:"volumeUsd"` // in 24 hours, as far as it is on record
	Since        int64    `json:"since"`     // since when it has a page
	Listed       bool     `json:"listed"`    // offered to search engines
}

// Coins is every coin with a page of its own, the deepest first.
type Coins struct {
	answer
	UpdatedAt int64       `json:"updatedAt"`
	GramUSD   *float64    `json:"gramUsd"`
	Coins     []CoinShort `json:"coins"`
}

// CoinPool is a pool of a coin, by the exchange it is on.
type CoinPool struct {
	Exchange     string `json:"exchange"`
	With         string `json:"with"`
	LiquidityUSD int64  `json:"liquidityUsd"`
}

// CoinPage is what stands on the page of a coin.
type CoinPage struct {
	answer
	CoinShort
	Raw           string   `json:"raw"` // what a quote is asked with; [GRAM] for GRAM
	Decimals      *int     `json:"decimals"`
	Supply        Amount   `json:"supply"`
	ImageLarge    string   `json:"imageLarge"` // 320 by 320, JPEG
	PriceGram     *float64 `json:"priceGram"`
	GramUSD       *float64 `json:"gramUsd"`
	LiquidityGram int64    `json:"liquidityGram"`
	Change        struct { // per cent, by the price in US dollars
		H1  *float64 `json:"h1"`
		D1  *float64 `json:"d1"`
		D7  *float64 `json:"d7"`
		D30 *float64 `json:"d30"`
	} `json:"change"`
	Trades        *int   `json:"trades"` // in 24 hours
	VolumeWeekUSD *int64 `json:"volumeWeekUsd"`
	Ath           *struct {
		USD float64 `json:"usd"`
		At  int64   `json:"at"`
	} `json:"ath"` // the highest price it ever had
	Born   *int64     `json:"born"`   // traded since
	Burned *float64   `json:"burned"` // the share of the liquidity of its main pool that nobody can take out, 0 … 1
	Check  TokenCheck `json:"check"`
	Flags  TokenFlags `json:"flags"`
	Twins  struct {
		Count int `json:"count"` // how many coins have this ticker
		Rank  int `json:"rank"`  // which of them it is by its depth
	} `json:"twins"`
	Imitates  *Imitated  `json:"imitates"`
	Pools     []CoinPool `json:"pools"`
	PoolCount int        `json:"poolCount"`
	Links     struct {
		Site     string `json:"site"`
		Telegram string `json:"telegram"`
		X        string `json:"x"`
	} `json:"links"`
	About string `json:"about"` // what its makers say of it
	Chart struct {
		H []float64 `json:"h"` // first a moment (unix seconds), then the closes in US dollars: one an hour, a month of them
		D []float64 `json:"d"` // one a day, a year of them
	} `json:"chart"`
	Similar   []CoinShort `json:"similar"`
	UpdatedAt int64       `json:"updatedAt"`
}

func (p CoinPage) coin() AssetInfo {
	return AssetInfo{Asset: p.Raw, Friendly: p.Address, Symbol: p.Symbol, Decimals: p.Decimals}
}
