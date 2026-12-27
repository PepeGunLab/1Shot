"""What the service answers, as dataclasses.

Amounts are ``int`` in the smallest unit: nanoGRAM for GRAM, the coin's own units for a coin. Times are unix seconds. Every object keeps the answer it was made of in ``raw``: a field this version does not know yet
is there. New values of the open words (exchanges, warnings, kinds of a market) may appear at any time.
"""

from __future__ import annotations

import dataclasses
import re
import sys
import types
import typing
from dataclasses import dataclass, field
from functools import lru_cache
from typing import Any, ClassVar, Optional, TypeVar, Union

T = TypeVar("T")
_UNIONS = (Union, getattr(types, "UnionType", Union))  # (Python 3.9 knows only the first)


def _camel(name: str) -> str:
    head, *rest = name.strip("_").split("_")
    return head + "".join(w.capitalize() for w in rest)


@lru_cache(maxsize=None)
def _shape(cls: type) -> "tuple[tuple[str, str, Any, bool], ...]":
    hints = typing.get_type_hints(cls, vars(sys.modules[cls.__module__]))
    return tuple((f.name, f.metadata.get("wire", _camel(f.name)), hints[f.name], f.default is dataclasses.MISSING and f.default_factory is dataclasses.MISSING) for f in dataclasses.fields(cls) if f.name != "raw" and "own" not in f.metadata)


def _value(hint: Any, v: Any) -> Any:
    origin = typing.get_origin(hint)
    if origin in _UNIONS:
        return None if v is None else _value(next(a for a in typing.get_args(hint) if a is not type(None)), v)
    if hint is Any:
        return v
    if origin is list:
        if isinstance(v, list):
            return [_value(typing.get_args(hint)[0], x) for x in v]
    elif hint is int:  # (amounts come as decimal strings, times and basis points as numbers)
        if isinstance(v, (int, float)) and not isinstance(v, bool) or isinstance(v, str) and re.fullmatch(r"-?[0-9]{1,80}", v):
            return int(v)
    elif hint is float:
        if isinstance(v, (int, float)) and not isinstance(v, bool):
            return float(v)
    elif origin is dict and typing.get_args(hint)[1] is not Any:
        if isinstance(v, dict):
            return {k: _value(typing.get_args(hint)[1], x) for k, x in v.items()}
    elif isinstance(hint, type) and dataclasses.is_dataclass(hint):
        return from_wire(hint, v)
    elif isinstance(v, origin or hint):
        return v
    raise TypeError("nothing where something has to be" if v is None else f"{type(v).__name__} where it has to be another thing")


def from_wire(cls: "type[T]", j: Any) -> T:
    """an answer → its dataclass; what is missing and has no default, and what is not what it has to be, raises a ValueError that names it"""
    made: Any = cls
    if isinstance(j, list) and getattr(cls, "_ROW", False):  # (a line of a table comes as a bare list)
        j = dict(zip((wire for _, wire, _, _ in _shape(made)), j))
    if not isinstance(j, dict):
        raise ValueError(f"{cls.__name__} is no object")
    kw: dict[str, Any] = {}
    for name, wire, hint, needed in _shape(made):
        if wire in j:
            try:
                kw[name] = _value(hint, j[wire])
                if name == "decimals" and kw[name] is not None and not 0 <= kw[name] <= 255:
                    raise TypeError("no number of decimals")
            except (TypeError, OverflowError) as e:
                raise ValueError(f"{cls.__name__}.{wire}: {e}") from e
        elif needed:
            raise ValueError(f"{cls.__name__}.{wire} is missing")
    return typing.cast(T, made(**kw, raw=j))


def _raw() -> Any:
    return field(default_factory=dict, repr=False, compare=False)


@dataclass(frozen=True)
class Health:
    status: str
    time: int
    gram_usd: Optional[float] = None
    #: how old the list of pools is, seconds
    list_age_s: Optional[int] = field(default=None, metadata={"wire": "listAgeS"})
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class TokenCheck:
    """our own verdict about a coin: ``ok`` checked · ``taxed`` it keeps a part of transfers · ``honeypot`` a sale of it is refused · ``unknown`` not checked"""

    verdict: str
    buy_tax_bps: Optional[int] = None
    sell_tax_bps: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Imitates:
    """the much deeper coin whose name this one carries"""

    address: str
    symbol: str
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class AssetInfo:
    asset: str
    symbol: Optional[str] = None
    decimals: Optional[int] = None
    friendly: Optional[str] = None
    imitates: Optional[Imitates] = None
    check: Optional[TokenCheck] = None
    #: the coin's picture, as in ``Token``; not given for GRAM
    image: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class TokenLaunch:
    launchpad: str
    pad: Optional[str] = None
    sold_bps: Optional[int] = None
    raised_nano: Optional[int] = None
    goal_nano: Optional[int] = None
    fee_bps: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Token:
    address: str
    friendly: str
    symbol: Optional[str]
    name: Optional[str]
    decimals: Optional[int]
    gram_liquidity_nano: int
    pool_count: int
    check: TokenCheck
    #: 1 = the deepest coin with this ticker; 2, 3 … are the others
    symbol_rank: int
    symbol_count: int
    imitates: Optional[Imitates] = None
    #: GRAM for one whole coin by the deepest of its pools that is alive; None: not known (a coin on its launchpad, for one). For showing: a trade asks for a quote. What a balance is worth: ``worth_gram``
    price_gram: Optional[float] = None
    #: how many there are in all, in the smallest units; None: not known. ``supply / 10**decimals * price_gram * gram_usd`` is the value of all of them (FDV)
    supply: Optional[int] = None
    #: the address of its picture, a square WebP of 96 pixels drawn anew by us and safe to show; None: there is none, show the first letter of the ticker
    image: Optional[str] = None
    #: the coin is still on its launchpad and has no pool
    launch: Optional[TokenLaunch] = None
    flags: dict[str, Any] = field(default_factory=dict)
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class TokenPage:
    tokens: list[Token]
    next_cursor: Optional[str] = None
    gram_usd: Optional[float] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Pool:
    address: str
    dex: str
    venue: str
    assets: list[Optional[str]]
    reserves: Optional[list[int]] = None
    fee_bps: Optional[int] = None
    gram_depth_nano: Optional[int] = None
    locked: Optional[bool] = None
    updated_at: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class PoolPage:
    pools: list[Pool]
    next_cursor: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Hop:
    pool: str
    venue: str
    asset_in: str
    asset_out: str
    amount_out: int
    min_amount_out: int
    fee_bps: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Stop:
    """a leg through another coin may end there when the price of its second step runs away: the wallet then holds that coin, at least ``min_amount`` of it"""

    asset: str
    symbol: Optional[str]
    decimals: Optional[int]
    min_amount: int
    expected_amount: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Leg:
    dex: str
    venue: str
    pool: str
    amount_in: int
    amount_out: int
    min_amount_out: int
    price_impact_bps: int
    fee_bps: Optional[int] = None
    hops: Optional[list[Hop]] = None
    stop: Optional[Stop] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Route:
    #: single, split, multihop, curve
    kind: str
    legs: list[Leg]
    extra_network_cost_nano: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Fees:
    """our 0.1 % of the GRAM (0.01 GRAM at least) and your own fee, each a message of its own in the same signature, paid from the wallet's GRAM at once"""

    platform_fee_nano: int
    partner_fee_nano: int
    how: str
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class TxSummary:
    message_count: int
    attached_nano: int
    #: the GRAM the wallet must hold for it
    required_balance_nano: int
    #: about what the network keeps
    network_fee_nano: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class SinglePool:
    dex: str
    venue: str
    pool: str
    amount_out: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Launch:
    """a coin traded with its launchpad's own contract"""

    pad: Optional[str]
    sold_bps: int
    raised_nano: int
    goal_nano: int
    fee_bps: int
    #: why less is spent than asked: ``end`` it buys the last coins · ``limit`` the most one purchase may take there · ``wallet`` the most one wallet may buy there, less what this one has bought already
    cut: Optional[str]
    asked_amount_in: Optional[int]
    #: this purchase ends the launch
    ends: bool
    #: the most of this coin one wallet may buy on its launchpad in all (the coin's smallest units); None: no such limit
    per_wallet: Optional[int] = None
    #: … and what of it is left for the wallet of the question; None: no wallet was named, no such limit, or it could not be read
    wallet_left: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Quote:
    #: what a build is made from; None: a quote without ``wallet``, or a coin whose trades are not built yet
    quote_id: Optional[str]
    expires_at: int
    #: buy = GRAM → coin, sell = coin → GRAM
    side: str
    wallet: Optional[str]
    from_: AssetInfo = field(metadata={"wire": "from"})
    to: AssetInfo
    #: what will really be spent: the amount asked, or less (warning ``amount_clamped``)
    amount_in: int
    #: what the wallet should receive, all fees and the coin's own tax taken off
    amount_out: int
    #: the least it receives, else the exchange returns the input
    min_amount_out: int
    slippage_bps: int
    price_impact_bps: int
    route: Route
    default_pool: Optional[SinglePool]
    #: what the route brings over one swap in the deepest pool
    saved_nano: Optional[int]
    transaction: TxSummary
    fees: Fees
    gram_usd: Optional[float]
    #: risks a person has to accept in so many words before a build: pass the same words as ``accept``
    must_accept: list[str]
    warnings: list[str]
    block_time: Optional[int] = None
    launch: Optional[Launch] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class WalletAddress:
    address: str
    friendly: str
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Build:
    quote_id: str
    build_id: str
    #: for ``track`` and ``wait``: keep it if your program may restart
    track_id: str
    wallet: WalletAddress
    side: str
    amount_in: int
    amount_out: int
    min_amount_out: int
    price_impact_bps: int
    route: Route
    query_ids: list[str]
    fees: Fees
    attached_nano: int
    network_fee_nano: int
    required_balance_nano: int
    #: exactly what TonConnect's ``sendTransaction`` takes, as plain JSON: ``{"validUntil", "from", "network", "messages": [{"address", "amount", "payload"}]}``
    transaction: dict[str, Any]
    warnings: list[str]
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Received:
    asset: str
    symbol: Optional[str]
    decimals: Optional[int]
    amount: int
    #: False: GRAM that came together with left-over gas, a little more than the swap's own
    exact: bool
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class TrackLeg:
    query_id: str
    dex: str
    status: str
    received: Optional[Received] = None
    reason: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Track:
    """``pending`` on its way · ``success`` everything arrived · ``partial`` some parts arrived, the others came back · ``stopped`` the route ended at the coin in the middle: it is in the wallet · ``refunded`` the
    exchange returned the input · ``failed`` the wallet sent nothing · ``expired`` never sent, and it cannot be any more · ``unknown`` the answer cannot be told: look at the wallet"""

    status: str
    #: it will not change any more
    final: bool
    received: list[Received]
    returned: list[Received]
    legs: list[TrackLeg]
    #: the wallet's own transaction (hex)
    tx_hash: Optional[str]
    valid_until: int
    updated_at: int
    raw: dict[str, Any] = _raw()
    #: only of what ``unlock()`` gives back: as in ``SwapResult``
    sign_error: Optional[BaseException] = field(default=None, compare=False, metadata={"own": True})


def _or(hint: Any, v: Any, other: Any = None) -> Any:
    try:
        return _value(hint, v)
    except (TypeError, ValueError, OverflowError):
        return other


def _money(l: Any) -> "list[Received]":
    """what came or went, as far as it can be read: one without an asset or an amount is left out, a ticker or decimals that are none are not known"""
    out = []
    for r in l if isinstance(l, list) else []:
        n = r.get("amount") if isinstance(r, dict) and isinstance(r.get("asset"), str) and r["asset"] else None
        if isinstance(n, str) and re.fullmatch(r"[0-9]{1,40}", n):
            decimals = r.get("decimals")
            out.append(Received(r["asset"], _or(str, r.get("symbol")), decimals if type(decimals) is int and 0 <= decimals <= 255 else None, int(n), r.get("exact") is not False, raw=r))
    return out


def _time(v: Any) -> int:
    return v if type(v) is int and abs(v) < 2**53 else 0


def track_of(j: Any) -> Track:
    """What became of a swap. This one is asked after a wallet has signed, so nothing in it may hide the rest: a part that cannot be read is left out, and the status, whether it is the end, and the transaction are
    told all the same. Without a status, or without a word on whether it is the end, it is no answer: it is asked again."""
    if not isinstance(j, dict) or not isinstance(j.get("status"), str) or not j["status"] or not isinstance(j.get("final"), bool):
        raise ValueError("it does not say what became of the swap")
    legs = [TrackLeg(_or(str, x.get("queryId"), ""), _or(str, x.get("dex"), ""), x["status"], next(iter(_money([x.get("received")])), None), _or(str, x.get("reason")), raw=x) for x in j["legs"] if isinstance(x, dict) and isinstance(x.get("status"), str) and x["status"]] if isinstance(j.get("legs"), list) else []  # fmt: skip
    return Track(j["status"], j["final"], _money(j.get("received")), _money(j.get("returned")), legs, _or(str, j.get("txHash")) or None, _time(j.get("validUntil")), _time(j.get("updatedAt")), raw=j)


@dataclass(frozen=True)
class VenueBest:
    venue: str
    pool: str
    amount_out: int
    extra_network_cost_nano: int
    net_amount_out: int
    price_impact_bps: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class VenueLine:
    dex: str
    #: ok, no_pool, cannot_fill, unread
    status: str
    best: Optional[VenueBest] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class RouteLine:
    kind: str
    amount_out: int
    net_amount_out: int
    extra_network_cost_nano: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Venues:
    side: str
    from_: AssetInfo = field(metadata={"wire": "from"})
    to: AssetInfo
    amount_in: int
    venues: list[VenueLine]
    route: RouteLine
    default_pool: Optional[SinglePool] = None
    saved_nano: Optional[int] = None
    gram_usd: Optional[float] = None
    #: the plain pools behind it, as the service gives them (docs/api/stream.md)
    book: Optional[dict[str, Any]] = None
    block_time: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class RoundAmount:
    symbol: str
    amount: float
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class LatestSwap:
    from_: RoundAmount = field(metadata={"wire": "from"})
    to: RoundAmount
    asset: Optional[str]
    dexes: list[str]
    parts: int
    hub_symbol: Optional[str]
    saved_nano: Optional[int]
    minute: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Saved:
    """what 1Shot has saved in all against the same swaps through one pool, extra gas taken off; ``since``: the day it is counted from"""

    total_nano: int
    swaps: int
    largest_nano: int
    since: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class LatestSwaps:
    swaps: list[LatestSwap]
    updated_at: Optional[int] = None
    #: None: not known now
    saved: Optional[Saved] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class StatsSum:
    """swaps, their volume, the wallets and the coins of a stretch of time"""

    swaps: int = field(metadata={"wire": "n"})
    #: volume, GRAM
    gram: float
    wallets: int
    coins: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class StatsDay:
    _ROW: ClassVar[bool] = True
    swaps: int
    #: volume, GRAM
    gram: float
    wallets: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class StatsLine:
    """an exchange, a launchpad, or a way of trading"""

    _ROW: ClassVar[bool] = True
    name: str
    swaps: int
    #: volume, GRAM
    gram: float
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class StatsView:
    all: StatsSum
    #: the last 30 days, the last 7, the last one
    d30: StatsSum
    d7: StatsSum
    d1: StatsSum
    #: a day (UTC, ``2026-12-25``) and what was traded on it; a day without a swap is not there
    days: dict[str, StatsDay]
    #: exchanges and launchpads, the largest volume first
    venues: list[StatsLine]
    #: how people trade in the bot: ``hand`` · ``sniper`` · ``limit`` · ``copy``
    ways: list[StatsLine]
    #: the day of the first swap (UTC); None: there is none
    since: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class StatsViews:
    #: everything together
    all: StatsView
    #: PepeGun Bot alone
    bot: StatsView
    #: 1Shot on pepegun.app alone
    site: StatsView
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Stats:
    """how much people trade through PepeGun. Totals only, never a wallet or a single swap"""

    updated_at: int
    views: StatsViews
    gram_usd: Optional[float] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinShort:
    """a coin with a page of its own, ``pepegun.app/token/{name}``. Prices are US dollars for one whole coin"""

    #: its name in the address of its page; it never changes
    name: str
    #: "" for GRAM
    address: str
    symbol: str
    #: both sides of its pools
    liquidity_usd: int
    #: since when it has a page
    since: int
    #: offered to search engines
    listed: bool
    #: its full name, when it says more than the ticker
    title: Optional[str] = None
    image: Optional[str] = None
    price_usd: Optional[float] = None
    #: per cent in 24 hours; None: nobody knows the price of a day ago
    change24h: Optional[float] = None
    fdv_usd: Optional[int] = None
    #: traded in 24 hours, as far as it is on record
    volume_usd: Optional[int] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Coins:
    updated_at: int
    #: the deepest first
    coins: list[CoinShort]
    gram_usd: Optional[float] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinChange:
    """per cent, by the price in US dollars: an hour, a day, a week, a month"""

    h1: Optional[float] = None
    d1: Optional[float] = None
    d7: Optional[float] = None
    d30: Optional[float] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinHighest:
    usd: float
    at: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinTwins:
    """how many coins have this ticker, and which of them it is by its depth"""

    count: int
    rank: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinPool:
    exchange: str
    with_: str
    liquidity_usd: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinLinks:
    site: Optional[str] = None
    telegram: Optional[str] = None
    x: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinChart:
    """first a moment (unix seconds), then the closes in US dollars: one an hour (``h``, a month), one a day (``d``, a year); empty: not on record"""

    h: list[float]
    d: list[float]
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class CoinPage:
    """what stands on the page of a coin: ``pepegun.app/token/{name}``"""

    name: str
    #: "" for GRAM
    address: str
    #: what a quote is asked with: ``native`` for GRAM
    contract: str = field(metadata={"wire": "raw"})
    symbol: str
    liquidity_usd: int
    liquidity_gram: int
    since: int
    listed: bool
    change: CoinChange
    check: TokenCheck
    twins: CoinTwins
    pools: list[CoinPool]
    pool_count: int
    links: CoinLinks
    chart: CoinChart
    similar: list[CoinShort]
    updated_at: int
    title: Optional[str] = None
    image: Optional[str] = None
    #: its picture, 320 by 320, JPEG
    image_large: Optional[str] = None
    decimals: Optional[int] = None
    #: in the smallest units
    supply: Optional[int] = None
    price_usd: Optional[float] = None
    price_gram: Optional[float] = None
    gram_usd: Optional[float] = None
    change24h: Optional[float] = None
    fdv_usd: Optional[int] = None
    volume_usd: Optional[int] = None
    volume_week_usd: Optional[int] = None
    #: in 24 hours, as far as they are on record
    trades: Optional[int] = None
    #: the highest price it ever had
    ath: Optional[CoinHighest] = None
    #: traded since
    born: Optional[int] = None
    #: the share of the liquidity of its main pool that nobody can take out, 0 … 1
    burned: Optional[float] = None
    imitates: Optional[Imitates] = None
    flags: dict[str, Any] = field(default_factory=dict)
    #: what its makers say of it
    about: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Unlock:
    """coins bought on Blum's launchpad are locked in the wallet that bought them until their owner says once that they may leave it"""

    locked: bool
    #: the one message that opens it; None: there is nothing to do
    transaction: Optional[dict[str, Any]] = None
    track_id: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Allowance:
    """``limit`` requests at once; used up, all of them are back after ``window_seconds``, one by one"""

    limit: int
    window_seconds: float
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class KeyLimits:
    quote: Allowance
    venues: Allowance
    #: builds and unlocks together
    build: Allowance
    track: Allowance
    balances: Allowance
    catalog: Allowance
    #: quotes of coins nobody has asked about for ten minutes, within ``quote``
    new_coin: Allowance
    #: quotes and builds worked on at the same time
    at_once: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class KeyFee:
    platform_bps: int
    platform_min_nano: int
    #: your own fee, 0: none
    partner_bps: int
    #: where it goes. For your settings, not for the check of a swap: the check is there to doubt this very service
    partner_fee_to: Optional[str] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class KeyUse:
    #: requests answered since 00:00 UTC
    today: int
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class Me:
    """what the service knows of your own key"""

    #: free, partner, owner …
    kind: str
    #: what this key may ask for: catalog, pools, quote, build, track …; anything else answers ``forbidden`` with the reason ``scope``
    scopes: list[str]
    limits: KeyLimits
    fee: KeyFee
    used: Optional[KeyUse] = None
    raw: dict[str, Any] = _raw()


@dataclass(frozen=True)
class SwapResult:
    """How a swap ended. Only ``success`` is everything as asked; the others are ends too: look at ``received`` and ``returned``."""

    status: str
    #: what the exchanges paid out
    received: list[Received]
    #: … and gave back
    returned: list[Received]
    #: what the swap brought: ``received``, on a sale less both fees, which left the wallet as messages of their own. The network's cost is not taken off (``quote.transaction.network_fee_nano``: about how much)
    net: list[Received]
    tx_hash: Optional[str]
    quote: Quote
    build: Build
    track: Track
    #: what ``sign`` failed with, when that was no «no»: the wallet's own error as it was raised. None: it did not fail. With ``expired`` it is why nothing was sent
    sign_error: Optional[BaseException] = None

    @property
    def ok(self) -> bool:
        return self.status == "success"
