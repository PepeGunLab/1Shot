# 1Shot for Go

Swaps on TON at the best price over DeDust, STON.fi, TONCO, BidAsk, swap.coffee and moon.cx: one pool, several at once, or a way through another coin, whichever gives more.
You get a transaction for the user's own wallet. Nobody holds a key or a coin, and before the wallet sees anything the library checks every message of it against the chain.

```go
import (
	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/tonwallet"
	"github.com/pepegunlab/1shot/go/words"
)

shot := oneshot.New(os.Getenv("ONESHOT_KEY"))
mine, err := tonwallet.New(os.Getenv("WALLET_WORDS"), tonwallet.Options{})
// …
res, err := shot.Swap(ctx, oneshot.SwapParams{
	From: oneshot.GRAM, To: "EQBlqsm144Dq6SjbPI4jjZvA1hqTIP3CvHovbIfW_t-SCALE", Amount: oneshot.MustParseGram("10"), Wallet: mine,
})
// …
fmt.Println(words.Explain(res, "en")) // [Done: 4 123.45 DUST.]
```

`res.Received` is a list: a swap that came back has nothing in it, so look before you take the first.

[Documentation](https://docs.pepegun.app/en/api) · `go get github.com/pepegunlab/1shot/go` · Go 1.22+ · the standard library alone · safe for many goroutines

When the wallet is somebody else's, give its address and a function that hands the transaction over:

```go
res, err := shot.Swap(ctx, oneshot.SwapParams{
	From: oneshot.GRAM, To: coin, Amount: amount, Address: address,
	Sign: func(ctx context.Context, tx oneshot.Transaction) (oneshot.Signed, error) {
		request, err := json.Marshal(tx) // what TonConnect's sendTransaction takes: validUntil, network, from, messages
		// … send it to the wallet, wait for its answer
		return oneshot.Signed{BOC: boc}, err
	},
})
```

`Sign` gives back what the wallet gave: a BoC, a hash, or nothing. When the person says no, return `oneshot.CodeRejected`. After any other error the chain is asked whether the swap went out: `OnSignError` hears it at once, and it is not returned, it stands in the result as `SignError`. It may take as long as a person does. A wallet that says nothing (closed, on another device, the line to it lost) may have sent all the same, so after ten seconds the chain is asked beside it; when the swap is found there, or its time is over, the context `Sign` has got is cancelled and `Swap` goes on without it.

## A key

Free, with a limit on how often you ask. You make it yourself: log in with a TON wallet on [pepegun.app/api-token](https://pepegun.app/api-token) and give it a name. Up to five keys a wallet, each shown once. Your own fee, 0 to 1 %, is set there too and comes to that wallet. Need more requests? Write to [support](https://t.me/pepegungster) and say what you are building.

`p1s_sk_…` lives on your server and nowhere else.

## Step by step

`Swap` is these five calls; take them apart when you want a screen of your own between them.

```go
quote, err := shot.Quote(ctx, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: amount, Wallet: address, SlippageBps: 100, MaxMessages: 4})
// show it: quote.AmountOut, quote.MinAmountOut, quote.PriceImpactBps, quote.Fees, quote.Route.Legs

build, err := shot.Build(ctx, quote, oneshot.BuildParams{})                            // good for about half a minute after the quote
proof, err := oneshot.Verify(ctx, oneshot.VerifyParams{Quote: quote, Build: build})    // is it what the person agreed to?

boc := sendToTheWallet(proof.Transaction)
end, err := shot.Wait(ctx, build.TrackID, oneshot.WaitParams{Signed: oneshot.Signed{BOC: boc}, OnStatus: func(t *oneshot.Track) { fmt.Println(t.Status) }})
```

**Amounts** are whole numbers of the smallest unit, written out: `ParseGram("10")` is 10 GRAM, `ParseUnits("1.5", 6)` is 1.5 USD₮, `shot.Amount(ctx, coin, "1.5")` asks the coin's decimals for you. `FormatGram` and `FormatUnits` go back, `Amount.Int` gives a `*big.Int` to count with. There is no way to give a float: `0.1 + 0.2` is not `0.3`, and this is money.

**Which coin** a person means tells `shot.FindToken(ctx, "$dust")`: the one with exactly this ticker, the deepest of them, or the one at this address; never one that is only like it. `GRAM` and `TON` are understood wherever a coin is asked for.

**`MinAmountOut`** is the promise: the exchange pays at least that or gives the input back. `Swap` never takes a worse one silently; set `Confirm` to ask the person again. The first quote's price is the service's word, and no check can judge it: a program that nobody watches should hold a floor of its own, `SwapParams.MinAmountOut`.

**`MaxImpactBps`**: how far a swap may move the price. Without `Confirm` nobody looks at the quote, so more than 1500 (15 %) is refused with `high_impact` unless you allow it.

**`MaxMessages`**: how many messages the wallet signs at once: 4 for v4, 255 for W5. More messages, more pools at once, a better price for a large sum. `tonwallet` knows its own.

**A sale** needs GRAM in the wallet beside the tokens, about 0.33, most of which comes back: `quote.Transaction.RequiredBalanceNano`.

## The end of a swap

An end is a result, not an error.

| `Status` | |
|---|---|
| `success` | everything arrived (`res.OK()`) |
| `partial` | some parts arrived, the others came back: see `Received` and `Returned` |
| `stopped` | a route through another coin ended there because the price ran away: that coin is in the wallet. The quote says beforehand when it can happen (`Legs[…].Stop`) |
| `refunded` | the price passed the limit; the exchange returned the input |
| `failed`, `expired` | nothing left the wallet. If the wallet failed, its own error is in `SignError` |
| `unknown` | the chain gives no clear answer: look at the wallet. Without a `TxHash` it has not gone out yet, but still may |

`Received` is what the exchanges paid out, `Returned` what they gave back, and `Net` what the swap brought: on a sale the fees leave the wallet as messages of their own, and `Net` is without them. The network's own cost is in neither, 0.006 to 0.02 GRAM for each part of a swap.

The end is read from the chain, so it does not matter whether the wallet's answer was lost on the way, who pays for the gas, or whether the wallet has a second factor. Keep `build.TrackID` (`SwapParams.BeforeSign` is the place; a long text, up to 4,096 characters) and `shot.Wait(ctx, trackID, …)` goes on after a restart of your program.

**How long it takes.** A person has two minutes to sign (`ValidForSeconds`: 30 to 600), then nothing can go out any more and the end is told within seconds. A swap on its way is mostly there in under a minute; after ten the end is `unknown`. A context with a deadline stops the waiting earlier, not what was signed.

## When something goes wrong

Every error of the library is an `*oneshot.Error`, and its code can be asked for by itself. (What your own `BeforeSign` returns comes back as it is, and nothing was sent.)

```go
if errors.Is(err, oneshot.CodeRejected) { … }

var e *oneshot.Error
if errors.As(err, &e) {
	e.Code        // rejected, price_moved, insufficient_funds, no_market, unverified, rate_limited …
	e.Reason      // why in more detail, when there is more
	e.Requote()   // a new quote helps
	e.Retryable() // the same again in a moment may work; the library has already tried twice
	e.RequestID   // for a question to us
	e.TrackID()   // "": nothing was sent. Else the swap may have gone out: shot.Wait(ctx, e.TrackID(), …), never swap again before you know.
	              // Wait can fail as well: then err is what there is to tell
}
```

`risk_not_accepted`: our check says that this coin cannot be sold again, or that its wallet drops the least amount. Show it in so many words, then pass `Accept: []string{oneshot.RiskHoneypot}`. We do not decide for the person, and neither should a silent default.

`Confirm(ctx, quote, before)` is called again if the price has got worse before the transaction was ready, with the quote seen before: `words.Explain(quote, "en", before)` says first of all what has changed.

**Many at once** wait, they do not fail. The requests of one kind stand in a line and go out as your limit has room; ten prices at once with a free key take some six seconds. A request that would have to wait longer than `WithPatience` says (30 seconds by default) is refused at once with `rate_limited`.

`wallet_locked`: coins bought on Blum's launchpad stay locked in the wallet that bought them until their owner says once that they may leave it. `shot.Unlock(ctx, oneshot.UnlockParams{Token: coin, Wallet: mine})` is that word, checked and signed like a swap; then sell with a new quote.

## Words for people

The package `words` says all of it in a sentence, in English or Russian: the risks and warnings of a quote before a person agrees, what went wrong, how it ended.

```go
import "github.com/pepegunlab/1shot/go/words"

words.Explain(quote, "en") // The route goes through USD₮. If the price runs away on the second step, at least 6.9 USD₮ comes instead of JURY.
words.Explain(err, "en")   // The smallest swap here is 0.1 GRAM.
words.Explain(res, "ru")   // Готово: 1 208.4 NOT.
words.Explain(quote, "en", before) // The price has changed: 160 JURY instead of 200 JURY.
```

A coin's ticker is a stranger's word. `oneshot.NameOf(coin)` gives it fit for a screen, without hidden characters or line breaks, 24 characters at the most; `Explain` and `FormatAmount` do so by themselves. In HTML escape it as always.

`FormatAmount(amount, quote.To)`, or `quote.To.Text(amount)`, writes an amount as a person reads it: `4 123.45 DUST`.

## The check

`Swap` and `Verify` read the transaction back byte by byte: every message goes to an exchange's own contract or to a pool proven from its code and its first state; the parts add up to what was agreed; the least amount stands inside; the result, a refund and the change go to the person's wallet and to nobody else; no message more than the fee that was named. What it needs to know of the chain it asks of servers that are not ours.

```go
reads := oneshot.TonCenterReads(oneshot.ReadsOptions{Key: os.Getenv("TONCENTER_KEY")}) // make it once: it remembers for a while whose wallet is whose
shot.Swap(ctx, oneshot.SwapParams{…, Reads: reads})                                     // a service with many swaps: your own key or your own node
```

By default three public servers in turn. Nobody answers → the swap is not signed (`unverified`, and `errors.Is(err, oneshot.ErrUnread)`). `SkipVerify` switches the check off.

**Whom you trust with it.** The first of them that answers is believed. That a pool is a real one follows from its code and its address, so nobody can make one up; what it holds now, whose wallet is whose and how much a wallet holds is that one server's word. A false word lets a transaction pass only together with a service that lies to you in the same way. For more than that ask a node of your own: `Reads` is an interface of three short methods.

**What it cannot see is the price.** `AmountOut` and `MinAmountOut` are our service's word, and on a sale our fee is a thousandth of them. A person sees the numbers in `Confirm`; a program that sells by itself compares `quote.AmountOut` there with a price of its own: one far too good is as wrong as one far too bad.

## Your own key signs

`tonwallet.New(words, …)` is W5; `Options{Version: tonwallet.V4R2}` for the older one (the same words have another address there: `mine.Address()`). The words are checked, each against TON's list: a typing mistake is an error that names the word by its number, never another, empty wallet. `TonCenterKey` or `Endpoint` for your own access to the network, `Network` for another way to it. It signs all messages of a swap in one, one swap after another; make one for one wallet and share it. Any type with `Address`, `MaxMessages` and `Sign` will do in its place.

## A price that lives

A quote again whenever the chain moves it, at most once a second.

```go
import "github.com/pepegunlab/1shot/go/stream"

prices, err := stream.Watch(ctx, shot, oneshot.QuoteParams{From: oneshot.GRAM, To: coin, Amount: amount}, stream.Options{
	OnError: func(e *oneshot.Error, again time.Duration) { fmt.Println(words.Explain(e, "en"), again) }, // again 0: it stays so for this trade
})
if err != nil { // an amount or an address that is none
	return err
}
defer prices.Close()
for live := range prices.Quotes() {
	fmt.Println(live.N, live.Quote.To.Text(live.Quote.AmountOut))
}
return prices.Err() // why it is over; nil after Close
```

`prices.Update(params)` asks for another trade, and gives back an error for one that is none (a typed «0»): the last good trade goes on. Without `OnError` a trade the service refuses for good closes the channel, and `Err` has the reason.

## The rest

`Tokens`, `AllTokens`, `Token`, `TokensByAddress` (a wallet's coins at once, each with its price and picture: `WorthGram(units, coin)` says what a balance is worth), `Pools`, `AllPools`, `Venues` (what each exchange alone would give), `Balances`, `LatestSwaps`, `Me` (your own key: how often it may ask, its fee, how much it asked today), `Health`. Open to everybody, without a key: `Coins` and `Coin` (a coin as its page on [pepegun.app](https://pepegun.app/tokens) shows it: price, highest price, chart, pools, links) and `Stats` (how much people trade through PepeGun). `AllTokens` and `AllPools` are for `range` and need Go 1.23. `oneshot.WithOnResponse` hears every answer with its time and what is left of your limit; `WithHTTPClient` takes a client of your own. Your key goes to the address it was given for, and nowhere else: no request follows a redirect, one is told as `bad_response`.

**Fees.** 0.1 % of the GRAM in the swap, at least 0.01 GRAM, as one more message of the same transaction; it is in the quote: on top of what you pay in a purchase, already taken off `AmountOut` in a sale. Your own fee, up to 1 %, is set on your key and paid straight to the wallet you made it with: pass that address as `PartnerFeeTo` so that the check knows whose it is.

**Examples**: [a program with its own key](examples/ownkey/main.go) · [a price watcher](examples/watch/main.go)
