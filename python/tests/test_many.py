"""Many at once: the requests of one class stand in one line and wait for each other. First the line by itself, on a clock of our own, then a made-up service with the limits of a free key, by its own rule
(rateLimit.ts): so many a second, so many in a row, one quote or build worked on at a time. Plain threads and asyncio alike."""

import asyncio
import concurrent.futures
import json
import sys
import threading
import time
import unittest
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src"))
sys.path.insert(0, str(ROOT / "tests"))

from test_client import ME, SWAP, Server, build, quote, refuse, track  # noqa: E402

from pepegun_oneshot import GRAM, AsyncOneShot, OneShot, OneShotError  # noqa: E402
from pepegun_oneshot._flow import Answer  # noqa: E402
from pepegun_oneshot._line import Line, Room  # noqa: E402


class TheLine(unittest.TestCase):
    def test_one_after_another(self):
        x = Line(Room())
        me = [x.join() for _ in range(10)]
        gone = [x.go(m, 0) for m in me[:5]]
        # five were counted, their answers come back in another order
        x.back(gone[4])
        x.hear(gone[4], 5, 0, 3, 0.1)
        x.back(gone[0])
        x.hear(gone[0], 5, 4, 1, 0.11)  # (an older word: it says nothing new)
        self.assertIsNone(x.go(me[5], 0.2))
        self.assertAlmostEqual(0.5, x.due(me[5], 0.2))  # (3 s for five places: one every 0.6 s)
        self.assertAlmostEqual(1.7, x.due(me[7], 0.2))
        self.assertIsNone(x.go(me[6], 0.8))
        n = x.go(me[5], 0.71)
        x.back(n)
        x.refused(0.75, 1)
        x.rejoin(me[5])
        self.assertAlmostEqual(1, x.due(me[5], 0.75))
        self.assertEqual((None, None), (x.go(me[6], 5), x.go(me[5], 1.7)))  # (the one that was refused goes first, when the line moves again)
        self.assertIsNotNone(x.go(me[5], 1.76))

    def test_too_much_at_once(self):
        room = Room()
        a, b = Line(room), Line(room)
        x, y = [a.join() for _ in range(3)], b.join()
        gone = [a.go(m, 0) for m in x]
        for n in (gone[2], gone[1]):
            a.back(n)
            room.busy(0)
        self.assertIsNone(b.go(y, 1))  # (quotes and builds are worked on in the same few places)
        a.back(gone[0])
        self.assertIsNotNone(b.go(y, 2))
        a.rejoin(x[1])
        self.assertIsNone(a.go(x[1], 3))
        self.assertIsNotNone(a.go(x[1], 61))  # (forgotten after a minute)


class FreeKey:
    """2 prices a second and 5 in a row, 1 build and 2, 1 look at the end and 4; one quote or build worked on at a time, and it takes a moment"""

    RATES = {"quote": (2, 5), "build": (1, 2), "track": (1, 4)}

    def __init__(self):
        self.lock, self.left, self.busy, self.answers = threading.Lock(), {}, Counter(), Counter()

    def begin(self, q):
        kind = q.url.partition("?")[0].rsplit("/", 1)[1]
        (rps, burst), room, now = self.RATES[kind], "small" if kind == "track" else "plans", time.monotonic()
        with self.lock:
            left, at = self.left.get(kind, (burst, now))
            left = min(burst, left + (now - at) * rps)
            code = "rate_limited" if left < 1 else "unavailable" if self.busy[room] else None
            left -= left >= 1
            self.left[kind] = left, now
            self.busy[room] += code is None
            self.answers[f"{kind} {'ok' if code is None else code}"] += 1
        heads = {"ratelimit-limit": str(burst), "ratelimit-remaining": str(int(left)), "ratelimit-reset": str(int((burst - left) / rps + 0.999)), "retry-after": "1"}
        if code:
            return room, 0, Answer(429 if code == "rate_limited" else 503, heads, json.dumps({"error": {"code": code, "message": code, "details": {"reason": "busy"} if code == "unavailable" else {}}}))
        body = json.loads(q.body) if q.body else None
        amount = q.url.partition("amount=")[2].partition("&")[0]
        j = quote(quoteId=f"q{amount}", amountIn=amount, wallet=ME if "wallet=" in q.url else None, slippageBps=100) if kind == "quote" else build(wallet={"address": ME, "friendly": "UQ"}, amountIn=body["quoteId"][1:]) if kind == "build" else track("success")
        return room, 0.12 if room == "plans" else 0.005, Answer(200, heads, json.dumps(j))

    def end(self, room):
        with self.lock:
            self.busy[room] -= 1

    def __call__(self, q):
        room, takes, a = self.begin(q)
        if takes:
            time.sleep(takes)
            self.end(room)
        return a

    async def asked(self, q):
        room, takes, a = self.begin(q)
        if takes:
            await asyncio.sleep(takes)
            self.end(room)
        return a


class GivesWay:
    """a lock after which everybody else has his turn: what two threads can do to each other between two steps, they do"""

    def __init__(self):
        self.lock = threading.Lock()

    def __enter__(self):
        self.lock.acquire()

    def __exit__(self, *_):
        self.lock.release()
        time.sleep(0.002)


class ManyAtOnce(unittest.TestCase):
    PRICES, TRADES = [1000 + i for i in range(10)], [2000 + i for i in range(10)]

    def judge(self, prices, trades, one, two, took):
        self.assertEqual((self.PRICES, ["success"] * 10), (prices, trades), (one.answers, two.answers))
        # (after the first burst the line knows better: hardly anything is refused any more)
        self.assertLessEqual(sum(n for k, n in one.answers.items() if not k.endswith(" ok")), 12, one.answers)
        self.assertLess(took, 60)

    def test_threads(self):
        one, two, t0 = FreeKey(), FreeKey(), time.monotonic()
        a, b = OneShot(transport=one), OneShot(transport=two)
        with concurrent.futures.ThreadPoolExecutor(20) as many:
            prices = [many.submit(lambda n: a.quote(GRAM, SWAP["to"], n).amount_in, n) for n in self.PRICES]
            trades = [many.submit(lambda n: b.swap(GRAM, SWAP["to"], n, wallet=ME, sign=lambda tx: "te6signed", verify=False, every=0.01).status, n) for n in self.TRADES]
            self.judge([x.result() for x in prices], [x.result() for x in trades], one, two, time.monotonic() - t0)

    def test_asyncio(self):
        one, two, t0 = FreeKey(), FreeKey(), time.monotonic()

        async def go():
            a, b = AsyncOneShot(transport=one.asked), AsyncOneShot(transport=two.asked)
            prices = [a.quote(GRAM, SWAP["to"], n) for n in self.PRICES]
            trades = [b.swap(GRAM, SWAP["to"], n, wallet=ME, sign=lambda tx: "te6signed", verify=False, every=0.01) for n in self.TRADES]
            got = await asyncio.gather(*prices, *trades)
            return [x.amount_in for x in got[:10]], [x.status for x in got[10:]]

        self.judge(*asyncio.run(go()), one, two, time.monotonic() - t0)

    def test_free_places(self):
        """as long as there are places nobody waits for another, however many come together"""
        for limits in ({}, {"RateLimit-Limit": "1000", "RateLimit-Remaining": "999", "RateLimit-Reset": "1"}):
            waits, together, shot = [], threading.Barrier(40), OneShot(transport=Server(lambda *_, h=limits: (200, {"tokens": [], "nextCursor": None}, h)))
            shot._driver.sleep, shot._core._gate = lambda s, w=waits: (w.append(s), time.sleep(s)), GivesWay()

            def ask(shot=shot, together=together):
                together.wait()
                return len(shot.tokens().tokens)

            with concurrent.futures.ThreadPoolExecutor(40) as many:
                self.assertEqual([0] * 40, [x.result() for x in [many.submit(ask) for _ in range(40)]])
            self.assertEqual([], waits)

    def test_patience(self):
        """a turn that would come after it is not waited for; used up, the refusal is told as it was"""
        s = Server(lambda *_: refuse(429, "rate_limited", None, {"Retry-After": "40", "RateLimit-Limit": "5", "RateLimit-Remaining": "0", "RateLimit-Reset": "3"}))
        shot, t0, said = OneShot(transport=s), time.monotonic(), []
        for ask in (shot.tokens, shot.latest_swaps):
            with self.assertRaises(OneShotError) as c:
                ask()
            said.append(c.exception)
        first, second = said
        self.assertEqual((("rate_limited", 429, 40), ("rate_limited", 0, True), 1), ((first.code, first.status, first.retry_after), (second.code, second.status, second.retry_after >= 39), len(s.asked)))
        for patience, reason, asked in ((0, None, 1), (1.4, "busy", 2)):
            s = Server(lambda *_, r=reason: refuse(503, "unavailable", {"reason": r}, {"Retry-After": "1"}) if r else refuse(429, "rate_limited", None, {"Retry-After": "1"}))
            with self.assertRaises(OneShotError) as c:
                OneShot(transport=s, patience=patience, retries=0).tokens()
            self.assertEqual((reason, asked), (c.exception.reason, len(s.asked)))
        self.assertLess(time.monotonic() - t0, 20)

    def test_nobody_is_left_in_the_line(self):
        """who is cancelled while he stands in it, or on his way, frees his place"""

        async def go():
            async def never(q):
                await asyncio.sleep(3600)

            shot = AsyncOneShot(transport=never)
            t = [asyncio.ensure_future(shot.tokens()) for _ in range(3)]
            await asyncio.sleep(0.01)
            shot._core._lines["catalog"].refused(time.monotonic(), 9)
            t.append(asyncio.ensure_future(shot.tokens()))
            await asyncio.sleep(0.01)
            line = shot._core._lines["catalog"]
            self.assertEqual((3, 1), (line.room.out, len(line._waiting)))
            for x in t:
                x.cancel()
            await asyncio.gather(*t, return_exceptions=True)
            self.assertEqual((0, [], set()), (line.room.out, line._waiting, line._out))

        asyncio.run(go())


if __name__ == "__main__":
    unittest.main()
