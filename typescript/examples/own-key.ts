/* A program that buys with its own key: shows the price, signs only after «yes».
 *   npm i @pepegun/1shot @ton/core @ton/crypto @ton/ton tsx
 *   ONESHOT_KEY=… WALLET_WORDS="24 words" TONCENTER_KEY=… npx tsx own-key.ts <a ticker or an address> <GRAM> */
import { createInterface } from 'node:readline/promises';
import { formatAmount, formatGram, GRAM, nameOf, parseGram } from '@pepegun/1shot';
import { OneShot, OneShotError } from '@pepegun/1shot';
import { keyWallet } from '@pepegun/1shot/ton';
import { toncenterReads } from '@pepegun/1shot/verify';
import { explain } from '@pepegun/1shot/words';

const [name, gram] = process.argv.slice(2);
if (!name || !gram) throw new Error('own-key.ts <coin> <GRAM>');

const toncenterKey = process.env.TONCENTER_KEY; // (works without one too, slower)
const mine = await keyWallet({ words: process.env.WALLET_WORDS!, toncenterKey });
console.log('your wallet', mine.wallet);
const shot = new OneShot({ apiKey: process.env.ONESHOT_KEY });
const terminal = createInterface({ input: process.stdin, output: process.stdout });

try {
  const coin = await shot.find(name);
  console.log(nameOf(coin), coin.friendly); // (anybody may give a coin any ticker: the address says which one it is)

  const result = await shot.swap({
    from: GRAM,
    to: coin.address,
    amount: parseGram(gram.replace(',', '.')),
    slippageBps: 100,
    ...mine,
    verify: toncenterReads({ apiKey: toncenterKey }),
    // called again if the price has got worse before the transaction was ready, with the one seen before:
    // `explain` then says first of all what has changed
    confirm: async (q, before) => {
      console.log(`You pay  ${formatAmount(q.amountIn, q.from)}, fee ${formatGram(q.fees.platformFeeNano)} GRAM`);
      console.log(`You get  ${formatAmount(q.amountOut, q.to)}, at least ${formatAmount(q.minAmountOut, q.to)}`);
      for (const line of explain(q, 'en', before)) console.log('Careful:', line);
      const yes = (await terminal.question('swap? yes / no: ')).trim() === 'yes';
      return yes && { accept: q.mustAccept };
    },
    // a service keeps this: with it the end can be learnt after a restart, by shot.wait(trackId)
    beforeSign: ({ build }) => console.log("signing, the swap's id begins with", build.trackId.slice(0, 12)),
    onStatus: (t) => console.log(t.status, t.txHash ?? ''),
  });
  console.log(...explain(result));
} catch (e) {
  if (!(e instanceof OneShotError)) throw e;
  console.log(...explain(e), `(${e.code})`);
  if (e.trackId) console.log('ask again how it ended: shot.wait(trackId), with', e.trackId);
} finally {
  terminal.close();
}
