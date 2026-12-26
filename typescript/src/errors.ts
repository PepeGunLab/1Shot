/** what can go wrong, by the API's own words; new ones may appear */
export type ApiErrorCode =
  | 'invalid_request' | 'invalid_quote' | 'unauthorized' | 'forbidden' | 'not_found' | 'method_not_allowed' | 'quote_moved' | 'quote_expired' | 'risk_not_accepted' | 'payload_too_large'
  | 'unsupported_media_type' | 'unsupported_pair' | 'unsupported_token' | 'unknown_token' | 'no_market' | 'no_route' | 'taxed_token' | 'amount_too_small' | 'amount_too_large' | 'insufficient_funds'
  | 'wallet_message_limit' | 'wallet_locked' | 'rate_limited' | 'internal' | 'not_implemented' | 'unavailable';
/** … and by this library's */
export type LocalErrorCode =
  /** no answer came: no connection, or none within `timeoutMs` */ | 'network_error'
  /** an answer that is not the API's */ | 'bad_response'
  /** a secret key in a browser */ | 'unsafe_key'
  /** the quote cannot be built: a coin whose trades are only shown yet */ | 'not_buildable'
  /** `confirm` said no */ | 'declined'
  /** a new quote gives less than what was agreed to; it is in `details.quote` */ | 'price_moved'
  /** the swap moves the price further than `maxImpactBps` (15 % when there is no `confirm`): a smaller amount, or a word of yours that it is meant */ | 'high_impact'
  /** the transaction could not be proven: it was not given to the wallet */ | 'unverified'
  /** the wallet said no: nothing was sent */ | 'rejected'
  /** a wallet with its own key signed, and no server took the message for certain. `swap()` never throws it: it asks the chain, and `signError` of the result has it */ | 'send_failed'
  /** the end of a swap could not be learnt; `details.trackId` asks again */ | 'track_lost'
  /** stopped by your `signal`, or by an error of your own `onStatus` or `onSignError` */ | 'aborted'
  /** a watch (`@pepegun/1shot/stream`) that is over was asked for something */ | 'closed';
export type ErrorCode = ApiErrorCode | LocalErrorCode | (string & {});

/** the words of whatever somebody has thrown: even of a thing that has none */
export const worded = (x: unknown): string => { try { return String(x ?? ''); } catch { return 'something without words'; } };

const AGAIN = new Set(['rate_limited', 'unavailable', 'network_error']), REQUOTE = new Set(['quote_moved', 'quote_expired', 'invalid_quote', 'price_moved']); // (and `unavailable` when the build did not pass the service's own last check)

/** Everything this library throws. `code` says what happened, `reason` why in more detail, `retryable` and `requote` what helps. */
export class OneShotError extends Error {
  readonly code: ErrorCode;
  /** `details.reason` of the API: 'later', 'graduated', 'fees-changed' … */
  readonly reason: string | null;
  /** the HTTP status; 0: no answer, or the error is this library's own */
  readonly status: number;
  readonly details: Readonly<Record<string, unknown>>;
  /** for a question to us about this very request */
  readonly requestId: string | null;
  /** seconds the server asks to wait */
  readonly retryAfter: number | null;
  constructor(o: { code: ErrorCode; message: string; status?: number; details?: Record<string, unknown> | null; requestId?: string | null; retryAfter?: number | null; cause?: unknown }) {
    super(o.message, o.cause === undefined ? undefined : { cause: o.cause });
    this.name = 'OneShotError';
    this.code = o.code;
    this.details = o.details ?? {};
    this.reason = typeof this.details.reason === 'string' ? this.details.reason : null;
    this.status = o.status ?? 0;
    this.requestId = o.requestId ?? null;
    this.retryAfter = o.retryAfter ?? null;
  }
  /** the same request may work in a moment (this library has already asked again `retries` times) */
  get retryable(): boolean { return AGAIN.has(this.code) && !this.requote; }
  /** a new quote helps; the same request again does not */
  get requote(): boolean { return REQUOTE.has(this.code) || (this.code === 'unavailable' && this.reason === 'build-check'); }
  /** set: the wallet was asked already and the swap may have gone out. Never swap again then: `shot.wait(e.trackId)` tells what became of it. null: nothing was sent */
  get trackId(): string | null { return typeof this.details.trackId === 'string' ? this.details.trackId : null; }
}
