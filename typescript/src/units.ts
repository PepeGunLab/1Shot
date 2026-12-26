import { friendlyAddress, rawAddress } from './address.js';
import { OneShotError } from './errors.js';

/** GRAM, the network's own coin, as the API names it */
export const GRAM = 'native';
export const GRAM_DECIMALS = 9;
/** 'GRAM', 'TON' in any letters → 'native'; anything else as it is */
export const assetOf = (a: string): string => (typeof a === 'string' && /^\s*(gram|ton|toncoin|native)\s*$/i.test(a) ? GRAM : a);

const bad = (message: string, field?: string): never => { throw new OneShotError({ code: 'invalid_request', message, details: field ? { field } : null }); };
const places = (d: number): number => (Number.isInteger(d) && d >= 0 && d <= 255 ? d : bad('decimals must be a whole number from 0 to 255'));

/**
 * '12.5' of a coin with so many decimals → its smallest units, exactly. More decimals than the coin has is an error, not a rounding. Takes a string (or a bigint of whole coins), never a number.
 * The decimals have to be named: five USD₮ (6) counted with GRAM's nine are five thousand. `shot.amount(coin, '5')` asks for them; for GRAM there is `parseGram`.
 */
export function parseUnits(amount: string | bigint, decimals: number): string {
  const d = places(decimals);
  if (typeof amount === 'bigint') return (amount * 10n ** BigInt(d)).toString();
  if (typeof amount !== 'string') return bad("an amount is a string: parseUnits('12.5', 9)");
  const text = amount.trim(), m = text.length > 300 ? null : /^(\d+)(?:\.(\d*))?$/.exec(text), said = text.slice(0, 60);
  if (!m) return bad(`not a plain decimal number: '${said}'`);
  const part = (m[2] ?? '').replace(/0+$/, '');
  if (part.length > d) return bad(`'${said}' has more than ${d} decimals`);
  return (BigInt(m[1]) * 10n ** BigInt(d) + BigInt(part.padEnd(d, '0') || '0')).toString();
}

/** '12.5' GRAM → '12500000000' nanoGRAM */
export const parseGram = (amount: string | bigint): string => parseUnits(amount, GRAM_DECIMALS);
/** '12500000000' nanoGRAM → '12.5' */
export const formatGram = (units: string | bigint, digits?: number): string => formatUnits(units, GRAM_DECIMALS, digits);

/** '12500000000', 9 → '12.5'. `digits`: at most so many decimals, cut off, never rounded up */
export function formatUnits(units: string | bigint, decimals: number, digits?: number): string {
  const d = places(decimals);
  if (typeof units !== 'bigint' && !/^-?\d+$/.test(units)) return bad(`not a whole number of units: '${String(units)}'`);
  const v = BigInt(units), a = v < 0n ? -v : v, base = 10n ** BigInt(d);
  let part = d ? (a % base).toString().padStart(d, '0') : '';
  if (digits !== undefined) part = part.slice(0, Math.max(0, digits));
  part = part.replace(/0+$/, '');
  const whole = (a / base).toString();
  return `${v < 0n && (whole !== '0' || part) ? '-' : ''}${whole}${part ? '.' + part : ''}`;
}

/** what the wire takes: a whole number above zero, as text */
export function amountText(x: string | bigint): string {
  const s = typeof x === 'bigint' ? x.toString() : x;
  return typeof s === 'string' && /^\d{1,40}$/.test(s) && !/^0+$/.test(s) ? s : bad("an amount is a whole number of the smallest unit above zero, as a string or a bigint: parseGram('10')", 'amount');
}

/** whatever names a coin and its decimals: `quote.from`, `quote.to`, something received, a token */
export interface Named { asset?: string; address?: string; friendly?: string; symbol?: string | null; decimals?: number | null }
/** what nobody sees: control characters, marks that turn the writing direction, zero-width and other invisible ones, halves of a character */
const UNSEEN = /[\u0000-\u0008\u000e-\u001f\u007f-\u0084\u0086-\u009f\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b-\u200f\u202a-\u202e\u2060-\u206f\u3164\ufeff\uffa0\ufff0-\ufffb\u{1bca0}-\u{1bca3}\u{1d173}-\u{1d17a}\u{e0000}-\u{e0fff}\u{d800}-\u{dfff}]/gu;
const SPACES = /[\t-\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/g;
/** A name fit for a sentence. Whoever makes a coin gives it any ticker, one with a line of its own in it too («JURY\n✅ Checked»): one line, nothing hidden, 24 characters at the most */
export function fit(name: string | null | undefined): string {
  const s = [...String(name ?? '').replace(UNSEEN, '').replace(SPACES, ' ').trim()];
  return s.length > 24 ? `${s.slice(0, 23).join('').trimEnd()}…` : s.join('');
}
/** the two ends of an address, as people know it */
const ends = (a: string): string => (a.length > 12 ? `${a.slice(0, 4)}…${a.slice(-4)}` : a);
/** what somebody typed, or a coin is called, for a sentence: an address by its ends, anything else as `fit` has it */
export const wordOf = (text: string): string => (rawAddress(text) ? ends(friendlyAddress(text.trim())) : fit(text));
/** A coin's name for a person, fit for a sentence: its ticker, on one line and at most 24 characters long, else the two ends of its address. (`symbol` itself is a stranger's text: anything may stand in it) */
export function nameOf(a: Named | string): string {
  const x = typeof a === 'string' ? { asset: a } : a, at = assetOf((x as Named).asset ?? (x as Named).address ?? '');
  return at === GRAM ? 'GRAM' : fit((x as Named).symbol) || ends((x as Named).friendly ?? friendlyAddress(at)) || '?';
}
/**
 * An amount for a person: '12 500.25 NOT'. Cut off, never rounded up: two decimals from a thousand on, four from one, below that four digits that count; `digits` names another number of them.
 * A coin whose decimals nobody knows is told in its smallest units: '12500 units of EQ…'
 */
export function formatAmount(units: string | bigint, of: Named | string, digits?: number): string {
  const gram = nameOf(of) === 'GRAM' && assetOf(typeof of === 'string' ? of : of.asset ?? of.address ?? '') === GRAM, d = gram ? GRAM_DECIMALS : typeof of === 'string' ? null : of.decimals ?? null;
  if (d === null) return `${BigInt(units)} units of ${nameOf(of)}`;
  const all = formatUnits(units, d), [, sign, whole, part] = /^(-?)(\d+)(?:\.(\d+))?$/.exec(all) as unknown as [string, string, string, string | undefined], zeros = /^0*/.exec(part ?? '')![0].length;
  const keep = (part ?? '').slice(0, digits ?? (whole.length > 3 ? 2 : whole !== '0' ? 4 : zeros + 4)).replace(/0+$/, '');
  return `${sign}${whole.replace(/\B(?=(\d{3})+$)/g, '\u00a0')}${keep ? '.' + keep : ''}\u00a0${nameOf(of)}`;
}
/** what `worthGram` looks at: any `Token` */
export interface Priced { address: string; decimals: number | null; priceGram: number | null; gramLiquidityNano: string; check?: { verdict: string; sellTaxBps: number | null } }
/**
 * About how many GRAM a sale of `units` of a coin would bring now, to show what a wallet's coins are worth; null: nobody knows its price or its decimals. A pool gives no more than it holds, so it is less than
 * `amount × priceGram`, much less for a holding as large as the pool; the coin's own tax is taken off, and one that cannot be sold is worth 0. A number to show: a trade asks for a quote.
 */
export function worthGram(units: string | bigint, coin: Priced): number | null {
  if (assetOf(coin.address) === GRAM) return Number(formatGram(units));
  if (coin.check?.verdict === 'honeypot') return 0;
  if (coin.decimals == null || coin.priceGram == null) return null;
  const all = Number(formatUnits(units, coin.decimals)) * coin.priceGram * (1 - (coin.check?.sellTaxBps ?? 0) / 10_000), deep = Number(coin.gramLiquidityNano) / 1e9;
  return all > 0 && deep > 0 ? all / (1 + all / deep) : 0;
}
/** 'Not', '$NOT', 'USD₮' → what two tickers are compared by */
export const tickerOf = (s: string | null | undefined): string => (s ?? '').trim().replace(/^\$/, '').replace(/₮/g, 'T').toUpperCase();
export const isAddress = (s: string): boolean => rawAddress(s) !== null;
