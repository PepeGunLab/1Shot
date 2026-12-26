/**
 * For a wallet whose key is yours (a bot, a service): a `sign` for `shot.swap()` over the usual @ton/core, @ton/crypto and @ton/ton.
 *
 *     const mine = await keyWallet({ words: process.env.WALLET_WORDS!, toncenterKey: process.env.TONCENTER_KEY });
 *     await shot.swap({ from: GRAM, to: coin, amount: parseGram('10'), ...mine });
 *
 * The words are checked before anything is made of them, each against TON's list and all of them together: a mistyped one would open another wallet, an empty one, and nobody would be told. A wallet of another kind, or a key from elsewhere:
 *
 *     const mine = keyWallet({ contract: WalletContractV3R2.create({ workchain: 0, publicKey }), secretKey, client: new TonClient({ endpoint, apiKey }) });
 *
 * The key stays in this object's closure: it is not stored, sent or logged anywhere.
 */
import { Address, beginCell, Cell, external, internal, loadStateInit, SendMode, storeMessage, storeMessageRelaxed, type MessageRelaxed, type StateInit } from '@ton/core';
import { known, names, refuse } from './asked.js';
import { OneShotError } from './errors.js';
import type { SwapParams } from './swap.js';
import type { SendTransactionRequest, Signed } from './types.js';

/** the messages of a transaction as @ton/core's own; the bounce flag stands in each address */
export function messagesOf(t: Pick<SendTransactionRequest, 'messages'>): MessageRelaxed[] {
  return t.messages.map((m) => {
    const to = Address.parseFriendly(m.address);
    return internal({ to: to.address, bounce: to.isBounceable, value: BigInt(m.amount), body: m.payload ? Cell.fromBase64(m.payload) : undefined, init: m.stateInit ? loadStateInit(Cell.fromBase64(m.stateInit).beginParse()) : undefined });
  });
}
/** any wallet of @ton/ton: v3, v4, v5r1 … */
export interface WalletLike { readonly address: Address; readonly init?: StateInit | null; createTransfer(args: never): Cell }
/** what is asked of the network; `TonClient` of @ton/ton fits as it is */
export interface NetworkLike {
  sendFile(boc: Buffer): Promise<unknown>;
  isContractDeployed(address: Address): Promise<boolean>;
  runMethod(address: Address, name: string): Promise<{ stack: { readNumber(): number } }>;
}
export interface KeyWalletOptions {
  contract: WalletLike; secretKey: Buffer; client: NetworkLike;
  /** how many messages it signs at once: by default 255 for a W5 wallet, 4 for all others */ maxMessages?: number;
}
/** the wallet behind 24 words, made with @ton/crypto and @ton/ton */
export interface WordsWalletOptions {
  /** the 24 words of a TON wallet, in one text or as a list. Whatever stands between them, large letters and small ones do not matter; a word too few, or one mistyped, is refused (and named by its number alone) */ words: string | readonly string[];
  /** 'v5r1' (W5, up to 255 messages at once; the default) or 'v4r2' (four). The same words have another address in each */ version?: 'v5r1' | 'v4r2';
  /** your key at toncenter.com, where the wallet's number is asked and the signed message goes: without one it answers once a second at the most. `endpoint`: another server that speaks its API v2 */ toncenterKey?: string; endpoint?: string;
}
const WORDS = names<WordsWalletOptions>({ words: 1, version: 1, toncenterKey: 1, endpoint: 1 });
export type KeyWallet = Required<Pick<SwapParams, 'wallet' | 'maxMessages'>> & { sign: (t: SendTransactionRequest) => Promise<Signed> };

/** of a W5 order: the message that leaves first (the innermost of its list) */
const firstOf = (body: Cell): Cell | undefined => { let list = body.refs[0], first: Cell | undefined; while (list?.refs.length) { first = list.refs[1]; list = list.refs[0]; } return first; };
const why = (e: unknown): string => String((e as { response?: { data?: { error?: unknown } } } | null)?.response?.data?.error ?? (e as Error | null)?.message ?? e).replace(/\s+/g, ' ').slice(0, 200);
/**
 * TonClient's own way (axios) follows a redirect, and takes the key along to whoever stands there: this one does not
 */
async function staying(c: { url?: string; data?: unknown; headers?: object; timeout?: number }): Promise<unknown> {
  const headers = Object.fromEntries(Object.entries(c.headers ?? {}).filter((x): x is [string, string] => typeof x[1] === 'string'));
  // (Node's own words for a lost connection are «fetch failed»; what it was stands behind them)
  const lost = (e: Error & { cause?: { message?: unknown } }): never => { throw new Error(String(e.cause?.message || e.message), { cause: e }); };
  const r = await fetch(String(c.url), { method: 'POST', headers, body: String(c.data), signal: AbortSignal.timeout(c.timeout || 30_000), redirect: 'manual' }).catch(lost), response = { data: await r.text(), status: r.status, statusText: r.statusText, headers: {}, config: c };
  if (r.ok) return response;
  throw Object.assign(new Error(r.status === 0 || (r.status >= 300 && r.status < 400) ? 'a redirect, and none is followed' : `answer ${r.status}`), { response });
}
const later = (ms: number): Promise<void> => new Promise((r) => { setTimeout(r, ms); });

async function ofWords(o: WordsWalletOptions): Promise<KeyWallet> {
  known('keyWallet()', o, WORDS);
  const version = o.version ?? 'v5r1', words = (typeof o.words === 'string' ? o.words : Array.isArray(o.words) ? o.words.join(' ') : '').trim().toLowerCase().split(/\s+/);
  if (version !== 'v5r1' && version !== 'v4r2') refuse('version', `a wallet of version v5r1 or v4r2, not ${String(version).slice(0, 20)}`);
  const need = (e: unknown): never => { throw new Error('a wallet of words needs TON\'s own packages: npm i @ton/core @ton/crypto @ton/ton', { cause: e }); };
  const { mnemonicToPrivateKey, mnemonicValidate, mnemonicWordList } = await import('@ton/crypto').catch(need), { TonClient, WalletContractV4, WalletContractV5R1 } = await import('@ton/ton').catch(need);
  const strange = words.length === 24 ? words.findIndex((x) => !mnemonicWordList.includes(x)) + 1 : 0;
  if (strange) refuse('words', `word ${strange} of the 24 is not one of TON's 2048 words`);
  if (words.length !== 24 || !(await mnemonicValidate(words))) refuse('words', 'these are not the 24 words of a TON wallet');
  const { publicKey, secretKey } = await mnemonicToPrivateKey(words), contract = (version === 'v5r1' ? WalletContractV5R1 : WalletContractV4).create({ workchain: 0, publicKey });
  return keyWallet({ contract, secretKey, client: new TonClient({ endpoint: o.endpoint ?? 'https://toncenter.com/api/v2/jsonRPC', ...(o.toncenterKey ? { apiKey: o.toncenterKey } : {}), httpAdapter: staying as never }) });
}

/** `await keyWallet({ words })`, or `keyWallet({ contract, secretKey, client })` for a wallet of any kind that you have made yourself */
export function keyWallet(o: WordsWalletOptions): Promise<KeyWallet>;
export function keyWallet(o: KeyWalletOptions): KeyWallet;
export function keyWallet(o: KeyWalletOptions | WordsWalletOptions): KeyWallet | Promise<KeyWallet> {
  if (!('contract' in o)) return ofWords(o);
  const w5 = 'walletId' in o.contract && typeof (o.contract as { walletId: unknown }).walletId === 'object', maxMessages = o.maxMessages ?? (w5 ? 255 : 4);
  /** one after another: two at once would take the same number of the wallet, and one of them would be lost */
  let turn: Promise<void> = Promise.resolve();
  const seqnoOf = async (): Promise<number> => (await o.client.runMethod(o.contract.address, 'seqno')).stack.readNumber();
  /** the wallet has moved on (or the message can no longer be taken): the next one may go */
  const moved = async (seqno: number, until: number): Promise<void> => {
    while (Date.now() < until) { await later(1_500); try { if ((await seqnoOf()) > seqno) return; } catch { /* not deployed yet, or no answer: asked again */ } }
  };
  const order = (t: SendTransactionRequest, seqno: number): Cell => {
    const make = (messages: MessageRelaxed[]): Cell => o.contract.createTransfer({ seqno, secretKey: o.secretKey, messages, sendMode: SendMode.PAY_GAS_SEPARATELY | SendMode.IGNORE_ERRORS, timeout: t.validUntil } as never);
    const messages = messagesOf(t), body = make(messages);
    // (they leave in the order of the transaction, the swap before the fee: @ton/ton 15 turns the list of a W5 wallet round)
    return w5 && !firstOf(body)?.equals(beginCell().store(storeMessageRelaxed(messages[0]!)).endCell()) ? make(messages.reverse()) : body;
  };
  const send = async (boc: Buffer): Promise<void> => {
    // (the same bytes again are the same message: the wallet takes it once)
    for (let again = 0; ; again++) {
      try { await o.client.sendFile(boc); return; }
      catch (e) { if (again === 2) throw new OneShotError({ code: 'send_failed', message: `no server took the signed message: ${why(e)}`, details: { boc: boc.toString('base64') }, cause: e }); }
      await later(1_000);
    }
  };
  return {
    wallet: o.contract.address.toString({ bounceable: false }), maxMessages,
    sign: async (t) => {
      if (t.from !== undefined && !Address.parse(t.from).equals(o.contract.address)) throw new OneShotError({ code: 'invalid_request', message: 'this transaction is another wallet\'s', details: { field: 'from' } });
      if (t.messages.length > maxMessages) throw new OneShotError({ code: 'wallet_message_limit', message: `this wallet signs ${maxMessages} messages at once, not ${t.messages.length}` });
      const before = turn;
      let free!: () => void;
      turn = new Promise((r) => { free = r; });
      await before;
      try {
        let seqno = 0, deployed = false;
        if (Date.now() >= t.validUntil * 1000) throw new OneShotError({ code: 'quote_expired', message: 'the time of this transaction is over: nothing was signed' });
        try { deployed = await o.client.isContractDeployed(o.contract.address); if (deployed) seqno = await seqnoOf(); }
        catch (e) { throw new OneShotError({ code: 'network_error', message: `the wallet's number could not be read, nothing was signed: ${why(e)}`, cause: e }); }
        let boc: Buffer;
        try { boc = beginCell().store(storeMessage(external({ to: o.contract.address, init: deployed ? undefined : o.contract.init, body: order(t, seqno) }))).endCell().toBoc(); }
        catch (e) { throw new OneShotError({ code: 'invalid_request', message: `not a transaction that can be signed: ${why(e)}`, cause: e }); }
        void moved(seqno, Math.min(t.validUntil * 1000, Date.now() + 60_000)).finally(free);
        await send(boc);
        return { boc: boc.toString('base64') };
      } catch (e) { if (!(e instanceof OneShotError && e.code === 'send_failed')) free(); throw e; }
    },
  };
}
