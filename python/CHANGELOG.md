# Changes

## 1.1.0

Three calls that need no key: `coins` lists every coin with a page of its own on pepegun.app, `coin` gives what stands on that page (price, highest price, a chart, pools, links), `stats` tells how much people trade through PepeGun, by day, by exchange and by the way of trading. Nothing in your code has to change.

## 1.0.1

**Update if you make a wallet of words.** `KeyWallet(words)` looks every word up in TON's list now and names a mistyped one by its number. Before, one mistyped phrase in 256 was taken all the same, and opened another wallet, an empty one.

The other checks are stricter too; nothing in your code has to change. The fee of a sale is held against `amount_out`, the number a person is shown, and a quote whose own numbers do not hold together is refused, by `swap()` and by `verify_build` alone: with a slippage near 100 % a false quote could carry any fee before. `verify_build` wants the quote as it came, `amount_out` and the fees with it. Your key goes to the address it was given for and nowhere else: no transport follows a redirect, neither to our API nor to TON Center or TON API, and one is told as `bad_response` (if your `base_url` begins with `http://`, make it `https://`); and the library no longer installs an opener of `urllib` for your whole program. An answer that is not the contract's is always a `OneShotError`, and once a wallet has signed nothing in it hides the status or the `track_id`. One `KeyWallet` signs one swap after another from threads and from asyncio at once. A `confirm` that gives back a dictionary or another object is an error (`invalid_request`), a quote whose least amount is nothing `amount_too_small`, a `Decimal` of a million figures an error at once. Whose wallet is whose is asked anew after ten minutes.

## 1.0.0

Coins carry their price in GRAM, how many there are and a picture; `tokens_by_address` asks for a wallet's coins at once, and `worth_gram` says what a balance is worth. The latest swaps come with what 1Shot has saved in all.

## 1.0.0rc1

The first version for API v1: quotes, builds, tracking, `swap()` and `wait()`, plain and under asyncio, the check of a transaction against the chain, the stream of quotes, a wallet with its own key, sentences for people.
