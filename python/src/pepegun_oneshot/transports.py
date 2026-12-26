"""How requests travel. The default needs nothing installed; a program that already has an ``httpx``, ``aiohttp`` or ``requests`` session gives it to the client instead:

    OneShot(transport=requests_transport(session))
    AsyncOneShot(transport=aiohttp_transport(session))

None of them follows a redirect, whatever the session does otherwise: a key goes to the address it was given for, and nowhere else. A transport of your own has to keep to that too, and give the answer back as it came.
"""

from __future__ import annotations

import asyncio
import concurrent.futures
import copy
import threading
import urllib.error
import urllib.request
from typing import Any, Optional

from ._flow import Answer, AsyncTransport, Http, Transport


def _lower(headers: Any) -> "dict[str, str]":
    return {str(k).lower(): str(v) for k, v in headers.items()}


_REDIRECTS = [f"http_error_{n}" for n in (301, 302, 303, 307, 308)]
_first = threading.Lock()
#: … and the opener of the program's own it was made after
_opener: "Optional[tuple[Any, urllib.request.OpenerDirector]]" = None


class _Staying(urllib.request.HTTPRedirectHandler):
    """a redirect is an answer like any other"""

    def redirect_request(self, *_: Any, **__: Any) -> None:
        return None


def _opened() -> urllib.request.OpenerDirector:
    """An opener that follows no redirect: with what this program has installed for itself (its proxies, its certificates), or the standard library's own. Nothing is installed for the program."""
    global _opener
    own, known = getattr(urllib.request, "_opener", None), _opener
    if known is None or known[0] is not own:
        with _first:  # (the first one looks up this machine's proxies; sixty threads doing it at once took four seconds on a Mac)
            known = _opener
            if known is None or known[0] is not own:
                known = _opener = (own, _after(own) if own else urllib.request.build_opener(_Staying))
    return known[1]


def _after(own: urllib.request.OpenerDirector) -> urllib.request.OpenerDirector:
    """the same with copies of its handlers (each of them knows its opener), but for the one that follows"""
    o = urllib.request.OpenerDirector()
    o.addheaders = list(own.addheaders)
    for h in own.handlers:  # type: ignore[attr-defined]
        if not any(hasattr(h, x) for x in _REDIRECTS):
            x = copy.copy(h)
            if isinstance(x, urllib.request.ProxyHandler):
                urllib.request.ProxyHandler.__init__(x, vars(h)["proxies"])  # (what it calls is bound to the one it was copied from)
            o.add_handler(x)
    o.add_handler(_Staying())
    return o


def urllib_transport(request: Http) -> Answer:
    """the standard library's own"""
    r = urllib.request.Request(request.url, data=request.body.encode() if request.body is not None else None, headers=dict(request.headers), method=request.method)
    try:
        with _opened().open(r, timeout=request.timeout) as a:
            return Answer(a.status, _lower(a.headers), a.read().decode("utf-8", "replace"))
    except urllib.error.HTTPError as e:
        with e:
            return Answer(e.code, _lower(e.headers or {}), e.read().decode("utf-8", "replace"))


_threads: "list[concurrent.futures.ThreadPoolExecutor]" = []


async def thread_transport(request: Http) -> Answer:
    """the same in threads, sixty-four at once: asyncio without a dependency. A bot with many people at once is better served by ``aiohttp_transport``, which keeps its connections open"""
    if not _threads:
        _threads.append(concurrent.futures.ThreadPoolExecutor(64, "oneshot"))
    return await asyncio.get_running_loop().run_in_executor(_threads[0], urllib_transport, request)


def requests_transport(session: Any) -> Transport:
    def send(q: Http) -> Answer:
        r = session.request(q.method, q.url, headers=dict(q.headers), data=q.body.encode() if q.body is not None else None, timeout=q.timeout, allow_redirects=False)
        return Answer(r.status_code, _lower(r.headers), r.text)

    return send


def httpx_transport(client: Any) -> Any:
    """an ``httpx.Client`` for ``OneShot``, an ``httpx.AsyncClient`` for ``AsyncOneShot``"""

    def kw(q: Http) -> "dict[str, Any]":
        return {"headers": dict(q.headers), "content": q.body.encode() if q.body is not None else None, "timeout": q.timeout, "follow_redirects": False}

    if type(client).__name__ == "AsyncClient" or hasattr(client, "aclose"):

        async def asend(q: Http) -> Answer:
            r = await client.request(q.method, q.url, **kw(q))
            return Answer(r.status_code, _lower(r.headers), r.text)

        return asend

    def send(q: Http) -> Answer:
        r = client.request(q.method, q.url, **kw(q))
        return Answer(r.status_code, _lower(r.headers), r.text)

    return send


def aiohttp_transport(session: Any) -> AsyncTransport:
    async def send(q: Http) -> Answer:
        import aiohttp

        async with session.request(q.method, q.url, headers=dict(q.headers), data=q.body.encode() if q.body is not None else None, timeout=aiohttp.ClientTimeout(total=q.timeout), allow_redirects=False) as r:
            return Answer(r.status, _lower(r.headers), await r.text())

    return send
