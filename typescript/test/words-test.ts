/* What `explain` and `formatAmount` say, sentence by sentence, as every library says it (fixtures/words.json). Run: node --import tsx test/words-test.ts */
import { readFileSync } from 'node:fs';
import { formatAmount, nameOf, OneShotError, worthGram, type Priced, type Quote, type SwapResult, type Track } from '../src/index.js';
import { netOf } from '../src/swap.js';
import { fit } from '../src/units.js';
import { explain } from '../src/words.js';
import { WORDS } from '../src/words.data.js';

type Json = Record<string, any>;
const V = JSON.parse(readFileSync(new URL('../../fixtures/words.json', import.meta.url), 'utf8')) as { explain: { what: string; name: string; in: any; quote?: Json; before?: Json; signError?: string; en: string[]; ru: string[] }[]; amounts: { units: string; of: Json | string; digits?: number; text: string }[]; names: { in: string | null; out: string; why: string }[] };
let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 700) : ''}`); };
const input = (x: (typeof V.explain)[number]): Quote | OneShotError | SwapResult | Track | string => (x.what === 'error' ? new OneShotError(x.in) : x.what === 'result' ? ({ ...x.in, net: netOf(x.quote as unknown as Quote, x.in.received), signError: x.signError === undefined ? null : x.signError ? new OneShotError({ code: x.signError, message: '' }) : new Error('x'), quote: x.quote, track: x.in } as unknown as SwapResult) : x.in);
const say = (x: (typeof V.explain)[number], l: 'en' | 'ru'): string[] => explain(input(x), l, x.before as unknown as Quote | undefined), other = V.explain.flatMap((x) => (['en', 'ru'] as const).filter((l) => JSON.stringify(say(x, l)) !== JSON.stringify(x[l])).map((l) => [x.name, l, say(x, l)]));
check(`W1 ${V.explain.length} quotes, errors, ends and bare words, in both languages`, other.length === 0 && V.explain.length >= 70, other);
const sums = V.amounts.filter((x) => formatAmount(x.units, x.of as never, x.digits) !== x.text);
check(`W2 ${V.amounts.length} amounts`, sums.length === 0 && V.amounts.length >= 20, sums);
const W = (V as unknown as { worth: { units: string; coin: Priced; gram: number | null; why: string }[] }).worth, off = W.filter((x) => { const g = worthGram(x.units, x.coin); return g === null || x.gram === null ? g !== x.gram : Math.abs(g - x.gram) > 1e-12 * Math.abs(x.gram); });
check(`W6 what ${W.length} holdings are worth`, off.length === 0 && W.length >= 12, off);
const names = V.names.filter((x) => fit(x.in) !== x.out || [...fit(x.in)].length > 24), lines = V.explain.flatMap((x) => [...x.en, ...x.ru]).filter((s) => /[\n\r\u2028\u2029\u202a-\u202e\u2066-\u2069\u200b-\u200f]/.test(s));
check(`W5 ${V.names.length} names strangers gave their coins: one line, nothing hidden, 24 characters at the most; no sentence has a line of a stranger's`, names.length === 0 && V.names.length >= 24 && lines.length === 0 && nameOf({ symbol: '\u202e', asset: '0:65aac9b5e380eae928db3c8e238d9bc0d61a9320fdc2bc7a2f6c87d6fedf9208' }) === 'EQBl…CALE' && nameOf({ symbol: 'x\ud800y' }) === 'xy' && nameOf({ symbol: 'GRAM\n', asset: 'native' }) === 'GRAM', [names, lines]);
check('W3 English unless said otherwise; «ru-RU» is Russian, a language nobody has is English; an error that is not ours says only that it did not work', explain('success')[0] === 'Done.' && explain('success', 'ru-RU')[0] === 'Готово.' && explain('success', 'de')[0] === 'Done.' && explain(new Error('x'))[0] === 'It did not work.' && explain('constructor')[0] === 'constructor');
const odd = Object.entries(WORDS).flatMap(([g, l]) => Object.entries(l).flatMap(([k, e]) => { const forms = (f: string | readonly string[]): string[] => (typeof f === 'string' ? [f] : [...f]), en = forms(e.en), ru = forms(e.ru), holes = (s: string): string => [...s.matchAll(/\{\w+\}/g)].map((m) => m[0]).sort().join(); return en.length === ru.length && en.every((s, i) => holes(s) === holes(ru[i]!)) && !holes(en.at(-1)!) && ![...en, ...ru].some((s) => /[—–]/.test(s)) ? [] : [`${g}.${k}`]; }));
check('W4 every sentence stands in both languages with the same numbers in it, the last form of each needs none', odd.length === 0, odd);
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
