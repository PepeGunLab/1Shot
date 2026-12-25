"""The check of a built swap: the very request a wallet is about to sign, read byte by byte, against what the person agreed to.

Nothing the request's author says about it is believed: what is needed is computed from the constants or asked of the chain.

Every message must be one of the shapes known here, whole: any other contract, operation, field, reference or left-over bit is a refusal. Of each swap message:

* where to: an exchange's own contract, an address that follows from the exchange's own rules, or a pool proven from its account (a known code, an address that follows from that code and its first state, the right
  coins, the coin's own wallet). A coin on its launchpad: its own contract, proven the same way and still selling
* what goes in: the parts add up to exactly the amount agreed; the GRAM on top is enough for the exchange's work and not more than that work can need
* what comes: the least each part asks of the exchange stands in the message and adds up to what was agreed; no part stays further behind its share than the price is moved
* to whom: the result, a refund and the change go to the person's own wallet; no referral, no payload for anybody else
* a route through another coin: only through the pinned pools, with steps that can be filled
* until when: the request ends before the messages' own deadlines

and after them exactly the agreed fee messages. The answer carries a new request made of the checked parts alone: that one is to be signed. A failed read is a refusal.

``check`` is a generator: it yields its questions about the chain (``Ask``) and is sent the answers, so one text serves the plain and the asyncio client alike.
"""

from __future__ import annotations

import json
import re
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Generator, NamedTuple, Optional

from .cell import Bits, Cell, CellLike, Known, Slice, address_of, friendly, parse_boc

_K: "dict[str, Any]" = json.loads(Path(__file__).with_name("constants.json").read_text("utf-8"))
MAX_GAS, MAX_GAS_TWO, MAX_NOTE = int(_K["maxGas"]), int(_K["maxGasTwo"]), int(_K["maxNote"])
CARRY: "dict[str, list[int]]" = _K["carry"]
CARRY_CURVES = {int(k): v for k, v in _K["carryCurves"].items()}
CARRY_ON: int = _K["carryOn"]
MAX_LIFE_S, DEADLINE_MARGIN_S = _K["maxLifeS"], _K["deadlineMarginS"]
DEDUST_FACTORY, DEDUST_INIT = _K["dedustFactory"], Known(*_K["dedustInit"])
COFFEE_FACTORY, COFFEE_INIT = _K["coffeeFactory"], Known(*_K["coffeeInit"])
TONCO: "list[list[str]]" = _K["tonco"]
CPMM_CODES, CPMM_CONTROLLERS = frozenset(_K["cpmmCodes"]), frozenset(_K["cpmmControllers"])
MOON_FACTORY, MOON_CODE = _K["moonFactory"], _K["moonCode"]
RANGE_FACTORY, RANGE_POOL, RANGE_CODE, RANGE_STEPS = _K["rangeFactory"], Known(*_K["rangePool"]), _K["rangeCode"], _K["rangeSteps"]
RANGE_BORN = [Known(*x) for x in _K["rangeBorn"]]
BIDASK_DLMM, BIDASK_DAMM, BIDASK_ADMIN = _K["bidaskDlmm"], _K["bidaskDamm"], _K["bidaskAdmin"]
HUBS: "dict[str, list[list[str]]]" = _K["hubs"]
SF_HUB_ROUTER, SF_POOL, SF_LP = _K["sfHubRouter"], Known(*_K["sfPool"]), [Known(*x) for x in _K["sfLp"]]
X1000_CODES, STONKS_CODES, STONKS_FEE_BPS, STONKS_FACTORIES = frozenset(_K["x1000Codes"]), _K["stonksCodes"], _K["stonksFeeBps"], _K["stonksFactories"]
MOON_CURVES, MOON_LAUNCHER, MOON_WALLET, MOON_WORK = frozenset(_K["moonCurves"]), _K["moonLauncher"], _K["moonWallet"], int(_K["moonWork"])
BLUM_CODES, BLUM_WALLET, BLUM_WORK, BLUM_PURSE = frozenset(_K["blumCodes"]), _K["blumWallet"], int(_K["blumWork"]), _K["blumPurse"]
BLUM_DEPLOYERS, BLUM_LISTS, BLUM_FIRST, BLUM_FIRST_WALLET = _K["blumDeployers"], _K["blumLists"], _K["blumFirst"], _K["blumFirstWallet"]
UNLOCK_GAS = int(_K["unlockGas"])
TB2_CODES: "dict[str, str]" = _K["tb2Codes"]
TB2_WORK, MERIDIAN_CODE, MERIDIAN_FACTORY, MERIDIAN_COIN = int(_K["tb2Work"]), _K["meridianCode"], _K["meridianFactory"], _K["meridianCoin"]


class Router(NamedTuple):
    router: str
    gram_wallet: str
    v1: bool


STONFI_ROUTERS = [Router(*x) for x in _K["stonfiRouters"]]
_SUPPLIES = (10**17, 10**18, 10**19)
_STEP_TOLERANCE_BPS = 300
#: how far the parts of a swap may ask for less than their shares, all together (basis points of the whole): this much, or as far as the person was told the trade moves the price. Each fills or comes back by
#: itself, so a sum alone could hide one unit in the largest
APART_BPS = int(_K["apartBps"])
_RAW = re.compile(r"0:[0-9a-f]{64}")
_ZERO = "0:" + "0" * 64

#: a purchase, a sale: the operations of the launches that are told to the coin itself
_LAUNCH_OPS = {"x1000": (0x94826557, 0xB7459E2C), "stonks": (0xCC1A97AE, 0xCC1A97AF), "moon": (0x29D1F1C1, 0x595F07BC), "blum": (0xAF750D34, 0x742B36D8)}
_LAUNCH_SALES = frozenset(x[1] for x in _LAUNCH_OPS.values())
# Blum's curve: how many coins it sells, the GRAM it sells them for, its two constants, how far its books may stand above what they say
_BLUM_SALE, _BLUM_GOAL, _E9, _E18, _BLUM_DUST = 800_000_000 * 10**9, 1_500 * 10**9, 10**9, 10**18, 1_000_000
_BLUM_T2 = 444444444444444444 * (_BLUM_GOAL * _E9) // _E18 * (_BLUM_SALE * _E9) // _E18
_BLUM_T3 = 333333333333333333 * (_BLUM_SALE * _E9) // _E18

GRAM: Optional[str] = None  # an asset is a coin's raw master, or None for GRAM


@dataclass
class Account:
    code: Cell
    data: Cell
    #: its GRAM now (nano). Only a launch of Blum's cannot be told without it: left out, there is none
    balance: Optional[int] = None


@dataclass
class Ask:
    """a question about the chain. ``account``: an active contract's code and data now, None: none there · ``wallet_of``: the coin's own word on an owner's wallet, None: it gives none · ``held``: what a coin's
    wallet holds. An answer that cannot be told is an exception thrown in"""

    what: str
    args: "tuple[str, ...]"


@dataclass
class Terms:
    """what the person agreed to"""

    side: str
    #: raw addresses
    wallet: str
    master: str
    amount_in: int
    #: the least the exchanges must be asked for, all parts together, before the fees
    min_out: int
    slippage_bps: int
    #: (raw address, nanoGRAM): the messages that must end the request, in this order
    fees: "list[tuple[str, int]]"
    max_messages: int
    now: int
    #: what the coin itself keeps of a purchase
    cut_bps: int = 0
    #: how far the trade moves the price, as the person was told; not told: 0
    impact_bps: int = 0


@dataclass
class CheckedLeg:
    exchange: str
    venue: str
    pool: Optional[str]
    hub: Optional[str]
    amount_in: int
    min: int
    gas_nano: int
    query_id: int
    deadline: int


@dataclass
class Checked:
    request: dict[str, Any]
    legs: "list[CheckedLeg]"
    gas_nano: int
    accounts: "list[str]"


class No(Exception):
    """the request is not what was agreed"""


def need(ok: bool, why: str) -> None:
    if not ok:
        raise No(why)


# ── addresses that follow from a rule ──


def _place(b: Bits, a: str) -> Bits:
    w, h = a.split(":")
    return b.uint(255 if w == "-1" else 0, 8).uint(int(h, 16), 256)


def _dd_asset(b: Bits, a: Optional[str]) -> Bits:
    return b.uint(0, 4) if a is None else _place(b.uint(1, 4), a)


def dedust_vault(a: Optional[str]) -> str:
    return address_of(DEDUST_INIT, _dd_asset(Bits().addr(DEDUST_FACTORY).uint(1, 8), a).cell())


def dedust_pool(stable: bool, x: Optional[str], y: Optional[str]) -> str:
    return address_of(DEDUST_INIT, _dd_asset(_dd_asset(Bits().addr(DEDUST_FACTORY).uint(2, 8).uint(int(stable), 1), x), y).cell())


def _is_dedust_pool(p: str, a: Optional[str], b: Optional[str]) -> bool:
    return any(dedust_pool(st, a, b) == p or dedust_pool(st, b, a) == p for st in (False, True))


def stonfi_pool(router: str, w0: str, w1: str) -> str:
    """the pool of two coins on a STON.fi v2.2 router, by the router's own rule from its wallets of the two; the wallet whose cell has the larger hash first"""

    def h(a: str) -> bytes:
        return Bits().addr(a).cell().hash

    a, b = (w0, w1) if h(w0) >= h(w1) else (w1, w0)
    return address_of(SF_POOL, Bits().uint(0, 23).uint(20, 16).uint(10, 16).ref(Bits().addr(router).addr(a).addr(b).ref(SF_LP[0]).ref(SF_LP[1]).cell()).cell())


def _cf_asset(b: Bits, a: Optional[str]) -> Bits:
    return b.uint(0, 2) if a is None else _place(b.uint(1, 2), a)


def coffee_vault(a: Optional[str]) -> str:
    return address_of(COFFEE_INIT, _cf_asset(Bits().addr(COFFEE_FACTORY).uint(0, 2), a).cell())


def coffee_pool(coin: str) -> str:
    return address_of(COFFEE_INIT, _cf_asset(_cf_asset(Bits().addr(COFFEE_FACTORY).uint(1, 2), None), coin).uint(0, 3).uint(0, 1).cell())


def _split_address(code: CellLike, data: CellLike) -> str:
    """the address of an x1000 coin: its factory deploys with a split depth of eight and puts the address's first byte itself"""
    return Bits().uint(0b1010000110, 10).ref(code).ref(data).cell().hash.hex()[2:]


class Beside(NamedTuple):
    """a contract that sells a coin from beside it: which coin, that contract's own wallet of it, and how many must be in it now (Meridian: what is not sold yet, with what its pool will get)"""

    coin: str
    wallet: str
    rest: Optional[int]


class LaunchState(NamedTuple):
    pad: str
    open: bool
    before: bool
    beside: Optional[Beside] = None


def blum_holds(sold: int) -> int:
    """what Blum's curve holds with so many coins out: what they would all bring back, without its fee"""
    left = (_BLUM_SALE - sold) * _E9
    return sold * _E9 * (_BLUM_T2 * _E18 // (_BLUM_T3 + left)) // _E18 * _E18 // (_BLUM_T3 + sold * _E9 + left) // _E9


def made_by(master: str, coin: Account, at: str) -> bool:
    """a coin of TopBlast V2's was made by the contract that sells it and born with that address in it: its own address follows from its account as it is and from that one contract, no other"""
    s = coin.data.read()
    s.coins()
    s.addr()
    about, wallet = s.ref(), s.ref()
    s.end()
    return address_of(coin.code, Bits().uint(0, 4).addr(at).ref(about).ref(wallet).cell()) == master


def made_once(coin: Account) -> bool:
    """a coin of Meridian's: all of it was made once, and nobody is left who could make more"""
    s = coin.data.read()
    s.coins()
    return coin.code.hash.hex() == MERIDIAN_COIN and s.addr() is None


def _topblast2(master: str, a: Account, s: Slice, launcher: str) -> Optional[LaunchState]:
    made, maker, paid, salt, own = s.addr(), s.addr(), s.addr(), s.uint(64), s.ref().read()
    s.end()
    own.addr()
    coin, again, at = own.addr(), own.addr(), own.ref().read()
    own.end()
    wallet = at.addr()
    at.addr()
    at.addr()
    now = at.ref().read()
    raised, cap = now.coins(), now.coins()
    for _ in range(3):
        now.coins()
    if made != launcher or again != launcher or paid != _ZERO or coin is None or wallet is None:
        return None
    if address_of(a.code, Bits().addr(made).addr(maker).addr(paid).uint(salt, 64).cell()) != master:
        return None
    return LaunchState("topblast2", not now.bit() and raised < cap, False, Beside(coin, wallet, None))


def _meridian(master: str, a: Account, s: Slice) -> Optional[LaunchState]:
    state, sold = s.uint(8), s.coins()
    s.coins()
    wallet, coin, terms, fees, pool = s.addr(), s.addr(), s.ref(), s.ref(), s.ref()
    s.end()
    t = terms.read()
    t.coins()
    sale, for_pool, who = t.coins(), t.coins(), t.ref().read()
    who.addr()
    if who.addr() != MERIDIAN_FACTORY or coin is None or wallet is None:
        return None
    if address_of(a.code, Bits().uint(0, 20).ref(terms).ref(fees).ref(pool).cell()) != master:
        return None
    return LaunchState("meridian", state == 2 and sold < sale, False, Beside(coin, wallet, sale - sold + for_pool))


def _moon_launch(master: str, a: Account, s: Slice) -> Optional[LaunchState]:
    factory, maker, salt, state, terms = s.addr(), s.addr(), s.uint(64), s.uint(2), s.ref().read()
    s.ref()
    s.ref()
    s.end()
    terms.ref()
    wallet = terms.ref()
    terms.ref()
    terms.end()
    if factory != MOON_LAUNCHER or maker is None or wallet.hash.hex() != MOON_WALLET:
        return None
    return LaunchState("moon", state == 1, False) if address_of(a.code, Bits().addr(factory).addr(maker).uint(salt, 64).cell()) == master else None


def _blum(a: Account, s: Slice) -> Optional[LaunchState]:
    """Blum's coin was born with the second of its launch in it, which nobody knows any more: the state itself is the proof. Its settings are Blum's own to the last one, its books say what the curve holds with so many
    coins out, and that GRAM is there: then it is as good as one of Blum's making, whoever made it"""
    sold, state = s.coins(), s.uint(2)
    s.ref()
    wallet, books, own = s.ref(), s.ref().read(), s.ref().read()
    s.end()
    goal = books.coins()
    books.uint(32)
    held = books.coins()
    books.end()
    deployer = own.addr()
    own.addr()
    flag, purse, fees, listing = own.bit(), own.addr(), (own.uint(16), own.uint(16)), own.coins()
    own.maybe()
    place = own.ref().read()
    own.end()
    router, till = place.addr(), place.addr()
    place.end()
    if not (wallet.hash.hex() == BLUM_WALLET and goal == _BLUM_GOAL and deployer in BLUM_DEPLOYERS and not flag and purse == BLUM_PURSE and fees == (100, 100) and listing == 50 * 10**9 and router in BLUM_LISTS and BLUM_LISTS[router] == till):
        return None
    if state != 0:  # (listed: its books are closed, and the coins of the pool are out as well)
        return LaunchState("blum", False, False)
    if sold > _BLUM_SALE:
        return None
    due = blum_holds(sold)
    return LaunchState("blum", sold < _BLUM_SALE, False) if due <= held <= due + _BLUM_DUST and a.balance is not None and a.balance >= held else None


def launch_of(master: str, a: Account) -> Optional[LaunchState]:
    """A coin on its launchpad, proven as a pool is: a known code, and an address that follows from that code and the coin's first state (Blum's: its state itself, `_blum`). None: no such coin. A curve beside its coin
    (TopBlast V2, Meridian) is proven at its own address, ``master``: from its launcher, the maker, GRAM and a number, or from the terms Meridian's factory gave it, all else at nothing; only that launcher, that
    factory can start it, and with that word it learns its coin and its own wallet of it: ``beside``"""
    code, s = a.code.hash.hex(), a.data.read()
    if code in TB2_CODES:
        return _topblast2(master, a, s, TB2_CODES[code])
    if code == MERIDIAN_CODE:
        return _meridian(master, a, s)
    if code in MOON_CURVES:
        return _moon_launch(master, a, s)
    if code in BLUM_CODES:
        return _blum(a, s)
    if code in X1000_CODES:
        cfg = s.ref()
        terms = s.ref() if s.refs_left else None
        made, moved, fee, over, v_coins, v_gram, sale = s.bit(), s.bit(), s.uint(16), s.bit(), s.coins(), s.coins(), s.coins()
        s.coins()
        sold, supply = s.coins(), s.coins()
        s.coins()
        if terms:
            s.coins()
        share = s.uint(16) if terms else 0
        s.end()
        born = next((x for x in _SUPPLIES if x >= supply), supply)
        first = Bits().uint(0, 2).uint(fee, 16).uint(0, 1).coins(v_coins).coins(v_gram).coins(sale).uint(0, 8).coins(born).uint(0, 8 if terms else 4)
        if terms:
            first.uint(share, 16)
        first.ref(cfg)
        if terms:
            first.ref(terms)
        if _split_address(a.code, first.cell()) == master[4:] and master.startswith("0:"):
            return LaunchState("x1000", made and not moved and not over and sold < sale, False)
        return None
    before = STONKS_CODES.get(code)
    if before is None:
        return None
    s.coins()
    s.addr()
    s.bit()
    about, wallet = s.ref(), s.ref()
    if not any(address_of(a.code, Bits().coins(_SUPPLIES[0]).addr(f).uint(0, 1).ref(about).ref(wallet).cell()) == master for f in STONKS_FACTORIES):
        return None
    launch = s.ref().read() if s.refs_left else None
    sells = launch is not None and launch.bit()
    goal, raised = (launch.coins(), launch.coins()) if launch else (0, 0)
    return LaunchState("stonks", sells and raised < goal, before)


def look_up(root: Cell, key: str) -> Optional[Slice]:
    """a dictionary with keys of 256 bits (or as many as ``key`` has) → the value of one, None: not there"""
    k, c = f"{int(key, 16):0{4 * len(key)}b}", root
    while True:
        s = c.read()
        width = len(k).bit_length()
        if not s.bit():
            n = 0
            while s.bit():
                n += 1
            label = f"{s.uint(n):0{n}b}" if n else ""
        elif not s.bit():
            n = s.uint(width)
            label = f"{s.uint(n):0{n}b}" if n else ""
        else:
            b = "1" if s.bit() else "0"
            label = b * s.uint(width)
        if not k.startswith(label):
            return None
        k = k[len(label) :]
        if not k:
            return s
        left, right = s.ref(), s.ref()
        c = left if k[0] == "0" else right
        k = k[1:]


@dataclass
class _Hub:
    coin: str
    kind: str
    gram_pool: str
    coin_pool: str
    min: int
    router: str = ""


@dataclass
class _Shape:
    exchange: str
    venue: str
    pool: Optional[str]
    amount_in: int
    min: int
    query_id: int
    deadline: int = 0
    hub: Optional[_Hub] = None
    runs: "list[str]" = field(default_factory=list)
    fwd: int = 0
    carry: "Optional[list[int]]" = None
    along: int = 0


class _Sides(NamedTuple):
    r_in: int
    r_out: int
    fee_bps: int


Q = Generator[Ask, Any, Any]


def _enough(nano: int, carry: int) -> bool:
    return nano * 4 >= carry * 3_000_000


def _none(x: object) -> None:
    need(x is None, "a referral or a payload of its own")


class _Check:
    def __init__(self, q: dict[str, Any], t: Terms) -> None:
        self.q, self.t = q, t
        self.buy = t.side == "buy"
        self.wallet, self.master = t.wallet, t.master
        self._seen: "dict[tuple[str, ...], Any]" = {}

    # ── the chain, each question once ──
    def _ask(self, what: str, *args: str) -> Q:
        k = (what, *args)
        if k not in self._seen:
            self._seen[k] = yield Ask(what, args)
        return self._seen[k]

    def account(self, a: str) -> Q:
        x = yield from self._ask("account", a)
        if x is None:
            raise No("a contract that is not there")
        return x

    def wallet_of(self, coin: str, owner: str) -> Q:
        w = yield from self._ask("wallet_of", coin, owner)
        if not isinstance(w, str) or not _RAW.fullmatch(w):
            raise No("the coin does not name its wallet")
        return w

    def me(self, a: Optional[str]) -> None:
        need(a == self.wallet, "somebody else would be paid")

    # ── pools proven from their accounts ──
    def cpmm(self, p: str) -> Q:
        """a DeDust cpmm-v2 pool: its two coins and reserves in its own order"""
        a: Account = yield from self.account(p)
        need(a.code.hash.hex() in CPMM_CODES, "an unknown pool code")
        s = a.data.read()
        cfg = s.ref()
        s.ref()
        extra = s.ref().read()
        controller, wallets = extra.addr(), extra.maybe()
        need(controller in CPMM_CONTROLLERS, "a pool under an unknown controller")
        # the address must follow from this code and an empty first state with these very terms: reserves in it were paid in, not written in
        first = Bits().ref(cfg).ref(Bits().uint(0, 26).cell()).ref(Bits().addr(controller).uint(0, 3).cell()).uint(0, 17).cell()
        need(address_of(a.code, first) == p, "a pool at an address of its own making")
        s.maybe()
        state = s.uint(2)
        s.bit()
        need(state == 2 and s.bit(), "a pool that does not trade")
        s.coins()
        rx, ry, c = s.coins(), s.coins(), cfg.read()
        x, y = c.addr(), c.addr()
        c.addr()
        fee_bps = c.uint(16)
        for coin in (x, y):
            if coin is not None:
                w = look_up(wallets, coin.split(":")[1]) if wallets else None
                need(w is not None, "a pool with a wallet that is not the coin's")
                own = yield from self.wallet_of(coin, p)
                need(w.addr() == own, "a pool with a wallet that is not the coin's")  # type: ignore[union-attr]
        return x, y, rx, ry, fee_bps

    def moon(self, p: str) -> Q:
        a: Account = yield from self.account(p)
        need(a.code.hash.hex() == MOON_CODE, "an unknown pool code")
        s = a.data.read()
        factory, gram_wallet, coin_wallet, fee = s.addr(), s.addr(), s.addr(), s.uint(8)
        s.uint(8)
        s.coins()
        s.ref()
        s.ref()
        s.ref()
        masters = s.ref()
        m = masters.read()
        need(factory == MOON_FACTORY and gram_wallet is None and m.addr() is None and m.addr() == self.master, "a pool of other coins")

        def at(f: int) -> bool:
            return address_of(a.code, Bits().addr(MOON_FACTORY).ref(masters).uint(f, 8).cell()) == p

        need(at(fee) or any(at(f) for f in range(256)), "a pool at an address of its own making")
        own = yield from self.wallet_of(self.master, p)
        need(coin_wallet == own, "a pool with a wallet that is not the coin's")

    def bidask(self, p: str, damm: bool) -> Q:
        a: Account = yield from self.account(p)
        need(a.code.hash.hex() == (BIDASK_DAMM if damm else BIDASK_DLMM), "an unknown pool code")
        s = a.data.read()
        need(s.uint(16) == (0 if damm else 1), "a pool that does not trade")
        claimed, r = s.coins(), s.ref().read()
        need(r.addr() == BIDASK_ADMIN, "a pool under an unknown controller")
        if not damm:
            r.uint(16 + 96 + 32 + 32 + 16)
        w = r.addr()
        if w is None:
            raise No("a pool of other coins")
        zero = r.addr() == _ZERO
        own = yield from self.wallet_of(self.master, p)
        need(zero and w == own, "a pool of other coins")
        held = yield from self._ask("held", w)
        need(isinstance(held, int) and held >= claimed, "a pool that holds less than it says")

    def range(self, p: str) -> Q:
        """moon.cx's range: its pool is the factory's for GRAM and this coin (one per step), its own address follows from that pool and its number"""
        a: Account = yield from self.account(p)
        need(a.code.hash.hex() == RANGE_CODE, "an unknown pool code")
        s = a.data.read()
        of, n, gram_wallet, coin_wallet = s.addr(), s.uint(16), s.addr(), s.addr()
        need(gram_wallet is None and any(address_of(RANGE_POOL, Bits().addr(RANGE_FACTORY).addr(None).addr(self.master).uint(x, 16).cell()) == of for x in RANGE_STEPS), "a pool of other coins")
        need(any(address_of(c, Bits().addr(of).uint(n, 16).cell()) == p for c in RANGE_BORN), "a pool at an address of its own making")
        own = yield from self.wallet_of(self.master, p)
        need(coin_wallet == own, "a pool with a wallet that is not the coin's")

    def sides(self, kind: str, p: str, pays: Optional[str], gets: Optional[str], router: str) -> Q:
        """a pool's two sides for one who pays ``pays`` in"""
        if kind == "cpmm":
            x, y, rx, ry, fee = yield from self.cpmm(p)
            need((x, y) in ((pays, gets), (gets, pays)), "a pool of other coins")
            return _Sides(rx, ry, fee) if x == pays else _Sides(ry, rx, fee)
        a: Account = yield from self.account(p)
        s = a.data.read()
        if kind == "dd":
            t = s.ref().read()
            need(t.addr() == DEDUST_FACTORY, "an unknown pool code")
            t.uint(8)
            need(not t.bit(), "an unknown kind of pool")
            first = GRAM if t.uint(4) == 0 else f"{-1 if t.uint(8) == 255 else 0}:{t.uint(256):064x}"
            s.uint(16)
            fee = s.uint(16)
            s.coins()
            r0, r1 = s.coins(), s.coins()
            return _Sides(r0, r1, fee) if pays == first else _Sides(r1, r0, fee)
        # STON.fi v2: locked · both reserves · … · the two fees · (router, its wallets of the two coins); the address was derived from that router and those wallets
        need(a.code.hash == SF_POOL.hash, "an unknown pool code")
        need(not s.bit(), "a pool that does not trade")
        r0, r1 = s.coins(), s.coins()
        s.coins()
        s.coins()
        s.coins()
        s.addr()
        fee = s.uint(16) + s.uint(16)
        t = s.ref().read()
        s.end()
        need(t.addr() == router, "a pool of another router")
        w0, w1 = t.addr(), t.addr()
        own = []
        for c in (pays, gets):
            own.append(next(x for x in STONFI_ROUTERS if x.router == router).gram_wallet if c is None else (yield from self.wallet_of(c, router)))
        wi, wo = own
        need((w0, w1) in ((wi, wo), (wo, wi)), "a pool of other coins")
        return _Sides(r0, r1, fee) if w0 == wi else _Sides(r1, r0, fee)

    def steps_ok(self, amount_in: int, first: _Sides, min1: int, second: _Sides, min2: int) -> None:
        """what is asked of the two steps: not far more than they give (they would surely not fill), and of the first not far less"""

        def gives(x: _Sides, n: int) -> int:
            paid = n * (10_000 - x.fee_bps)
            return x.r_out * paid // (x.r_in * 10_000 + paid) if x.r_in > 0 and x.r_out > 0 else 0

        left = 10_000 - self.t.slippage_bps - _STEP_TOLERANCE_BPS
        need(min1 > 0 and (left <= 0 or min1 * 10_000 >= gives(first, amount_in) * left), "the first step of the route could give far less than now")
        need(left <= 0 or gives(second, min1) * 10_000 >= min2 * left, "the route could not arrive with what its first step may give")

    # ── the shapes ──
    def dedust_steps(self, s: Slice, sale: bool) -> "tuple[list[tuple[str, int]], int]":
        """DeDust v2: step (pool · kind · limit · next) and params (deadline · recipient · referral · fulfil · reject)"""

        def pool_of(x: Slice) -> str:
            a = x.addr()
            if a is None:
                raise No("no pool")
            return a

        pool, kind, least, nxt = pool_of(s), s.bit(), s.coins(), s.maybe()
        p = s.ref().read()
        steps = [(pool, least)]
        if nxt:
            n = nxt.read()
            p2 = pool_of(n)
            need(not n.bit(), "an unknown kind of step")
            steps.append((p2, n.coins()))
            _none(n.maybe())
            n.end()
        need(not kind or (sale and not nxt), "an unknown kind of step")
        deadline, to = p.uint(32), p.addr()
        if to is not None or nxt:
            self.me(to)  # (a single swap that names nobody pays the one who asked: the vault's rule)
        _none(p.addr())
        _none(p.maybe())
        _none(p.maybe())
        p.end()
        s.end()
        return steps, deadline

    def _hub_by(self, kind: str, pool: str) -> str:
        for coin, pools in HUBS.items():
            if coin != self.master and any(k == kind and p == pool for k, p in pools):
                return coin
        raise No("a route through an unknown coin")

    def dedust_shape(self, steps: "list[tuple[str, int]]", amount_in: int, query_id: int, deadline: int, vault: str) -> _Shape:
        if len(steps) == 1:
            need(_is_dedust_pool(steps[0][0], GRAM, self.master), "a pool of other coins")
            return _Shape("dedust", "dedust-v2", steps[0][0], amount_in, steps[0][1], query_id, deadline, runs=[vault, steps[0][0]])
        gram_side, coin_side = steps if self.buy else (steps[1], steps[0])
        hub = self._hub_by("dd", gram_side[0])
        need(_is_dedust_pool(coin_side[0], hub, self.master), "a pool of other coins")
        return _Shape("dedust", "route", steps[0][0], amount_in, steps[-1][1], query_id, deadline, _Hub(hub, "dd", gram_side[0], coin_side[0], steps[0][1]), [vault, gram_side[0], coin_side[0]])

    def coffee_shape(self, s: Slice, amount_in: int, query_id: int, vault: str) -> _Shape:
        """swap.coffee: pool · min · next · params (deadline · recipient · referral · notification)"""
        pool = coffee_pool(self.master)
        need(f"0:{s.uint(256):064x}" == pool, "a pool of other coins")
        least = s.coins()
        _none(s.maybe())
        p = s.ref().read()
        deadline = p.uint(32)
        self.me(p.addr())
        _none(p.addr())
        _none(p.maybe())
        p.end()
        s.end()
        return _Shape("coffee", "coffee", pool, amount_in, least, query_id, deadline, runs=[vault, pool])

    def stonfi1_shape(self, s: Slice, out: str, amount_in: int, query_id: int, router: str) -> _Shape:
        """STON.fi v1's payload; ``out``: the router's wallet of what is to come out"""
        need(s.uint(32) == 0x25938561, "an unknown operation")
        need(s.addr() == out, "another coin would come out")
        least = s.coins()
        self.me(s.addr())
        need(not s.bit(), "a referral or a payload of its own")
        s.end()
        return _Shape("stonfi", "stonfi-v1", None, amount_in, least, query_id, runs=[router])

    def sf2(self, s: Slice) -> "tuple[Optional[str], int, int, Optional[str], Optional[Cell], int, int]":
        """STON.fi v2's: refund and change to the person; the result to ``to``, with ``next`` along"""
        need(s.uint(32) == 0x6664DE2A, "an unknown operation")
        ask = s.addr()
        self.me(s.addr())
        self.me(s.addr())
        deadline, t = s.uint(64), s.ref().read()
        least, to, along, nxt, back = t.coins(), t.addr(), t.coins(), t.maybe(), t.coins()
        _none(t.maybe())
        t.uint(16)
        _none(t.addr())
        t.end()
        s.end()
        return ask, deadline, least, to, nxt, along, back

    def stonfi2_shape(self, s: Slice, amount_in: int, query_id: int, r: Router) -> Q:
        ask, deadline, least, to, nxt, along, back = self.sf2(s)
        if nxt is None:
            want = (yield from self.wallet_of(self.master, r.router)) if self.buy else r.gram_wallet
            need(ask == want, "another coin would come out")
            self.me(to)
            need(along == 0 and back == 0, "a referral or a payload of its own")
            return _Shape("stonfi", "stonfi-v2", None, amount_in, least, query_id, deadline, runs=[r.router], carry=CARRY_CURVES.get(next(i for i, x in enumerate(STONFI_ROUTERS) if x.router == r.router)))
        # the first swap pays another router and tells it the second one: GRAM ⇄ the coin in the middle on the pinned router, that coin ⇄ this one on any
        hub = next(((c, p) for c, pools in HUBS.items() if c != self.master for k, p in pools if k == "sf"), None)
        if hub is None:
            raise No("a route through an unknown coin")
        ask2, deadline2, least2, to2, nxt2, along2, back2 = self.sf2(nxt.read())
        far = next((x for x in STONFI_ROUTERS if not x.v1 and x.router == (to if self.buy else r.router)), None)
        if far is None or (r.router if self.buy else to) != SF_HUB_ROUTER:
            raise No("a route through an unknown pool")
        pin = next(x for x in STONFI_ROUTERS if x.router == SF_HUB_ROUTER)
        mid_here = yield from self.wallet_of(hub[0], far.router)
        coin_here = yield from self.wallet_of(self.master, far.router)
        want = (yield from self.wallet_of(hub[0], SF_HUB_ROUTER)) if self.buy else mid_here
        need(ask == want and ask2 == (coin_here if self.buy else pin.gram_wallet), "another coin would come out")
        self.me(to2)
        _none(nxt2)
        need(along <= MAX_GAS and back <= MAX_NOTE and along2 <= MAX_NOTE and back2 <= MAX_NOTE, "an amount that does not add up")
        need(_enough(along, CARRY_ON), "too little GRAM for the exchange's work")
        coin_pool = stonfi_pool(far.router, mid_here, coin_here)
        return _Shape("stonfi", "route", hub[1] if self.buy else coin_pool, amount_in, least2, query_id, min(deadline, deadline2), _Hub(hub[0], "sf", hub[1], coin_pool, least, far.router),
                      [r.router, far.router if self.buy else SF_HUB_ROUTER, hub[1], coin_pool], along=along)  # fmt: skip

    def tonco_shape(self, s: Slice, venue: str, out: str, amount_in: int, query_id: int, router: str) -> _Shape:
        need(s.uint(32) == 0xA7FB58F8, "an unknown operation")
        need(s.addr() == out, "another coin would come out")
        s.uint(160)
        least = s.coins()
        self.me(s.addr())
        m = s.maybe()
        if m:
            t = m.read()
            self.me(t.addr())
            need(t.coins() == 0, "a payload of its own")
            _none(t.maybe())
            need(t.coins() == 0, "a payload of its own")
            _none(t.maybe())
            self.me(t.addr())
            t.end()
        if venue == "tonco-v2":
            need(not s.bit(), "a referral or a payload of its own")
        else:
            _none(m)
        s.end()
        return _Shape("tonco", venue, None, amount_in, least, query_id, runs=[router])

    def cpmm_shape(self, s: Slice, at: str, amount_in: int, query_id: int) -> Q:
        """cpmm-v2: swap (min · deadline · next · no partner · no referrer) and payout (fulfil · reject · excesses: all the person's)"""
        w, o = s.ref().read(), s.ref().read()
        s.end()
        for _ in range(2):
            self.me(o.addr())
            o.coins()
            _none(o.maybe())
            need(not o.bit(), "a payload of its own")
        self.me(o.addr())
        o.end()
        need(w.uint(32) == 0xC442500F, "an unknown operation")
        least, deadline, nxt = w.coins(), w.uint(40), w.maybe()
        partner = w.bit()
        need(not partner and not w.bit(), "a referral or a payload of its own")
        w.end()
        here = yield from self.cpmm(at)
        if nxt is None:
            need((here[0], here[1]) in ((GRAM, self.master), (self.master, GRAM)), "a pool of other coins")
            return _Shape("dedust", "dedust-cpmm-v2", at, amount_in, least, query_id, deadline, runs=[at])
        n = nxt.read()
        then = n.addr()
        if then is None:
            raise No("no pool")
        least2, deadline2 = n.coins(), n.uint(40)
        _none(n.maybe())
        n.end()
        gram_pool, coin_pool = (at, then) if self.buy else (then, at)
        hub = self._hub_by("cpmm", gram_pool)
        other = yield from self.cpmm(then)
        g, c = (here, other) if self.buy else (other, here)
        need((g[0], g[1]) in ((GRAM, hub), (hub, GRAM)) and (c[0], c[1]) in ((hub, self.master), (self.master, hub)), "a pool of other coins")
        return _Shape("dedust", "route", at, amount_in, least2, query_id, min(deadline, deadline2), _Hub(hub, "cpmm", gram_pool, coin_pool, least), [at, then])

    def moon_shape(self, s: Slice, at: str, amount_in: int, query_id: int) -> Q:
        self.me(s.addr())
        least = s.coins()
        _none(s.maybe())
        _none(s.maybe())
        s.end()
        yield from self.moon(at)
        return _Shape("moon", "moon-cpmm", at, amount_in, least, query_id, runs=[at])

    def range_shape(self, s: Slice, at: str, amount_in: int, query_id: int) -> Q:
        self.me(s.addr())
        s.uint(256)  # (the price limit: a second guard beside the least amount)
        least = s.coins()
        _none(s.maybe())
        _none(s.maybe())
        s.end()
        yield from self.range(at)
        return _Shape("moon", "moon-clmm", at, amount_in, least, query_id, runs=[at])

    def bidask_shape(self, s: Slice, damm: bool, at: str, amount_in: int, query_id: int) -> Q:
        self.me(s.addr())
        if not damm:
            need(not s.bit(), "a part of it could be left behind")
        least = s.coins()
        if damm:
            self.me(s.addr())
        need(s.coins() == 0, "an unknown kind of swap")
        if damm:
            _none(s.maybe())
        else:
            m = s.maybe()
            if m is None:
                raise No("no refund address")
            x = m.read()
            self.me(x.addr())
            _none(x.addr())
            x.end()
        _none(s.maybe())
        _none(s.maybe())
        s.end()
        yield from self.bidask(at, damm)
        return _Shape("bidask", "bidask-damm" if damm else "bidask-dlmm", at, amount_in, least, query_id, runs=[at])

    def launched(self, op: int, s: Slice, query_id: int, to: str, value: int) -> Q:
        """a trade with the coin's own contract, still selling: a purchase is told to it, a sale to the person's own wallet of the coin"""
        a = yield from self.account(self.master)
        state = launch_of(self.master, a)
        if state is None or state.beside:  # (those two sell a coin from beside it: below)
            raise No("not a launch of this launchpad's own making")
        need(state.open, "the launch is over")
        need(op == _LAUNCH_OPS[state.pad][0 if self.buy else 1], "an unknown operation")
        # (moon.cx and Blum are not told what a purchase spends: all that came, less what their contract keeps for its work)
        kept = MOON_WORK if state.pad == "moon" else BLUM_WORK if state.pad == "blum" else 0
        amount_in = value - kept if self.buy and kept else s.coins()
        if state.pad == "moon" and not self.buy:  # (a sale is a burn that says so and names its least amount; without that word the coins would be gone for nothing)
            self.me(s.addr())
            word = s.maybe()
            if word is None:
                raise No("a burn, not a sale")
            w = word.read()
            need(w.uint(32) == 0xB97A94B7, "a burn, not a sale")
            least = w.coins()
            w.end()
        else:
            if state.pad == "stonks" and not self.buy:
                self.me(s.addr())
            least = s.coins()
            if state.pad == "x1000":
                self.me(s.addr())
                need(s.uint(2) == 0, "a referral or a payload of its own")
            if state.pad == "blum":
                if self.buy:
                    self.me(s.addr())
                _none(s.maybe())
        s.end()
        # (Stonks' older codes hold the least amount of a sale against its price before their own fee: what arrives is that much less)
        return _Shape("launchpad", f"curve-{state.pad}", None, amount_in, least - least * STONKS_FEE_BPS // 10_000 if state.before and not self.buy else least, query_id, runs=[self.master] if self.buy else [to, self.master])

    def beside(self, op: int, s: Slice, query_id: int, at: str, paid: int) -> Q:
        """A trade with a contract that sells the coin from beside it (TopBlast V2, Meridian). Its address comes with the message and is worth nothing until it is proven, from both sides: the contract (its address
        follows from the launchpad's code and the terms that launch was born with, it still sells, it names this coin, and its wallet of it is the one the coin names) and the coin (TopBlast V2: its own address
        follows from that contract's and from no other; Meridian: nobody can make more of it, and every coin that is not sold yet lies in that contract's wallet). ``paid``: the message's GRAM, or the coins sent"""
        tb = op in (0x42555921, 0x53454C4C)
        a = yield from self.account(at)
        state = launch_of(at, a)
        own = yield from self.wallet_of(self.master, at)
        coin = yield from self.account(self.master)
        b = state.beside if state else None
        if state is None or b is None or state.pad != ("topblast2" if tb else "meridian") or b.coin != self.master or b.wallet != own:
            raise No("not a launch of this launchpad's own making")
        need(made_by(self.master, coin, at) if tb else made_once(coin), "a launch that is not this coin's")
        if not tb:
            held = yield from self._ask("held", own)
            need(isinstance(held, int) and b.rest is not None and held >= b.rest, "a launch that is not this coin's")
        need(state.open, "the launch is over")
        need(op == ((0x42555921 if self.buy else 0x53454C4C) if tb else (0x19A8DAB7 if self.buy else 0x5E11DA7A)), "an unknown operation")
        if tb and not self.buy:  # (its word for a sale repeats the message's number)
            need(s.uint(64) == query_id, "another number in it")
        # (TopBlast V2 is not told what a purchase spends either)
        amount_in = paid if not self.buy else paid - TB2_WORK if tb else s.coins()
        least = s.coins()
        if not tb:
            self.me(s.addr())
            _none(s.maybe())
            _none(s.maybe())
        s.end()
        return _Shape("launchpad", f"curve-{state.pad}", None, amount_in, least, query_id, runs=[at, self.master])

    def bought(self, to: str, value: int, body: Cell) -> Q:
        s = body.read()
        op, query_id = s.uint(32), s.uint(64)
        if to == self.master:
            return (yield from self.launched(op, s, query_id, to, value))
        if op in (0x42555921, 0x19A8DAB7):
            return (yield from self.beside(op, s, query_id, to, value))
        if to == dedust_vault(GRAM):
            need(op == 0xEA06185D, "an unknown operation")
            a = s.coins()
            steps, deadline = self.dedust_steps(s, False)
            return self.dedust_shape(steps, a, query_id, deadline, to)
        if to == coffee_vault(GRAM):
            need(op == 0xC0FFEE00, "an unknown operation")
            a = s.coins()
            return self.coffee_shape(s, a, query_id, to)
        st = next((r for r in STONFI_ROUTERS if r.gram_wallet == to), None)
        tc = next((r for r in TONCO if r[1] == to), None)
        if st and st.v1:
            need(op == 0x0F8A7EA5, "an unknown operation")
            a = s.coins()
            need(s.addr() == st.router, "another destination")
            _none(s.addr())
            _none(s.maybe())
            s.coins()
            need(s.bit(), "no payload")
            p = s.ref()
            s.end()
            out = yield from self.wallet_of(self.master, st.router)
            return self.stonfi1_shape(p.read(), out, a, query_id, st.router)
        if st or tc:
            need(op == 0x01F3835D, "an unknown operation")
            a = s.coins()
            self.me(s.addr())
            need(s.bit(), "no payload")
            p = s.ref()
            s.end()
            if st:
                return (yield from self.stonfi2_shape(p.read(), a, query_id, st))
            out = yield from self.wallet_of(self.master, tc[0])  # type: ignore[index]
            return self.tonco_shape(p.read(), tc[2], out, a, query_id, tc[0])  # type: ignore[index]
        a = s.coins()
        return (yield from self._pool_itself(op, s, to, a, query_id, 0xA5A7CBF8))

    def _pool_itself(self, op: int, s: Slice, at: str, amount_in: int, query_id: int, cpmm_op: int) -> Q:
        if op == cpmm_op:
            return (yield from self.cpmm_shape(s, at, amount_in, query_id))
        if op == 0xFA45056B:
            return (yield from self.moon_shape(s, at, amount_in, query_id))
        if op == 0xD151210F:
            return (yield from self.range_shape(s, at, amount_in, query_id))
        if op in (0xC09DA84E, 0xDD79732C):
            return (yield from self.bidask_shape(s, op == 0xDD79732C, at, amount_in, query_id))
        raise No("an unknown destination")

    def sold(self, to: str, value: int, body: Cell) -> Q:
        own = yield from self.wallet_of(self.master, self.wallet)
        need(to == own, "not the person's own wallet of the coin")
        s = body.read()
        op0 = s.uint(32)
        if op0 in _LAUNCH_SALES:
            query_id = s.uint(64)
            x = yield from self.launched(op0, s, query_id, to, value)
            x.fwd = value
            return x
        need(op0 == 0x0F8A7EA5, "an unknown operation")
        query_id, a, dest = s.uint(64), s.coins(), s.addr()
        if dest is None:
            raise No("no destination")
        self.me(s.addr())
        _none(s.maybe())
        fwd = s.coins()
        need(fwd < value, "more GRAM forwarded than sent")
        need(s.bit(), "no payload")
        p = s.ref().read()
        s.end()
        st = next((r for r in STONFI_ROUTERS if r.router == dest), None)
        tc = next((r for r in TONCO if r[0] == dest), None)
        if st:
            x = self.stonfi1_shape(p, st.gram_wallet, a, query_id, dest) if st.v1 else (yield from self.stonfi2_shape(p, a, query_id, st))
        elif tc:
            x = self.tonco_shape(p, tc[2], tc[1], a, query_id, dest)
        else:
            op = p.uint(32)
            if dest == dedust_vault(self.master):
                need(op == 0xE3A0D482, "an unknown operation")
                steps, deadline = self.dedust_steps(p, True)
                x = self.dedust_shape(steps, a, query_id, deadline, dest)
            elif dest == coffee_vault(self.master):
                need(op == 0xC0FFEE10, "an unknown operation")
                x = self.coffee_shape(p, a, query_id, dest)
            elif op in (0x53454C4C, 0x5E11DA7A):
                x = yield from self.beside(op, p, query_id, dest, a)
            else:
                x = yield from self._pool_itself(op, p, dest, a, query_id, 0xCBC33949)
        x.runs = [to, *x.runs]
        x.fwd = fwd
        return x

    # ── message by message ──
    @staticmethod
    def nano(m: Any) -> int:
        need(isinstance(m, dict) and all(k in ("address", "amount", "payload") for k in m) and isinstance(m.get("address"), str) and isinstance(m.get("amount"), str) and bool(re.fullmatch(r"[1-9][0-9]{0,19}", m["amount"])),
             "a message of another form")  # fmt: skip
        return int(m["amount"])

    @staticmethod
    def payload(m: dict[str, Any], why: str) -> Cell:
        p = m.get("payload")
        if p is None:
            raise No(why)
        return parse_boc(p)

    def run(self) -> Q:
        q, t = self.q, self.t
        need(t.side in ("buy", "sell") and all(_RAW.fullmatch(a) for a in (t.wallet, re.sub(r"^-1:", "0:", t.master), *(f[0] for f in t.fees))) and t.wallet != t.master and t.amount_in > 0 and t.min_out > 0
             and 1 <= t.slippage_bps <= 10_000 and 0 <= t.cut_bps < 10_000 and 0 <= t.impact_bps <= 10_000 and all(f[1] > 0 and f[0] != t.wallet for f in t.fees), "a question that makes no sense")  # fmt: skip
        need(isinstance(q, dict) and all(k in ("validUntil", "from", "network", "messages") for k in q) and isinstance(q.get("messages"), list), "an unknown field")
        need(q.get("from", t.wallet) == t.wallet, "another wallet")
        need(q.get("network") == "-239", "another network")
        until = q.get("validUntil")
        need(isinstance(until, int) and not isinstance(until, bool) and t.now < until <= t.now + MAX_LIFE_S, "the time it is valid")
        messages, n_fees = q["messages"], len(t.fees)
        need(n_fees < len(messages) <= min(t.max_messages, 16), "the number of messages")
        out: "list[dict[str, Any]]" = []
        legs: "list[CheckedLeg]" = []
        runs: "dict[str, None]" = {}
        total = least = gas = 0
        for m in messages[: len(messages) - n_fees]:
            value = self.nano(m)
            to, bounce = friendly(m["address"])
            body = self.payload(m, "a message without a payload")
            need(bounce, "GRAM that would not come back from an empty address")
            x: _Shape = (yield from self.bought(to, value, body)) if self.buy else (yield from self.sold(to, value, body))
            over = value - x.amount_in if self.buy else value
            need(x.min > 0, "no least amount")
            need(x.amount_in > 0 and 0 < over <= (MAX_GAS_TWO if x.hub and x.hub.kind == "sf" else MAX_GAS), "an amount that does not add up")
            carry = x.carry or CARRY.get(f"route-{x.hub.kind}" if x.hub else x.venue)
            if carry is None:
                raise No("an unknown kind of swap")
            need(_enough((over if self.buy else x.fwd) - x.along, carry[0 if self.buy else 1]), "too little GRAM for the exchange's work")
            need(x.deadline == 0 or x.deadline >= until + DEADLINE_MARGIN_S, "it could be signed after its own deadline")
            need(all(leg.query_id != x.query_id for leg in legs), "the same number twice")
            if x.hub:
                h = x.hub
                if self.buy:
                    one = yield from self.sides(h.kind, h.gram_pool, GRAM, h.coin, SF_HUB_ROUTER)
                    two = yield from self.sides(h.kind, h.coin_pool, h.coin, self.master, h.router)
                else:
                    one = yield from self.sides(h.kind, h.coin_pool, self.master, h.coin, h.router)
                    two = yield from self.sides(h.kind, h.gram_pool, h.coin, GRAM, SF_HUB_ROUTER)
                self.steps_ok(x.amount_in, one, h.min, two, x.min)
            total, least, gas = total + x.amount_in, least + x.min, gas + over
            runs.update(dict.fromkeys(x.runs))
            legs.append(CheckedLeg(x.exchange, x.venue, x.pool, x.hub.coin if x.hub else None, x.amount_in, x.min, over, x.query_id, x.deadline))
            out.append({"address": m["address"], "amount": m["amount"], "payload": m["payload"]})
        need(total == t.amount_in, "another amount than agreed")
        # (one basis point of room: the cut is told in whole ones)
        kept = t.cut_bps if self.buy else 0
        need(least >= t.min_out if kept == 0 else least * (10_001 - kept) // 10_000 >= t.min_out, "less could come back than agreed")
        want = t.min_out if kept == 0 else t.min_out * 10_000 // (10_001 - kept)
        need(sum(max(0, want * leg.amount_in // total - leg.min) for leg in legs) * 10_000 <= want * max(APART_BPS, t.impact_bps), "a part asks for less than its share")
        need(len(legs) == 1 or all(leg.exchange != "launchpad" for leg in legs), "a launch traded in several messages")
        for i, (fee_to, fee_nano) in enumerate(t.fees):
            m = messages[len(messages) - n_fees + i]
            need(self.nano(m) == fee_nano and friendly(m["address"])[0] == fee_to, "another fee than agreed")
            s = self.payload(m, "another fee than agreed").read()  # (a text comment, nothing else)
            need(s.uint(32) == 0 and 0 < s.left <= 800 and s.left % 8 == 0 and s.refs_left == 0, "another fee than agreed")
            out.append({"address": m["address"], "amount": m["amount"], "payload": m["payload"]})
        return Checked({"validUntil": until, "from": t.wallet, "network": "-239", "messages": out}, legs, gas, list(runs))


@dataclass
class CheckedUnlock:
    #: made anew of the checked parts: this one is to be signed
    request: dict[str, Any]
    #: the wallet it opens
    at: str
    gas_nano: int
    query_id: int


def _asked(what: str, *args: str) -> Q:
    return (yield Ask(what, args))


def blum_lock(wallet: str, master: str) -> Q:
    """The coins Blum's curve gave somebody can be passed on to nobody, an exchange neither, until their owner says once that they may, and that only after the coin is listed. What the chain says of the person's own
    wallet of the coin: it holds coins, is still locked and can be opened now: (where it is, the operation that opens it). None: there is nothing to open. Raises when that cannot be told"""
    m = yield from _asked("account", master)
    code = m.code.hash.hex() if m else ""
    first = code == BLUM_FIRST
    if m is None or (not first and code not in BLUM_CODES):
        return None
    s = m.data.read()
    s.coins()
    if first:
        s.addr()
        s.ref()
        s.ref()
        s.uint(32)
        s.coins()
        s.coins()
        s.addr()
        t = s.ref().read()
        t.coins()
        t.coins()
        t.addr()
        t.addr()
        t.uint(32)
        listed = not t.bit()
    else:
        listed = s.uint(2) == 2
    if not listed:
        return None
    at = yield from _asked("wallet_of", master, wallet)
    w = None if at is None else (yield from _asked("account", at))
    if at is None or w is None or w.code.hash.hex() != (BLUM_FIRST_WALLET if first else BLUM_WALLET):
        return None
    x = w.data.read()
    state, held, owner, coin = x.uint(4) if first else 0, x.coins(), x.addr(), x.addr()
    is_open = state == 1 if first else x.bit()
    x.end()
    need(owner == wallet and coin == master, "not the person's own wallet of the coin")
    return (at, 0x9D65E47A if first else 0xF0FD50BB) if not is_open and held > 0 else None


def check_unlock(q: dict[str, Any], wallet: str, master: str, now: int) -> Q:
    """the last look at an unlock before the person signs it: exactly one message, to that very wallet, with the known GRAM along, the one known operation in it and a number, nothing else. Yields and raises as ``check``"""
    need(bool(_RAW.fullmatch(wallet) and _RAW.fullmatch(master)) and wallet != master, "asked wrongly")
    need(isinstance(q, dict) and all(k in ("validUntil", "from", "network", "messages") for k in q) and isinstance(q.get("messages"), list), "an unknown field")
    need(q.get("from", wallet) == wallet, "another wallet")
    need(q.get("network") == "-239", "another network")
    until = q.get("validUntil")
    need(isinstance(until, int) and not isinstance(until, bool) and now < until <= now + MAX_LIFE_S, "the time it is valid")
    need(len(q["messages"]) == 1, "the number of messages")
    m = q["messages"][0]
    need(isinstance(m, dict) and all(k in ("address", "amount", "payload") for k in m) and isinstance(m.get("address"), str) and isinstance(m.get("payload"), str), "a message of another form")
    lock = yield from blum_lock(wallet, master)
    if lock is None:
        raise No("there is nothing to unlock")
    (to, bounce), s = friendly(m["address"]), parse_boc(m["payload"]).read()
    need(to == lock[0] and bounce, "not the person's own wallet of the coin")
    need(m.get("amount") == str(UNLOCK_GAS), "another amount")
    need(s.uint(32) == lock[1], "an unknown operation")
    query_id = s.uint(64)
    s.end()
    return CheckedUnlock({"validUntil": until, "from": wallet, "network": "-239", "messages": [{"address": m["address"], "amount": m["amount"], "payload": m["payload"]}]}, lock[0], UNLOCK_GAS, query_id)


def check(request: dict[str, Any], terms: Terms) -> Q:
    """yields ``Ask``, is sent the answers, returns ``Checked``; raises ``No`` (or whatever a hostile request makes it raise) when the request is not what was agreed"""
    return _Check(request, terms).run()
