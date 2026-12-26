/**
 * Sentences for people, English or Russian: what to tell them of a quote before they agree, of an error, of how a swap ended.
 *
 *     import { explain } from '@pepegun/1shot/words';
 *     explain(quote, 'ru');    // every risk and every warning, one sentence each; nothing to know: []
 *     explain(quote, 'ru', before);   // … and first of all how the price has changed since the quote before it
 *     explain(error, 'ru');    // ['Самый маленький обмен здесь 0.1 GRAM.']
 *     explain(result, 'ru');   // ['Готово: 1 208.4 NOT.']
 *
 * What nobody has words for comes back as it is, never as nothing. Names of coins are strangers' words: they stand in a sentence as `nameOf` has them.
 */
import { OneShotError } from './errors.js';
import { further } from './fit.js';
import { fit, formatAmount, GRAM, type Named, nameOf, wordOf } from './units.js';
import { WORDS, type Form } from './words.data.js';
import type { SwapResult, UnlockResult } from './swap.js';
import type { Build, Quote, Received, Track } from './types.js';

export type Lang = 'en' | 'ru' | (string & {});
type Values = Record<string, string | null | undefined>;
type Group = keyof typeof WORDS;

/** the first of these there are words for, in its first form whose numbers are all known */
function say(group: Group, keys: (string | null)[], lang: Lang, v: Values = {}): string | null {
  const l = String(lang).toLowerCase().startsWith('ru') ? 'ru' : 'en';
  for (const k of keys) {
    const e = k === null || !Object.prototype.hasOwnProperty.call(WORDS[group], k) ? undefined : WORDS[group][k]?.[l] as Form | undefined;
    for (const f of e === undefined ? [] : typeof e === 'string' ? [e] : e) if ([...f.matchAll(/\{(\w+)\}/g)].every((m) => v[m[1]!])) return f.replace(/\{(\w+)\}/g, (_m, x: string) => v[x]!);
  }
  return null;
}
const pct = (bps: unknown): string | null => (typeof bps === 'number' && Number.isFinite(bps) ? `${Number((bps / 100).toFixed(2))}%` : null);
const gram = (nano: unknown): string | null => (typeof nano === 'string' && /^\d+$/.test(nano) ? formatAmount(nano, 'native') : null);
const amount = (units: unknown, of: Named | null | undefined): string | null => { try { return of && typeof units === 'string' && /^\d+$/.test(units) ? formatAmount(units, of) : null; } catch { return null; } }; // (a coin with decimals that are none: a sentence without the number)
const listOf = <T>(l: readonly T[] | null | undefined): readonly T[] => (Array.isArray(l) ? l : []);
const sum = (l: readonly Received[] | null | undefined): string | null => listOf(l).flatMap((x) => { const a = amount(x?.amount, x); return a === null ? [] : [(x.exact === false ? '≈ ' : '') + a]; }).join(' + ') || null;

/** a coin's ticker for a sentence; null when it has none */
const ticker = (a: { symbol?: string | null } | null | undefined): string | null => fit(a?.symbol) || null;
/** what is different since the quote a person saw last */
function sinceThen(q: Quote, before: Quote, lang: Lang): string[] {
  const now = amount(q.amountOut, q.to), was = amount(before.amountOut, before.to), out: string[] = [];
  if (q.amountOut !== before.amountOut || q.minAmountOut !== before.minAmountOut) out.push(say('warnings', ['price_changed'], lang, now === was ? {} : { now, was })!);
  if (further(q, before)) out.push(say('warnings', ['impact_changed'], lang, { impact: pct(q.priceImpactBps), impact_was: pct(before.priceImpactBps || 0) })!);
  return out;
}
function ofQuote(q: Quote | Build, lang: Lang, before: Quote | null): string[] {
  const from = 'from' in q ? q.from : null, to = 'to' in q ? q.to : null, coin = q.side === 'sell' ? from : to, launch = 'launch' in q ? q.launch : null, hub = listOf(q.route?.legs).find((l) => l?.stop)?.stop, must = 'mustAccept' in q ? listOf(q.mustAccept) : [];
  const v: Values = {
    in: amount(q.amountIn, from), to: ticker(to), most: launch ? amount(launch.perWallet, to) : null, hub: ticker(hub), stop: hub ? amount(hub.minAmount, hub) : null, buy: pct(coin?.check?.buyTaxBps), sell: pct(coin?.check?.sellTaxBps),
    slippage: 'slippageBps' in q ? pct(q.slippageBps) : null, impact: pct(q.priceImpactBps), original: ticker(coin?.imitates),
  };
  const out = before && 'to' in q ? sinceThen(q, before, lang) : [];
  if (coin?.imitates) out.push(say('risks', ['imitates'], lang, v)!);
  if (coin?.check?.verdict === 'unknown') out.push(say('risks', ['unchecked'], lang)!); // (nobody has looked: an empty list would say that there is nothing to know)
  for (const w of new Set([...must, ...listOf(q.warnings)])) out.push(say('risks', [q.side === 'sell' ? `${w}:sell` : null, w], lang, v) ?? say('warnings', [w === 'amount_clamped' && launch?.cut ? `${w}:${launch.cut}` : null, w], lang, v) ?? w);
  return out;
}
function ofError(e: OneShotError, lang: Lang): string {
  if (e.trackId) return say('errors', ['after'], lang)!;
  const d = e.details as Record<string, unknown> & { quote?: Quote; close?: string[] };
  return say('errors', [e.reason ? `${e.code}:${e.reason}` : null, e.code, '?:none'], lang, {
    min: gram(d.minNano), max: gram(d.maxNano), need: gram(d.requiredNano), have: gram(d.balanceNano), text: typeof d.text === 'string' ? wordOf(d.text) : null, close: Array.isArray(d.close) ? d.close.map((s) => nameOf({ symbol: String(s) })).join(', ') : null,
    least: d.quote ? amount(d.quote.minAmountOut, d.quote.to) : null, impact: d.quote ? pct(d.quote.priceImpactBps) : null,
  })!;
}
/** a result knows the fees of a sale, a track does not: each says which GRAM it means, for the two numbers differ */
function ofEnd(x: Track | SwapResult | UnlockResult, lang: Lang): string {
  const result = 'track' in x, t = result ? x.track : x, all = result ? x.net : x.received, got = sum(all), late = 'signError' in x ? x.signError : null, s = t.status;
  const key = s === 'refunded' && listOf(t.legs).some((l) => l?.reason === 'graduated') ? 'refunded:graduated' : s === 'unknown' || s === 'pending' ? `${s}:${t.txHash ? 'sent' : 'none'}` : s === 'expired' && late ? (late instanceof OneShotError && late.code === 'send_failed' ? 'expired:send_failed' : 'expired:error') : null;
  const told = say('ends', [key, s], lang, { got, back: sum(t.returned) }) ?? s, sale = got !== null && all.some((r) => r.asset === GRAM) && (s === 'success' || s === 'partial');
  return sale ? `${told} ${say('ends', [result ? 'note:net' : 'note:gross'], lang)!}` : told;
}

/** What to tell a person of a quote (or a build), an error, a result (or a track), or a bare code. `before`: the quote he saw last (the second argument of `confirm`), so that the first sentence says how the price has
 *  changed since */
export function explain(x: Quote | Build | SwapResult | UnlockResult | Track | Error | string, lang: Lang = 'en', before: Quote | null = null): string[] {
  if (typeof x === 'string') return [say('risks', [x], lang) ?? say('warnings', [x], lang) ?? say('errors', [x], lang) ?? say('ends', [x], lang) ?? x];
  if (x instanceof OneShotError) return [ofError(x, lang)];
  if (x instanceof Error) { const inside = (x as { cause?: unknown }).cause; return inside instanceof Error && inside !== x ? explain(inside, lang) : [say('errors', ['?'], lang)!]; }
  return 'warnings' in x ? ofQuote(x, lang, before) : [ofEnd(x, lang)];
}
