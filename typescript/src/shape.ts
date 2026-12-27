/**
 * What this library itself leans on in an answer, looked through before anything is made of it: one that is not the contract's is told as that (`bad_response`), and never as a mistake of the language somewhere later. All else in it is handed
 * on as it came: new fields and new words pass. Each function gives the answer, or in a word what of it is not as it should be.
 */
import { whole } from './fit.js';
import type { Balances, Build, CoinPage, Coins, PoolPage, Quote, Received, SendTransactionRequest, Stats, Token, TokenPage, Track, TrackLeg, Unlock } from './types.js';

type Any = Record<string, unknown>;
export const isObject = (x: unknown): x is Any => typeof x === 'object' && x !== null && !Array.isArray(x);
const textOrNone = (x: unknown): boolean => x === undefined || x === null || typeof x === 'string', number = (x: unknown): x is number => typeof x === 'number' && Number.isFinite(x);
const list = (x: unknown, of: (y: unknown) => boolean): boolean => Array.isArray(x) && x.every(of), texts = (x: unknown): boolean => list(x, (y) => typeof y === 'string');
const decimals = (x: unknown): boolean => Number.isInteger(x) && Number(x) >= 0 && Number(x) <= 255, isToken = (x: unknown): boolean => isObject(x) && textOrNone(x.symbol) && (x.decimals === undefined || x.decimals === null || decimals(x.decimals));

const isCoin = (x: unknown): boolean => isToken(x) && typeof (x as Any).address === 'string' && (x as Any).address !== '';
export const tokenOf = (x: Token): Token | string => (isCoin(x) ? x : 'its address, its symbol or its decimals');
export const tokensOf = (x: TokenPage): TokenPage | string => (list(x.tokens, isCoin) && textOrNone(x.nextCursor) ? x : 'its tokens');
export const poolsOf = (x: PoolPage): PoolPage | string => (list(x.pools, isObject) && textOrNone(x.nextCursor) ? x : 'its pools');
const isPage = (x: unknown): boolean => isToken(x) && typeof (x as Any).name === 'string' && (x as Any).name !== '';
export const coinOf = (x: CoinPage): CoinPage | string => (isPage(x) && typeof x.raw === 'string' && x.raw !== '' ? x : 'its name, its contract or its decimals');
export const coinsOf = (x: Coins): Coins | string => (list(x.coins, isPage) ? x : 'its coins');
export const statsOf = (x: Stats): Stats | string => (isObject(x.views) && [x.views.all, x.views.bot, x.views.site].every((v) => isObject(v) && isObject(v.all) && isObject(v.days)) ? x : 'its views');
export const balancesOf = (x: Balances): Balances | string => (Object.values(x).every((v) => v === null || whole(v)) ? x : 'an amount that is no whole number');

export function quoteOf(q: Quote): Quote | string {
  if (!isToken(q.from) || !isToken(q.to)) return 'its coins';
  if (!isObject(q.fees) || !whole(q.fees.platformFeeNano) || !whole(q.fees.partnerFeeNano)) return 'its fees';
  if (!texts(q.mustAccept) || !texts(q.warnings)) return 'its risks and warnings';
  if (!isObject(q.route) || !list(q.route.legs, isObject)) return 'its route';
  return number(q.priceImpactBps) ? q : 'its price impact';
}
const signable = (t: unknown): t is SendTransactionRequest => isObject(t) && Number.isSafeInteger(t.validUntil) && Array.isArray(t.messages) && t.messages.length > 0 && t.messages.every((m) => isObject(m) && typeof m.address === 'string' && whole(m.amount));
export const buildOf = (b: Build): Build | string => (!isObject(b.wallet) ? 'its wallet' : typeof b.trackId !== 'string' || !b.trackId ? 'its trackId' : signable(b.transaction) ? b : 'its transaction');
export const unlockOf = (u: Unlock): Unlock | string => (typeof u.locked !== 'boolean' ? 'whether they are locked' : u.locked && !(signable(u.transaction) && typeof u.trackId === 'string' && u.trackId) ? 'locked, and nothing to open it with' : u);

/** what came or went, as far as it can be read */
const moneyOf = (l: unknown): Received[] => (Array.isArray(l) ? l.filter((x): x is Any => isObject(x) && typeof x.asset === 'string' && x.asset !== '' && whole(x.amount)).map((x) => ({ ...x, symbol: typeof x.symbol === 'string' ? x.symbol : null, decimals: decimals(x.decimals) ? x.decimals : null }) as unknown as Received) : []);
/**
 * What became of a swap. This one is asked after a wallet has signed, so nothing in it may hide the rest: a part that cannot be read is left out, and the status, whether it is the end, and the transaction are told all the same. Without a status, or without a word on
 * whether it is the end, it is no answer: it is asked again
 */
export function trackOf(t: Track): Track | string {
  if (typeof t.status !== 'string' || !t.status || typeof t.final !== 'boolean') return 'what became of the swap';
  const legs = Array.isArray(t.legs) ? t.legs.filter((l) => isObject(l) && typeof l.status === 'string' && l.status !== '').map((l): TrackLeg => ({ ...l, received: moneyOf([l.received])[0] ?? null })) : [];
  return { ...t, received: moneyOf(t.received), returned: moneyOf(t.returned), legs, txHash: typeof t.txHash === 'string' && t.txHash ? t.txHash : null, validUntil: Number.isSafeInteger(t.validUntil) ? t.validUntil : 0, updatedAt: Number.isSafeInteger(t.updatedAt) ? t.updatedAt : 0 };
}
