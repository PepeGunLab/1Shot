/* What 100 GRAM of a coin cost now, every time it changes, and which exchange would give the most by itself.
 *   ONESHOT_KEY=… npx tsx watch.ts <a ticker or an address>
 * Node 22 and newer. For an older one: npm i ws, and its WebSocket beside onError, { onError, WebSocket }. */
import { formatAmount, GRAM, nameOf, OneShot, parseGram } from '@pepegun/1shot';
import { watch } from '@pepegun/1shot/stream';
import { explain } from '@pepegun/1shot/words';

const shot = new OneShot({ apiKey: process.env.ONESHOT_KEY });
const coin = await shot.find(process.argv[2] ?? 'JURY');
console.log(nameOf(coin), coin.friendly);

const prices = watch(shot, { from: GRAM, to: coin.address, amount: parseGram('100') }, {
  // `again` null: it stays so for this trade, the key is off or the amount too small
  onError: (e, again) => console.log(...explain(e), `(${e.code}, ${again === null ? 'it stays so' : `again in ${again} ms`})`),
});
process.on('SIGINT', () => prices.close());

for await (const { quote, venues } of prices) {
  const time = new Date().toISOString().slice(11, 19);
  console.log(time, formatAmount(quote.amountOut, quote.to), quote.route.legs.map((l) => l.venue).join(' + '));

  const alone = (venues?.venues ?? []).filter((v) => v.best);
  alone.sort((a, b) => (BigInt(b.best!.netAmountOut) > BigInt(a.best!.netAmountOut) ? 1 : -1));
  if (alone[0]) console.log(`  ${alone[0].dex} alone: ${formatAmount(alone[0].best!.amountOut, quote.to)}`);
}
