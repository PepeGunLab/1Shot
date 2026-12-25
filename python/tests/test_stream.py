"""The stream against a WebSocket server of a few lines on this machine, and, with a door (ONESHOT_DOOR), against the service's own."""

import asyncio
import base64
import hashlib
import json
import os
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from test_client import KEY, SWAP, Server, quote, refuse  # noqa: E402

from pepegun_oneshot import GRAM, AsyncOneShot, OneShot, OneShotError, explain, parse_gram  # noqa: E402
from pepegun_oneshot.stream import watch  # noqa: E402

D = json.loads(os.environ.get("ONESHOT_DOOR") or "{}")
TRADE = {k: v for k, v in SWAP.items() if k != "max_messages"}


async def serve(story):
    """story(send, read, n): what the server says on its n-th socket; returns to hang up"""
    heads = []

    async def client(r, w):
        head = (await r.readuntil(b"\r\n\r\n")).decode()
        heads.append(head)
        key = next(x.split(": ")[1] for x in head.split("\r\n") if x.lower().startswith("sec-websocket-key"))
        accept = base64.b64encode(hashlib.sha1((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
        w.write(f"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: {accept}\r\n\r\n".encode())

        async def frame(op, data):
            n = len(data)
            w.write(bytes((0x80 | op,)) + (bytes((n,)) if n < 126 else b"\x7e" + n.to_bytes(2, "big")) + data)
            await w.drain()

        async def send(x):
            await frame(1, json.dumps(x).encode())

        async def read():
            while True:
                a, b = await r.readexactly(2)
                n = b & 127
                n = int.from_bytes(await r.readexactly(2), "big") if n == 126 else n
                assert b & 0x80, "a client's frame is masked"
                mask, data = await r.readexactly(4), await r.readexactly(n)
                data = bytes(c ^ mask[i & 3] for i, c in enumerate(data))
                if a & 15 == 1:
                    return json.loads(data)
                if a & 15 == 10:
                    return {"pong": data}
                if a & 15 == 8:
                    raise EOFError

        try:
            await story(send, read, len(heads), frame)
        except (EOFError, ConnectionError, asyncio.IncompleteReadError):
            pass
        finally:
            w.close()

    s = await asyncio.start_server(client, "127.0.0.1", 0)
    return s, f"http://127.0.0.1:{s.sockets[0].getsockname()[1]}", heads


def shot(url, server=None, key=KEY):
    async def send(q):
        return (server or Server())(q)

    return AsyncOneShot(key, base_url=url, transport=send, retries=0)


class TheStream(unittest.TestCase):
    def run_async(self, f):
        asyncio.run(asyncio.wait_for(f(), 15))

    def test_a_watch_an_update_and_what_does_not_belong(self):
        async def go():
            asked, errors, still = [], [], []

            async def story(send, read, n, frame):
                asked.append(await read())
                await send({"type": "quote", "id": 0, "n": 1, "quote": quote(quoteId="ws1")})
                await frame(9, b"are you there")
                asked.append(await read())
                asked.append(await read())
                await send({"type": "quote", "id": 0, "n": 2, "quote": quote(quoteId="old")})
                await send({"type": "quote", "id": 1, "n": 1, "quote": quote(quoteId="lie")})
                await send({"type": "still", "id": 1, "n": 1, "blockTime": 5})
                await send({"type": "error", "id": 1, "error": {"code": "no_market", "message": "x"}, "retryAfterMs": None})
                await send({"type": "quote", "id": 1, "n": 1, "quote": quote(quoteId="ws2", amountIn="77", raw="x" * 300)})
                await read()

            s, url, heads = await serve(story)
            w = watch(shot(url), **TRADE, on_error=lambda e, again: errors.append((e.code, again)), on_still=still.append)
            a = await w.__anext__()
            await asyncio.sleep(0.05)
            w.update(amount=77)
            b = await w.__anext__()
            self.assertTrue(w.live)
            self.assertEqual(("ws1", "ws2", 1), (a.quote.quote_id, b.quote.quote_id, b.n))
            self.assertEqual(([("bad_response", None), ("no_market", None)], [5]), (errors, still))
            self.assertEqual({"pong": b"are you there"}, asked[1])
            self.assertEqual((0, str(SWAP["amount"]), 1, "77", SWAP["to"]), (asked[0]["id"], asked[0]["amount"], asked[2]["id"], asked[2]["amount"], asked[2]["to"]))
            self.assertIn(f"Authorization: Bearer {KEY}", heads[0])
            with self.assertRaises(TypeError):
                w.update(amont=1)
            await w.close()
            with self.assertRaises(StopAsyncIteration):
                await w.__anext__()
            s.close()

        self.run_async(go)

    def test_lost_and_found(self):
        async def go():
            async def story(send, read, n, frame):
                await read()
                await send({"type": "quote", "id": 0, "n": 1, "quote": quote(quoteId=f"ws{n}")})
                if n == 1:
                    return
                await read()

            s, url, heads = await serve(story)
            got = []
            async with watch(shot(url, Server(quote=[quote(quoteId="http", amountOut="5")])), **TRADE) as w:
                async for x in w:
                    got.append(x.quote.quote_id)
                    if got[-1] == "ws2":
                        break
            self.assertEqual((["ws1", "http", "ws2"], 2), (got, len(heads)))
            s.close()

        self.run_async(go)

    def test_a_silent_service_and_a_final_answer(self):
        async def go():
            async def silent(send, read, n, frame):
                await read()
                await send({"type": "quote", "id": 0, "n": 1, "quote": quote(quoteId=f"ws{n}")})
                await read()

            s, url, heads = await serve(silent)
            got = []
            async with watch(shot(url, Server(quote=[quote(quoteId="http", amountOut="5")])), **TRADE, silence=0.1) as w:
                async for x in w:
                    got.append(x.quote.quote_id)
                    if len(got) == 3:
                        break
            self.assertEqual(["ws1", "http", "ws2"], got)
            s.close()

            async def final(send, read, n, frame):
                await read()
                await send({"type": "error", "id": 0, "error": {"code": "no_market", "message": "x"}, "retryAfterMs": None})
                await read()
                await send({"type": "quote", "id": 1, "n": 1, "quote": quote(quoteId="after", amountIn="77")})
                await read()

            s, url, heads = await serve(final)
            errors, plain = [], Server()
            async with watch(shot(url, plain), **TRADE, silence=0.05, on_error=lambda e, again: errors.append(e.code)) as w:
                first = asyncio.ensure_future(w.__anext__())
                await asyncio.sleep(0.4)
                self.assertEqual((["no_market"], [], 1, True), (errors, plain.asked, len(heads), w.live))
                w.update(amount=77)
                self.assertEqual("after", (await first).quote.quote_id)
            s.close()
            # … and without a socket: told once, asked again only for another trade
            errors, plain = [], Server(lambda a, n: refuse(422, "no_market") if n == 1 else quote(amountIn=a[2]["amount"]))
            async with watch(shot("http://127.0.0.1:9", plain), **TRADE, every=0.01, on_error=lambda e, again: errors.append((e.code, again))) as w:
                first = asyncio.ensure_future(w.__anext__())
                await asyncio.sleep(0.3)
                self.assertEqual(([("no_market", None)], 1), (errors, len(plain.asked)))
                w.update(amount=77)
                self.assertEqual(77, (await first).quote.amount_in)

        self.run_async(go)

    def test_a_trade_that_cannot_be_one(self):
        """a typed «0» is raised at whoever says it; nothing is changed, and the watch goes on with the last good trade"""

        async def go():
            asked = []

            async def story(send, read, n, frame):
                asked.append(await read())
                await send({"type": "quote", "id": 0, "n": 1, "quote": quote(quoteId="ws1")})
                asked.append(await read())
                await send({"type": "quote", "id": 1, "n": 1, "quote": quote(quoteId="ws2", amountIn="77")})
                await read()

            s, url, heads = await serve(story)
            for bad in ({"amount": parse_gram("0")}, {"amount": "1.5"}, {"wallet": ""}):
                with self.assertRaises(OneShotError) as c:
                    watch(shot(url), **{**TRADE, **bad})
                self.assertEqual(("invalid_request", next(iter(bad))), (c.exception.code, c.exception.details["field"]))
            w = watch(shot(url), **TRADE)
            self.assertEqual("ws1", (await w.__anext__()).quote.quote_id)
            for bad in ({"amount": parse_gram("0")}, {"wallet": "x"}):
                with self.assertRaises(OneShotError) as c:
                    w.update(**bad)
                self.assertEqual(next(iter(bad)), c.exception.details["field"])
            self.assertEqual((True, 1), (w.live, len(asked)))
            w.update(amount=77)
            self.assertEqual("ws2", (await w.__anext__()).quote.quote_id)
            await w.close()
            s.close()

        self.run_async(go)

    def test_after_close(self):
        """``live`` is false, ``update()`` says that it is closed, and whoever still reads is let go, however many there are"""

        async def go():
            async def story(send, read, n, frame):
                await read()
                await read()

            s, url, heads = await serve(story)
            w = watch(shot(url), **TRADE)
            readers = [asyncio.ensure_future(w.__anext__()) for _ in range(3)]
            while not w.live:
                await asyncio.sleep(0.005)
            closing = asyncio.ensure_future(w.close())
            await asyncio.sleep(0)
            for _ in range(2):  # (while it closes, and afterwards)
                with self.assertRaises(OneShotError) as c:
                    w.update(amount=77)
                self.assertEqual(("closed", False, ["Эта живая цена уже выключена."]), (c.exception.code, w.live, explain(c.exception, "ru")))
                await closing
            got = await asyncio.wait_for(asyncio.gather(*readers, return_exceptions=True), 2)
            self.assertEqual(["StopAsyncIteration"] * 3, [type(x).__name__ for x in got])
            async for _ in w:
                self.fail("closed, and it goes on")
            s.close()

        self.run_async(go)

    def test_whatever_ends_it_ends_the_loop(self):
        """a mistake in the caller's own function, plain or a coroutine, is raised out of the loop; without ``on_error`` the last word on a trade is, too"""

        class Mine(OSError):  # (an OSError: it must not be taken for a lost socket)
            pass

        def boom(*_):
            raise Mine("a mistake in my own function")

        async def aboom(*_):
            raise Mine("a mistake in my own coroutine")

        last = {"type": "error", "id": 0, "error": {"code": "no_market", "message": "x"}, "retryAfterMs": None}

        async def go():
            for what, o, end in ((last, {"on_error": boom}, Mine), (last, {"on_error": aboom}, Mine), ({"type": "still", "id": 0, "n": 1, "blockTime": 5}, {"on_still": boom}, Mine), (last, {}, OneShotError)):

                async def story(send, read, n, frame, what=what):
                    await read()
                    await send(what)
                    await read()

                s, url, heads = await serve(story)
                w = watch(shot(url), **TRADE, **o)

                async def loop(w=w):
                    async for _ in w:
                        pass

                with self.assertRaises(end) as c:
                    await asyncio.wait_for(loop(), 3)
                with self.assertRaises(OneShotError) as d:
                    w.update(amount=77)
                self.assertEqual(("closed", c.exception, False), (d.exception.code, d.exception.__cause__, w.live))
                with self.assertRaises(StopAsyncIteration):  # (told once)
                    await w.__anext__()
                s.close()
            # … and without a socket: a key that is off, a mistake in the caller's own metrics
            with self.assertRaises(OneShotError) as c:
                async for _ in watch(shot("http://127.0.0.1:9", Server(quote=[refuse(401, "unauthorized")])), **TRADE):
                    pass
            self.assertEqual("unauthorized", c.exception.code)

            async def send(q):
                return Server()(q)

            with self.assertRaises(Mine):
                async for _ in watch(AsyncOneShot(KEY, base_url="http://127.0.0.1:9", transport=send, on_response=boom), **TRADE):
                    pass

        self.run_async(go)

    def test_closed_by_its_own_function(self):
        async def go():
            async def story(send, read, n, frame):
                await read()
                await send({"type": "error", "id": 0, "error": {"code": "no_market", "message": "x"}, "retryAfterMs": None})
                await read()

            s, url, heads = await serve(story)
            w = watch(shot(url), **TRADE, on_error=lambda e, again: w.close())

            async def loop():
                return [x async for x in w]

            self.assertEqual([], await asyncio.wait_for(loop(), 3))
            s.close()

        self.run_async(go)

    def test_no_socket_at_all(self):
        async def go():
            n = 0

            def f(a, k):
                return quote(quoteId=f"p{k}")

            got = []
            async with watch(shot("http://127.0.0.1:9", Server(f)), **TRADE, every=0.01) as w:
                async for x in w:
                    got.append(x.quote.quote_id)
                    n += 1
                    if n == 3:
                        self.assertFalse(w.live)
                        break
            self.assertEqual("p1", got[0])
            self.assertEqual(3, len(set(got)))

        self.run_async(go)

    def test_only_under_asyncio(self):
        with self.assertRaises(TypeError):
            watch(OneShot(), GRAM, SWAP["to"], 5)  # type: ignore[arg-type]

    @unittest.skipUnless(D, "no door: set ONESHOT_DOOR")
    def test_the_services_own_stream(self):
        async def go():
            async with watch(AsyncOneShot(D["key"], base_url=D["url"]), GRAM, D["coin"], 10**10) as w:
                a = await w.__anext__()
                self.assertTrue(w.live)
                self.assertEqual((10**10, 6), (a.quote.amount_in, len(a.venues.venues)))
                w.update(amount=2 * 10**10)
                self.assertEqual(2 * 10**10, (await w.__anext__()).quote.amount_in)

        self.run_async(go)


if __name__ == "__main__":
    unittest.main()
