import { rawAddress } from './address.js';
import { GRAM } from './units.js';
import type { Quote, QuoteParams } from './types.js';

export const whole = (x: unknown): boolean => typeof x === 'string' && /^\d{1,40}$/.test(x);
/** what of a quote is not what was asked; '' when it answers the question. (The service's word is not enough here: everything after this, the check of the transaction too, stands on the quote) */
export function unlike(q: Quote, p: QuoteParams): string {
  const side = p.from === GRAM ? 'buy' : 'sell', same = (asked: string, said: string | undefined): boolean => (asked === GRAM ? said === GRAM : rawAddress(asked) !== null && rawAddress(asked) === rawAddress(said));
  if (q.side !== side || !same(p.from, q.from?.asset) || !same(p.to, q.to?.asset)) return 'another coin';
  if (p.wallet !== undefined && rawAddress(q.wallet) !== rawAddress(p.wallet)) return 'another wallet';
  if (q.slippageBps !== (p.slippageBps ?? 100)) return 'another slippage';
  if (![q.amountIn, q.amountOut, q.minAmountOut].every(whole)) return 'an amount that is no whole number';
  const n = BigInt(q.amountIn), amount = BigInt(p.amount);
  return n > amount ? 'more than the amount asked' : n < amount && !q.warnings?.includes('amount_clamped') ? 'another amount' : '';
}
/** it moves the price a per cent further than the one before it, and more than three in all: somebody has to have seen that */
export const further = (q: Quote, before: Quote): boolean => q.priceImpactBps > Math.max(300, (before.priceImpactBps || 0) + 100);
