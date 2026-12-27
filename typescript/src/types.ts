/**
 * The shapes of the 1Shot API (openapi.yaml). Amounts are decimal strings of the smallest unit: nanoGRAM for GRAM, the coin's own units for a coin. Times are unix seconds.
 * New fields and new values of the open lists (`Dex`, `Venue`, `warnings` …) may appear at any time: read what you know, let the rest pass.
 */

/** a decimal string of whole units: '10000000000' is 10 GRAM */
export type Amount = string;
/** 'native' (GRAM) or a jetton master address; in answers always raw, '0:<64 hex>' */
export type AssetId = string;
type Open<T extends string> = T | (string & {});

export type Dex = Open<'dedust' | 'stonfi' | 'tonco' | 'bidask' | 'coffee' | 'moon'>;
/** the exact kind of market: 'stonfi-v2', 'dedust-cpmm-v2', 'bidask-dlmm', 'curve-<launchpad>', 'route' (through another coin) … */
export type Venue = string;
export type Side = 'buy' | 'sell';

export interface Health { status: Open<'ok' | 'degraded'>; time: number; gramUsd: number | null; /** how old the list of pools is, seconds */ listAgeS: number | null }

/** our own verdict about a coin: 'ok' checked · 'taxed' it keeps a part of transfers · 'honeypot' a sale of it is refused · 'unknown' not checked */
export interface TokenCheck { verdict: Open<'ok' | 'taxed' | 'honeypot' | 'unknown'>; buyTaxBps: number | null; sellTaxBps: number | null }
/** the much deeper coin whose name this one carries; null: nobody's */
export type Imitates = { address: AssetId; symbol: string } | null;
export interface AssetInfo {
  asset: AssetId; /** user-friendly master address (coins only) */ friendly?: string; symbol: string | null; decimals: number | null; imitates?: Imitates; check?: TokenCheck;
  /** the coin's picture, as in `Token`; not given for GRAM */ image?: string | null;
}

export interface TokenLaunch { launchpad: string; pad: string | null; soldBps: number | null; raisedNano: Amount | null; goalNano: Amount | null; feeBps: number | null }
export interface Token {
  address: string; friendly: string; symbol: string | null; name: string | null; decimals: number | null;
  gramLiquidityNano: Amount; poolCount: number; check: TokenCheck;
  /** GRAM for one whole coin by the deepest of its pools that is alive; null: not known (a coin on its launchpad, for one). For showing: a trade asks for a quote. What a balance is worth: `worthGram` */
  priceGram: number | null;
  /** how many there are in all, in the smallest units; null: not known. `supply / 10^decimals × priceGram × gramUsd` is the value of all of them (FDV) */
  supply: Amount | null;
  /** the address of its picture, a square WebP of 96 pixels drawn anew by us and safe to show; null: there is none, show the first letter of the ticker */
  image: string | null;
  /** 1 = the deepest coin with this ticker; 2, 3 … are the others */
  symbolRank: number; symbolCount: number; imitates: Imitates;
  /** the coin is still on its launchpad and has no pool */
  launch?: TokenLaunch;
  flags: { mintable?: boolean | null; adminRevoked?: boolean | null; walletStandard?: boolean | null };
}
export interface TokenPage { tokens: Token[]; nextCursor: string | null; gramUsd: number | null }

export interface Pool {
  address: string; dex: Dex; venue: Venue; assets: [string | null, string | null]; reserves: Amount[] | null; feeBps: number | null;
  gramDepthNano: Amount | null; locked: boolean | null; updatedAt: number | null;
}
export interface PoolPage { pools: Pool[]; nextCursor: string | null }

export interface Hop { pool: string; venue: Venue; assetIn: AssetId; assetOut: AssetId; amountOut: Amount; minAmountOut: Amount; feeBps?: number | null }
/** a leg through another coin may end there when the price of its second step runs away: the wallet then holds that coin, at least `minAmount` of it */
export interface Stop { asset: string; symbol: string | null; decimals: number | null; minAmount: Amount; expectedAmount: Amount }
export interface Leg {
  dex: Dex; venue: Venue; pool: string; amountIn: Amount; amountOut: Amount; minAmountOut: Amount; priceImpactBps: number; feeBps?: number | null; hops?: Hop[]; stop?: Stop;
}
export interface Route { kind: Open<'single' | 'split' | 'multihop' | 'curve'>; /** what it costs in network fee beyond one swap in the default pool */ extraNetworkCostNano?: Amount | null; legs: Leg[] }
/** our 0.1 % of the GRAM (0.01 GRAM at least) and your own fee, each a message of its own in the same signature, paid from the wallet's GRAM at once */
export interface Fees { platformFeeNano: Amount; partnerFeeNano: Amount; how: Open<'separate-message'> }
export interface TxSummary {
  messageCount: number; /** everything the messages carry; most of the exchanges' gas comes back */ attachedNano: Amount;
  /** the GRAM the wallet must hold for it */ requiredBalanceNano: Amount; /** about what the network keeps */ networkFeeNano: Amount;
}
export interface SinglePool { dex: Dex; venue: Venue; pool: string; amountOut: Amount }
/** a coin traded with its launchpad's own contract */
export interface Launch {
  pad: string | null; soldBps: number; raisedNano: Amount; goalNano: Amount; feeBps: number;
  /** why less is spent than asked: 'end' it buys the last coins · 'limit' the most one purchase may take there · 'wallet' the most one wallet may buy there, less what this one has bought already */
  cut: Open<'end' | 'limit' | 'wallet'> | null;
  /** the most of this coin one wallet may buy on its launchpad in all (the coin's smallest units), and what of it is left for the wallet of the question; null: no such limit, or not told */
  perWallet: Amount | null; walletLeft: Amount | null;
  askedAmountIn: Amount | null; /** this purchase ends the launch */ ends: boolean;
}
export interface Quote {
  /** what a build is made from; null: a quote without `wallet`, or a coin whose trades are not built yet */
  quoteId: string | null;
  expiresAt: number; side: Side; wallet: string | null; from: AssetInfo; to: AssetInfo;
  /** what will really be spent: the amount asked, or less (warning 'amount_clamped') */ amountIn: Amount;
  /** what the wallet should receive, all fees and the coin's own tax taken off */ amountOut: Amount;
  /** the least it receives, else the exchange returns the input */ minAmountOut: Amount;
  slippageBps: number; priceImpactBps: number; route: Route; defaultPool: SinglePool | null;
  /** what the route brings over one swap in the deepest pool, nanoGRAM */ savedNano: Amount | null;
  transaction: TxSummary; fees: Fees; gramUsd: number | null;
  /** risks a person has to accept in so many words before a build: pass the same words as `accept` */ mustAccept: string[];
  warnings: string[]; blockTime: number | null; launch: Launch | null;
}

/** what a TonConnect wallet is asked to send: hand it over unchanged */
export interface TonConnectMessage { address: string; amount: Amount; payload?: string; stateInit?: string }
export interface SendTransactionRequest {
  validUntil: number; from?: string;
  /** '-239', the main network. (`any`, because TonConnect's own type for it is an enum up to version 2 of its library and a string from 3 on: this one fits both) */
  network?: any;
  messages: TonConnectMessage[];
}
export interface Build {
  quoteId: string; buildId: string; /** for `track` and `wait`: keep it if your program may restart */ trackId: string;
  wallet: { address: string; friendly: string }; side: Side; amountIn: Amount; amountOut: Amount; minAmountOut: Amount; priceImpactBps: number; route: Route; queryIds: string[]; fees: Fees;
  attachedNano: Amount; networkFeeNano: Amount; requiredBalanceNano: Amount; transaction: SendTransactionRequest; warnings: string[];
}

export interface Received { asset: AssetId; symbol: string | null; decimals: number | null; amount: Amount; /** false: GRAM that came together with left-over gas, a little more than the swap's own */ exact: boolean }
/**
 * 'pending' on its way · 'success' everything arrived · 'partial' some parts arrived, the others came back · 'stopped' the route ended at the coin in the middle: it is in the wallet · 'refunded' the exchange
 * returned the input · 'failed' the wallet sent nothing · 'expired' never sent, and it cannot be any more · 'unknown' the answer cannot be told: look at the wallet
 */
export type SwapStatus = Open<'pending' | 'success' | 'partial' | 'stopped' | 'refunded' | 'failed' | 'expired' | 'unknown'>;
export interface TrackLeg { queryId: string; dex: Dex; status: SwapStatus; reason?: string | null; received: Received | null }
export interface Track {
  status: SwapStatus; /** it will not change any more */ final: boolean; received: Received[]; returned: Received[]; legs: TrackLeg[]; /** the wallet's own transaction (hex) */ txHash: string | null;
  validUntil: number; updatedAt: number;
}

export interface VenueBest { venue: Venue; pool: string; amountOut: Amount; extraNetworkCostNano: Amount; netAmountOut: Amount; priceImpactBps: number }
export interface VenueLine { dex: Dex; status: Open<'ok' | 'no_pool' | 'cannot_fill' | 'unread'>; best: VenueBest | null }
export interface BookPath { dex: Dex; venue: Venue; pools: string[]; costNano: Amount; partNano: Amount; hops: { in: Amount; out: Amount; feeInPpm: number; feeOutPpm: number }[] }
export interface Book { time: number; side: Side; complete: boolean; cutPpm: number; maxParts: number; paths: BookPath[] }
export interface Venues {
  side: Side; from: AssetInfo; to: AssetInfo; amountIn: Amount; venues: VenueLine[];
  route: { kind: string; amountOut: Amount; extraNetworkCostNano: Amount | null; netAmountOut: Amount }; defaultPool: SinglePool | null; savedNano: Amount | null; gramUsd: number | null; book: Book | null; blockTime: number | null;
}
/** the assets asked, under the very text they were asked with; null: it could not be read now (never told as 0) */
export type Balances = Record<string, Amount | null>;
export interface LatestSwap { from: { symbol: string; amount: number }; to: { symbol: string; amount: number }; asset: string | null; dexes: Dex[]; parts: number; hubSymbol: string | null; savedNano: Amount | null; minute: number }
/** what 1Shot has saved in all against the same swaps through one pool, extra gas taken off; `since`: the day it is counted from */
export interface Saved { totalNano: Amount; swaps: number; largestNano: Amount; since: number }
export interface LatestSwaps { swaps: LatestSwap[]; updatedAt: number | null; /** null: not known now */ saved: Saved | null }

/** swaps, their volume, the wallets and the coins of a stretch of time */
export interface StatsSum { /** swaps */ n: number; /** volume, GRAM */ gram: number; wallets: number; coins: number }
export interface StatsView {
  /** the day of the first swap (UTC); null: there is none */ since: string | null; all: StatsSum; /** the last 30 days */ d30: StatsSum; d7: StatsSum; d1: StatsSum;
  /** a day (UTC) → its swaps, its volume in GRAM, its wallets; a day without a swap is not there */ days: Record<string, [swaps: number, gram: number, wallets: number]>;
  /** exchanges and launchpads, the largest volume first */ venues: [name: string, swaps: number, gram: number][];
  /** how people trade in the bot: by hand, with snipes, limit orders, copy trading */ ways: [way: Open<'hand' | 'sniper' | 'limit' | 'copy'>, swaps: number, gram: number][];
}
/** how much people trade through PepeGun: all of it, PepeGun Bot alone, 1Shot on pepegun.app alone. Totals only, never a wallet or a single swap */
export interface Stats { updatedAt: number; gramUsd: number | null; views: { all: StatsView; bot: StatsView; site: StatsView } }

/** a coin with a page of its own, pepegun.app/token/{name}. Prices are US dollars for one whole coin */
export interface CoinShort {
  /** its name in the address of its page; it never changes */ name: string; /** '' for GRAM */ address: string; symbol: string; /** its full name, when it says more than the ticker */ title: string | null; image: string | null;
  priceUsd: number | null; /** per cent; null: nobody knows the price of a day ago */ change24h: number | null; /** both sides of its pools */ liquidityUsd: number; fdvUsd: number | null;
  /** traded in 24 hours, as far as it is on record */ volumeUsd: number | null; /** since when it has a page */ since: number; /** offered to search engines */ listed: boolean;
}
export interface Coins { updatedAt: number; /** the deepest first */ coins: CoinShort[]; gramUsd: number | null }
/** what stands on the page of a coin */
export interface CoinPage extends CoinShort {
  /** what a quote is asked with: 'native' for GRAM */ raw: AssetId; decimals: number | null; /** in the smallest units */ supply: Amount | null; /** its picture, 320 by 320, JPEG */ imageLarge: string | null;
  priceGram: number | null; gramUsd: number | null; liquidityGram: number; /** per cent, by the price in US dollars */ change: { h1: number | null; d1: number | null; d7: number | null; d30: number | null };
  /** in 24 hours */ trades: number | null; volumeWeekUsd: number | null; /** the highest price it ever had */ ath: { usd: number; at: number } | null; /** traded since */ born: number | null;
  /** the share of the liquidity of its main pool that nobody can take out, 0 … 1 */ burned: number | null; check: TokenCheck; flags: { mintable: boolean | null; adminRevoked: boolean | null; walletStandard: boolean | null };
  /** how many coins have this ticker, and which of them it is by its depth */ twins: { count: number; rank: number }; imitates: Imitates; pools: { exchange: string; with: string; liquidityUsd: number }[]; poolCount: number;
  links: { site: string | null; telegram: string | null; x: string | null }; /** what its makers say of it */ about: string | null;
  /** first a moment (unix seconds), then the closes in US dollars: one an hour (`h`, a month), one a day (`d`, a year); empty: not on record */ chart: { h: number[]; d: number[] }; similar: CoinShort[]; updatedAt: number;
}

/** a whole amount in the smallest unit; a number is refused on purpose: 0.1 + 0.2 is not 0.3 */
export type AmountLike = string | bigint;
export interface QuoteParams {
  /** what you pay: GRAM ('native') or a jetton master address */ from: AssetId; /** what you receive; exactly one of the two is GRAM */ to: AssetId;
  /** exact input in the smallest unit: parseGram('10') */ amount: AmountLike;
  /** tolerance in basis points, 100 = 1 % (the default) */ slippageBps?: number;
  /** the sender's wallet; without it the quote is only for showing */ wallet?: string;
  /** exchanges the route must not use */ exclude?: readonly Dex[]; /** no way through another coin */ direct?: boolean;
  /** how many messages the wallet signs at once: 4 (v4, the default), 255 (W5). TonConnect tells it: SendTransaction.maxMessages */ maxMessages?: number;
}
export interface VenuesParams { from: AssetId; to: AssetId; amount: AmountLike; maxMessages?: number }
export interface TokensParams { /** a ticker, a name or its part, an address in any form */ search?: string; /** 1 … 100, 50 by default */ limit?: number; cursor?: string }
export interface PoolsParams { token?: string; dex?: Dex; limit?: number; cursor?: string }
export interface BuildOptions { /** by default the wallet the quote was made for */ wallet?: string; /** 30 … 600 s, 120 by default */ validForSeconds?: number; /** the quote's `mustAccept`, once a person has accepted it */ accept?: readonly string[] }
/** what the wallet gave back, if it did: TonConnect's `boc`, or the hash of the signed external message. Neither is needed: a swap is found by its own numbers */
export interface Signed { boc?: string; hash?: string }

/** so many requests at once; used up, all of them are back after `windowSeconds`, one by one */
export interface Allowance { limit: number; windowSeconds: number }
/** what the service knows of your own key */
export interface Me {
  kind: Open<'free' | 'partner' | 'owner' | 'site'>;
  /** what this key may ask for; anything else answers 'forbidden' with the reason 'scope' */ scopes: Open<'catalog' | 'pools' | 'quote' | 'build' | 'track'>[];
  limits: { quote: Allowance; venues: Allowance; /** builds and unlocks together */ build: Allowance; track: Allowance; balances: Allowance; catalog: Allowance; /** quotes of coins nobody has asked about for ten minutes, within `quote` */ newCoin: Allowance; /** quotes and builds worked on at the same time */ atOnce: number };
  fee: { platformBps: number; platformMinNano: Amount; /** your own fee, 0: none */ partnerBps: number; /** where it goes. For your settings, not for the check of a swap: the check is there to doubt this very service */ partnerFeeTo: string | null };
  /** requests answered since 00:00 UTC; null: not counted now */ used: { today: number } | null;
}
/** coins bought on Blum's launchpad are locked in the wallet that bought them until their owner says once that they may leave it */
export interface Unlock { locked: boolean; /** the one message that opens it; null: there is nothing to do */ transaction: SendTransactionRequest | null; trackId: string | null }
