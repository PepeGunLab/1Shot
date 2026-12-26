import { rawAddress } from './address.js';
import { GRAM } from './units.js';
import type { Quote, QuoteParams } from './types.js';

export const whole = (x: unknown): x is string => typeof x === 'string' && /^\d{1,40}$/.test(x);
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
/**
 * What is wrong with a quote's own numbers; '' when they hold together. The exchanges are asked for its least amount, so a small one beside a small slippage would be a guard that is not there: it is something, not above what is expected, and not
 * lower than the slippage allows. On a sale the fees are looked at together with it, for the slippage is taken off before them. `parts`: how many the swap is made of, each rounded down by itself (two units of room for each, and a
 * hundredth of a per cent of the whole)
 */
export function unsound(q: Pick<Quote, 'side' | 'amountIn' | 'amountOut' | 'minAmountOut' | 'slippageBps' | 'fees'>, parts: number): string {
  if (![q.amountIn, q.amountOut, q.minAmountOut, q.fees?.platformFeeNano, q.fees?.partnerFeeNano].every(whole)) return 'an amount that is no whole number';
  if (!Number.isInteger(q.slippageBps) || q.slippageBps < 1 || q.slippageBps > 10_000) return 'a slippage that is none';
  const fees = q.side === 'sell' ? BigInt(q.fees.platformFeeNano) + BigInt(q.fees.partnerFeeNano) : 0n, out = BigInt(q.amountOut) + fees, least = BigInt(q.minAmountOut) + fees;
  if (least === fees) return 'it promises nothing';
  if (least > out) return 'it promises more than it expects';
  const floor = (out * BigInt(10_000 - q.slippageBps)) / 10_000n;
  return least + 2n * BigInt(Math.max(1, parts)) + floor / 10_000n < floor ? 'it promises less than its slippage allows' : '';
}
/** it moves the price a per cent further than the one before it, and more than three in all: somebody has to have seen that */
export const further = (q: Quote, before: Quote): boolean => q.priceImpactBps > Math.max(300, (before.priceImpactBps || 0) + 100);
