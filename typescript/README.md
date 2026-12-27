# @pepegun/1shot

Swaps on TON at the best price over DeDust, STON.fi, TONCO, BidAsk, swap.coffee and moon.cx: one pool, several at once, or a way through another coin, whichever gives more.
You get a transaction for the user's own wallet. Nobody holds a key or a coin, and before the wallet sees anything the library checks every message of it against the chain.

What does it cost now? Nothing moves, no wallet is needed:

```ts
import { formatAmount, GRAM, OneShot, parseGram } from '@pepegun/1shot';

const shot = new OneShot({ apiKey: process.env.ONESHOT_KEY });
const coin = await shot.find('DUST');  // exactly this ticker, or the coin at an address
const quote = await shot.quote({ from: GRAM, to: coin.address, amount: parseGram('10') });
console.log(formatAmount(quote.amountOut, quote.to));  // 4 123.45 DUST
```

A swap in a page or a mini app, signed by the person's own wallet:

```ts
import { explain } from '@pepegun/1shot/words';

const shot = new OneShot({ apiKey: 'p1s_pk_…' });
const result = await shot.swap({
  from: GRAM, to: coin.address, amount: parseGram('10'), wallet: tonConnectUI.account!.address,
  // the price and every risk in words. Called again, with the quote seen before, if the price has got worse meanwhile
  confirm: async (q, before) => (await show(q, explain(q, 'en', before))) && { accept: q.mustAccept },
  beforeSign: ({ build }) => localStorage.setItem('swap', build.trackId),  // a phone may load the page anew: shot.wait(trackId)
  sign: (tx) => tonConnectUI.sendTransaction(tx),
});
console.log(...explain(result));  // Done: 4 123.45 DUST.
```

With a key of your own, for a bot: [below](#your-own-key-signs).

[Documentation](https://docs.pepegun.app/en/api) · `npm i @pepegun/1shot` · no dependencies · Node 18+, browsers, Telegram mini apps, Deno, Bun · ESM and CommonJS · 9 KB compressed; the check another 22 KB, loaded when it is needed; the words for people 8 KB

## A key

Free, with a limit on how often you ask. You make it yourself: log in with a TON wallet on [pepegun.app/api-token](https://pepegun.app/api-token) and give it a name. Up to five keys a wallet, each shown once. Your own fee, 0 to 1 %, is set there too and comes to that wallet. Need more requests? Write to [support](https://t.me/pepegungster) and say what you are building.

| | |
|---|---|
| `p1s_sk_…` | for your server. Never in a page: the library refuses to start with one in a browser |
| `p1s_pk_…` | for a page or a mini app: prices and swaps. Works only from the addresses you name, `http://localhost:3000` too. Its limit is one for all visitors together |

## Step by step

`swap()` is these five calls; take them apart when you want a screen of your own between them.

```ts
import { verifyBuild } from '@pepegun/1shot/verify';

const quote = await shot.quote({ from: GRAM, to: coin, amount: parseGram('10'), slippageBps: 100, wallet, maxMessages: 4 });
// show it: quote.amountOut, quote.minAmountOut, quote.priceImpactBps, quote.fees, quote.route.legs

const build = await shot.build(quote);                     // good for about half a minute after the quote
const proof = await verifyBuild({ quote, build });         // is it what the person agreed to?
if (!proof.ok) throw new Error(proof.why);

const { boc } = await tonConnectUI.sendTransaction(proof.transaction);
const end = await shot.wait(build, { boc, onStatus: (t) => console.log(t.status) });
```

**Amounts** are whole numbers of the smallest unit, as strings: `parseGram('10')` is 10 GRAM, `parseUnits('1.5', 6)` is 1.5 USD₮, `await shot.amount(coin, '1.5')` asks the coin's decimals for you. `formatGram` and `formatUnits` go back, `formatAmount(amount, quote.to)` writes it for a person: `12 500.25 NOT`. A JavaScript number is refused: `0.1 + 0.2` is not `0.3`, and this is money.

**Which coin** a person means tells `shot.find('$dust')`: the one with exactly this ticker, the deepest of them, or the one at this address; never one that is only like it. Anybody may give a coin any ticker: show `coin.friendly` too. `GRAM` and `TON` are understood wherever a coin is asked for.

**`minAmountOut`** is the promise: the exchange pays at least that or gives the input back. `swap()` never takes a worse one silently; pass `confirm: (quote) => …` to ask the person again: `true` or `{ accept: quote.mustAccept }` is a yes. The first quote's price is the service's word, and no check can judge it: a program that nobody watches should hold a floor of its own, `minAmountOut`.

**`maxImpactBps`**: how far a swap may move the price. Without `confirm` nobody looks at the quote, so more than 1500 (15 %) is refused with `high_impact` unless you allow it.

**`maxMessages`**: how many messages the wallet signs at once. TonConnect tells it (`SendTransaction.maxMessages`); 4 for v4, 255 for W5. More messages, more pools at once, a better price for a large sum.

**A sale** needs GRAM in the wallet beside the tokens, about 0.33, most of which comes back: `quote.transaction.requiredBalanceNano`.

An option the library does not know is refused by its name (`invalid_request`): a misspelt `minAmountOut` is not a guard that is silently missing.

## The end of a swap

An end is a result, not an error.

| `status` | |
|---|---|
| `success` | everything arrived |
| `partial` | some parts arrived, the others came back: see `received` and `returned` |
| `stopped` | a route through another coin ended there because the price ran away: that coin is in the wallet. The quote says beforehand when it can happen (`legs[].stop`) |
| `refunded` | the price passed the limit; the exchange returned the input |
| `failed`, `expired` | nothing left the wallet. If the wallet failed, its own error is in `signError` |
| `unknown` | the chain gives no clear answer: look at the wallet. Without a `txHash` it has not gone out yet, but still may |

`received` is what the exchanges paid out, `returned` what they gave back, and `net` what the swap brought: on a sale the fees leave the wallet as messages of their own, and `net` is without them. The network's own cost is in neither, 0.006 to 0.02 GRAM for each part of a swap.

The end is read from the chain, so it does not matter whether the wallet's answer was lost on the way or never came, who pays for the gas, or whether the wallet has a second factor. Keep `build.trackId` (`beforeSign: ({ build }) => save(build.trackId)`; a long text, up to 4,096 characters) and `shot.wait(trackId)` goes on after a restart of your program.

**How long it takes.** A person has two minutes to sign (`validForSeconds`: 30 to 600), then nothing can go out any more and the end is told within seconds. A swap on its way is mostly there in under a minute; after ten the end is `unknown`. `signal: AbortSignal.timeout(180_000)` stops the waiting earlier, not what was signed.

## When something goes wrong

Everything the library throws is a `OneShotError`. (What your own `confirm` or `beforeSign` throws comes out as it is, and nothing was sent.)

```ts
try { await shot.swap(params); }
catch (e) {
  if (!(e instanceof OneShotError)) throw e;
  e.trackId;    // null: nothing was sent. Else the swap may have gone out: shot.wait(e.trackId), never swap again before you know.
                // `wait` can fail as well: then `e` is what there is to tell
  e.code;       // 'rejected', 'price_moved', 'insufficient_funds', 'no_market', 'unverified', 'rate_limited' …
  e.reason;     // why in more detail, when there is more
  e.requote;    // a new quote helps
  e.retryable;  // the same again in a moment may work; the library has already tried twice
  e.requestId;  // for a question to us
}
```

`risk_not_accepted`: our check says that this coin cannot be sold again, or that its wallet drops the least amount. Show it in so many words, then pass `accept: ['honeypot']`. We do not decide for the person, and neither should a silent default.

The person says no in a wallet you reach by a way of your own: `throw new OneShotError({ code: 'rejected', message: 'no' })` in `sign`. After any other error, or ten seconds without a word, the chain is asked whether the swap went out, until its time is over. `onSignError` hears the wallet's error at once; it is never thrown, it stands in the result as `signError`.

**Many at once** wait, they do not fail. The requests of one kind stand in a line and go out as your limit has room; ten prices at once with a free key take some six seconds. A request that would have to wait longer than `patienceMs` (30 seconds unless you say otherwise) is refused at once with `rate_limited`.

## Words for people

All of it in a sentence, in English or Russian: the risks and warnings of a quote before a person agrees, what went wrong, how it ended.

```ts
import { explain } from '@pepegun/1shot/words';

explain(quote);          // ['The route goes through USD₮. If the price runs away on the second step, at least 6.9 USD₮ comes instead of JURY.']
explain(error);          // ['The smallest swap here is 0.1 GRAM.']
explain(result, 'ru');   // ['Готово: 1 208.4 NOT.']
explain(quote, 'en', before);  // ['The price has changed: 160 JURY instead of 200 JURY.']
```

A coin's ticker is a stranger's word. `nameOf(coin)` gives it fit for a screen, without hidden characters or line breaks, 24 characters at the most; `explain` and `formatAmount` do so by themselves. In HTML escape it as always.

## The check

`swap()` and `verifyBuild()` read the transaction back byte by byte: every message goes to an exchange's own contract or to a pool proven from its code and its first state; the parts add up to what was agreed; the least amount stands inside; the result, a refund and the change go to the person's wallet and to nobody else; no message more than the fee that was named. What it needs to know of the chain it asks of servers that are not ours.

```ts
import { publicReads, toncenterReads, tonapiReads } from '@pepegun/1shot/verify';
await shot.swap({ …, verify: toncenterReads({ apiKey }) });   // a service with many swaps: your own key or your own node
```

By default three public servers in turn. Nobody answers → the swap is not signed (`unverified`, `details.unread`). `verify: false` switches it off.

**Whom you trust with it.** The first of them that answers is believed. That a pool is a real one follows from its code and its address, so nobody can make one up; what it holds now, whose wallet is whose and how much a wallet holds is that one server's word. A false word lets a transaction pass only together with a service that lies to you in the same way. For more than that ask a node of your own: `Reads` is three short questions.

**What it cannot see is the price.** `amountOut` and `minAmountOut` are our service's word, and on a sale our fee is a thousandth of them. A person sees the numbers in `confirm`; a program that sells by itself compares `quote.amountOut` there with a price of its own: one far too good is as wrong as one far too bad.

## Your own key signs

For a bot or a service (`npm i @ton/core @ton/ton @ton/crypto`):

```ts
import { keyWallet } from '@pepegun/1shot/ton';

const mine = await keyWallet({ words: process.env.WALLET_WORDS! });  // the 24 words, a W5 wallet
await shot.swap({ from: GRAM, to: coin, amount: parseGram('10'), ...mine });
```

It signs all messages in one, one swap after another. The words are checked, each against TON's list: a typing mistake is an error that names the word by its number, never another, empty wallet. `version: 'v4r2'` for the older wallet (the same words have another address there: `mine.wallet`), `toncenterKey` or `endpoint` for your own access to the network. A wallet of another kind, or a key that is not kept as words: `keyWallet({ contract, secretKey, client })` with those of `@ton/ton`. [examples/own-key.ts](examples/own-key.ts)

Coins bought on **Blum's** launchpad are locked in the wallet that bought them: selling them answers `wallet_locked` until their owner has said once that they may leave it. `await shot.unlock({ token, ...mine })` is that one word, checked before it is signed like everything else.

## A price that lives

For servers: a quote again whenever the chain moves it, at most once a second.

```ts
import { watch } from '@pepegun/1shot/stream';

const prices = watch(shot, { from: GRAM, to: coin, amount: parseGram('100') }, {
  onError: (e, again) => console.log(...explain(e), again),  // again null: it stays so for this trade
});
for await (const { quote, venues } of prices) console.log(formatAmount(quote.amountOut, quote.to));
```

`prices.update({ amount })` asks for another trade, `prices.close()` ends the loop. An amount that is none (a typed «0») is thrown right there, and the last good trade goes on. Without `onError` a trade the service refuses for good ends the loop with that error.

Node 22 and newer have a WebSocket; for an older one `npm i ws` and pass its `WebSocket` beside `onError`. Without one, and while a connection is lost, the quotes come from plain requests every ten seconds (`live` says which).

## The rest

`tokens`, `allTokens`, `token`, `tokensByAddress` (a wallet's coins at once, each with its price and picture: `worthGram(units, coin)` says what a balance is worth), `pools`, `allPools`, `venues` (what each exchange alone would give), `balances`, `latestSwaps`, `me` (your own key: its limits, its fee, how much it asked today), `health`. Open to everybody, without a key: `coins` and `coin` (a coin as its page on [pepegun.app](https://pepegun.app/tokens) shows it: price, highest price, chart, pools, links) and `stats` (how much people trade through PepeGun). Every method takes `{ signal }`. `new OneShot({ onResponse })` hears every answer with its time and what is left of your limit. Your key goes to the address it was given for, and nowhere else: no request follows a redirect, one is told as `bad_response`. (A `fetch` of your own gets `redirect: 'manual'` and has to keep to it.)

**Fees.** 0.1 % of the GRAM in the swap, at least 0.01 GRAM, as one more message of the same transaction; it is in the quote: on top of what you pay in a purchase, already taken off `amountOut` in a sale. Your own fee, up to 1 %, is set on your key and paid straight to the wallet you made it with: pass that address as `partnerFeeTo` so that the check knows whose it is.

**Examples**: [a Telegram mini app](examples/miniapp.tsx) · [a bot with its own key](examples/own-key.ts) · [a price watcher](examples/watch.ts)
