import { known, names, refuse, walletOf } from './asked.js';
import { pause, stopped, type OneShot } from './client.js';
import { OneShotError, worded } from './errors.js';
import { further, unsound, whole } from './fit.js';
import { GRAM } from './units.js';
import type { AmountLike, AssetId, Build, Dex, Quote, Received, SendTransactionRequest, Signed, SwapStatus, Track } from './types.js';
import type { Reads } from './verify/index.js';

/** what a wallet may give back: TonConnect's `{ boc }`, the BoC or the hash itself, or nothing */
export type SignAnswer = Signed | string | void | null | undefined;
export interface WaitOptions extends Signed {
  /** hears every change once, and the end */ onStatus?: (t: Track) => void;
  /** how often to ask; 2 000 ms */ everyMs?: number;
  signal?: AbortSignal;
}
export interface SwapParams {
  /** what you pay: GRAM or a coin's address */ from: AssetId; to: AssetId;
  /** exact input in the smallest unit: parseGram('10'), or await shot.amount(coin, '12.5') */ amount: AmountLike;
  /** the sender's wallet, any form of its address */ wallet: string;
  /**
   * hand the transaction to the wallet and give back what it gave. TonConnect: `(tx) => tonConnectUI.sendTransaction(tx)`; with a key of your own: `@pepegun/1shot/ton`.
   * The person says no: throw `new OneShotError({ code: 'rejected', message })` (TonConnect's own errors are understood). After any other error the swap may have gone out, so the chain is asked, and the error is
   * not thrown: it stands in the result as `signError`. A wallet that says nothing for ten seconds does not hold the swap up either: the chain is asked beside it
   */
  sign: (transaction: SendTransactionRequest, about: { quote: Quote; build: Build }) => SignAnswer | Promise<SignAnswer>;
  /** 100 = 1 % */ slippageBps?: number; /** 4 (v4), 255 (W5) */ maxMessages?: number; exclude?: readonly Dex[]; direct?: boolean; validForSeconds?: number;
  /**
   * sees every quote before it is built, and says yes: `true`, or `{ accept: quote.mustAccept }` once a person has accepted the risks named there. Anything else is a no.
   * An object without that list is a mistake, and told as one. `before` is the quote it saw last, when the price has got worse since; null the first time. Say what is different, `explain(quote, lang, before)` has the words: the same screen again looks like the same price.
   * Without `confirm` the first quote is taken as agreed, and a worse one is never taken silently ('price_moved')
   */
  confirm?: (quote: Quote, before: Quote | null) => boolean | { accept: readonly string[] } | Promise<boolean | { accept: readonly string[] }>;
  /** the least you agree to, in the smallest unit; by default what the first quote promises */ minAmountOut?: AmountLike;
  /** how far the swap may move the price (`quote.priceImpactBps`); further: 'high_impact'. Without `confirm` nobody looks at the quote: 1 500 (15 %) then; with it no limit but yours */ maxImpactBps?: number;
  /** risks accepted beforehand: 'honeypot', 'minimum_not_kept' */ accept?: readonly string[];
  /** the check of every message against the chain before the wallet sees it. By default through public servers; your own: `toncenterReads({ apiKey })`; `false`: none, and nothing is proven */
  verify?: Reads | boolean;
  /** if your key has a fee of its own: the address it is paid to; the check refuses it otherwise */ partnerFeeTo?: string;
  /** the transaction is ready and nothing is signed yet: the place to keep `build.trackId`, with which `shot.wait(trackId)` goes on after your program was started anew. What it throws stops the swap */
  beforeSign?: (about: { quote: Quote; build: Build }) => void | Promise<void>;
  /** hears every change once, from the signature on. A swap is on its way when there is a `txHash`: 'pending' without one may as well be a wallet that nobody has opened */ onStatus?: (t: Track) => void;
  /** `sign` failed, and not with a «no» (the wallet's window was closed, its line was lost): the swap may have gone out all the same, so the chain is asked until the transaction's time is over, two minutes as a rule.
   *  Told here at once, so that you can say so */ onSignError?: (e: unknown) => void;
  /** Stops the waiting, whatever it is for: 'aborted', with the `trackId` once the wallet was asked. What was signed goes on. Without it a swap that nobody signs ends some seconds after its transaction's time */ signal?: AbortSignal;
}
const SWAP = names<SwapParams>({ from: 1, to: 1, amount: 1, wallet: 1, sign: 1, slippageBps: 1, maxMessages: 1, exclude: 1, direct: 1, validForSeconds: 1, confirm: 1, minAmountOut: 1, maxImpactBps: 1, accept: 1, verify: 1, partnerFeeTo: 1, beforeSign: 1, onStatus: 1, onSignError: 1, signal: 1 });
export interface SwapResult {
  /** only 'success' is everything as asked; the others are ends too: look at `received` and `returned` */ status: SwapStatus; ok: boolean;
  /** what the exchanges paid out */ received: Received[]; /** … and gave back */ returned: Received[];
  /** what the swap brought: `received`, on a sale less both fees, which left the wallet as messages of their own. The network's cost is not taken off (`quote.transaction.networkFeeNano`: about how much) */ net: Received[];
  txHash: string | null;
  /** what `sign` failed with, when that was no «no»: the wallet's own error as it was thrown. null: it did not fail. With 'expired' it is why nothing was sent */ signError: unknown;
  quote: Quote; build: Build; track: Track;
}

/**
 * A wallet's no, in the words of the wallets' libraries. An error of the network is none, whatever its words («Request canceled», AbortError): nobody knows what happened then. Nor is a server's: «external message
 * rejected by transaction» also comes when the very same message has already gone through.
 */
export function isRejection(e: unknown): boolean {
  const x = e as { name?: unknown; message?: unknown; code?: unknown } | null, text = `${worded(x?.name)} ${worded(x?.message ?? e)}`;
  if (x?.code === 300 || /UserReject/i.test(text)) return true;
  if (/AbortError|CanceledError|TimeoutError|NetworkError|ERR_CANCELED/.test(`${text} ${worded(x?.code)}`) || /external message|exit ?code/i.test(text)) return false;
  return /reject|declin/i.test(text) || (/cancel/i.test(text) && /user/i.test(text));
}
/** (what cannot be read of it is left out: the swap is found by its own numbers as well) */
const signedOf = (x: SignAnswer): Signed => {
  if (typeof x === 'string') return /^[0-9a-fA-F]{64}$/.test(x) || x.length === 44 ? { hash: x } : { boc: x };
  const { boc, hash } = x && typeof x === 'object' ? x : ({} as Signed);
  return typeof boc === 'string' && boc ? { boc } : typeof hash === 'string' && hash ? { hash } : {};
};

export async function runSwap(shot: OneShot, p: SwapParams): Promise<SwapResult> {
  known('swap()', p, SWAP);
  signer(p.sign);
  if (p.minAmountOut !== undefined && !/^\d{1,40}$/.test(String(p.minAmountOut))) refuse('minAmountOut', '`minAmountOut` is a whole number of the smallest unit');
  const wallet = walletOf(p.wallet), o = { signal: p.signal }, accepted = new Set(p.accept ?? []), least = p.minAmountOut === undefined ? null : BigInt(p.minAmountOut), far = p.maxImpactBps ?? (p.confirm ? 10_000 : 1_500);
  const ask = (): Promise<Quote> => shot.quote({ from: p.from, to: p.to, amount: p.amount, wallet, slippageBps: p.slippageBps, maxMessages: p.maxMessages, exclude: p.exclude, direct: p.direct }, o);
  if (!(far >= 0)) refuse('maxImpactBps', `maxImpactBps is basis points, 1 500 for 15 %, not ${String(p.maxImpactBps)}`);
  let quote = await ask(), floor = least ?? -1n, /** the quote the person saw last */ seen: Quote | null = null;
  const agree = async (q: Quote): Promise<void> => {
    bounds(q);
    if (least !== null && BigInt(q.minAmountOut) < least) throw new OneShotError({ code: 'price_moved', message: 'the least this swap promises is below your `minAmountOut`', details: { quote: q, minAmountOut: least.toString() } });
    if (p.confirm) {
      const said: unknown = await p.confirm(q, seen);
      if (p.signal?.aborted) throw stopped();
      if (said && typeof said === 'object') {
        const { accept } = said as { accept?: unknown };
        if (Array.isArray(accept) || accept instanceof Set) accept.forEach((x) => accepted.add(String(x)));
        else refuse('confirm', '`confirm` gives back true, or { accept: [...] } with the risks a person has accepted: an object without that list says neither');
      } else if (said !== true) throw new OneShotError({ code: 'declined', message: 'not confirmed', details: { quote: q } });
    }
    risks(q);
    floor = BigInt(q.minAmountOut); seen = q;
  };
  /** what no quote may be, the first one or a renewed one */
  const bounds = (q: Quote): void => {
    if (!q.quoteId) throw unbuildable(q);
    if (/^0+$/.test(q.minAmountOut)) throw new OneShotError({ code: 'amount_too_small', message: 'the least this swap promises is nothing: take more, or a smaller slippage', details: { quote: q } });
    const odd = unsound(q, q.route.legs.length);
    if (odd) throw new OneShotError({ code: 'bad_response', status: 200, message: `the quote does not hold together: ${odd}`, details: { quote: q } });
    if (q.priceImpactBps > far) throw new OneShotError({ code: 'high_impact', message: `this swap moves the price by ${q.priceImpactBps / 100} %, more than ${far / 100} %: take less, or pass \`maxImpactBps\` if it is meant`, details: { quote: q, maxImpactBps: far } });
  };
  const risks = (q: Quote): void => {
    const open = q.mustAccept.filter((x) => !accepted.has(x));
    if (open.length) throw new OneShotError({ code: 'risk_not_accepted', message: `a person has to accept this first: ${open.join(', ')}`, details: { quote: q, mustAccept: open } });
  };
  await agree(quote);
  let build: Build | null = null;
  for (let again = 0; !build; again++) {
    try { build = await shot.build(quote, { validForSeconds: p.validForSeconds, accept: quote.mustAccept }, o); }
    catch (x) {
      if (!(x instanceof OneShotError) || !x.requote || again >= 3) throw x;
      if (x.retryAfter) await pause(Math.min(x.retryAfter, 2) * 1_000, p.signal);
      quote = await ask();
      bounds(quote);
      const less = BigInt(quote.minAmountOut) < floor;
      if (less && !p.confirm) throw new OneShotError({ code: 'price_moved', message: 'the price moved: a new quote promises less than the first one', details: { quote, minAmountOut: floor.toString() }, cause: x });
      // (who is asked at all is asked again, too, when it moves the price a per cent further than he saw: the check lets the parts of a split stand as far apart as the quote says)
      if (less || (p.confirm && further(quote, seen!))) await agree(quote); else risks(quote);
    }
  }
  let transaction = build.transaction;
  if (p.verify !== false) {
    const v = await import('./verify/index.js'), said = await v.verifyBuild({ quote, build, maxMessages: p.maxMessages ?? 4, partnerFeeTo: p.partnerFeeTo }, p.verify === undefined || p.verify === true ? v.publicReads() : p.verify);
    if (!said.ok) throw unproven(said);
    transaction = said.transaction;
  }
  await p.beforeSign?.({ quote, build });
  const made = build, { track, signError } = await finish(shot, p, build, () => p.sign(transaction, { quote, build: made }));
  return { status: track.status, ok: track.status === 'success', received: track.received, returned: track.returned, net: netOf(quote, track.received), txHash: track.txHash, signError, quote, build, track };
}
const signer = (f: unknown): void => { if (typeof f !== 'function') refuse('sign', 'who signs? `sign: (transaction) => …`, or a wallet with a key of its own: @pepegun/1shot/ton'); };

/** (`maxMessages` changes nothing here, it is one message: so that a wallet with a key of its own goes in as it is, `...mine`) */
export interface UnlockParams extends Pick<SwapParams, 'verify' | 'onStatus' | 'onSignError' | 'signal' | 'maxMessages'> { /** the coin that was bought on Blum's launchpad */ token: AssetId; wallet: string; sign: (transaction: SendTransactionRequest) => SignAnswer | Promise<SignAnswer> }
const UNLOCK = names<UnlockParams>({ token: 1, wallet: 1, sign: 1, verify: 1, onStatus: 1, onSignError: 1, signal: 1, maxMessages: 1 });
/** how it ended; `signError` as in SwapResult */
export interface UnlockResult extends Track { signError: unknown }
export async function runUnlock(shot: OneShot, p: UnlockParams): Promise<UnlockResult | null> {
  known('unlock()', p, UNLOCK);
  signer(p.sign);
  const u = await shot.unlockTransaction(p.wallet, p.token, { signal: p.signal });
  if (!u.locked) return null;
  if (!u.transaction || !u.trackId) throw new OneShotError({ code: 'bad_response', status: 200, message: 'locked, and nothing to open it with' });
  let transaction = u.transaction;
  if (p.verify !== false) {
    const v = await import('./verify/index.js'), said = await v.verifyUnlock({ wallet: p.wallet, token: p.token, transaction }, p.verify === undefined || p.verify === true ? v.publicReads() : p.verify);
    if (!said.ok) throw unproven(said);
    transaction = said.transaction;
  }
  const { track, signError } = await finish(shot, p, { trackId: u.trackId, transaction }, () => p.sign(transaction));
  return { ...track, signError };
}

export const netOf = (q: Quote, l: Received[]): Received[] => {
  let fee = q.side === 'sell' ? [q.fees.platformFeeNano, q.fees.partnerFeeNano].reduce((t, x) => (whole(x) ? t + BigInt(x) : t), 0n) : 0n;
  return l.map((x) => { if (x.asset !== GRAM || !fee || !whole(x.amount)) return x; const v = BigInt(x.amount), take = v < fee ? v : fee; fee -= take; return { ...x, amount: (v - take).toString() }; });
};
const unbuildable = (q: Quote): OneShotError => new OneShotError({ code: 'not_buildable', message: 'this coin is only shown yet: its trades are not built here', details: { quote: q, warnings: q.warnings } });
const unproven = (said: { why: string; unread: boolean }): OneShotError => new OneShotError({ code: 'unverified', message: said.unread ? `the transaction could not be checked, nobody answered about the chain: ${said.why}` : `the transaction is not what was agreed: ${said.why}`, details: { why: said.why, unread: said.unread } });

/** how long a wallet may say nothing before the chain is asked beside it, how often then, and how often after its answer (ms) */
export const timing = { silentMs: 10_000, besideMs: 5_000, everyMs: 2_000 };
/** what `onStatus` has heard last: every change once, whoever asked */
interface Heard { last: string }
function tell(t: Track, heard: Heard, p: Pick<SwapParams, 'onStatus'>, trackId: string): void {
  const now = `${t.status}|${t.final}|${t.txHash ?? ''}|${t.legs.map((l) => l.status).join()}`;
  if (now === heard.last) return;
  heard.last = now;
  yours('onStatus', trackId, () => p.onStatus?.(t));
}
/** a mistake in the caller's own function, after the signature: it stops the waiting, and must not hide which swap it was */
function yours(name: string, trackId: string, f: () => void): void {
  try { f(); } catch (cause) { throw new OneShotError({ code: 'aborted', message: `stopped by an error of your ${name}: ${worded((cause as Error | null)?.message ?? cause)}`, details: { trackId }, cause }); }
}
/** an error of the time after the signature: with the id that tells what became of the swap */
const after = (e: OneShotError, trackId: string): OneShotError => (e.trackId ? e : new OneShotError({ code: e.code, message: e.message, status: e.status, details: { ...e.details, trackId }, requestId: e.requestId, retryAfter: e.retryAfter, cause: e.cause }));
const lost = (trackId: string, cause: unknown): OneShotError => new OneShotError({ code: 'track_lost', message: 'the end of this swap could not be learnt: look in the wallet', details: { trackId }, cause });

/** the wallet's signature, and what became of it. The wallet's own error is never thrown: it stands beside the end */
async function finish(shot: OneShot, p: Pick<SwapParams, 'onStatus' | 'onSignError' | 'signal'>, what: Pick<Build, 'trackId' | 'transaction'>, sign: () => SignAnswer | Promise<SignAnswer>): Promise<{ track: Track; signError: unknown }> {
  const { trackId } = what, heard: Heard = { last: '' };
  if (p.signal?.aborted) throw stopped();
  type First = { signed: Signed } | { e: unknown } | { track: Track } | { lost: unknown };
  const stop = new AbortController(), off = (): void => stop.abort();
  p.signal?.addEventListener('abort', off, { once: true });
  const answer: Promise<First> = (async () => signedOf(await sign()))().then((signed) => ({ signed }), (e: unknown) => ({ e }));
  // A wallet that is closed, or on another device, or lost its line to us, may have sent all the same and never say so. (Until something is found nobody is told «pending»: most likely the person is still reading)
  const beside = async (): Promise<First> => {
    const rest = (ms: number): Promise<void> => pause(ms, stop.signal).catch(() => { throw stopped({ trackId }); });
    await rest(timing.silentMs);
    for (const until = what.transaction.validUntil + PATIENCE_S; ;) {
      try { const track = await shot.track(trackId, {}, { signal: stop.signal }); if (track.final || track.txHash) { tell(track, heard, p, trackId); return { track }; } }
      catch (x) { if ((x instanceof OneShotError && x.code === 'aborted') || Date.now() / 1000 > until) return { lost: x }; }
      await rest(timing.besideMs);
    }
  };
  let signed: Signed = {}, signError: unknown = null;
  try {
    const gone = new Promise<never>((_ok, no) => { stop.signal.addEventListener('abort', () => no(stopped({ trackId })), { once: true }); }), first = await Promise.race([answer, beside(), gone]);
    if ('lost' in first) throw first.lost instanceof OneShotError && first.lost.code === 'aborted' ? first.lost : lost(trackId, first.lost);
    if ('track' in first && first.track.final) return { track: first.track, signError };
    if ('signed' in first) signed = first.signed;
    if ('e' in first) {
      const { e } = first;
      // (an error of this library's own wallet: it signed nothing, or it says that it is not sure)
      if (e instanceof OneShotError ? e.code !== 'send_failed' : isRejection(e)) throw e instanceof OneShotError ? e : new OneShotError({ code: 'rejected', message: 'the wallet said no: nothing was sent', cause: e });
      // (a wallet with its own key signed, and only the network's answer is missing: what it signed helps to find it)
      if (e instanceof OneShotError && typeof e.details.boc === 'string') signed = { boc: e.details.boc };
      signError = e ?? new Error('the wallet failed without a word');
      yours('onSignError', trackId, () => p.onSignError?.(signError));
    }
  } finally { p.signal?.removeEventListener('abort', off); stop.abort(); }
  return { track: await runWait(shot, what, { ...signed, onStatus: p.onStatus, signal: p.signal }, heard), signError };
}

/** how long after a swap's own deadline the server may stay silent before this gives up (s) */
const PATIENCE_S = 900;
const HOPELESS = new Set(['unauthorized', 'forbidden', 'not_found', 'not_implemented']);
export async function runWait(shot: OneShot, swap: Pick<Build, 'trackId' | 'transaction'> | string, o: WaitOptions, heard: Heard = { last: '' }): Promise<Track> {
  const trackId = typeof swap === 'string' ? swap : swap?.trackId, ends = typeof swap === 'string' ? undefined : swap?.transaction?.validUntil, signed = signedOf(o), has = !!(signed.boc || signed.hash);
  if (typeof trackId !== 'string' || !trackId) refuse('trackId', 'which swap? `wait(trackId)`, or the build itself');
  let until = (Number.isFinite(ends) ? ends! : Date.now() / 1000 + 600) + PATIENCE_S, bare = !has, useless = !has;
  for (;;) {
    let t: Track | null = null;
    try { t = await shot.track(trackId, bare ? {} : signed, { signal: o.signal }); }
    catch (x) {
      // (not one of this library's: a mistake in the caller's own `onResponse`)
      if (!(x instanceof OneShotError)) throw new OneShotError({ code: 'aborted', message: `stopped by an error of your own: ${worded((x as Error | null)?.message ?? x)}`, details: { trackId }, cause: x });
      const e = x;
      if (e.code === 'aborted') throw stopped({ trackId });
      if (HOPELESS.has(e.code)) throw after(e, trackId);
      // (the wallet's answer may be one the server cannot read, or fails on: the swap's own numbers find it as well)
      const unread = e.code === 'invalid_request';
      if (unread && bare) throw after(e, trackId);
      if (unread) useless = true;
      bare = useless || !bare;
      if (Date.now() / 1000 > until) throw lost(trackId, e);
      if (unread) continue;
    }
    if (t) {
      until = Math.max(until, Math.min(t.validUntil, Date.now() / 1000 + 86_400) + PATIENCE_S);
      bare = useless;
      tell(t, heard, o, trackId);
      if (t.final) return t;
    }
    await pause(o.everyMs ?? timing.everyMs, o.signal).catch(() => { throw stopped({ trackId }); });
  }
}
