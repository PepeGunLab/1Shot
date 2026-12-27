# Changes

## 1.1.0

Three calls that need no key: `coins` lists every coin with a page of its own on pepegun.app, `coin` gives what stands on that page (price, highest price, a chart, pools, links), `stats` tells how much people trade through PepeGun, by day, by exchange and by the way of trading. Nothing in your code has to change.

## 1.0.1

Checks made stricter; nothing in your code has to change. The fee of a sale is held against `amountOut`, the number a person is shown, and a quote whose own numbers do not hold together is refused, by `swap()` and by `verifyBuild` alone: with a slippage near 100 % a false quote could carry any fee before. Your key goes to the address it was given for and nowhere else: no request follows a redirect, neither to our API nor to TON Center or TON API, and one is told as `bad_response` (if your `baseUrl` begins with `http://`, make it `https://`). `verifyBuild` wants the quote as it came, `amountOut` and the fees with it. A mistyped word of `keyWallet({ words })` is named by its number. An answer that is not the contract's is always a `OneShotError`, and once a wallet has signed nothing in it hides the status or the `trackId`. A `confirm` that gives back an object without `accept` is an error (`invalid_request`), a quote whose least amount is nothing `amount_too_small`, a secret key in a browser's worker `unsafe_key`, as on a page. Whose wallet is whose is asked anew after ten minutes.

## 1.0.0

Coins carry their price in GRAM, how many there are and a picture; `tokensByAddress` asks for a wallet's coins at once, and `worthGram` says what a balance is worth. The latest swaps come with what 1Shot has saved in all.

## 1.0.0-rc.1

The first version for API v1: quotes, builds, tracking, `swap()` and `wait()`, the check of a transaction against the chain, the stream of quotes, a wallet with its own key, sentences for people.
