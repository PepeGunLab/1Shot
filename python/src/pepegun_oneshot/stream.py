"""The stream of quotes, under asyncio: the same trade quoted again whenever the chain moves it.

    async with watch(shot, GRAM, coin, parse_gram("100"), on_error=print) as prices:
        async for live in prices:
            print(live.quote.amount_out)

    prices.update(amount=parse_gram("250"))    # another amount, coin, slippage: the answers to the old one are dropped
    await prices.close()

A lost connection is opened again; where there is no socket (a proxy) the same quotes come from plain requests. Nothing has to be installed for it.

A trade that cannot be one (an amount of «0», an address that is none) is raised at whoever names it, by ``watch`` and by ``update``, and the watch goes on with the last good one.
"""

from __future__ import annotations

import asyncio
import base64
import hashlib
import inspect
import json
import os
import random
import ssl
import time
from dataclasses import dataclass
from typing import Any, AsyncIterator, Callable, Optional, Union
from urllib.parse import urlsplit

from ._core import _unlike, _wallet
from .client import AsyncOneShot
from .errors import OneShotError
from .models import Quote, Venues, _or, from_wire
from .units import amount_text, asset_of


@dataclass(frozen=True)
class LiveQuote:
    quote: Quote
    #: what each exchange gives; None when it came from a plain request
    venues: Optional[Venues]
    #: the plain pools behind it, as the service gives them; None: none, or a plain request
    book: Optional[dict[str, Any]]
    #: the how manieth to this very question, over lost connections too
    n: int


def _numbers(x: Any) -> Any:
    """what makes a quote or a table news: all of it but its seal and its time"""
    return None if x is None else {k: v for k, v in x.raw.items() if k not in ("quoteId", "expiresAt", "blockTime", "gramUsd")}


class _Closed(Exception):
    pass


class _Ends(Exception):
    """what ends a watch and belongs to its loop: a mistake in one of the caller's own functions, or a last word that nobody else would hear. (Wrapped, so that an ``OSError`` of the caller's is not taken for a lost
    socket)"""

    def __init__(self, why: BaseException) -> None:
        super().__init__(why)
        self.why = why


class _Socket:
    """just enough of a WebSocket (RFC 6455) for text messages both ways"""

    def __init__(self, r: asyncio.StreamReader, w: asyncio.StreamWriter) -> None:
        self._r, self._w = r, w

    @classmethod
    async def open(cls, url: str, headers: "dict[str, str]", timeout: float) -> "_Socket":
        u = urlsplit(url)
        host, secure = u.hostname or "", u.scheme == "wss"
        port = u.port or (443 if secure else 80)
        r, w = await asyncio.wait_for(asyncio.open_connection(host, port, ssl=ssl.create_default_context() if secure else None, server_hostname=host if secure else None), timeout)
        try:
            key = base64.b64encode(os.urandom(16)).decode()
            lines = [f"GET {u.path or '/'} HTTP/1.1", f"Host: {host}{'' if u.port is None else f':{port}'}", "Upgrade: websocket", "Connection: Upgrade", f"Sec-WebSocket-Key: {key}", "Sec-WebSocket-Version: 13", *(f"{k}: {v}" for k, v in headers.items())]
            w.write(("\r\n".join(lines) + "\r\n\r\n").encode())
            head = (await asyncio.wait_for(r.readuntil(b"\r\n\r\n"), timeout)).decode("latin-1").split("\r\n")
            got = {k.strip().lower(): v.strip() for k, _, v in (x.partition(":") for x in head[1:])}
            want = base64.b64encode(hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()  # noqa: S324 (the protocol's own)
            if " 101 " not in head[0] + " " or got.get("sec-websocket-accept") != want:
                raise ConnectionError(f"no stream: {head[0][:60]}")
            return cls(r, w)
        except BaseException:
            w.close()
            raise

    async def _frame(self, op: int, data: bytes) -> None:
        mask, n = os.urandom(4), len(data)
        size = bytes((0x80 | n,)) if n < 126 else bytes((0xFE,)) + n.to_bytes(2, "big") if n < 65_536 else bytes((0xFF,)) + n.to_bytes(8, "big")
        self._w.write(bytes((0x80 | op,)) + size + mask + bytes(b ^ mask[i & 3] for i, b in enumerate(data)))
        await self._w.drain()

    async def send(self, text: str) -> None:
        await self._frame(1, text.encode())

    async def read(self) -> str:
        """the next text message; pings are answered on the way"""
        parts = b""
        while True:
            a, b = await self._r.readexactly(2)
            op, n = a & 15, b & 127
            if n > 125:
                n = int.from_bytes(await self._r.readexactly(2 if n == 126 else 8), "big")
            if b & 0x80 or a & 0x70 or n > 4_000_000:
                raise _Closed("a frame of another form")
            data = await self._r.readexactly(n)
            if op == 8:
                raise _Closed("closed")
            if op == 9:
                await self._frame(10, data)
            elif op in (0, 1):
                parts += data
                if a & 0x80:
                    return parts.decode()

    async def close(self) -> None:
        try:
            await asyncio.wait_for(self._frame(8, (1000).to_bytes(2, "big")), 1)
        except Exception:  # noqa: BLE001, S110 (gone already)
            pass
        self._w.close()


class Watch:
    """An async iterator of ``LiveQuote``; a slow reader gets the newest, not a backlog. Whatever ends it besides ``close()``, a mistake in your own ``on_error`` most of all, is raised out of the loop."""

    def __init__(self, shot: AsyncOneShot, trade: "dict[str, Any]", on_still: Optional[Callable[[Optional[int]], Any]], on_error: Optional[Callable[[OneShotError, Optional[float]], Any]], every: float, silence: float) -> None:
        self._shot, self._p, self._still, self._error, self._every, self._silence = shot, trade, on_still, on_error, every, silence
        self._id = self._n = 0
        self._last: Optional[LiveQuote] = None
        #: the newest one, not read yet; set when there is one, or none will come any more
        self._newest: Optional[LiveQuote] = None
        self._news = asyncio.Event()
        self._changed = asyncio.Event()
        self._socket: Optional[_Socket] = None
        self._task: "Optional[asyncio.Task[None]]" = None
        self._over = False
        #: what ended it, when that was not ``close()``, and whether the loop has heard it
        self._failure: Optional[BaseException] = None
        self._told = False
        #: the answer to this trade stays as it is (an unknown coin, an amount too small): the service says nothing more about it, and nothing is asked again before ``update``
        self._final = False

    @property
    def live(self) -> bool:
        """whether the quotes come from a socket now"""
        return self._socket is not None and not self._over

    def update(self, **trade: Any) -> None:
        """``from_``, ``to``, ``amount``, ``slippage_bps``, ``wallet``, ``max_messages``, ``exclude``, ``direct``. A trade that cannot be one is raised, and nothing is changed; after ``close()`` it raises ``closed``"""
        strange = set(trade) - set(self._p)
        if strange:
            raise TypeError(f"update() knows no {', '.join(sorted(strange))}")
        if self._over:
            raise OneShotError("closed", "this watch is over: start another one") from self._failure
        self._p = _trade({**self._p, **trade})
        self._id, self._n, self._last, self._newest, self._final = self._id + 1, 0, None, None, False
        self._changed.set()

    async def close(self) -> None:
        self._end(None)
        if self._task and self._task is not asyncio.current_task():
            self._task.cancel()
            await asyncio.wait({self._task})

    def _end(self, why: Optional[BaseException]) -> None:
        """the end; whoever waits is let go"""
        if self._over:
            return
        self._over, self._failure, self._newest = True, why, None
        self._news.set()
        self._changed.set()

    def __aiter__(self) -> "AsyncIterator[LiveQuote]":
        return self

    async def __anext__(self) -> LiveQuote:
        if self._task is None and not self._over:
            self._task = asyncio.ensure_future(self._live())
        while self._newest is None and not self._over:
            self._news.clear()
            await self._news.wait()
        x, self._newest = self._newest, None
        if x is not None:
            return x
        if self._failure is not None and not self._told:
            self._told = True
            raise self._failure
        raise StopAsyncIteration

    async def __aenter__(self) -> "Watch":
        return self

    async def __aexit__(self, *_: Any) -> None:
        await self.close()

    async def _call(self, f: "Optional[Callable[..., Any]]", *args: Any) -> None:
        """one of the caller's own functions, plain or a coroutine"""
        try:
            said = f(*args) if f and not self._over else None
            if inspect.isawaitable(said):
                await said
        except Exception as e:  # noqa: BLE001
            raise _Ends(e) from e

    async def _tell(self, e: OneShotError, again: Optional[float]) -> None:
        if not self._error and self._final:
            raise _Ends(e)  # (nobody else would hear it: the loop does)
        await self._call(self._error, e, again)

    async def _live(self) -> None:
        """the whole life of it: no end of it goes by without a word"""
        try:
            await self._run()
        except _Ends as e:
            self._end(e.why)
        except asyncio.CancelledError:
            self._end(None)
            raise
        except BaseException as e:  # noqa: BLE001
            self._end(e)
            if not isinstance(e, Exception):
                raise

    async def _run(self) -> None:
        wait, core = 1.0, self._shot._core
        url, headers = core.base.replace("http", "ws", 1) + "/v1/stream", {"Authorization": f"Bearer {core._key}"} if core._key else {}
        while not self._over:
            bye = ""
            try:
                self._socket = await _Socket.open(url, headers, core.timeout)
                wait = 1.0
                bye = await self._listen(self._socket)
            except (OSError, EOFError, ssl.SSLError, asyncio.TimeoutError, asyncio.IncompleteReadError, _Closed, ValueError):
                pass
            finally:
                s, self._socket = self._socket, None
                if s:
                    await s.close()
            # (the quotes go on by plain requests until the next socket is there)
            rest = 1 + 2 * random.random() if bye == "restart" else wait * (1 + random.random())  # noqa: S311
            wait = min(wait * 2, 30.0)
            await self._poll(time.monotonic() + rest)

    async def _ask(self, s: _Socket) -> None:
        self._changed.clear()
        self._final = False
        p = self._p
        m = {"type": "watch", "id": self._id, "from": p["from_"], "to": p["to"], "amount": p["amount"], "slippageBps": p["slippage_bps"] or 100, "maxMessages": p["max_messages"] or 4}
        m.update({k: v for k, v in (("exclude", list(p["exclude"] or ())), ("direct", p["direct"]), ("wallet", p["wallet"])) if v})
        await s.send(json.dumps(m, separators=(",", ":")))

    async def _listen(self, s: _Socket) -> str:
        """until the socket ends; what the server said when it closed"""
        bye = ""
        await self._ask(s)
        reading: "asyncio.Future[str]" = asyncio.ensure_future(s.read())
        changed: "asyncio.Future[bool]" = asyncio.ensure_future(self._changed.wait())
        try:
            while not self._over:
                # (the service speaks every three seconds: when it says nothing for ten, something is wrong, and it is asked by plain requests again)
                both: "set[asyncio.Future[Any]]" = {reading, changed}
                done, _ = await asyncio.wait(both, timeout=None if self._final else self._silence, return_when=asyncio.FIRST_COMPLETED)
                if not done:
                    return bye
                if self._over:
                    break
                if changed in done:
                    await self._ask(s)
                    changed = asyncio.ensure_future(self._changed.wait())
                if reading in done:
                    try:
                        text = reading.result()
                    except (OSError, EOFError, _Closed, asyncio.IncompleteReadError):
                        return bye
                    bye = await self._hear(text) or bye
                    reading = asyncio.ensure_future(s.read())
            return bye
        finally:
            reading.cancel()
            changed.cancel()

    async def _hear(self, text: str) -> str:
        try:
            x = json.loads(text)
        except (ValueError, RecursionError):
            return ""
        if not isinstance(x, dict):
            return ""
        if x.get("type") == "bye":
            return x["reason"] if isinstance(x.get("reason"), str) else ""
        if x.get("id") != self._id:
            return ""
        if x.get("type") == "quote":
            try:
                q, v = from_wire(Quote, x.get("quote")), from_wire(Venues, x["venues"]) if x.get("venues") else None
            except ValueError as e:
                await self._tell(OneShotError("bad_response", f"an answer that is not the API's: {e}"), None)
                return ""
            self._final = False
            await self._quote(q, v, _or(dict, x.get("book")))
        elif x.get("type") == "still":
            await self._call(self._still, _or(int, x.get("blockTime")))
        elif x.get("type") == "error" and isinstance(x.get("error"), dict):
            said, again = x["error"], _or(float, x.get("retryAfterMs"))
            self._final = "retryAfterMs" in x and x["retryAfterMs"] is None
            await self._tell(OneShotError(_or(str, said.get("code"), "internal"), _or(str, said.get("message"), ""), details=_or(dict, said.get("details")), request_id=_or(str, said.get("requestId"))), None if again is None else again / 1000)
        return ""

    async def _quote(self, q: Quote, v: Optional[Venues], book: Optional[dict[str, Any]]) -> None:
        p = self._p
        other = _unlike(q, p["from_"], p["to"], int(p["amount"]), p["slippage_bps"], p["wallet"])
        if other:
            await self._tell(OneShotError("bad_response", f"the quote is not the one asked for: {other}", details={"quote": q}), None)
            return
        # (news is another number, or a last quote that is about to end, as the stream has it; else the last one still holds)
        last = self._last
        if last and last.quote.expires_at - time.time() > 12 and _numbers(q) == _numbers(last.quote) and (v is None or _numbers(v) == _numbers(last.venues)):
            await self._call(self._still, q.block_time)
            return
        self._n += 1
        self._last = self._newest = LiveQuote(q, v, book, self._n)
        self._news.set()

    async def _poll(self, until: float) -> None:
        while not self._over:
            mine, rest = self._id, self._every
            self._changed.clear()
            try:
                if not self._final:
                    q = await self._shot.quote(**self._p)
                    if mine == self._id:
                        await self._quote(q, None, None)
            except OneShotError as e:
                if mine == self._id:
                    rest = max(rest, e.retry_after or 0) if e.retryable else rest
                    self._final = not e.retryable and e.status >= 400
                    await self._tell(e, rest if e.retryable else None)
            left = until - time.monotonic()
            if left <= 0:
                return
            try:
                await asyncio.wait_for(self._changed.wait(), left if self._final else min(rest, left))
            except asyncio.TimeoutError:
                if time.monotonic() >= until:
                    return


def _trade(p: "dict[str, Any]") -> "dict[str, Any]":
    """a trade that may be asked for: GRAM under its own name, the amount a whole number above zero, the wallet, if there is one, a wallet"""
    return {**p, "from_": asset_of(p["from_"]), "to": asset_of(p["to"]), "amount": amount_text(p["amount"]), "wallet": None if p["wallet"] is None else _wallet(p["wallet"])}


def watch(shot: AsyncOneShot, from_: str, to: str, amount: Union[int, str], *, wallet: Optional[str] = None, slippage_bps: Optional[int] = None, max_messages: Optional[int] = None, exclude: Any = None, direct: bool = False,
          on_still: Optional[Callable[[Optional[int]], Any]] = None, on_error: Optional[Callable[[OneShotError, Optional[float]], Any]] = None, every: float = 10.0, silence: float = 10.0) -> Watch:  # fmt: skip
    """``on_error(error, again)``: what the service refuses, and what it lost. ``again`` seconds, or None when the answer stays so for this trade (a key that is off, an unknown coin, an amount too small): nothing is
    asked again then before ``update``. Without ``on_error`` such a last word is raised out of the loop, for nobody else would hear it. ``on_still(block_time)``: nothing changed, the last quote is what the chain
    gives at this block too. ``every``: how often to ask while there is no socket. ``silence``: how long the service may say nothing before it is asked by plain requests again."""
    if not isinstance(shot, AsyncOneShot):
        raise TypeError("watch() lives under asyncio: give it an AsyncOneShot")
    return Watch(shot, _trade({"from_": from_, "to": to, "amount": amount, "slippage_bps": slippage_bps, "wallet": wallet, "max_messages": max_messages, "exclude": exclude, "direct": direct}), on_still, on_error, every, silence)
