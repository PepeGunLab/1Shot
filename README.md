# 1Shot

Swaps on TON at the best price over DeDust, STON.fi, TONCO, BidAsk, swap.coffee and moon.cx, for your wallet, bot or mini app. The libraries of the [PepeGun](https://pepegun.app) 1Shot API.

You get a transaction for the user's own wallet. Nobody holds a key or a coin, and before the wallet sees anything the library checks every message of it against the chain.

| | | |
|---|---|---|
| [TypeScript](typescript) | `npm i @pepegun/1shot` | Node, browsers, Telegram mini apps, Deno, Bun |
| [Python](python) | `pip install pepegun-1shot` | plain and asyncio, 3.9 and newer |
| [Go](go) | `go get github.com/pepegunlab/1shot/go` | 1.22 and newer |

All three do the same thing by the same rules and need nothing else installed.

```ts
const result = await shot.swap({ from: GRAM, to: coin, amount: parseGram('10'), wallet, sign: (tx) => tonConnectUI.sendTransaction(tx) });
```
```python
result = shot.swap(GRAM, coin, parse_gram("10"), wallet=KeyWallet(words))
```
```go
result, err := shot.Swap(ctx, oneshot.SwapParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: mine})
```

**A key** is free, with a limit on how often you ask: log in with a TON wallet on [pepegun.app/api-token](https://pepegun.app/api-token) and give it a name.
**Documentation**: [docs.pepegun.app/en/api](https://docs.pepegun.app/en/api), по-русски: [docs.pepegun.app/api](https://docs.pepegun.app/api). The contract itself: [openapi.yaml](openapi.yaml).

## The check in a language of your own

[vectors](vectors) holds 101 real transactions that have to pass the check and 3,653 altered ones that have to be refused, with every answer of the chain they need. The three libraries are judged by them; a fourth one can be too.

## Something is wrong

A bug: open an issue, with the `requestId` of the error if there is one. Never with a key or a wallet's words in it. A hole: [SECURITY.md](SECURITY.md).

MIT
