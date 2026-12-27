# Changes

## 1.1.0

Three calls that need no key: `Coins` lists every coin with a page of its own on pepegun.app, `Coin` gives what stands on that page (price, highest price, a chart, pools, links), `Stats` tells how much people trade through PepeGun, by day, by exchange and by the way of trading. Nothing in your code has to change.

## 1.0.1

**Update if you make a wallet of words.** `tonwallet.New` looks every word up in TON's list now and names a mistyped one by its number. Before, one mistyped phrase in 256 was taken all the same, and opened another wallet, an empty one.

The other checks are stricter too; nothing in your code has to change. The fee of a sale is held against `AmountOut`, the number a person is shown, and a quote whose own numbers do not hold together is refused, by `Swap` and by `Verify` alone: with a slippage near 100 % a false quote could carry any fee before. `Verify` wants the quote as it came, `AmountOut` and the fees with it. Your key goes to the address it was given for and nowhere else: no request follows a redirect, neither to our API nor to TON Center or TON API, whatever your own `http.Client` does otherwise (it is left as it is), and one is told as `bad_response` (if your base URL begins with `http://`, make it `https://`). An answer without what the contract has in it is `bad_response` and never a panic, and once a wallet has signed nothing in it hides the status or the `TrackID`. A quote whose least amount is nothing is `amount_too_small`; a secret key in a browser's worker (WebAssembly) `unsafe_key`, as on a page. Whose wallet is whose is asked anew after ten minutes, and `010` in an answer is ten, not eight.

## 1.0.0

Coins carry their price in GRAM, how many there are and a picture; `TokensByAddress` asks for a wallet's coins at once, and `WorthGram` says what a balance is worth. The latest swaps come with what 1Shot has saved in all.

## 1.0.0-rc.1

The first version for API v1: quotes, builds, tracking, `Swap` and `Wait`, `Unlock` for coins from Blum's launchpad, the check of a transaction against the chain, the stream of quotes, a wallet with its own key, sentences for people.
