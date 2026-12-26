/* The check against sdk/vectors: every real build passes with the very same legs, every altered one is refused; the same of the word that opens a wallet with Blum's coins. And verifyBuild around it: what it takes from a quote.
 * Run: node --import tsx test/verify-test.ts */
import { readFileSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { checkBuild, checkUnlock, type Reads } from '../src/verify/check.js';
import { parseBoc } from '../src/verify/cell.js';
import { anyBag } from '../src/verify/reads.js';
import { verifyBuild, verifyUnlock } from '../src/verify/index.js';
import type { Quote, SendTransactionRequest } from '../src/types.js';

interface Ask { side: 'buy' | 'sell'; wallet: string; master: string; amountIn: string; minOut: string; cutBps?: number; slippageBps: number; fees: { to: string; nano: string }[]; maxMessages: number; now: number }
interface Case { name: string; ask: Ask; quote: { amountOut: string; minAmountOut: string }; request: SendTransactionRequest; reads: { accounts: Record<string, { code: string; data: string; balance: string } | null>; wallets: Record<string, string | null>; held: Record<string, string> }; expect: { legs: Record<string, unknown>[]; gasNano: string; accounts: string[] }; altered: { name: string; request: SendTransactionRequest; why: string; impactBps?: number }[]; also?: { name: string; request: SendTransactionRequest; impactBps: number }[] }
interface Opening { name: string; ask: { wallet: string; master: string; now: number }; request: SendTransactionRequest; reads: Case['reads']; expect: { at: string; gasNano: string; queryId: string }; altered: { name: string; request: SendTransactionRequest; ask?: Partial<Opening['ask']>; wallets?: Record<string, string> }[] }
const V = JSON.parse(gunzipSync(readFileSync(new URL('../../vectors/verify.json.gz', import.meta.url))).toString('utf8')) as { codes: Record<string, string>; cases: Case[]; quotes: { name: string; case: string; quote: Partial<Quote>; request: SendTransactionRequest; why?: string }[]; unlocks: Opening[] };
let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 700) : ''}`); };
const bytes = (s: string): Uint8Array => Uint8Array.from(Buffer.from(s, 'base64'));

const readsOf = (c: Pick<Case, 'reads'>, missing: string[], bag = parseBoc): Reads => ({
  account: async (a) => { const x = c.reads.accounts[a]; if (x === undefined) { missing.push(a); throw new Error('not in the vectors'); } return x && { code: bag(V.codes[x.code]!), data: bag(x.data), balance: BigInt(x.balance) }; },
  walletOf: async (m, o) => { const k = `${m}|${o}`; if (!(k in c.reads.wallets)) { missing.push(k); throw new Error('not in the vectors'); } return c.reads.wallets[k]!; },
  held: async (w) => { const x = c.reads.held[w]; if (x === undefined) { missing.push(w); throw new Error('not in the vectors'); } return BigInt(x); },
});
const askOf = (a: Ask) => ({ ...a, amountIn: BigInt(a.amountIn), minOut: BigInt(a.minOut), fees: a.fees.map((f) => ({ to: f.to, nano: BigInt(f.nano) })) });
const flat = (l: readonly { amountIn: bigint; min: bigint; gasNano: bigint; queryId: bigint }[]): string => JSON.stringify(l.map((x) => { const { pairs: _p, ...y } = x as unknown as Record<string, unknown>; return y; }), (_k, v: unknown) => (typeof v === 'bigint' ? v.toString() : v));

const wrong: string[] = [], passes: string[] = [], missing: string[] = [];
let honest = 0, altered = 0, apart = 0;
for (const c of V.cases) {
  const r = await checkBuild(c.request, askOf(c.ask), readsOf(c, missing));
  if (r.ok && flat(r.legs) === JSON.stringify(c.expect.legs) && r.gasNano.toString() === c.expect.gasNano && JSON.stringify([...r.accounts].sort()) === JSON.stringify(c.expect.accounts) && JSON.stringify(r.request.messages) === JSON.stringify(c.request.messages)) honest++;
  else wrong.push(`${c.name}: ${r.ok ? 'other legs' : r.why}`);
  for (const t of c.also ?? []) { const x = await checkBuild(t.request, { ...askOf(c.ask), impactBps: t.impactBps }, readsOf(c, missing)); if (x.ok) apart++; else wrong.push(`${c.name}: ${t.name}: ${x.why}`); }
  for (const t of c.altered) { const x = await checkBuild(t.request, { ...askOf(c.ask), impactBps: t.impactBps }, readsOf(c, missing)); if (x.ok) passes.push(`${c.name}: ${t.name}`); else altered++; }
}
check(`V1 ${honest} real builds pass, each with the same legs, gas and contracts; ${apart} splits whose parts stand as far apart as the price is moved, and no further`, wrong.length === 0 && honest === V.cases.length && honest >= 101 && apart >= 12, wrong.slice(0, 5));
check(`V2 ${altered} altered ones refused, none passes`, passes.length === 0 && altered >= 3653, passes.slice(0, 5));
check('V3 nothing was asked that the vectors do not hold', missing.length === 0, missing.slice(0, 5));
{ // a server's way to write a bag of cells: with an index, without a checksum
  const c = V.cases[0]!, r = await checkBuild(c.request, askOf(c.ask), readsOf(c, [], (s) => anyBag(bytes(s))));
  check('V4 accounts read through the reader of servers\' answers', r.ok);
}

{
  const lost: string[] = [], bad: string[] = [], far: string[] = [];
  let n = 0;
  for (const c of V.unlocks) {
    const k = await checkUnlock(c.request, c.ask, readsOf(c, lost)), v = await verifyUnlock({ wallet: c.ask.wallet, token: c.ask.master, transaction: c.request, now: c.ask.now }, readsOf(c, lost));
    if (!k.ok || !v.ok || k.at !== c.expect.at || k.gasNano.toString() !== c.expect.gasNano || k.queryId.toString() !== c.expect.queryId || JSON.stringify(v.transaction.messages) !== JSON.stringify(c.request.messages)) bad.push(`${c.name}: ${k.ok ? 'another' : k.why}`);
    for (const x of c.altered) { const own = { reads: { ...c.reads, wallets: { ...c.reads.wallets, ...x.wallets } } }; if ((await checkUnlock(x.request, { ...c.ask, ...x.ask }, readsOf(own, lost))).ok) far.push(`${c.name}: ${x.name}`); else n++; }
  }
  check(`V5 the word that opens a wallet with Blum's coins: ${V.unlocks.length} real ones pass, ${n} altered are refused`, !bad.length && !far.length && !lost.length && V.unlocks.length === 2 && n >= 50, [bad, far, lost]);
}

// verifyBuild: the numbers of the quote a person saw
const quoteOf = (c: Case): Quote => {
  const sell = c.ask.side === 'sell', coin = { asset: c.ask.master, symbol: 'X', decimals: 9, check: { verdict: 'ok', buyTaxBps: c.ask.cutBps ?? 0, sellTaxBps: 0 } }, gram = { asset: 'native', symbol: 'GRAM', decimals: 9 };
  return { quoteId: 'q', side: c.ask.side, wallet: c.ask.wallet, from: sell ? coin : gram, to: sell ? gram : coin, amountIn: c.ask.amountIn, ...c.quote, priceImpactBps: 0, slippageBps: c.ask.slippageBps, fees: { platformFeeNano: c.ask.fees[0]?.nano ?? '0', partnerFeeNano: c.ask.fees[1]?.nano ?? '0', how: 'separate-message' } } as unknown as Quote;
};
{
  const bad: string[] = [];
  let n = 0;
  for (const c of V.cases) {
    const partner = c.ask.fees[1]?.to, v = await verifyBuild({ quote: quoteOf(c), build: { transaction: c.request }, maxMessages: c.ask.maxMessages, now: c.ask.now, ...(partner ? { partnerFeeTo: partner } : {}) }, readsOf(c, []));
    if (v.ok) n++; else bad.push(`${c.name}: ${v.why}`);
  }
  check(`B1 ${n} of ${V.cases.length} through verifyBuild with the quote's own numbers`, bad.length === 0, bad.slice(0, 5));
  const c = V.cases.find((x) => x.ask.side === 'buy' && x.ask.fees.length === 1)!, q = quoteOf(c), go = (o: Partial<Quote>, x: Record<string, unknown> = {}) => verifyBuild({ quote: { ...q, ...o }, build: { transaction: c.request }, now: c.ask.now, ...x }, readsOf(c, []));
  const more = await go({ minAmountOut: (BigInt(q.minAmountOut) * 2n).toString() }), fee = await go({ fees: { ...q.fees, platformFeeNano: (BigInt(q.amountIn) / 10n).toString() } }), other = await go({}, { wallet: '0:' + '11'.repeat(32) }), late = await go({}, { now: c.request.validUntil + 1 }), spent = await go({ amountIn: (BigInt(q.amountIn) - 1n).toString() });
  check('B2 more promised than the messages ask for, a fee of a tenth, another wallet, after its time, a unit less agreed: each refused', [more, fee, other, late, spent].every((x) => !x.ok && !x.unread), [more, fee, other, late, spent].map((x) => (x.ok ? 'ok' : x.why)));
  const p = V.cases.find((x) => x.ask.fees.length === 2)!, pv = (to?: string) => verifyBuild({ quote: quoteOf(p), build: { transaction: p.request }, now: p.ask.now, maxMessages: p.ask.maxMessages, ...(to ? { partnerFeeTo: to } : {}) }, readsOf(p, []));
  const [none, theirs, thief] = [await pv(), await pv(p.ask.fees[1]!.to), await pv('0:' + 'e5'.repeat(32))];
  check('B3 a partner\'s fee: only to the address the caller names', !none.ok && theirs.ok && !thief.ok, [none, thief].map((x) => (x.ok ? 'ok' : x.why)));
  const s = V.cases.find((x) => x.also)!, [t] = s.also!, sv = (impact?: number) => verifyBuild({ quote: { ...quoteOf(s), ...(impact === undefined ? {} : { priceImpactBps: impact }) }, build: { transaction: t!.request }, now: s.ask.now, maxMessages: s.ask.maxMessages, ...(s.ask.fees[1] ? { partnerFeeTo: s.ask.fees[1].to } : {}) }, readsOf(s, []));
  check('B5 how far the parts may stand apart is the impact of the quote the person saw', (await sv(t!.impactBps)).ok && !(await sv(t!.impactBps - 1)).ok && !(await sv()).ok && !(await sv(10_001)).ok);
  const silent = await verifyBuild({ quote: q, build: { transaction: c.request }, now: c.ask.now }, { account: () => Promise.reject(Object.assign(new Error('nobody'), { unread: true })), walletOf: () => Promise.reject(Object.assign(new Error('nobody'), { unread: true })), held: () => Promise.reject(new Error('x')) });
  check('B4 nobody answers about the chain: not proven, and said to be only that', !silent.ok && silent.unread, silent);
}
{ // the numbers of a quote alone: messages that do just what they say are refused all the same when they do not hold together, or when a fee is more than its part of what the person is shown
  const by = new Map(V.cases.map((c) => [c.name, c])), bad: string[] = [];
  let sound = 0, refused = 0, fees = 0;
  for (const q of V.quotes) {
    const c = by.get(q.case)!, partner = c.ask.fees[1]?.to, v = await verifyBuild({ quote: { ...quoteOf(c), ...q.quote }, build: { transaction: q.request }, maxMessages: c.ask.maxMessages, now: c.ask.now, ...(partner ? { partnerFeeTo: partner } : {}) }, readsOf(c, []));
    if (v.ok ? q.why : !q.why || !v.why.startsWith(q.why)) bad.push(`${c.name}: ${q.name}: ${v.ok ? 'passes' : v.why}`);
    if (v.ok) sound++; else { refused++; if (/fee/.test(v.why)) fees++; }
  }
  check(`B6 ${refused} quotes that do not hold together, or with a fee that is no part of what is shown, are refused though the messages agree with them (${fees} of them for the fee); ${sound} that do hold pass`, !bad.length && refused >= 815 && fees >= 288 && sound >= 659, bad.slice(0, 6));
}
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
