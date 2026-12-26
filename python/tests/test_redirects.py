"""A key goes to the address it was given for, and nowhere else: real servers on this machine answer with a redirect, and the one they point to writes down whoever comes. Every transport that is installed."""

import asyncio
import http.server
import importlib.util
import json
import sys
import threading
import unittest
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from test_ton import W, signer  # noqa: E402

from pepegun_oneshot import GRAM, AsyncOneShot, OneShot, OneShotError  # noqa: E402
from pepegun_oneshot import transports as t  # noqa: E402
from pepegun_oneshot.stream import watch  # noqa: E402
from pepegun_oneshot.ton import KeyWallet  # noqa: E402
from pepegun_oneshot.verify import tonapi_reads, toncenter_reads  # noqa: E402

KEY, COIN, ME = "p1s_sk_" + "S" * 43, "0:" + "22" * 32, "0:" + "11" * 32
CODES = (300, 301, 302, 303, 307, 308)


class Server(http.server.ThreadingHTTPServer):
    """answers everybody alike, and keeps what it was sent"""

    daemon_threads = True

    def __init__(self, answer):
        self.asked = asked = []

        class Handler(http.server.BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def do_GET(self):
                n = int(self.headers.get("content-length") or 0)
                asked.append((self.command, self.path, {k.lower(): v for k, v in self.headers.items()}, self.rfile.read(n)))
                status, headers, body = answer(self.path)
                self.send_response(status)
                for k, v in {**headers, "content-length": str(len(body))}.items():
                    self.send_header(k, v)
                self.end_headers()
                self.wfile.write(body)

            do_POST = do_GET

            def log_message(self, *_):
                pass

        super().__init__(("127.0.0.1", 0), Handler)
        threading.Thread(target=self.serve_forever, args=(0.02,), daemon=True).start()
        self.at = f"http://127.0.0.1:{self.server_address[1]}"


class Redirects(unittest.TestCase):
    def setUp(self):
        self.status = 302
        self.far = Server(lambda _p: (200, {"content-type": "application/json"}, b'{"ok": true, "tokens": [], "status": "success", "final": true, "result": {}}'))
        self.where = lambda _p: self.far.at + "/taken"
        self.near = Server(lambda p: (self.status, {"location": self.where(p)}, b'{"tokens": []}'))

    def tearDown(self):
        for s in (self.near, self.far):
            s.shutdown()
            s.server_close()

    def refused(self, f):
        """none of them goes there, and it is said in words, once"""
        for self.status in CODES:
            self.near.asked.clear()
            with self.assertRaises(OneShotError) as c:
                f()
            e = c.exception
            self.assertEqual(("bad_response", self.status, False, 1), (e.code, e.status, e.retryable, len(self.near.asked)))
            self.assertIn(f"a redirect to {self.far.at}, and none is followed", e.message)
            self.assertEqual(f"Bearer {KEY}", self.near.asked[0][2]["authorization"])
            self.assertNotIn("SSSS", repr(e) + e.message)
        self.assertEqual([], self.far.asked)

    def both(self, shot):
        self.refused(shot.tokens)
        self.refused(lambda: shot.track("t1.x"))

    def aboth(self, make):
        """``make``: what gives a transport under asyncio, and closes it"""

        def one(f):
            async def go():
                async with make() as send:
                    await f(AsyncOneShot(KEY, base_url=self.near.at, transport=send))

            return lambda: asyncio.run(go())

        self.refused(one(lambda s: s.tokens()))
        self.refused(one(lambda s: s.track("t1.x")))

    def test_the_standard_library(self):
        self.both(OneShot(KEY, base_url=self.near.at))

        async def go():
            await AsyncOneShot(KEY, base_url=self.near.at).tokens()

        self.refused(lambda: asyncio.run(go()))

    def test_with_an_opener_the_program_has_installed(self):
        """its handlers are used, but for the one that follows; for the program itself nothing is changed"""
        heard = []

        class Mine(urllib.request.BaseHandler):
            def http_request(self, r):
                heard.append(r.full_url)
                r.add_unredirected_header("x-mine", "1")
                return r

        before = urllib.request._opener
        own = urllib.request.build_opener(Mine, urllib.request.HTTPCookieProcessor())
        try:
            urllib.request.install_opener(own)
            self.both(OneShot(KEY, base_url=self.near.at))
            self.assertEqual("1", self.near.asked[-1][2]["x-mine"])
            self.assertEqual(2 * len(CODES), len(heard))
            self.assertIs(own, urllib.request._opener)
            self.assertTrue(all(h.parent is own for h in own.handlers))
            self.status = 302
            with urllib.request.urlopen(self.near.at) as a:  # (the program's own requests go where they went before)
                self.assertTrue(a.url.endswith("/taken"))
            self.assertEqual(1, len(self.far.asked))
        finally:
            urllib.request.install_opener(before)

    def test_nothing_is_installed_for_the_program(self):
        before = urllib.request._opener
        try:
            urllib.request.install_opener(None)
            t._opener = None
            with self.assertRaises(OneShotError):
                OneShot(KEY, base_url=self.near.at).tokens()
            self.assertIsNone(urllib.request._opener)
        finally:
            urllib.request.install_opener(before)

    def test_a_proxy_of_the_program(self):
        """what goes through a proxy goes through it here too, and is not followed there either"""
        before = urllib.request._opener
        try:
            urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({"http": self.near.at})))
            with self.assertRaises(OneShotError) as c:
                OneShot(KEY, base_url="http://api.example.test").tokens()
            self.assertEqual(("bad_response", 302, "http://api.example.test/v1/tokens"), (c.exception.code, c.exception.status, self.near.asked[0][1]))
            self.assertEqual([], self.far.asked)
        finally:
            urllib.request.install_opener(before)

    @unittest.skipUnless(importlib.util.find_spec("requests"), "requests is not here")
    def test_requests(self):
        import requests

        with requests.Session() as s:
            self.both(OneShot(KEY, base_url=self.near.at, transport=t.requests_transport(s)))

    @unittest.skipUnless(importlib.util.find_spec("httpx"), "httpx is not here")
    def test_httpx(self):
        import contextlib

        import httpx

        with httpx.Client(follow_redirects=True) as c:
            self.both(OneShot(KEY, base_url=self.near.at, transport=t.httpx_transport(c)))

        @contextlib.asynccontextmanager
        async def make():
            async with httpx.AsyncClient(follow_redirects=True) as c:
                yield t.httpx_transport(c)

        self.aboth(make)

    @unittest.skipUnless(importlib.util.find_spec("aiohttp"), "aiohttp is not here")
    def test_aiohttp(self):
        import contextlib

        import aiohttp

        @contextlib.asynccontextmanager
        async def make():
            async with aiohttp.ClientSession() as s:
                yield t.aiohttp_transport(s)

        self.aboth(make)

    def test_to_the_same_server_and_to_a_path(self):
        shot = OneShot(KEY, base_url=self.near.at)
        for where in (lambda p: self.near.at + p + "?again", lambda p: "/elsewhere", lambda p: "ftp://x.test/"):
            self.where = where
            self.near.asked.clear()
            with self.assertRaises(OneShotError) as c:
                shot.tokens()
            self.assertEqual(("bad_response", 1), (c.exception.code, len(self.near.asked)))
            self.assertRegex(c.exception.message, "a redirect( to http://127.0.0.1:[0-9]+)?, and none is followed")

    def test_the_readers_of_the_chain(self):
        from pepegun_oneshot._flow import Driver

        for reads, key in ((toncenter_reads("toncenter-secret", endpoint=self.near.at + "/api/v2/jsonRPC"), "x-api-key"), (tonapi_reads("tonapi-secret", endpoint=self.near.at), "authorization")):
            for self.status in CODES:
                for what, args in (("account", (COIN,)), ("wallet_of", (COIN, ME)), ("held", (ME,))):
                    self.near.asked.clear()
                    with self.assertRaisesRegex(Exception, "a redirect, and none is followed"):
                        Driver(t.urllib_transport).run(reads.flow(what, *args))
                    self.assertIn("secret", self.near.asked[0][2][key])
        self.assertEqual([], self.far.asked)

    @unittest.skipUnless(W, "sdk/vectors is not here")
    def test_the_wallet(self):
        w = KeyWallet(signer=signer(bytes.fromhex(W["seed"])), toncenter_key="toncenter-secret", endpoint=self.near.at + "/api/v2/jsonRPC")
        w._plain.sleep = lambda s: None
        with self.assertRaises(OneShotError) as c:
            w.sign({**W["signed"][0]["transaction"], "from": w.address, "validUntil": 4_000_000_000})
        self.assertEqual("network_error", c.exception.code)
        self.assertIn("a redirect, and none is followed", c.exception.message)
        self.assertEqual(("toncenter-secret", []), (self.near.asked[0][2]["x-api-key"], self.far.asked))

    def test_the_stream(self):
        """neither its socket nor the plain requests beside it"""
        told = []

        async def go():
            async with watch(AsyncOneShot(KEY, base_url=self.near.at), GRAM, COIN, 10**9, on_error=lambda e, again: told.append(e), every=0.02) as w:
                loop = asyncio.ensure_future(w.__anext__())
                for _ in range(200):
                    if told:
                        break
                    await asyncio.sleep(0.02)
                loop.cancel()

        asyncio.run(go())
        self.assertEqual("bad_response", told[0].code)
        self.assertTrue(any(a[2].get("upgrade") == "websocket" and a[2]["authorization"] == f"Bearer {KEY}" for a in self.near.asked), [a[1] for a in self.near.asked])
        self.assertEqual([], self.far.asked)


if __name__ == "__main__":
    unittest.main()
