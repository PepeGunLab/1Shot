# The vectors

What the check before a signature is judged by, in every language.

`verify.json.gz`: `{ codes: { name: BoC }, cases: [ { name, ask, request, reads, expect, altered } ], unlocks: [ the same ] }`

- `ask`: what the person agreed to: side, wallet, the coin, the amount in, the least out, slippage, fees, how many messages the wallet signs, the time. Amounts are decimal strings.
- `request`: a real transaction for it, in TonConnect's form.
- `reads`: the chain's answers. `accounts`: address → `null` (nothing there) or `{ code: a name in codes, data: BoC, balance: nanoGRAM }`; `wallets`: `coin|owner` → address; `held`: wallet → amount. Everything a case asks for is in it: a question that is not there is a mistake of the port.
- `expect`: the honest request passes with exactly these legs, this gas, these contracts.
- `altered`: requests with one thing changed. Each has to be refused; `why` says how the TypeScript check puts it. A port may word it differently, never decide differently.

`unlocks` is the same for the one word that opens a wallet with coins from Blum's launchpad: `ask` is the wallet, the coin and the time; an altered one may bring an `ask` of its own, and `wallets`: answers that differ from the honest ones.

`constants.json`: the exchanges' own contracts, codes and pools the check knows.

`wallets.json`: words → key → address → signed messages for v4r2 and W5, first ones and later ones. The words are made up for this file and open nothing.

The two wallets in the transactions are made up as well.
