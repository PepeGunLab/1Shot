"""What the check asks of the chain, answered by servers that are not ours: Orbs' gateway, TON Center, TON API."""

from __future__ import annotations

import base64
import json
import re
import threading
import time
from typing import Any, Callable, Optional
from urllib.parse import quote as _url

from .._flow import Answer, Flow, Http, Sleep
from .cell import Cell, any_bag, bytes_of
from .check import Account


class Unread(Exception):
    """nobody answered: nothing is known, so nothing is proven"""


_GAP = 1.1  # one question a second without a key
_HEIGHT_LASTS, _WALLET_LASTS = 300.0, 600.0
#: when each server that is asked without a key may be asked again: one line for the whole program, whoever asks
_free: "dict[str, float]" = {}
_line = threading.Lock()


def _reason(text: str) -> str:
    """what the server says about its refusal"""
    try:
        x = json.loads(text)
        return str(x.get("error") or x.get("result") or "")[:160]
    except (ValueError, AttributeError):
        return ""


def _form() -> Exception:
    return ValueError("an answer of another form")


def number(v: Any) -> int:
    """a whole number as these servers write it: ``0x1f``, or ``31``"""
    if not isinstance(v, str) or not re.fullmatch(r"0[xX][0-9a-fA-F]{1,64}|[0-9]{1,80}", v):
        raise _form()
    return int(v, 16 if v[:2] in ("0x", "0X") else 10)


def address_bag(raw: str) -> str:
    """a bag with one cell and an address in it: what «whose wallet» is asked with"""
    w, h = raw.split(":")
    v = ((4 << 264) | ((255 if w == "-1" else 0) << 256) | int(h, 16)) << 5 | 16
    return base64.b64encode(bytes((0xB5, 0xEE, 0x9C, 0x72, 1, 1, 1, 1, 0, 36, 0, 0, 67)) + v.to_bytes(34, "big")).decode()


def _b64(s: Any) -> Cell:
    if not isinstance(s, str) or not s:
        raise _form()
    return any_bag(bytes_of(s))


def _hex(s: Any) -> Cell:
    if not isinstance(s, str) or not s:
        raise _form()
    return any_bag(bytes.fromhex(s))


def _state(s: Any, code: Any, data: Any, bag: Callable[[Any], Cell], balance: Any) -> Optional[Account]:
    if s == "active":
        return Account(bag(code), bag(data), int(balance) if str(balance).isdigit() else None)
    if s in ("uninit", "uninitialized", "nonexist", "frozen"):
        return None
    raise _form()


def _ran(code: Any) -> bool:
    """0 and 1 are fine, 11 is «I have no such question»; anything else says that this server could not run it, which says nothing about the contract"""
    if code in (0, 1):
        return True
    if code == 11:
        return False
    raise ValueError(f"could not be run: {code}")


class _Source:
    def __init__(self, url: str, headers: "dict[str, str]", slow: bool, timeout: float) -> None:
        self.url, self.headers, self.slow, self.timeout = url, headers, slow, timeout
        self._host = url.split("/")[2] if "://" in url else url

    def json(self, method: str, url: str, body: Any = None) -> Flow:
        if self.slow:
            with _line:
                now = time.monotonic()
                at = max(now, _free.get(self._host, 0.0))
                _free[self._host] = at + _GAP
            if at > now:
                yield Sleep(at - now)
        a: Answer = yield Http(method, url, {**self.headers, **({"content-type": "application/json"} if body is not None else {}), "user-agent": "pepegun-1shot-python"}, json.dumps(body, separators=(",", ":")) if body is not None else None, self.timeout)  # (no spaces: one gateway cuts a question at its first)
        if 300 <= a.status < 400:
            raise ValueError("a redirect, and none is followed")
        if a.status != 200:
            raise ValueError(f"answer {a.status} {_reason(a.text)}".strip())
        return json.loads(a.text)

    def account(self, a: str) -> Flow:
        raise NotImplementedError

    def wallet_of(self, m: str, o: str) -> Flow:
        raise NotImplementedError

    def held(self, w: str) -> Flow:
        raise NotImplementedError

    def head(self) -> Flow:
        raise NotImplementedError


class _Center(_Source):
    """TON Center's API, version 2: its own server and Orbs' gateway speak it. ``height``: the network's height by somebody else's word (a gateway answers for another network now and then, or stands still)"""

    height: "Optional[Callable[[], Flow]]" = None

    def _call(self, method: str, params: "dict[str, Any]") -> Flow:
        r = yield from self.json("POST", self.url, {"id": 1, "jsonrpc": "2.0", "method": method, "params": params})
        r = r.get("result") if isinstance(r, dict) else None
        if not isinstance(r, dict):
            raise _form()
        return r

    def _near(self, r: "dict[str, Any]") -> Flow:
        if self.height:
            n, at = yield from self.height()
            seqno = (r.get("block_id") or {}).get("seqno")
            if not isinstance(seqno, int) or not n - 1000 <= seqno <= n + 1000 + (time.monotonic() - at) * 5:
                raise ValueError("a server of another network, or far behind")

    def _run(self, address: str, method: str, stack: "list[Any]", now: bool = False) -> Flow:
        r = yield from self._call("runGetMethod", {"address": address, "method": method, "stack": stack})
        if now:
            yield from self._near(r)
        if not _ran(r.get("exit_code")):
            return None
        if not isinstance(r.get("stack"), list):
            raise _form()
        return r["stack"]

    def account(self, a: str) -> Flow:
        r = yield from self._call("getAddressInformation", {"address": a})
        yield from self._near(r)
        return _state(r.get("state"), r.get("code"), r.get("data"), _b64, r.get("balance"))

    def wallet_of(self, m: str, o: str) -> Flow:
        s = yield from self._run(m, "get_wallet_address", [["tvm.Slice", address_bag(o)]])
        return _b64((s[0][1] or {}).get("bytes")).read().addr() if s else None

    def held(self, w: str) -> Flow:
        s = yield from self._run(w, "get_wallet_data", [], True)
        return number(s[0][1]) if s and s[0][0] == "num" else None

    def head(self) -> Flow:
        r = yield from self._call("getMasterchainInfo", {})
        return r["last"]["seqno"]


class _Tonapi(_Source):
    def _at(self, a: str) -> str:
        return f"{self.url}/v2/blockchain/accounts/{_url(a, safe='')}"

    def account(self, a: str) -> Flow:
        r = yield from self.json("GET", self._at(a))
        return _state(r.get("status"), r.get("code"), r.get("data"), _hex, r.get("balance"))

    def wallet_of(self, m: str, o: str) -> Flow:
        r = yield from self.json("GET", f"{self._at(m)}/methods/get_wallet_address?args={_url(o, safe='')}")
        return _hex(r["stack"][0].get("cell")).read().addr() if _ran(r.get("exit_code")) else None

    def held(self, w: str) -> Flow:
        r = yield from self.json("GET", f"{self._at(w)}/methods/get_wallet_data")
        return number(r["stack"][0]["num"]) if _ran(r.get("exit_code")) else None

    def head(self) -> Flow:
        r = yield from self.json("GET", f"{self.url}/v2/blockchain/masterchain-head")
        return r["seqno"]


class NetReads:
    """One question, the servers in turn: the next one is asked when the one before failed or says there is nothing. Two different ones say that there is nothing: there is nothing; with one server its own word is taken. Whose
    wallet is whose is asked once in ten minutes: only a coin whose own code is changed names another one. May be shared by many clients."""

    def __init__(self, sources: "list[_Source]") -> None:
        self._sources, self._wallets, self._turn = sources, {}, 0  # type: ignore[var-annotated]
        self._height: "Optional[tuple[int, float]]" = None
        if len(sources) > 1 and isinstance(sources[0], _Center):
            sources[0].height = self._level

    def _level(self) -> Flow:
        # (asked anew every five minutes: by a word of an hour ago a gateway that stands still would no longer be noticed; when the new one cannot be had, the old one is still a word on it)
        if self._height is None or time.monotonic() - self._height[1] > _HEIGHT_LASTS:
            last: Exception = ValueError("no answer")
            for s in reversed(self._sources[1:]):
                try:
                    n = yield from s.head()
                    if isinstance(n, int) and n > 10**7:
                        self._height = (n, time.monotonic())
                        break
                    raise _form()
                except Exception as e:  # noqa: BLE001 (the next one is asked)
                    last = e
            else:
                if self._height is None:
                    raise last
        return self._height

    def _first(self, what: str, *args: str) -> Flow:
        first, *rest = self._sources
        if rest:
            self._turn += 1
            k = self._turn % len(rest)
            rest = rest[k:] + rest[:k]
        nothing: "set[int]" = set()
        last = "no answer"
        for s in [first, *rest, first]:
            try:
                v = yield from getattr(s, what)(*args)
            except Exception as e:  # noqa: BLE001 (a server that fails is one that says nothing)
                last = re.sub(r"\s+", " ", str(e))[:80] or type(e).__name__
                continue
            if v is not None:
                return v
            nothing.add(id(s))
            if len(nothing) >= min(2, len(self._sources)):
                return None
        raise Unread("only one server says that there is nothing" if nothing else f"nobody could be asked ({last})")

    def flow(self, what: str, *args: str) -> Flow:
        if what == "wallet_of":
            known = self._wallets.get(args)
            if known and time.monotonic() - known[0] < _WALLET_LASTS:
                return known[1]
            since, wallet = time.monotonic(), (yield from self._first(what, *args))
            if len(self._wallets) > 5_000:
                self._wallets.clear()
            if wallet is not None:
                self._wallets[args] = (since, wallet)
            return wallet
        v = yield from self._first(what, *args)
        if what == "held" and v is None:
            raise Unread("nobody says how much is held")
        return v


def toncenter_reads(api_key: Optional[str] = None, endpoint: Optional[str] = None, timeout: float = 6.0) -> NetReads:
    """TON Center with your own key, or a server of your own that speaks its API v2 (``endpoint``: the address of ``jsonRPC``)"""
    return NetReads([_Center(endpoint or "https://toncenter.com/api/v2/jsonRPC", {"x-api-key": api_key} if api_key else {}, not api_key and not endpoint, timeout)])


def tonapi_reads(token: Optional[str] = None, endpoint: Optional[str] = None, timeout: float = 6.0) -> NetReads:
    """TON API with your own token"""
    return NetReads([_Tonapi((endpoint or "https://tonapi.io").rstrip("/"), {"authorization": f"Bearer {token}"} if token else {}, not token and not endpoint, timeout)])


_shared: Optional[NetReads] = None


def public_reads() -> NetReads:
    """Three public servers, no key: Orbs' gateway, TON Center, TON API. Good for a bot of one person; a service with many swaps does better with a key of its own (``toncenter_reads``, ``tonapi_reads``).

    Whom you trust with it: the first of them that answers is believed, the others are asked when it fails or says that there is nothing. That a pool is a real one follows from its code and its address, so nobody can
    make one up; what it holds now, whose wallet is whose and how much a wallet holds is that one server's word. A false word lets a transaction pass only together with a service that lies to you in the same way. For
    more than that ask a node of your own: ``reads`` is three short questions."""
    global _shared
    if _shared is None:
        _shared = NetReads([_Center("https://ton.access.orbs.network/route/1/mainnet/toncenter-api-v2/jsonRPC", {}, False, 6.0), _Center("https://toncenter.com/api/v2/jsonRPC", {}, True, 6.0), _Tonapi("https://tonapi.io", {}, True, 6.0)])
    return _shared
