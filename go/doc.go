// Package oneshot swaps on TON at the best price over DeDust, STON.fi, TONCO, BidAsk, swap.coffee and moon.cx: one pool, several at once, or a way through another coin, whichever gives more.
//
// It gives a transaction for the user's own wallet. Nobody holds a key or a coin, and before the wallet sees anything the library checks every message of it against the chain. It needs nothing but Go's standard
// library.
//
//	shot := oneshot.New(os.Getenv("ONESHOT_KEY"))
//	mine, err := tonwallet.New(os.Getenv("WALLET_WORDS"), tonwallet.Options{})
//	…
//	res, err := shot.Swap(ctx, oneshot.SwapParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: mine})
//	…
//	fmt.Println(words.Explain(res, "en")[0]) // Done: 4 123.45 DUST.
//
// # Step by step
//
// [Client.Swap] is five calls that can be made one by one: [Client.Quote] finds the best way for an amount, [Client.Build] makes the transaction for it, [Verify] proves the transaction, the wallet signs it, and
// [Client.Wait] tells the end.
//
// The package tonwallet beside this one is a wallet whose key is yours; for the wallets of others hand [SwapParams] an Address and a [SignFunc]. The package stream quotes a trade again whenever its price moves. The
// package words says a quote's warnings, an error and an end in sentences for people.
//
// # Amounts
//
// An [Amount] is a whole number of a coin's smallest unit, written out: "10000000000" is 10 GRAM. [ParseGram] and [ParseUnits] read a person's number, [Client.Amount] asks a coin's decimals for you, [FormatAmount]
// writes one with its coin, and [Amount.Int] gives a big.Int to count with. There is no way to use a float.
//
// # Ends and errors
//
// How a swap ended is a result, not an error: a price that passed the limit gives a [SwapResult] with [StatusRefunded] and what came back. Everything that prevented a swap is an *[Error]. Its [Code] can be asked
// for by errors.Is:
//
//	switch {
//	case errors.Is(err, oneshot.CodeRejected): // the person said no
//	case errors.Is(err, oneshot.CodePriceMoved): // show the new price: err's Quote
//	}
//
// An error with an [Error.TrackID] came after the wallet was asked: the swap may have gone out, and [Client.Wait] tells what became of it. Never swap again before you know. Without one nothing was sent. What the
// wallet's own Sign failed with is no error of [Client.Swap]: it stands beside the end, in [SwapResult.SignError].
//
// # What is proven, and what is not
//
// [Client.Quote] holds every quote against the question, [Verify] every transaction against the quote and the chain. What no check can see is whether the price is a good one: MinAmountOut of the first quote is the
// service's word. A program that nobody watches should hold a floor of its own, [SwapParams.MinAmountOut].
//
// # Many at once
//
// Every call takes a context first and stops with it. A [Client] may be used from many goroutines, keeps nothing running and needs no closing. Many requests at once wait for each other when the key's limit is used
// up, 30 seconds at the most ([WithPatience]).
package oneshot
