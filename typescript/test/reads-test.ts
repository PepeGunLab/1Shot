/* Who is asked about the chain, and what is believed: three made-up servers that speak like the real ones. No network. Run: node --import tsx test/reads-test.ts */
import { readFileSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { Address, beginCell, Cell } from '@ton/core';
import { hex } from '../src/verify/cell.js';
import { publicReads, toncenterReads, tonapiReads, type Reads } from '../src/verify/index.js';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra, (_k, v: unknown) => (typeof v === 'bigint' ? v.toString() : v)).slice(0, 700) : ''}`); };
const V = JSON.parse(gunzipSync(readFileSync(new URL('../../vectors/verify.json.gz', import.meta.url))).toString('utf8')) as { codes: Record<string, string>; cases: { reads: { accounts: Record<string, { code: string; data: string; balance: string } | null>; wallets: Record<string, string>; held: Record<string, string> } }[] };
const R = V.cases.find((c) => Object.values(c.reads.accounts).some(Boolean) && Object.values(c.reads.wallets).some(Boolean))!.reads, at = Object.keys(R.accounts).find((a) => R.accounts[a])!, x = R.accounts[at]!, coin = Object.keys(R.wallets)[0]!.split('|') as [string, string], jw = R.wallets[coin.join('|')]!;
const toHex = (b64: string): string => Buffer.from(b64, 'base64').toString('hex'), slice = (a: string): Cell => beginCell().storeAddress(Address.parseRaw(a)).endCell();

type Say = 'yes' | 'none' | 'fail' | 'far' | 'silent';
/** orbs, center, api: how each of them behaves now; `height`: the network's */
function net(say: { orbs: Say; center: Say; api: Say }, height = { n: 90_000_000 }, num: unknown = '0x7') {
  const asked: string[] = [];
  const fetch = async (url: string, init: { body?: string; signal: AbortSignal }): Promise<{ ok: boolean; status: number; json(): Promise<unknown> }> => {
    const who = url.includes('orbs') ? 'orbs' : url.includes('toncenter') ? 'center' : 'api', how = say[who], json = (j: unknown, status = 200) => ({ ok: status === 200, status, json: async () => j }), block = { block_id: { seqno: how === 'far' ? height.n - 500_000 : height.n } };
    const b = init.body ? JSON.parse(init.body) as { method: string; params: { method?: string } } : null, what = b ? (b.method === 'runGetMethod' ? b.params.method! : b.method) : url.includes('head') ? 'head' : url.includes('get_wallet_address') ? 'get_wallet_address' : url.includes('get_wallet_data') ? 'get_wallet_data' : 'account';
    asked.push(`${who} ${what}`);
    if (how === 'silent') return new Promise((_ok, no) => init.signal.addEventListener('abort', () => no(new Error('aborted'))));
    if (what === 'getMasterchainInfo') return json({ result: { last: { seqno: height.n } } });
    if (what === 'head') return json({ seqno: height.n });
    if (how === 'fail') return json({}, 500);
    if (who === 'api') return json(what === 'account' ? (how === 'none' ? { status: 'nonexist' } : { status: 'active', code: toHex(V.codes[x.code]!), data: toHex(x.data), balance: 5 }) : how === 'none' ? { exit_code: 11, stack: [] } : what === 'get_wallet_address' ? { exit_code: 0, stack: [{ cell: slice(jw).toBoc().toString('hex') }] } : { exit_code: 0, stack: [{ num }] });
    return json({ result: what === 'getAddressInformation' ? (how === 'none' ? { state: 'uninitialized', ...block } : { state: 'active', code: V.codes[x.code], data: x.data, balance: '5', ...block }) : { ...block, exit_code: how === 'none' ? 11 : 0, stack: how === 'none' ? [] : what === 'get_wallet_address' ? [['cell', { bytes: slice(jw).toBoc().toString('base64') }]] : [['num', num]] } });
  };
  return { asked, fetch: fetch as never };
}
const right = async (r: Reads): Promise<boolean> => { const a = await r.account(at); return !!a && hex(a.code.hash()) === Cell.fromBase64(V.codes[x.code]!).hash().toString('hex') && hex(a.data.hash()) === Cell.fromBase64(x.data).hash().toString('hex') && a.balance === 5n && (await r.walletOf(...coin)) === jw && (await r.held(jw)) === 7n; };
const why = (p: Promise<unknown>): Promise<{ message: string; unread?: boolean } | null> => p.then(() => null, (e: { message: string; unread?: boolean }) => e);
const yes = { orbs: 'yes', center: 'yes', api: 'yes' } as const;

check('A1 each server\'s own words: TON Center, TON API, the three in turn', (await right(toncenterReads({ apiKey: 'k', fetch: net(yes).fetch }))) && (await right(tonapiReads({ token: 't', fetch: net(yes).fetch }))) && (await right(publicReads({ fetch: net(yes).fetch }))));
{
  const a = net({ ...yes, orbs: 'fail' }), b = net({ ...yes, orbs: 'none' }), c = net({ orbs: 'none', center: 'none', api: 'none' }), d = net({ orbs: 'none', center: 'fail', api: 'fail' }), e = net({ orbs: 'fail', center: 'fail', api: 'fail' });
  const got = await Promise.all([publicReads({ fetch: a.fetch }).account(at), publicReads({ fetch: b.fetch }).account(at), publicReads({ fetch: c.fetch }).account(at)]), alone = await why(publicReads({ fetch: d.fetch }).account(at)), deaf = await why(publicReads({ fetch: e.fetch }).account(at));
  check('A2 one that fails or says «nothing»: the next is asked; two different ones say «nothing»: nothing', !!got[0] && !!got[1] && got[2] === null, [a.asked, b.asked, c.asked]);
  check('A3 the only one that says «nothing», asked twice, is still one: not known', alone?.unread === true && /only one/.test(alone.message) && d.asked.filter((y) => y === 'orbs getAddressInformation').length === 2 && deaf?.unread === true, [alone, d.asked, deaf]);
}
{
  const far = net({ ...yes, orbs: 'far' }), got = await publicReads({ fetch: far.fetch }).account(at);
  check('A4 a gateway far behind the network (or on another one) is not believed', !!got && far.asked.some((y) => /^(center getAddressInformation|api account)/.test(y)), far.asked);
  // it stands still from now on, while the network goes on: noticed by the height that is asked anew
  const height = { n: 90_000_000 }, still = net(yes, height), r = publicReads({ fetch: still.fetch }), real = Date.now, t0 = real();
  await r.account(at);
  still.asked.length = 0; height.n += 2_000; Date.now = () => t0 + 301_000; await r.account(at); await new Promise((ok) => { setTimeout(ok, 30); });
  Date.now = real;
  check('A5 the network\'s height is asked anew after five minutes', still.asked.some((y) => /head|getMasterchainInfo/.test(y)), still.asked);
}
{
  const n = net(yes), r = toncenterReads({ apiKey: 'k', fetch: n.fetch }); await Promise.all([r.walletOf(...coin), r.walletOf(...coin)]); await r.walletOf(...coin);
  const real = Date.now, then = real(); Date.now = () => then + 599_000; await r.walletOf(...coin); const kept = n.asked.length; Date.now = () => then + 601_000; await r.walletOf(...coin); await r.walletOf(...coin); Date.now = real;
  check('A6 whose wallet is whose is asked once, and anew after ten minutes', kept === 1 && n.asked.length === 2, [kept, n.asked]);
  const says = async (num: unknown): Promise<string> => { const y = net(yes, undefined, num), of = async (q: Reads): Promise<string> => q.held(jw).then(String, (e: { unread?: boolean }) => (e.unread ? 'unread' : 'raw')); return [await of(toncenterReads({ apiKey: 'k', fetch: y.fetch })), await of(tonapiReads({ token: 't', fetch: y.fetch }))].join(); };
  const numbers = [await says('0x1F'), await says('31'), await says('010')], none = await Promise.all(['', '0x', '-0x1', '-5', ' 5', '5 ', '1e3', '0b11', '0o17', '1_000', '5.0', 'x', 5, null, [], '0x' + 'f'.repeat(65)].map(says));
  check('A9 a number as servers write it: hex after 0x, else ten figures (010 is ten); anything else is no answer', JSON.stringify(numbers) === '["31,31","31,31","10,10"]' && none.every((y) => y === 'unread,unread'), [numbers, none]);
  const s = net(yes), t0 = Date.now(); await Promise.all([toncenterReads({ fetch: s.fetch }).held(jw), toncenterReads({ fetch: s.fetch }).held(jw)]);
  check('A7 without a key: one line for the whole program, a question a second', Date.now() - t0 >= 1_000, Date.now() - t0);
  const slow = net({ ...yes, orbs: 'silent' }), t1 = Date.now(), got = await publicReads({ fetch: slow.fetch }).walletOf(...coin);
  check('A8 one that says nothing for a while: the next is asked beside it', got === jw && Date.now() - t1 < 5_000, Date.now() - t1);
}
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
