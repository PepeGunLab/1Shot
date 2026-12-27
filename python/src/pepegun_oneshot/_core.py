"""What both clients do, written once (see _flow.py)."""

from __future__ import annotations

import json
import math
import re
import threading
import time
from dataclasses import dataclass, replace
from typing import Any, Callable, Iterable, Mapping, Optional, Union
from urllib.parse import quote as _url

from ._flow import Answer, Beside, Call, Flow, GivenAsync, Http, Sleep
from ._line import Line, Room
from .errors import OneShotError
from ._fit import signable, unsound
from .models import Build, CoinPage, Coins, Health, LatestSwaps, Me, PoolPage, Quote, Received, Stats, SwapResult, Token, TokenCheck, TokenPage, Track, Unlock, Venues, from_wire, track_of
from .units import GRAM, GRAM_DECIMALS, amount_text, asset_of, name_of, parse_units, ticker_of, word_of

VERSION = "1.1.0"
BASE_URL = "https://api.pepegun.app"


@dataclass(frozen=True)
class Limits:
    """what the server said of a request's allowance: ``limit`` in a row, ``remaining`` of them left, all of them again after ``reset`` seconds"""

    limit: int
    remaining: int
    reset: int
    #: when it said so (``time.time()``)
    at: float = 0.0


@dataclass(frozen=True)
class ResponseInfo:
    """one answer, for your own metrics; no key and no wallet in it"""

    kind: str
    method: str
    #: as the API describes it, without an address in it: ``/v1/wallets/{address}/balances``
    path: str
    status: int
    seconds: float
    #: 0 the first time, then 1, 2 …
    attempt: int
    request_id: Optional[str]
    limits: Optional[Limits]


def _pattern(path: str) -> str:
    return re.sub(r"^(/v1/coins/)[^/]+", r"\1{name}", re.sub(r"^(/v1/(?:tokens|wallets)/)[^/]+", r"\1{address}", path.partition("?")[0]))


def _query(**p: Any) -> str:
    parts = [f"{k.rstrip('_')}={_url(str(v), safe='')}" for k, v in p.items() if v is not None and v != ""]
    return "?" + "&".join(parts) if parts else ""


def _signed(x: Any) -> "dict[str, str]":
    """what a wallet may give back: TonConnect's ``{"boc": …}``, the BoC or the hash itself, or nothing"""
    if isinstance(x, (bytes, bytearray)):
        import base64

        return {"boc": base64.b64encode(bytes(x)).decode()}
    if isinstance(x, str) and x:
        return {"hash": x} if re.fullmatch(r"[0-9a-fA-F]{64}", x) or len(x) == 44 else {"boc": x}
    if isinstance(x, Mapping):  # (what cannot be read of it is left out: the swap is found by its own numbers as well)
        for k in ("boc", "hash"):
            v = x.get(k)
            if isinstance(v, str) and v:
                return {k: v}
            if k == "boc" and isinstance(v, (bytes, bytearray)):
                return _signed(v)
    return {}


def _words(e: BaseException) -> str:
    """the words of an error, even of one that has none"""
    try:
        return str(e)
    except Exception:  # noqa: BLE001 (a mistake in somebody's own __str__)
        return ""


def is_rejection(e: BaseException) -> bool:
    """A wallet's no, in the words of the wallets' libraries. An error of the network is none, whatever its words («request canceled», a timeout): nobody knows what happened then. Nor is a server's: «external message
    rejected by transaction» also comes when the very same message has already gone through."""
    text = f"{type(e).__name__} {_words(e)}"
    if getattr(e, "code", None) == 300 or re.search("UserReject", text, re.I):
        return True
    if isinstance(e, (OSError, TimeoutError, EOFError)) or re.search(r"CancelledError|CanceledError|Timeout|external message|exit ?code", text, re.I):
        return False
    return bool(re.search("reject|declin", text, re.I) or (re.search("cancel", text, re.I) and re.search("user", text, re.I)))


def _is_address(t: str) -> bool:
    return bool(re.fullmatch(r"-?\d+:[0-9a-fA-F]{64}|[A-Za-z0-9_+/-]{48}", t)) and _raw(t) is not None


def _raw(a: Optional[str]) -> Optional[str]:
    from .verify.cell import raw_address

    try:
        return raw_address(a or "")
    except ValueError:
        return None


def _wallet(a: Any) -> str:
    """a wallet's address, in any form. (The address itself is in no text of an error)"""
    if isinstance(a, str) and _raw(a) is not None:
        return a.strip()
    raise OneShotError("invalid_request", "whose wallet? wallet=… is empty" if not a else "wallet=… is not an address of TON's main network", details={"field": "wallet"})


def further(q: Quote, before: Quote) -> bool:
    """it moves the price a per cent further than the one before it, and more than three in all: somebody has to have seen that"""
    return q.price_impact_bps > max(300, before.price_impact_bps + 100)


#: what the service counts together: the latest swaps are its catalog's; quotes, tables and builds are worked on in the same few places, its small questions in others
_CLASS = {"latest": "catalog"}
_ROOM = {"quote": "plans", "venues": "plans", "build": "plans", "health": "health", "stats": "stats", "coins": "coins"}
#: open to everybody: asked without the key, and counted by the address they come from
_OPEN = {"health", "stats", "coins"}


def _unlike(q: Quote, from_: str, to: str, amount: int, slippage_bps: Optional[int], wallet: Optional[str]) -> str:
    """What of a quote is not what was asked; "" when it answers the question. (The service's word is not enough here: everything after this, the check of the transaction too, stands on the quote.)"""

    def same(asked: str, said: str) -> bool:
        return said == GRAM if asked == GRAM else _raw(asked) is not None and _raw(asked) == _raw(said)

    if q.side != ("buy" if from_ == GRAM else "sell") or not same(from_, q.from_.asset) or not same(to, q.to.asset):
        return "another coin"
    if wallet and _raw(q.wallet) != _raw(wallet):
        return "another wallet"
    if q.slippage_bps != (100 if slippage_bps is None else slippage_bps):
        return "another slippage"
    if q.amount_in > amount:
        return "more than the amount asked"
    return "another amount" if q.amount_in < amount and "amount_clamped" not in q.warnings else ""


def _own(p: "dict[str, Any]", sign: str) -> "dict[str, Any]":
    """a wallet that signs by itself brings its address, its signature and how many messages it signs at once"""
    if not isinstance(p["wallet"], str):
        own = p["wallet"]
        if own is None:
            _wallet(own)
        p = {**p, "wallet": own.address, "sign": p["sign"] or getattr(own, sign, None) or own.sign, "max_messages": p.get("max_messages") or own.max_messages}
    if p["sign"] is None:
        raise OneShotError("invalid_request", "who signs? sign=…, or a wallet with a key of its own: pepegun_oneshot.ton.KeyWallet", details={"field": "sign"})
    return {**p, "wallet": _wallet(p["wallet"])}


def _net(q: Quote, received: "list[Received]") -> "list[Received]":
    """what a swap brought: on a sale less both fees, which left the wallet as messages of their own. (Not the network's cost)"""
    fee, out = q.fees.platform_fee_nano + q.fees.partner_fee_nano if q.side == "sell" else 0, []
    for x in received:
        take = min(fee, x.amount) if x.asset == GRAM else 0
        fee -= take
        out.append(replace(x, amount=x.amount - take) if take else x)
    return out


def _yours(name: str, track_id: str, e: Exception) -> OneShotError:
    """a mistake in the caller's own function, after the signature: it stops the waiting, and must not hide which swap it was"""
    return OneShotError("aborted", f"stopped by an error of your {name}: {type(e).__name__}: {_words(e)}", details={"track_id": track_id})


def _after(e: OneShotError, track_id: str) -> OneShotError:
    """an error of the time after the signature: with the id that tells what became of the swap"""
    e.details.setdefault("track_id", track_id)
    return e


class _Heard:
    """what ``on_status`` has heard last: every change once, whoever asked"""

    last: Any = None


def _unbuildable(q: Quote) -> OneShotError:
    return OneShotError("not_buildable", "this coin is only shown yet: its trades are not built here", details={"quote": q})


def _elsewhere(location: Optional[str]) -> str:
    """in whose hands a key would be then"""
    m = re.match(r"(https?://[^/?#\s@]{1,200})(?:[/?#]|$)", location or "")
    return f"the address answers with a redirect{' to ' + m.group(1) if m else ''}, and none is followed, so that a key stays where it was sent: look at base_url"


def _proven(proof: Any) -> "dict[str, Any]":
    if not proof.ok:
        raise OneShotError("unverified", f"the transaction could not be checked, nobody answered about the chain: {proof.why}" if proof.unread else f"the transaction is not what was agreed: {proof.why}", details={"why": proof.why, "unread": proof.unread})
    return proof.transaction


def _build_of(j: Any) -> Build:
    b = from_wire(Build, j)
    if not b.track_id or not signable(b.transaction):
        raise ValueError("its transaction" if b.track_id else "its trackId")
    return b


def _unlock_of(j: Any) -> Unlock:
    u = from_wire(Unlock, j)
    if u.locked and not (u.track_id and signable(u.transaction)):
        raise ValueError("locked, and nothing to open it with")
    return u


def _balances_of(j: "dict[str, Any]") -> "dict[str, Optional[int]]":
    if not all(v is None or isinstance(v, str) and re.fullmatch(r"[0-9]{1,40}", v) for v in j.values()):
        raise ValueError("an amount that is no whole number")
    return {k: None if v is None else int(v) for k, v in j.items()}


class Core:
    PATIENCE_S = 900
    #: how long a wallet may say nothing before the chain is asked beside it, and how often then
    SILENT_S, BESIDE_S = 10.0, 5.0

    def __init__(self, api_key: Optional[str], base_url: str, timeout: float, retries: int, max_wait: float, patience: float, on_response: Optional[Callable[[ResponseInfo], None]]) -> None:
        self._key, self.base, self.timeout, self.retries, self.max_wait, self.patience, self.on_response = api_key, base_url.rstrip("/"), timeout, max(0, retries), max_wait, patience, on_response
        self.limits: "dict[str, Limits]" = {}
        self._decimals: "dict[str, int]" = {}
        #: (many threads may stand in one line: whoever looks at it or changes it holds this for a moment)
        self._gate = threading.Lock()
        self._lines: "dict[str, Line]" = {}
        self._rooms: "dict[str, Room]" = {}

    def __repr__(self) -> str:  # (a key must not end up in a log by accident)
        return f"(base_url={self.base!r}, api_key={self._key[:7] + '…' if self._key else None!r})"

    # ── one request ──
    def ask(self, kind: str, method: str, path: str, body: "Optional[dict[str, Any]]" = None) -> Flow:
        headers = {"accept": "application/json", "user-agent": f"pepegun-1shot-python/{VERSION}"}
        if self._key and kind not in _OPEN:
            headers["authorization"] = f"Bearer {self._key}"
        if body is not None:
            headers["content-type"] = "application/json"
        text, since = json.dumps(body, separators=(",", ":")) if body is not None else None, time.monotonic()
        attempt = failed = 0
        refusal: Optional[OneShotError] = None
        with self._gate:
            line = self._line(kind)
            me = line.join()
            n = line.go(me, since)  # (in the same breath: of many that come together, none waits for one that has only just come)
        try:
            while True:
                if n is None:
                    n = yield from self._turn(line, me, since, refusal)
                wait = 0.0
                try:
                    return (yield from self._once(kind, method, path, headers, text, attempt, line, n))
                except OneShotError as e:
                    busy = e.code == "unavailable" and e.reason == "busy"
                    if e.code == "rate_limited" or busy:  # (too many: the line waits, and this one goes first when it moves again)
                        with self._gate:
                            line.refused(time.monotonic(), 1.0 if e.retry_after is None else e.retry_after)
                            if busy:
                                line.room.busy(time.monotonic())
                        refusal = e
                    elif not e.retryable or failed >= self.retries:
                        raise
                    else:
                        wait, failed = min(e.retry_after if e.retry_after is not None else 0.3 * 2**failed, self.max_wait), failed + 1
                n, attempt = None, attempt + 1
                if wait > 0:
                    yield Sleep(wait)
                with self._gate:
                    line.rejoin(me)
        finally:
            with self._gate:
                line.leave(me)

    def _line(self, kind: str) -> Line:
        """the line for requests of this kind, and the room it shares with others"""
        k = _CLASS.get(kind, kind)
        if k not in self._lines:
            self._lines[k] = Line(self._rooms.setdefault(_ROOM.get(k, "small"), Room()))
        return self._lines[k]

    def _turn(self, line: Line, me: int, since: float, refusal: Optional[OneShotError]) -> Flow:
        """waits until it is its turn. One that would come later than its patience lasts is told so now"""
        while True:
            now = time.monotonic()
            with self._gate:
                n = line.go(me, now)
                if n is not None:
                    return n
                due, tick = line.due(me, now), line.tick(me)
            if now + due - since > self.patience:
                raise refusal or OneShotError("rate_limited", f"too many requests at once for this key: the turn of this one would come in {math.ceil(due)} s", retry_after=max(1, math.ceil(due)))
            yield Sleep(max(due, tick))

    def _once(self, kind: str, method: str, path: str, headers: "dict[str, str]", text: Optional[str], attempt: int, line: Line, n: int) -> Flow:
        t0 = time.monotonic()
        try:
            a: Answer = yield Http(method, self.base + path, headers, text, self.timeout)
        except Exception as e:
            self._tell(ResponseInfo(kind, method, _pattern(path), 0, time.monotonic() - t0, attempt, None, None))
            slow = isinstance(e, TimeoutError) or "timed out" in _words(e).lower() or "timeout" in type(e).__name__.lower()
            raise OneShotError("network_error", f"no answer within {self.timeout:g} s" if slow else f"no connection ({type(e).__name__})") from e
        finally:
            with self._gate:
                line.back(n)

        def num(name: str) -> Optional[int]:
            v = a.headers.get(name)
            return int(v) if v is not None and re.fullmatch(r"[0-9]{1,15}", v) else None

        request_id, limit, remaining, reset = a.headers.get("x-request-id"), num("ratelimit-limit"), num("ratelimit-remaining"), num("ratelimit-reset")
        limits = Limits(limit, remaining, reset, time.time()) if limit is not None and remaining is not None and reset is not None else None
        if limits:
            self.limits[kind] = limits
            with self._gate:
                line.hear(n, limits.limit, limits.remaining, limits.reset, time.monotonic())
        self._tell(ResponseInfo(kind, method, _pattern(path), a.status, time.monotonic() - t0, attempt, request_id, limits))
        if 300 <= a.status < 400:
            raise OneShotError("bad_response", _elsewhere(a.headers.get("location")), status=a.status, request_id=request_id)
        try:
            j = json.loads(a.text)
        except (ValueError, RecursionError):
            j = None
        if 200 <= a.status < 300:
            if not isinstance(j, dict):
                raise OneShotError("bad_response", "an answer that is not the API's", status=a.status, request_id=request_id)
            return j
        x, retry_after = (j.get("error") if isinstance(j, dict) else None), num("retry-after")
        if not isinstance(x, dict) or not isinstance(x.get("code"), str):
            code = "rate_limited" if a.status == 429 else "unavailable" if a.status in (502, 503, 504) else "bad_response"
            raise OneShotError(code, f"HTTP {a.status}, and not from the API itself", status=a.status, request_id=request_id, retry_after=retry_after)
        details, said, theirs = x.get("details"), x.get("message"), x.get("requestId")
        raise OneShotError(x["code"], said if isinstance(said, str) and said else x["code"], status=a.status, details=details if isinstance(details, dict) else None, request_id=theirs if isinstance(theirs, str) and theirs else request_id, retry_after=retry_after)

    def _tell(self, r: ResponseInfo) -> None:
        if self.on_response:
            self.on_response(r)

    def _read(self, read: Any, kind: str, method: str, path: str, body: "Optional[dict[str, Any]]" = None) -> Flow:
        """``read``: the dataclass of the answer, or what makes one of it. What cannot be read raises a ValueError that names it"""
        j = yield from self.ask(kind, method, path, body)
        try:
            return from_wire(read, j) if isinstance(read, type) else read(j)
        except ValueError as e:
            raise OneShotError("bad_response", f"an answer that is not the API's: {e}", status=200) from e

    # ── the calls of the contract ──
    def health(self) -> Flow:
        return self._read(Health, "health", "GET", "/v1/health")

    def tokens(self, search: Optional[str], limit: Optional[int], cursor: Optional[str]) -> Flow:
        return self._read(TokenPage, "catalog", "GET", "/v1/tokens" + _query(search=search, limit=limit, cursor=cursor))

    def tokens_by_address(self, addresses: "Iterable[str]") -> Flow:
        asked = [addresses] if isinstance(addresses, str) else [str(a) for a in addresses]
        found: "list[Token]" = []
        usd: Optional[float] = None
        for i in range(0, len(asked), 100):  # (none asked, none answered: without the list the service would give its own)
            page: TokenPage = yield from self._read(TokenPage, "catalog", "GET", "/v1/tokens" + _query(addresses=",".join(asked[i : i + 100])))
            found, usd = found + page.tokens, page.gram_usd
        return TokenPage(found, None, usd, raw={"tokens": [t.raw for t in found], "nextCursor": None, "gramUsd": usd})

    def token(self, address: str) -> Flow:
        return self._read(Token, "catalog", "GET", f"/v1/tokens/{_url(address, safe='')}")

    def find(self, text: str) -> Flow:
        t = str(text).strip()

        def none(close: "list[str]") -> OneShotError:
            return OneShotError("unknown_token", f"there is no token {word_of(t)}{'; close ones: ' + ', '.join(name_of({'symbol': x}) for x in close) if close else ''}", details={"text": t, "close": close})

        if asset_of(t) == GRAM:
            return Token(address=GRAM, friendly=GRAM, symbol="GRAM", name="GRAM", decimals=GRAM_DECIMALS, gram_liquidity_nano=0, pool_count=0, check=TokenCheck("ok", 0, 0), symbol_rank=1, symbol_count=1, price_gram=1.0)
        if re.fullmatch(r"[$\s]*", t):
            raise OneShotError("invalid_request", "which coin? A ticker or an address", details={"field": "text"})
        if _is_address(t):
            try:
                return (yield from self.token(t))
            except OneShotError as e:
                if e.code == "not_found":
                    raise none([]) from e
                raise
        page: Any = (yield from self.tokens(t[1:] if t.startswith("$") else t, 20, None)).tokens
        for x in page:
            if ticker_of(x.symbol) == ticker_of(t):
                return x
        raise none(list(dict.fromkeys(x.symbol for x in page if x.symbol))[:5])

    def pools(self, token: Optional[str], dex: Optional[str], limit: Optional[int], cursor: Optional[str]) -> Flow:
        return self._read(PoolPage, "catalog", "GET", "/v1/pools" + _query(token=token, dex=dex, limit=limit, cursor=cursor))

    def quote(self, from_: str, to: str, amount: Union[int, str], slippage_bps: Optional[int], wallet: Optional[str], exclude: Optional[Iterable[str]], direct: bool, max_messages: Optional[int]) -> Flow:
        from_, to, wallet = asset_of(from_), asset_of(to), None if wallet is None else _wallet(wallet)
        q = _query(from_=from_, to=to, amount=amount_text(amount), slippageBps=slippage_bps, wallet=wallet, exclude=",".join(exclude) if exclude else None, direct="true" if direct else None, maxMessages=max_messages)
        got: Quote = yield from self._read(Quote, "quote", "GET", "/v1/quote" + q)
        other = _unlike(got, from_, to, int(amount), slippage_bps, wallet)
        if other:
            raise OneShotError("bad_response", f"the quote is not the one asked for: {other}", status=200, details={"quote": got})
        return got

    def venues(self, from_: str, to: str, amount: Union[int, str], max_messages: Optional[int]) -> Flow:
        return self._read(Venues, "venues", "GET", "/v1/venues" + _query(from_=asset_of(from_), to=asset_of(to), amount=amount_text(amount), maxMessages=max_messages))

    def build(self, quote: Union[Quote, str], wallet: Optional[str], valid_for_seconds: Optional[int], accept: Optional[Iterable[str]]) -> Flow:
        quote_id = quote if isinstance(quote, str) else quote.quote_id
        own = wallet if wallet is not None or isinstance(quote, str) else quote.wallet
        if not quote_id:
            if not isinstance(quote, str) and quote.wallet:
                raise _unbuildable(quote)
            raise OneShotError("not_buildable", "this quote was made without wallet=…, for showing alone: ask again with it")
        own = _wallet(own)
        body: "dict[str, Any]" = {"quoteId": quote_id, "wallet": own}
        if valid_for_seconds is not None:
            body["validForSeconds"] = valid_for_seconds
        if accept:
            body["accept"] = list(accept)
        got: Build = yield from self._read(_build_of, "build", "POST", "/v1/swap/build", body)
        other = "another wallet" if _raw(got.wallet.address) != _raw(own) else ""
        if not other and isinstance(quote, Quote):
            other = "another trade" if (got.side, got.amount_in) != (quote.side, quote.amount_in) else "less is promised" if got.min_amount_out < quote.min_amount_out else ""
        if other:
            raise OneShotError("bad_response", f"the build is not the quote's: {other}", status=200)
        return got

    def track(self, swap: Union[Build, str], signed: "dict[str, str]") -> Flow:
        body = {"trackId": swap if isinstance(swap, str) else swap.track_id}
        if signed.get("boc"):
            body["externalBoc"] = signed["boc"]
        elif signed.get("hash"):
            body["messageHash"] = signed["hash"]
        return self._read(track_of, "track", "POST", "/v1/swap/track", body)

    def balances(self, wallet: str, assets: Iterable[str]) -> Flow:
        asked = list(assets)
        got: "dict[str, Optional[int]]" = yield from self._read(_balances_of, "balances", "GET", f"/v1/wallets/{_url(_wallet(wallet), safe='')}/balances?assets={','.join(_url(a, safe='') for a in dict.fromkeys(map(asset_of, asked)))}")
        if GRAM in got:  # (under the very words it was asked with)
            gram = got.pop(GRAM)
            got.update({a: gram for a in asked if asset_of(a) == GRAM})
        return got

    def unlock_transaction(self, wallet: str, token: str) -> Flow:
        return self._read(_unlock_of, "build", "POST", "/v1/swap/unlock", {"wallet": _wallet(wallet), "token": token})

    def me(self) -> Flow:
        return self._read(Me, "catalog", "GET", "/v1/me")

    def latest_swaps(self) -> Flow:
        return self._read(LatestSwaps, "latest", "GET", "/v1/swaps/latest")

    def stats(self) -> Flow:
        return self._read(Stats, "stats", "GET", "/v1/stats")

    def coins(self) -> Flow:
        return self._read(Coins, "coins", "GET", "/v1/coins")

    def coin(self, name: str) -> Flow:
        if not isinstance(name, str) or not name.strip():
            raise OneShotError("invalid_request", "which coin? Its name on pepegun.app, or its address", details={"field": "name"})
        return self._read(CoinPage, "coins", "GET", f"/v1/coins/{_url(name.strip(), safe='')}")

    def decimals(self, asset: str) -> Flow:
        if asset_of(asset) == GRAM:
            return GRAM_DECIMALS
        if asset not in self._decimals:
            d = (yield from self.token(asset)).decimals
            if d is None:
                raise OneShotError("not_found", "nobody knows how many decimals this coin has: say the amount in its smallest unit", details={"asset": asset})
            self._decimals[asset] = d
        return self._decimals[asset]

    def amount(self, asset: str, text: Any) -> Flow:
        return parse_units(text, (yield from self.decimals(asset)))

    # ── the end of a swap ──
    def _hear(self, t: Track, heard: _Heard, on_status: Optional[Callable[[Track], Any]], track_id: str) -> Flow:
        now = (t.status, t.final, t.tx_hash, tuple(x.status for x in t.legs))
        if now == heard.last:
            return
        heard.last = now
        if on_status:
            try:
                yield Call(on_status, (t,))
            except Exception as e:
                raise _yours("on_status", track_id, e) from e

    def wait(self, swap: Union[Build, str], signed: "dict[str, str]", on_status: Optional[Callable[[Track], Any]], every: float, until: Optional[int] = None, heard: Optional[_Heard] = None) -> Flow:
        track_id = swap if isinstance(swap, str) else getattr(swap, "track_id", None)
        if not isinstance(track_id, str) or not track_id:
            raise OneShotError("invalid_request", "which swap? wait(track_id), or the build itself", details={"field": "swap"})
        ends = until or (None if isinstance(swap, str) else swap.transaction.get("validUntil"))
        until = (ends if isinstance(ends, int) else int(time.time()) + 600) + self.PATIENCE_S
        bare = useless = not signed
        heard = heard or _Heard()
        while True:
            t: Optional[Track] = None
            try:
                t = yield from self.track(track_id, {} if bare else signed)
            except OneShotError as e:
                if e.code in ("unauthorized", "forbidden", "not_found", "not_implemented"):
                    raise _after(e, track_id)
                # (the wallet's answer may be one the server cannot read, or fails on: the swap's own numbers find it as well)
                unread = e.code == "invalid_request"
                if unread and bare:
                    raise _after(e, track_id)
                useless = useless or unread
                bare = useless or not bare
                if time.time() > until:
                    raise OneShotError("track_lost", "the end of this swap could not be learnt: look in the wallet", details={"track_id": track_id}) from e
                if unread:
                    continue
            except Exception as e:  # (not one of this library's: a mistake in the caller's own)
                raise _yours("on_response", track_id, e) from e
            if t is not None:
                until, bare = max(until, min(t.valid_until, int(time.time()) + 86_400) + self.PATIENCE_S), useless
                yield from self._hear(t, heard, on_status, track_id)
                if t.final:
                    return t
            yield Sleep(every)

    def _beside(self, track_id: str, until: int, on_status: Optional[Callable[[Track], Any]], heard: _Heard) -> Flow:
        """while the wallet says nothing: the first word of the chain about this swap, or None when there will be none"""
        while True:
            try:
                t: Track = yield from self.track(track_id, {})
                if t.final or t.tx_hash:  # (until something is found nobody is told «pending»: most likely the person is still reading)
                    yield from self._hear(t, heard, on_status, track_id)
                    return t
            except OneShotError as e:
                if e.code == "aborted":
                    raise
                if time.time() > until + self.PATIENCE_S:
                    raise OneShotError("track_lost", "the end of this swap could not be learnt: look in the wallet", details={"track_id": track_id}) from e
            yield Sleep(self.BESIDE_S)

    # ── the whole way ──
    def swap(self, p: "dict[str, Any]", sign: str) -> Flow:
        from .verify import public_reads, verify_flow

        p = _own(p, sign)
        if p["min_amount_out"] is not None and not re.fullmatch(r"[0-9]{1,40}", str(p["min_amount_out"])):
            raise OneShotError("invalid_request", "min_amount_out is a whole number of the smallest unit", details={"field": "min_amount_out"})
        accepted, least, confirm = set(p["accept"] or ()), None if p["min_amount_out"] is None else int(p["min_amount_out"]), p["confirm"]
        #: without ``confirm`` nobody looks at how far a swap moves the price
        far = p["max_impact_bps"] if p["max_impact_bps"] is not None else 10_000 if confirm else 1_500
        if not far >= 0:
            raise OneShotError("invalid_request", f"max_impact_bps is basis points, 1500 for 15 %, not {far!r}", details={"field": "max_impact_bps"})
        #: the least that was agreed to, and the quote the person saw last
        floor = -1
        seen: Optional[Quote] = None

        def bounds(q: Quote) -> None:
            if not q.quote_id:
                raise _unbuildable(q)
            if q.min_amount_out == 0:
                raise OneShotError("amount_too_small", "the least this swap promises is nothing: take more, or a smaller slippage", details={"quote": q})
            odd = unsound(q, len(q.route.legs))
            if odd:
                raise OneShotError("bad_response", f"the quote does not hold together: {odd}", status=200, details={"quote": q})
            if q.price_impact_bps > far:
                raise OneShotError("high_impact", f"this swap moves the price by {q.price_impact_bps / 100:g} %, more than {far / 100:g} %: take less, or pass max_impact_bps if it is meant", details={"quote": q, "max_impact_bps": far})

        def ask() -> Flow:
            return self.quote(p["from_"], p["to"], p["amount"], p["slippage_bps"], p["wallet"], p["exclude"], p["direct"], p["max_messages"])

        def risks(q: Quote) -> None:
            still = [x for x in q.must_accept if x not in accepted]
            if still:
                raise OneShotError("risk_not_accepted", f"a person has to accept this first: {', '.join(still)}", details={"quote": q, "must_accept": still})

        def agree(q: Quote) -> Flow:
            nonlocal floor, seen
            bounds(q)
            if least is not None and q.min_amount_out < least:
                raise OneShotError("price_moved", "the least this swap promises is below your min_amount_out", details={"quote": q, "min_amount_out": least})
            if confirm:
                said = yield Call(confirm, (q, seen))
                if said is True:
                    pass
                elif isinstance(said, (list, tuple, set, frozenset)):
                    accepted.update(map(str, said))
                elif said is not None and not isinstance(said, (bool, int, float, str, bytes)):
                    raise OneShotError("invalid_request", f"confirm gives back True, or the list of risks a person has accepted: {type(said).__name__} says neither", details={"field": "confirm"})
                else:
                    raise OneShotError("declined", "not confirmed", details={"quote": q})
            risks(q)
            floor, seen = q.min_amount_out, q

        quote: Quote = yield from ask()
        yield from agree(quote)
        build: Optional[Build] = None
        again = 0
        while build is None:
            try:
                build = yield from self.build(quote, p["wallet"], p["valid_for_seconds"], quote.must_accept)
            except OneShotError as e:
                if not e.requote or again >= 3:
                    raise
                again, cause = again + 1, e
                if e.retry_after:
                    yield Sleep(min(e.retry_after, 2.0))
                quote = yield from ask()
                bounds(quote)
                less = quote.min_amount_out < floor
                if less and not confirm:
                    raise OneShotError("price_moved", "the price moved: a new quote promises less than the first one", details={"quote": quote, "min_amount_out": floor}) from cause
                # (who is asked at all is asked again, too, when it moves the price a per cent further than he saw: the check lets the parts of a split stand as far apart as the quote says)
                if less or (confirm and seen and further(quote, seen)):
                    yield from agree(quote)
                else:
                    risks(quote)
        transaction, verify = build.transaction, p["verify"]
        if verify is not False:
            proof = yield from verify_flow(quote, transaction, public_reads() if verify is None or verify is True else verify, wallet=p["wallet"], partner_fee_to=p["partner_fee_to"], max_messages=p["max_messages"] or 4, now=None)
            transaction = _proven(proof)
        if p["before_sign"]:
            yield Call(p["before_sign"], (quote, build))
        track, late = yield from self._finish(p, build.track_id, transaction)
        return SwapResult(track.status, track.received, track.returned, _net(quote, track.received), track.tx_hash, quote, build, track, late)

    def unlock(self, p: "dict[str, Any]", sign: str) -> Flow:
        from .verify import public_reads, unlock_flow

        p = _own(p, sign)
        u: Unlock = yield from self.unlock_transaction(p["wallet"], p["token"])
        if not u.locked:
            return None
        if not u.transaction or not u.track_id:
            raise OneShotError("bad_response", "locked, and nothing to open it with", status=200)
        transaction, verify = u.transaction, p["verify"]
        if verify is not False:
            transaction = _proven((yield from unlock_flow(transaction, public_reads() if verify is None or verify is True else verify, wallet=p["wallet"], token=p["token"], now=None)))
        track, late = yield from self._finish(p, u.track_id, transaction)
        return track if late is None else replace(track, sign_error=late)

    def _finish(self, p: "dict[str, Any]", track_id: str, transaction: "dict[str, Any]") -> Flow:
        """the wallet's signature, and what became of it → (the end, what ``sign`` failed with). The wallet's own error is never raised: it stands beside the end"""
        signed: "dict[str, str]" = {}
        late: Optional[Exception] = None
        heard, until = _Heard(), int(transaction["validUntil"])
        try:
            # (a wallet that is closed, or on another device, or lost its line to us, may have sent all the same and never say so)
            answered, x = yield Beside(Call(p["sign"], (transaction,)), self.SILENT_S, lambda: self._beside(track_id, until, p["on_status"], heard))
            if not answered and x.final:
                return x, None
            signed = _signed(x) if answered else {}
        except GivenAsync:
            raise
        except Exception as e:
            if isinstance(e, OneShotError) and e.track_id:
                raise
            if isinstance(e, OneShotError) and e.code != "send_failed":
                raise  # (this library's own wallet: it signed nothing)
            if not isinstance(e, OneShotError) and is_rejection(e):
                raise OneShotError("rejected", "the wallet said no: nothing was sent") from e
            late = e  # (no answer is not a «no»: a phone may have dropped it, so the chain is asked)
            if isinstance(e, OneShotError) and isinstance(e.details.get("boc"), str):
                signed = {"boc": e.details["boc"]}  # (a wallet with its own key signed, and only the network's answer is missing: what it signed helps to find it)
        if late is not None and p["on_sign_error"]:
            try:
                yield Call(p["on_sign_error"], (late,))
            except Exception as e:
                raise _yours("on_sign_error", track_id, e) from e
        return (yield from self.wait(track_id, signed, p["on_status"], p["every"], until, heard)), late
