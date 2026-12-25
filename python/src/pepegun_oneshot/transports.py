"""How requests travel. The default needs nothing installed; a program that already has an ``httpx``, ``aiohttp`` or ``requests`` session gives it to the client instead:

    OneShot(transport=requests_transport(session))
    AsyncOneShot(transport=aiohttp_transport(session))
"""

from __future__ import annotations

import asyncio
import concurrent.futures
import threading
import urllib.error
import urllib.request
from typing import Any

from ._flow import Answer, AsyncTransport, Http, Transport


def _lower(headers: Any) -> "dict[str, str]":
    return {str(k).lower(): str(v) for k, v in headers.items()}


_first = threading.Lock()


def urllib_transport(request: Http) -> Answer:
    """the standard library's own"""
    if getattr(urllib.request, "_opener", True) is None:
        with _first:  # (the first call looks up this machine's proxies; sixty threads doing it at once took four seconds on a Mac)
            if getattr(urllib.request, "_opener", True) is None:
                urllib.request.install_opener(urllib.request.build_opener())
    r = urllib.request.Request(request.url, data=request.body.encode() if request.body is not None else None, headers=dict(request.headers), method=request.method)
    try:
        with urllib.request.urlopen(r, timeout=request.timeout) as a:  # noqa: S310 (the address is the client's own)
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
        r = session.request(q.method, q.url, headers=dict(q.headers), data=q.body.encode() if q.body is not None else None, timeout=q.timeout)
        return Answer(r.status_code, _lower(r.headers), r.text)

    return send


def httpx_transport(client: Any) -> Any:
    """an ``httpx.Client`` for ``OneShot``, an ``httpx.AsyncClient`` for ``AsyncOneShot``"""

    def kw(q: Http) -> "dict[str, Any]":
        return {"headers": dict(q.headers), "content": q.body.encode() if q.body is not None else None, "timeout": q.timeout}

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

        async with session.request(q.method, q.url, headers=dict(q.headers), data=q.body.encode() if q.body is not None else None, timeout=aiohttp.ClientTimeout(total=q.timeout)) as r:
            return Answer(r.status, _lower(r.headers), await r.text())

    return send
