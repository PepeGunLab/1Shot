/* examples/miniapp.tsx as it stands, its buttons pressed: React, TonConnect and the service are a few lines here, the library is the real one. Run: node --import tsx test/miniapp-test.ts */
import { readFileSync } from 'node:fs';
import ts from 'typescript';
import * as sdk from '../src/index.js';
import { timing } from '../src/swap.js';
import * as words from '../src/words.js';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 900) : ''}`); };
Object.assign(timing, { silentMs: 200, besideMs: 20, everyMs: 5 });

// ── a React of a few lines: what a component keeps, and drawing it anew ──
type El = { type: unknown; props: Record<string, any> } | string | number | boolean | null | undefined | El[];
interface Page { cells: any[]; at: number; draw(): void; effects: (() => void)[] }
let page!: Page;
const react = {
  useState(x: unknown) { const p = page, k = p.at++; if (!(k in p.cells)) p.cells[k] = x; return [p.cells[k], (v: unknown) => { p.cells[k] = typeof v === 'function' ? (v as (b: unknown) => unknown)(p.cells[k]) : v; p.draw(); }]; },
  useEffect(f: () => void | (() => void)) { const p = page, k = p.at++; if (!(k in p.cells)) { p.cells[k] = null; p.effects.push(() => { p.cells[k] = f() ?? null; }); } },
};
const jsx = (type: unknown, props: Record<string, unknown>): El => ({ type, props });
const text = (e: El): string => (e == null || e === false || e === true ? '' : Array.isArray(e) ? e.map(text).join('') : typeof e !== 'object' ? String(e) : e.type === 'input' ? `[input ${e.props.value}]` : e.type === 'button' ? `[${text(e.props.children)}${e.props.disabled ? ' (off)' : ''}]` : typeof e.type === 'function' ? `<${e.type.name}>` : (e.type === 'p' ? ' ' : '') + text(e.props.children));
const find = (e: El, f: (x: { type: unknown; props: Record<string, any> }) => boolean): { props: Record<string, any> } | null => { if (!e || typeof e !== 'object') return null; if (Array.isArray(e)) { for (const x of e) { const r = find(x, f); if (r) return r; } return null; } return f(e) ? e : find(e.props.children, f); };

// ── the wallet, and the service ──
const ME = '0:' + '22'.repeat(32), COIN = '0:' + '01'.repeat(32), GRAMS = { asset: 'native', symbol: 'GRAM', decimals: 9 }, JURY = { asset: COIN, symbol: 'JURY', decimals: 9 };
const wallet = { account: { address: ME, chain: '-239' }, device: { features: ['SendTransaction', { name: 'SendTransaction', maxMessages: 4 }] } };
let send: () => Promise<{ boc: string }>, store = new Map<string, string>();
const track = (status: string, txHash: string | null, o: object = {}): object => ({ status, final: status !== 'pending', received: status === 'success' ? [{ ...JURY, amount: '200000000000', exact: true }] : [], returned: [], legs: [], txHash, validUntil: Date.now() / 1000 + 120, updatedAt: 0, ...o });
interface World { gives?: string[]; moves?: number; tracks: (object | [number, string])[] }
let world: World, asked: { path: string; q: URLSearchParams }[] = [], n = { quote: 0, build: 0, track: 0 };
const answer = async (url: string, init: { body?: string }): Promise<{ status: number; headers: { get(): null }; text(): Promise<string> }> => {
  const u = new URL(url), kind = u.pathname.split('/').pop() as 'quote' | 'build' | 'track', i = n[kind]++, say = (status: number, b: unknown) => ({ status, headers: { get: () => null }, text: async () => JSON.stringify(b) }), no = (status: number, code: string) => say(status, { error: { code, message: code } });
  asked.push({ path: kind, q: u.searchParams });
  const amountIn = u.searchParams.get('amount'), out = world.gives?.[Math.min(n.quote - 1, world.gives.length - 1)] ?? '200000000000', fees = { platformFeeNano: '10000000', partnerFeeNano: '0', how: 'separate-message' };
  if (kind === 'quote') return say(200, { quoteId: `q${i}|${amountIn}|${out}`, side: 'buy', wallet: ME, from: GRAMS, to: JURY, amountIn, amountOut: out, minAmountOut: out, slippageBps: 100, priceImpactBps: 10, route: { kind: 'single', legs: [] }, fees, mustAccept: [], warnings: [], expiresAt: 0 });
  if (kind === 'build') { if (i < (world.moves ?? 0)) return no(409, 'quote_moved'); const [, a, o] = String(JSON.parse(init.body!).quoteId).split('|'); return say(200, { trackId: 't1.open', wallet: { address: ME }, side: 'buy', amountIn: a, minAmountOut: o, warnings: [], transaction: { validUntil: Math.floor(Date.now() / 1000) + 120, messages: [{ address: 'EQ', amount: '1' }] } }); }
  const t = world.tracks[Math.min(i, world.tracks.length - 1)]!;
  return Array.isArray(t) ? no(t[0], t[1]) : say(200, t);
};
class Shot extends sdk.OneShot { constructor(o: sdk.OneShotOptions) { super({ ...o, fetch: answer as never }); } override swap(p: sdk.SwapParams) { return super.swap({ ...p, verify: false }); } } // (nobody could prove a made-up trade)
const modules: Record<string, unknown> = { react, 'react/jsx-runtime': { jsx, jsxs: jsx, Fragment: 'fragment' }, '@tonconnect/ui-react': { TonConnectButton: function TonConnectButton() {}, useTonWallet: () => wallet, useTonConnectUI: () => [{ sendTransaction: () => send() }] }, '@pepegun/1shot': { ...sdk, OneShot: Shot }, '@pepegun/1shot/words': words };
const code = ts.transpileModule(readFileSync(new URL('../examples/miniapp.tsx', import.meta.url), 'utf8'), { compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX } }).outputText;
Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v); }, removeItem: (k: string) => { store.delete(k); } } });

/** the page as a person sees it: everything that has stood on it, in its order */
class Screen {
  readonly seen: string[] = []; private frame: El; private readonly page: Page;
  constructor() {
    const { Buy } = (() => { const m = { exports: {} as Record<string, any> }; new Function('require', 'exports', 'module', code)((x: string) => { if (!(x in modules)) throw new Error(`no ${x} here`); return modules[x]; }, m.exports, m); return m.exports; })();
    this.page = { cells: [], at: 0, effects: [], draw: () => { page = this.page; page.at = 0; this.frame = Buy({ coin: COIN }); const s = text(this.frame).trim(); if (s !== this.seen.at(-1)) this.seen.push(s); } };
    this.page.draw(); this.page.effects.splice(0).forEach((f) => f());
  }
  get now(): string { return this.seen.at(-1)!; }
  press(label: string): void { const b = find(this.frame, (x) => x.type === 'button' && text(x.props.children) === label); if (!b || b.props.disabled) throw new Error(`no button «${label}» on: ${this.now}`); b.props.onClick(); }
  type(value: string): void { find(this.frame, (x) => x.type === 'input')!.props.onChange({ target: { value } }); }
  async until(what: RegExp): Promise<string> { for (const end = Date.now() + 5_000; Date.now() < end;) { if (what.test(this.now)) return this.now; await new Promise((r) => setTimeout(r, 2)); } throw new Error(`never seen: ${String(what)}; ${JSON.stringify(this.seen)}`); }
  has(what: RegExp): boolean { return this.seen.some((s) => what.test(s)); }
}
const story = async (name: string, w: World, wallet_: typeof send, f: () => Promise<[boolean, unknown?]>): Promise<void> => {
  world = w; send = wallet_; store = new Map(); asked = []; n = { quote: 0, build: 0, track: 0 };
  let r: [boolean, unknown?]; try { r = await f(); } catch (e) { r = [false, String(e)]; }
  check(name, r[0], r[1]);
};
const fine = async (): Promise<{ boc: string }> => ({ boc: 'te6signed' }), idle = /\[Buy\]/, BUSY = /\[Buy \(off\)\]/;

await story('M1 a good swap: the price, the button, the wallet, on its way once it is on the chain, done; nothing is left to remember', { tracks: [track('pending', null), track('pending', 'aa'), track('success', 'aa')] }, fine, async () => {
  const s = new Screen(); s.press('Buy'); await s.until(/\[Swap\]/); s.press('Swap'); await s.until(idle);
  const last = s.seen.slice(-4).map((x) => x.replace(/^.*\] /, ''));
  return [last.join('|') === ['Confirm it in your wallet', 'On its way…', 'Done: 200\u00a0JURY.', 'Done: 200\u00a0JURY.'].join('|') && store.size === 0, s.seen];
});
await story('M2 the person closes TonConnect\'s own window: never «On its way», the page says that it looks, and tells the end; then one may buy again', { tracks: [track('pending', null), track('pending', null), track('pending', null), track('expired', null)] }, async () => { throw Object.assign(new Error('Transaction was not sent'), { name: 'TonConnectUIError' }); }, async () => {
  const s = new Screen(); s.press('Buy'); await s.until(/\[Swap\]/); s.press('Swap'); await s.until(idle);
  return [!s.has(/On its way/) && s.has(/No answer from the wallet/) && /The wallet did not confirm the swap, and nothing was sent\./.test(s.now) && store.size === 0, s.seen];
});
await story('M3 «0,5» is half a GRAM: some keyboards have only a comma', { tracks: [track('success', 'aa')] }, fine, async () => { const s = new Screen(); s.type('0,5'); s.press('Buy'); await s.until(/\[Swap\]/); return [asked[0]!.q.get('amount') === '500000000' && /You pay 0\.5\u00a0GRAM/.test(s.now), s.seen]; });
await story('M4 the page is loaded anew on the way back from the wallet: it knows the swap, no second one can be bought meanwhile, and the end is told', { tracks: [track('pending', 'aa'), track('pending', 'aa'), track('success', 'aa')] }, () => new Promise(() => undefined), async () => {
  const s = new Screen(); s.press('Buy'); await s.until(/\[Swap\]/); s.press('Swap'); await s.until(/Confirm it/); const kept = [...store.values()].join();
  const anew = new Screen(), first = anew.now; await anew.until(idle);
  return [kept === 't1.open' && BUSY.test(first) && /Looking how your last swap ended/.test(first) && /Done: 200\u00a0JURY\./.test(anew.now) && store.size === 0 && n.build === 1, [kept, anew.seen]];
});
await story('M5 the price got worse: the second screen says so, and its button is another one', { gives: ['200000000000', '160000000000'], moves: 1, tracks: [track('success', 'aa')] }, fine, async () => {
  const s = new Screen(); s.press('Buy'); const a = await s.until(/\[Swap\]/); s.press('Swap'); const b = await s.until(/\[Swap at the new price\]/); s.press('Swap at the new price'); await s.until(idle);
  return [!/changed/.test(a) && /The price has changed: 160\u00a0JURY instead of 200\u00a0JURY\./.test(b) && !/\[Swap\]/.test(b), [a, b]];
});
await story('M6 the key stops working after the signature: look in the wallet; the swap is not forgotten, and the next load tells its end', { tracks: [[401, 'unauthorized'], track('success', 'aa')] }, fine, async () => {
  const s = new Screen(); s.press('Buy'); await s.until(/\[Swap\]/); s.press('Swap'); await s.until(idle); const kept = store.size === 1 && /may have gone out/.test(s.now), anew = new Screen(); await anew.until(idle);
  return [kept && /Done/.test(anew.now) && store.size === 0, [s.seen, anew.seen]];
});
await story('M7 the person says no, in the page or in the wallet: no words, nothing to remember', { tracks: [track('success', 'aa')] }, async () => { throw Object.assign(new Error('Reject request'), { name: 'UserRejectsError' }); }, async () => {
  const s = new Screen(); s.press('Buy'); await s.until(/\[Swap\]/); s.press('Back'); await s.until(idle); const back = s.now; s.press('Buy'); await s.until(/\[Swap\]/); s.press('Swap'); await s.until(idle);
  return [back.endsWith('[Buy]') && s.has(/Confirm it/) && s.now.endsWith('[Buy]') && store.size === 0, [back, s.now]];
});
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
