/**
 * Proof before a signature: `verifyBuild` reads the transaction of a build back, message by message, against the quote a person agreed to and against the chain, asked through servers that are not ours.
 *
 *     const v = await verifyBuild({ quote, build });
 *     if (!v.ok) throw new Error(v.why);                      // nothing was signed
 *     await tonConnectUI.sendTransaction(v.transaction);      // made anew of the checked parts alone
 *
 * `shot.swap()` does this by itself.
 *
 * What it cannot prove is the price: `amountOut` and `minAmountOut` are the service's word, and our fee is a part of them on a sale. They are what `confirm` shows a person; who sells without looking compares `amountOut` with a price of his own.
 */
import { unsound } from '../fit.js';
import type { Build, Quote, SendTransactionRequest } from '../types.js';
import { friendly } from './cell.js';
import { checkBuild, checkUnlock, type Leg, type Reads } from './check.js';
import { publicReads, Unread } from './reads.js';

export type { Account, Leg, Reads } from './check.js';
export { publicReads, toncenterReads, tonapiReads, type ReadsOptions } from './reads.js';

export interface VerifyInput {
  /** what the person agreed to */ quote: Quote;
  build: Pick<Build, 'transaction'>;
  /** the wallet that will sign, any form; by default the quote's */ wallet?: string;
  /** what the wallet signs at once; by default no limit but the check's own (16) */ maxMessages?: number;
  /** the address your key's own fee is paid to */ partnerFeeTo?: string;
  /** unix seconds, if this machine's clock cannot be trusted */ now?: number;
}
export type Verdict =
  | { ok: true; /** sign this one */ transaction: SendTransactionRequest; legs: Leg[]; /** the GRAM on top of the swap; most of it comes back */ gasNano: bigint }
  | { ok: false; why: string; /** only that nobody could be asked: try again, or pass reads of your own */ unread: boolean };

const raw = (a: string): string => { const x = a.trim(); return /^(0|-1):[0-9a-fA-F]{64}$/.test(x) ? x.toLowerCase() : friendly(x).raw; };
/** our fee: 0.1 % of the GRAM, 0.01 GRAM at the least; one per cent of it as room for rounding */
const FEE_PART = 1000n, FEE_MIN = 10_000_000n, PARTNER_PART = 100n;

export async function verifyBuild(i: VerifyInput, reads: Reads = publicReads()): Promise<Verdict> {
  let unread = false;
  const no = (why: string): Verdict => ({ ok: false, why, unread });
  try {
    const { quote: q } = i, t = i.build.transaction, buy = q.side === 'buy', wallet = raw(i.wallet ?? q.wallet ?? '');
    if (q.wallet !== null && raw(q.wallet) !== wallet) return no('the quote was made for another wallet');
    const odd = unsound(q, t.messages.length - [q.fees?.platformFeeNano, q.fees?.partnerFeeNano].filter((x) => /[1-9]/.test(String(x))).length);
    if (odd) return no(`the quote does not hold together: ${odd}`);
    const amountIn = BigInt(q.amountIn), least = BigInt(q.minAmountOut), ours = BigInt(q.fees.platformFeeNano), theirs = BigInt(q.fees.partnerFeeNano);
    // the GRAM of the swap: what goes in, or what the person is told will come out, before the fees. (Not what would come out by the least amount and the slippage: with a large one that is any number)
    const gram = buy ? amountIn : BigInt(q.amountOut) + ours + theirs, most = (part: bigint, min: bigint): bigint => { const f = gram / part > min ? gram / part : min; return f + f / 100n; };
    if (ours > most(FEE_PART, FEE_MIN)) return no('a larger fee than the service\'s');
    if (theirs > most(PARTNER_PART, 0n)) return no('a larger partner\'s fee than one per cent');
    if (theirs > 0n && !i.partnerFeeTo) return no('a partner\'s fee, and nobody said whose: pass `partnerFeeTo`');
    const fees: { to: string; nano: bigint }[] = [], n = t.messages.length;
    if (ours > 0n) { const m = t.messages[n - (theirs > 0n ? 2 : 1)]; if (!m) return no('no fee message'); fees.push({ to: friendly(m.address).raw, nano: ours }); }
    if (theirs > 0n) fees.push({ to: raw(i.partnerFeeTo!), nano: theirs });
    const told = <T>(p: Promise<T>): Promise<T> => p.catch((e: unknown) => { if (e instanceof Unread || (e as { unread?: unknown })?.unread === true) unread = true; throw e; });
    const r = await checkBuild({ ...t, messages: [...t.messages] }, {
      side: q.side, wallet, master: buy ? q.to.asset : q.from.asset, amountIn, minOut: buy ? least : least + ours + theirs, ...(buy && q.to.check?.buyTaxBps ? { cutBps: q.to.check.buyTaxBps } : {}), impactBps: q.priceImpactBps,
      slippageBps: q.slippageBps, fees, maxMessages: i.maxMessages ?? 255, now: i.now ?? Math.floor(Date.now() / 1000),
    }, { account: (a) => told(reads.account(a)), walletOf: (m, o) => told(reads.walletOf(m, o)), held: (w) => told(reads.held(w)) });
    return r.ok ? { ok: true, transaction: r.request, legs: r.legs, gasNano: r.gasNano } : no(r.why);
  } catch (e) { return no(`could not be checked: ${String((e as Error)?.message ?? e).slice(0, 120)}`); }
}

/** The same for the word that opens a wallet with coins from Blum's launchpad (`shot.unlock()` does it by itself): exactly one message, to the person's own wallet of that coin, with nothing else in it. */
export async function verifyUnlock(i: { wallet: string; token: string; transaction: SendTransactionRequest; /** unix seconds */ now?: number }, reads: Reads = publicReads()): Promise<{ ok: true; /** sign this one */ transaction: SendTransactionRequest } | { ok: false; why: string; unread: boolean }> {
  let unread = false;
  const told = <T>(p: Promise<T>): Promise<T> => p.catch((e: unknown) => { if (e instanceof Unread || (e as { unread?: unknown })?.unread === true) unread = true; throw e; });
  try {
    const r = await checkUnlock({ ...i.transaction, messages: [...i.transaction.messages] }, { wallet: raw(i.wallet), master: raw(i.token), now: i.now ?? Math.floor(Date.now() / 1000) }, { account: (a) => told(reads.account(a)), walletOf: (m, o) => told(reads.walletOf(m, o)) });
    return r.ok ? { ok: true, transaction: r.request } : { ok: false, why: r.why, unread };
  } catch (e) { return { ok: false, why: `could not be checked: ${String((e as Error)?.message ?? e).slice(0, 120)}`, unread }; }
}
