# pepegun-1shot

Swaps on TON at the best price over DeDust, STON.fi, TONCO, BidAsk, swap.coffee and moon.cx: one pool, several at once, or a way through another coin, whichever gives more.
You get a transaction for the user's own wallet. Nobody holds a key or a coin, and before the wallet sees anything the library checks every message of it against the chain.

```python
from pepegun_oneshot import GRAM, OneShot, explain, format_amount, parse_gram
from pepegun_oneshot.ton import KeyWallet

shot = OneShot(os.environ["ONESHOT_KEY"])
coin = shot.find("DUST")                                   # exactly this ticker, or the coin at an address
quote = shot.quote(GRAM, coin.address, parse_gram("10"))
print(format_amount(quote.amount_out, quote.to))           # 4 123.45 DUST

mine = KeyWallet(os.environ["WALLET_WORDS"])
result = shot.swap(GRAM, coin.address, parse_gram("10"), wallet=mine)
print(*explain(result))                                    # Done: 4 123.45 DUST.
```

[Documentation](https://docs.pepegun.app/en/api) · `pip install pepegun-1shot`, with a key of your own `pip install "pepegun-1shot[ton]"` · Python 3.9+ · nothing else is installed · typed

Under asyncio everything is the same with an `await`:

```python
from pepegun_oneshot import AsyncOneShot

shot = AsyncOneShot(os.environ["ONESHOT_KEY"])
result = await shot.swap(GRAM, coin, parse_gram("10"), wallet=address, sign=connector_send)
```

`sign` hands the transaction to the person's wallet and gives back what it gave: a BoC, a hash, `{"boc": …}` or nothing. The transaction is a dict in TonConnect's own form: `validUntil`, `network`, `from`, `messages`. When the person says no, raise `OneShotError("rejected", "…")`. After any other error the chain is asked whether the swap went out: `on_sign_error` hears it at once, and it is never raised, it stands in the result as `sign_error`. A wallet that says nothing (closed, on another device, the line to it lost) may have sent all the same: after ten seconds `AsyncOneShot` asks the chain beside it. The plain `OneShot` waits as long as `sign` does, so give it a time limit of its own.

## A key

Free, with a limit on how often you ask. You make it yourself: log in with a TON wallet on [pepegun.app/api-token](https://pepegun.app/api-token) and give it a name. Up to five keys a wallet, each shown once. Your own fee, 0 to 1 %, is set there too and comes to that wallet. Need more requests? Write to [support](https://t.me/pepegungster) and say what you are building.

`p1s_sk_…` lives on your server and nowhere else.

## Step by step

`swap()` is these five calls; take them apart when you want a screen of your own between them.

```python
from pepegun_oneshot.verify import verify_build            # asyncio: averify_build

quote = shot.quote(GRAM, coin, parse_gram("10"), wallet=address, slippage_bps=100, max_messages=4)
# show it: quote.amount_out, quote.min_amount_out, quote.price_impact_bps, quote.fees, quote.route.legs

build = shot.build(quote)                                  # good for about half a minute after the quote
proof = verify_build(quote, build)                         # is it what the person agreed to?
if not proof.ok:
    raise RuntimeError(proof.why)

boc = send_to_the_wallet(proof.transaction)
end = shot.wait(build, boc=boc, on_status=lambda t: print(t.status))
```

**Amounts** are `int` in the smallest unit: `parse_gram("10")` is 10 GRAM, `parse_units("1.5", 6)` is 1.5 USD₮, `shot.amount(coin, "1.5")` asks the coin's decimals for you. `format_gram` and `format_units` go back, `format_amount(amount, quote.to)` writes it for a person: `12 500.25 NOT`. A `float` is refused: `0.1 + 0.2` is not `0.3`, and this is money.

**Which coin** a person means tells `shot.find("$dust")`: the one with exactly this ticker, the deepest of them, or the one at this address; never one that is only like it. Anybody may give a coin any ticker: show `coin.friendly` too. `GRAM` and `TON` are understood wherever a coin is asked for.

**`min_amount_out`** is the promise: the exchange pays at least that or gives the input back. `swap()` never takes a worse one silently; pass `confirm=…` to ask the person again. The first quote's price is the service's word, and no check can judge it: a program that nobody watches should hold a floor of its own, `min_amount_out`.

**`max_impact_bps`**: how far a swap may move the price. Without `confirm` nobody looks at the quote, so more than 1500 (15 %) is refused with `high_impact` unless you allow it.

**`max_messages`**: how many messages the wallet signs at once: 4 for v4, 255 for W5. More messages, more pools at once, a better price for a large sum. `KeyWallet` knows its own.

**A sale** needs GRAM in the wallet beside the tokens, about 0.33, most of which comes back: `quote.transaction.required_balance_nano`.

## The end of a swap

An end is a result, not an error.

| `status` | |
|---|---|
| `success` | everything arrived (`result.ok`) |
| `partial` | some parts arrived, the others came back: see `received` and `returned` |
| `stopped` | a route through another coin ended there because the price ran away: that coin is in the wallet. The quote says beforehand when it can happen (`legs[…].stop`) |
| `refunded` | the price passed the limit; the exchange returned the input |
| `failed`, `expired` | nothing left the wallet. If the wallet failed, its own error is in `sign_error` |
| `unknown` | the chain gives no clear answer: look at the wallet. Without a `tx_hash` it has not gone out yet, but still may |

`received` is what the exchanges paid out, `returned` what they gave back, and `net` what the swap brought: on a sale the fees leave the wallet as messages of their own, and `net` is without them. The network's own cost is in neither, 0.006 to 0.02 GRAM for each part of a swap.

The end is read from the chain, so it does not matter whether the wallet's answer was lost on the way, who pays for the gas, or whether the wallet has a second factor. Keep `build.track_id` (`before_sign=lambda quote, build: save(build.track_id)`; a long text, up to 4,096 characters) and `shot.wait(track_id)` goes on after a restart of your program.

**How long it takes.** A person has two minutes to sign (`valid_for_seconds`: 30 to 600), then nothing can go out any more and the end is told within seconds. A swap on its way is mostly there in under a minute; after ten the end is `unknown`. Under asyncio `asyncio.wait_for(shot.swap(…), 180)` stops the waiting earlier, not what was signed.

## When something goes wrong

Everything the library raises is a `OneShotError`. (What your own `confirm` or `before_sign` raises comes out as it is, and nothing was sent.)

```python
try:
    shot.swap(…)
except OneShotError as e:
    e.track_id     # None: nothing was sent. Else the swap may have gone out: shot.wait(e.track_id), never swap again before you know.
                   # `wait` can fail as well: then `e` is what there is to tell
    e.code         # 'rejected', 'price_moved', 'insufficient_funds', 'no_market', 'unverified', 'rate_limited' …
    e.reason       # why in more detail, when there is more
    e.requote      # a new quote helps
    e.retryable    # the same again in a moment may work; the library has already tried twice
    e.request_id   # for a question to us
```

`risk_not_accepted`: our check says that this coin cannot be sold again, or that its wallet drops the least amount. Show it in so many words, then pass `accept=["honeypot"]`. We do not decide for the person, and neither should a silent default.

`confirm(quote, before)` is called again if the price has got worse before the transaction was ready, with the quote seen before: `explain(quote, before=before)` says first of all what has changed.

**Many at once** wait, they do not fail. The requests of one kind stand in a line and go out as your limit has room; ten prices at once with a free key take some six seconds. A request that would have to wait longer than `patience` (30 seconds unless you say otherwise) is refused at once with `rate_limited`.

## Words for people

All of it in a sentence, in English or Russian: the risks and warnings of a quote before a person agrees, what went wrong, how it ended.

```python
from pepegun_oneshot import explain

explain(quote)           # ['The route goes through USD₮. If the price runs away on the second step, at least 6.9 USD₮ comes instead of JURY.']
explain(error)           # ['The smallest swap here is 0.1 GRAM.']
explain(result, "ru")    # ['Готово: 1 208.4 NOT.']
explain(quote, before=before)  # ['The price has changed: 160 JURY instead of 200 JURY.']
```

A coin's ticker is a stranger's word. `name_of(coin)` gives it fit for a screen, without hidden characters or line breaks, 24 characters at the most; `explain` and `format_amount` do so by themselves. In HTML escape it as always.

## The check

`swap()` and `verify_build()` read the transaction back byte by byte: every message goes to an exchange's own contract or to a pool proven from its code and its first state; the parts add up to what was agreed; the least amount stands inside; the result, a refund and the change go to the person's wallet and to nobody else; no message more than the fee that was named. What it needs to know of the chain it asks of servers that are not ours.

```python
from pepegun_oneshot.verify import toncenter_reads, tonapi_reads

reads = toncenter_reads(os.environ["TONCENTER_KEY"])       # make it once: it remembers for a while whose wallet is whose
shot.swap(…, verify=reads)                                 # a service with many swaps: your own key or your own node
```

By default three public servers in turn. Nobody answers → the swap is not signed (`unverified`, `details["unread"]`). `verify=False` switches it off.

**Whom you trust with it.** The first of them that answers is believed. That a pool is a real one follows from its code and its address, so nobody can make one up; what it holds now, whose wallet is whose and how much a wallet holds is that one server's word. A false word lets a transaction pass only together with a service that lies to you in the same way. For more than that ask a node of your own: `reads` is an object with three short methods.

**What it cannot see is the price.** `amount_out` and `min_amount_out` are our service's word, and on a sale our fee is a thousandth of them. A person sees the numbers in `confirm`; a program that sells by itself compares `quote.amount_out` there with a price of its own: one far too good is as wrong as one far too bad.

## Your own key signs

`KeyWallet(words)` is W5; `version="v4r2"` for the older one (the same words have another address there: `mine.address`); `toncenter_key=…` or `endpoint=…` for your own access to the network. The words are checked, each against TON's list: a typing mistake is an error that names the word by its number, never another, empty wallet. It signs all messages of a swap in one, one swap after another, from threads and from asyncio alike; one object for one wallet. Any object with `address`, `max_messages` and `sign(transaction)` will do in its place.

Coins bought on **Blum's** launchpad are locked in the wallet that bought them: selling them answers `wallet_locked` until their owner has said once that they may leave it. `shot.unlock(coin, wallet=mine)` is that one word, checked before it is signed like everything else.

## A price that lives

Under asyncio: a quote again whenever the chain moves it, at most once a second.

```python
from pepegun_oneshot.stream import watch

def trouble(e, again):                                     # again None: it stays so for this trade
    print(*explain(e), again)

async with watch(shot, GRAM, coin, parse_gram("100"), on_error=trouble) as prices:
    async for live in prices:
        print(format_amount(live.quote.amount_out, live.quote.to))
```

`prices.update(amount=…)` asks for another trade, `await prices.close()` ends the loop. An amount that is none (a typed «0») is raised right there, and the last good trade goes on. Without `on_error` a trade the service refuses for good ends the loop with that error.

## The rest

`tokens`, `all_tokens`, `token`, `tokens_by_address` (a wallet's coins at once, each with its price and picture: `worth_gram(units, coin)` says what a balance is worth), `pools`, `all_pools`, `venues` (what each exchange alone would give), `balances`, `latest_swaps`, `me` (your own key: its limits, its fee, how much it asked today), `health`. Open to everybody, without a key: `coins` and `coin` (a coin as its page on [pepegun.app](https://pepegun.app/tokens) shows it: price, highest price, chart, pools, links) and `stats` (how much people trade through PepeGun). `OneShot(on_response=…)` hears every answer with its time and what is left of your limit. A program with a session of its own gives it, and one with many people at once should have one: `transport=aiohttp_transport(session)`, `httpx_transport(client)`, `requests_transport(session)`. Your key goes to the address it was given for, and nowhere else: no request follows a redirect, one is told as `bad_response`. (A transport of your own has to keep to that.)

**Fees.** 0.1 % of the GRAM in the swap, at least 0.01 GRAM, as one more message of the same transaction; it is in the quote: on top of what you pay in a purchase, already taken off `amount_out` in a sale. Your own fee, up to 1 %, is set on your key and paid straight to the wallet you made it with: pass that address as `partner_fee_to` so that the check knows whose it is.

**Examples**: [a bot with its own key](https://github.com/PepeGunLab/1Shot/blob/main/python/examples/own_key.py) · [a Telegram bot where people sign in their own wallets](https://github.com/PepeGunLab/1Shot/blob/main/python/examples/telegram_bot.py) · [a price watcher](https://github.com/PepeGunLab/1Shot/blob/main/python/examples/watch.py)
