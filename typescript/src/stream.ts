/**
 * The stream of quotes, for servers: the same trade quoted again whenever the chain moves it.
 *
 *     const live = watch(shot, { from: GRAM, to: coin, amount: parseGram('100') }, {
 *       onQuote: (q) => console.log(formatAmount(q.quote.amountOut, q.quote.to)),
 *       onError: (e, again) => console.log(e.code, again === null ? 'and it stays so' : 'asked again soon'),
 *     });
 *     live.update({ amount: parseGram('250') });
 *     live.close();
 *
 * or `for await (const q of live) …`. A lost connection is opened again; where there is no socket (an old Node, a proxy, a browser: it cannot send a key with one) the same quotes come from plain requests.
 *
 * A trade that cannot be one (an amount of «0», an address that is none) is thrown at whoever names it, by `watch` and by `update`, and the watch goes on with the last good one.
 */
import { known, names, trade } from './asked.js';
import { pause, type OneShot } from './client.js';
import { OneShotError } from './errors.js';
import { unlike } from './fit.js';
import { isObject, quoteOf } from './shape.js';
import type { Book, Quote, QuoteParams, Venues } from './types.js';

export interface LiveQuote { quote: Quote; /** what each exchange gives; null when it came from a plain request */ venues: Venues | null; /** the plain pools behind it; null: none, or a plain request */ book: Book | null; /** the how manieth to this very question, over lost connections too */ n: number }
/** Everything beside the trade. A mistake in one of your three functions ends the watch: see `Watch.closed` */
export interface WatchOptions {
  onQuote?: (q: LiveQuote) => void;
  /** nothing changed: the last quote is what the chain gives at this block too */ onStill?: (blockTime: number | null) => void;
  /** What the service refuses, and what it lost. `retryAfterMs` null: the answer stays so for this trade (a key that is off, an unknown coin, an amount too small), and nothing is asked again before `update`.
   *  Without this function such a last word ends the `for await` loop with the error, for nobody else would hear it */ onError?: (e: OneShotError, retryAfterMs: number | null) => void;
  /** a WebSocket that takes headers: `ws`, or Node's own (22 and newer, the default there) */ WebSocket?: new (url: string, o: { headers: Record<string, string> }) => SocketLike;
  /** without a socket: how often to ask; 10 000 ms */ everyMs?: number;
  /** how long the service may say nothing before it is asked by plain requests again (it speaks every three seconds); 10 000 ms */ silenceMs?: number;
}
const OPTIONS = names<WatchOptions>({ onQuote: 1, onStill: 1, onError: 1, WebSocket: 1, everyMs: 1, silenceMs: 1 });
export interface SocketLike { readyState: number; send(data: string): void; close(code?: number): void; addEventListener(type: 'open' | 'message' | 'close' | 'error', f: (e: { data?: unknown; code?: number }) => void): void }
export interface Watch extends AsyncIterable<LiveQuote> {
  /** another amount, coin, slippage: the answers to the old one are dropped. A trade that cannot be one is thrown, and nothing is changed; after `close` it throws 'closed' */ update(p: Partial<QuoteParams>): void;
  close(): void;
  /** whether the quotes come from a socket now */ readonly live: boolean;
  /** Fulfilled when you close it; rejected when something else ended it, a mistake in your own `onQuote`, `onStill` or `onError`. A `for await` loop hears that by itself. With functions alone look here: unheard it is an
   *  unhandled rejection, as everywhere */ readonly closed: Promise<void>;
}
type Reader = { ok(x: IteratorResult<LiveQuote>): void; no(e: unknown): void };

export function watch(shot: OneShot, params: QuoteParams, o: WatchOptions = {}): Watch {
  known('watch()', o, OPTIONS);
  const node = (globalThis as { process?: { versions?: { node?: string } } }).process?.versions?.node, Own = node && Number(node.split('.')[0]) >= 22 ? (globalThis as unknown as { WebSocket?: WatchOptions['WebSocket'] }).WebSocket : undefined, Socket = o.WebSocket ?? Own;
  let p = trade('watch()', params), last: LiveQuote | null = null, id = 0, n = 0, ws: SocketLike | null = null, open = false, over = false, wait = 1_000, heard = 0, plain: AbortController | null = null, nap: ReturnType<typeof setTimeout> | null = null;
  /** the answer to this trade stays as it is (an unknown coin, an amount too small): the service says nothing more about it, and nothing is asked again before `update` */ let final = false;
  /** the newest one, not read yet; who waits for one */ let newest: LiveQuote | null = null; const readers: Reader[] = [];
  /** what ended it, when that was not `close`; whether a loop has heard of it */ let failure: { e: unknown; told: boolean } | null = null;
  let looped = false, fulfil!: () => void, broken!: (e: unknown) => void; const closed = new Promise<void>((ok, no) => { fulfil = ok; broken = no; });

  /** the end. With `why`: not by `close`, and the loop ends with that very error */
  const end = (why?: { e: unknown }): void => {
    if (over) return;
    over = true; open = false; newest = null;
    clearInterval(guard); if (nap) clearTimeout(nap); quiet();
    const s = ws; ws = null; try { s?.close(1000); } catch { /* gone already */ }
    if (why) { failure = { ...why, told: readers.length > 0 }; readers.shift()?.no(why.e); broken(why.e); } else fulfil();
    readers.splice(0).forEach((r) => r.ok({ value: undefined, done: true }));
  };
  /** one of the caller's own functions: a mistake in it must not be thrown into a socket */
  const call = (f: () => void): void => { if (over) return; try { f(); } catch (e) { end({ e }); } };
  const still = (blockTime: number | null): void => call(() => o.onStill?.(blockTime));
  const tell = (e: OneShotError, again: number | null): void => { if (o.onError) call(() => o.onError!(e, again)); else if (final && looped) end({ e }); };

  const numbers = ({ quoteId: _i, expiresAt: _e, blockTime: _b, gramUsd: _g, ...x }: Quote): string => JSON.stringify(x), table = (v: Venues | null): string => JSON.stringify(v && { ...v, blockTime: 0, gramUsd: 0 });
  /** a quote is news when a number in it is another, or when the last one is about to end (as the stream has it); else the last one still holds */
  const give = (quote: Quote, venues: Venues | null, book: Book | null): void => {
    if (last && last.quote.expiresAt - Date.now() / 1000 > 12 && numbers(quote) === numbers(last.quote) && (!venues || table(venues) === table(last.venues))) { still(quote.blockTime ?? null); return; }
    const q: LiveQuote = (last = { quote, venues, book, n: ++n }), mine = id;
    call(() => o.onQuote?.(q));
    if (over || mine !== id) return; // (that function has closed it, or asks for another trade now)
    const r = readers.shift();
    if (r) r.ok({ value: q, done: false }); else newest = q; // (a slow reader gets the newest, not a backlog)
  };
  const ask = (): void => {
    final = false; heard = Date.now();
    ws!.send(JSON.stringify({ type: 'watch', id, from: p.from, to: p.to, amount: p.amount, slippageBps: p.slippageBps ?? 100, maxMessages: p.maxMessages ?? 4, ...(p.exclude?.length ? { exclude: p.exclude } : {}), ...(p.direct ? { direct: true } : {}), ...(p.wallet ? { wallet: p.wallet } : {}) }));
  };

  /** plain requests, while there is no socket */
  const poll = async (): Promise<void> => {
    if (plain || over || final) return;
    const ac = (plain = new AbortController());
    while (!ac.signal.aborted) {
      const mine = id;
      let next = o.everyMs ?? 10_000;
      try { const quote = await shot.quote(p, { signal: ac.signal }); if (mine === id && !ac.signal.aborted) give(quote, null, null); }
      catch (e) {
        if (ac.signal.aborted) break;
        if (!(e instanceof OneShotError)) { end({ e }); return; } // (the caller's own `onResponse`, or his `fetch`)
        if (mine === id) { if (e.retryable && e.retryAfter) next = Math.max(next, e.retryAfter * 1000); final = !e.retryable && e.status >= 400; tell(e, e.retryable ? next : null); }
      }
      if (mine !== id) continue;
      if (final) { if (plain === ac) plain = null; return; }
      await pause(next, ac.signal).catch(() => undefined);
    }
  };
  const quiet = (): void => { plain?.abort(); plain = null; };

  let bye = '';
  const hear = (data: string): void => {
    let x: unknown;
    try { x = JSON.parse(data); } catch { return; }
    if (!isObject(x)) return;
    if (x.type === 'bye') { bye = typeof x.reason === 'string' ? x.reason : ''; return; }
    if (x.id !== id) return;
    const some = <T>(y: unknown): T | null => (isObject(y) ? (y as T) : null), word = (y: unknown): string | null => (typeof y === 'string' ? y : null), number = (y: unknown): number | null => (typeof y === 'number' ? y : null);
    if (x.type === 'quote') {
      const q = isObject(x.quote) ? quoteOf(x.quote as unknown as Quote) : 'no quote in it', other = typeof q === 'string' ? `an answer that is not the API's: ${q}` : unlike(q, p) && `the quote is not the one asked for: ${unlike(q, p)}`;
      if (typeof q === 'string' || other) tell(new OneShotError({ code: 'bad_response', message: other, details: { quote: x.quote } }), null);
      else { final = false; give(q, some<Venues>(x.venues), some<Book>(x.book)); }
    } else if (x.type === 'still') still(number(x.blockTime));
    else if (x.type === 'error' && isObject(x.error)) {
      final = x.retryAfterMs === null;
      tell(new OneShotError({ code: word(x.error.code) ?? 'internal', message: word(x.error.message) ?? '', details: some(x.error.details), requestId: word(x.error.requestId) }), number(x.retryAfterMs));
    }
  };
  let lost: (() => void) | null = null;
  const connect = (): void => {
    if (over) return;
    if (!Socket) { void poll(); return; }
    const { url, headers } = shot.openStream();
    let s: SocketLike;
    try { s = new Socket(url, { headers }); } catch { void poll(); return; }
    ws = s; bye = '';
    // (nothing may be thrown in these four: nobody stands around them, and the whole program would end)
    s.addEventListener('open', () => { if (ws !== s) return; open = true; wait = 1_000; quiet(); try { ask(); } catch { lost?.(); } });
    s.addEventListener('message', (m) => { if (ws !== s || typeof m.data !== 'string') return; heard = Date.now(); hear(m.data); });
    const gone = (): void => {
      if (ws !== s) return;
      ws = null; open = false;
      if (over) return;
      void poll(); // (the quotes go on meanwhile)
      const ms = bye === 'restart' ? 1_000 + Math.random() * 2_000 : wait * (1 + Math.random());
      wait = Math.min(wait * 2, 30_000);
      nap = setTimeout(connect, ms);
    };
    lost = () => { gone(); try { s.close(); } catch { /* gone already */ } };
    s.addEventListener('close', gone);
    s.addEventListener('error', gone);
  };
  // the service speaks every three seconds: when it says nothing for ten, something is wrong, and it is asked by plain requests again (some sockets close only when the other side answers: not waited for)
  const guard = setInterval(() => { if (open && !final && Date.now() - heard > (o.silenceMs ?? 10_000)) lost?.(); }, Math.min(1_000, o.silenceMs ?? 1_000));
  (guard as { unref?: () => void }).unref?.();
  connect();
  return {
    update(x) {
      if (over) throw new OneShotError({ code: 'closed', message: 'this watch is over: start another one', cause: failure?.e });
      const now = trade('update()', { ...p, ...x }), rested = final; // (thrown before anything is changed)
      p = now; id++; n = 0; last = null; newest = null; final = false; heard = Date.now();
      if (open) { try { ask(); } catch { lost?.(); } } else if (plain || rested) { quiet(); void poll(); }
    },
    close: () => end(),
    get live() { return open; },
    closed,
    [Symbol.asyncIterator]() {
      looped = true; closed.catch(() => undefined); // (the loop hears it)
      return {
        next: () => {
          if (newest) { const value = newest; newest = null; return Promise.resolve({ value, done: false as const }); }
          if (!over) return new Promise((ok, no) => { readers.push({ ok, no }); });
          if (failure && !failure.told) { failure.told = true; return Promise.reject(failure.e); }
          return Promise.resolve({ value: undefined, done: true as const });
        },
        return: () => { end(); return Promise.resolve({ value: undefined, done: true as const }); },
      };
    },
  };
}
