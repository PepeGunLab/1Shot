/** What a caller asks for, looked through before anything goes out: a misspelt guard, an address that is none and an amount that is none are his mistakes, and told at once. */
import { rawAddress } from './address.js';
import { OneShotError } from './errors.js';
import { amountText, assetOf } from './units.js';
import type { QuoteParams } from './types.js';

export const refuse = (field: string, message: string): never => { throw new OneShotError({ code: 'invalid_request', message, details: { field } }); };
/** the names of a type as a list; the compiler says when one is missing, or one too many */
export const names = <T extends object>(all: { [K in keyof Required<T>]: 1 }): readonly string[] => Object.keys(all);
/** a name nobody knows is not passed over: `minOut` beside `minAmountOut` would be a guard that is not there */
export function known(call: string, given: object | null | undefined, all: readonly string[]): void {
  for (const k of Object.keys(given ?? {})) if (!all.includes(k)) refuse(k, `${call} does not know '${k}'. It knows ${all.join(', ')}`);
}
/** a wallet's address, in any form. (The address itself is in no text of an error) */
export function walletOf(a: unknown): string {
  if (typeof a === 'string' && rawAddress(a) !== null) return a.trim();
  return refuse('wallet', a === undefined || a === null || a === '' ? 'whose wallet? `wallet` is empty' : '`wallet` is not an address of TON\'s main network');
}
export const TRADE = names<QuoteParams>({ from: 1, to: 1, amount: 1, slippageBps: 1, wallet: 1, exclude: 1, direct: 1, maxMessages: 1 });
/** a trade that may be asked for: its names known, GRAM under its own name, the amount a whole number above zero, the wallet, if there is one, a wallet */
export function trade(call: string, p: QuoteParams): QuoteParams & { amount: string } {
  known(call, p, TRADE);
  return { ...p, from: assetOf(p.from), to: assetOf(p.to), amount: amountText(p.amount), ...(p.wallet === undefined ? {} : { wallet: walletOf(p.wallet) }) };
}
