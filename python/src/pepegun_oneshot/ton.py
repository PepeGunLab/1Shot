"""For a wallet whose key is yours (a bot, a service): what ``swap()`` needs to sign by itself.

    mine = KeyWallet(os.environ["WALLET_WORDS"], toncenter_key=os.environ["TONCENTER_KEY"])
    shot.swap(GRAM, coin, parse_gram("10"), wallet=mine)          # AsyncOneShot: await shot.swap(…, wallet=mine)

W5 (``v5r1``, up to 255 messages at once) or ``v4r2`` (four). All messages of a swap go in one signature, one swap after another. The key stays in this object: it is not stored, sent or logged anywhere.
One object for one wallet, for plain threads and for asyncio, at once too: two objects of the same key would take the same number, and one of the two swaps would be lost.

The words are checked before anything is made of them, each against TON's list and all of them together: a mistyped one would open another wallet, an empty one, and nobody would be told.

The signature itself is made by ``cryptography`` or ``PyNaCl``: ``pip install "pepegun-1shot[ton]"``.
"""

from __future__ import annotations

import asyncio
import base64
import binascii
import concurrent.futures
import hashlib
import hmac
import threading
import time
from functools import lru_cache
from pathlib import Path
from typing import Any, Callable, Optional, Sequence, Union

from ._fit import signable
from ._flow import AsyncTransport, Driver, Flow, Sleep, Transport
from .errors import OneShotError
from .transports import thread_transport, urllib_transport
from .verify.cell import Bits, Cell, address_of, any_bag, bytes_of, friendly, raw_address, _crc32c
from .verify.reads import _Center, number

_CODES = {
    "v4r2": (
        "te6cckECFAEAAtQAART/APSkE/S88sgLAQIBIAIPAgFIAwYC5tAB0NMDIXGwkl8E4CLXScEgkl8E4ALTHyGCEHBsdWe9IoIQZHN0cr2wkl8F4AP6QDAg+kQByMoHy//J0O1E0IEBQNch9AQwXIEBCPQKb6Exs5JfB+AF0z/IJYIQcGx1Z7qS"
        "ODDjDQOCEGRzdHK6kl8G4w0EBQB4AfoA9AQw+CdvIjBQCqEhvvLgUIIQcGx1Z4MesXCAGFAEywUmzxZY+gIZ9ADLaRfLH1Jgyz8gyYBA+wAGAIpQBIEBCPRZMO1E0IEBQNcgyAHPFvQAye1UAXKwjiOCEGRzdHKDHrFwgBhQBcsFUAPPFiP6"
        "AhPLassfyz/JgED7AJJfA+ICASAHDgIBIAgNAgFYCQoAPbKd+1E0IEBQNch9AQwAsjKB8v/ydABgQEI9ApvoTGACASALDAAZrc52omhAIGuQ64X/wAAZrx32omhAEGuQ64WPwAARuMl+1E0NcLH4AFm9JCtvaiaECAoGuQ+gIYRw1AgIR6ST"
        "fSmRDOaQPp/5g3gSgBt4EBSJhxWfMYQE+PKDCNcYINMf0x/THwL4I7vyZO1E0NMf0x/T//QE0VFDuvKhUVG68qIF+QFUEGT5EPKj+AAkpMjLH1JAyx9SMMv/UhD0AMntVPgPAdMHIcAAn2xRkyDXSpbTB9QC+wDoMOAhwAHjACHAAuMAAcAD"
        "kTDjDQOkyMsfEssfy/8QERITAG7SB/oA1NQi+QAFyMoHFcv/ydB3dIAYyMsFywIizxZQBfoCFMtrEszMyXP7AMhAFIEBCPRR8qcCAHCBAQjXGPoA0z/IVCBHgQEI9FHyp4IQbm90ZXB0gBjIywXLAlAGzxZQBPoCFMtqEssfyz/Jc/sAAgBs"
        "gQEI1xj6ANM/MFIkgQEI9Fnyp4IQZHN0cnB0gBjIywXLAlAFzxZQA/oCE8tqyx8Syz/Jc/sAAAr0AMntVAj45Sg="
    ),
    "v5r1": (
        "te6cckECFAEAAoEAART/APSkE/S88sgLAQIBIAINAgFIAwQC3NAg10nBIJFbj2Mg1wsfIIIQZXh0br0hghBzaW50vbCSXwPgghBleHRuuo60gCDXIQHQdNch+kAw+kT4KPpEMFi9kVvg7UTQgQFB1yH0BYMH9A5voTGRMOGAQNchcH/bPOAx"
        "INdJgQKAuZEw4HDiEA8CASAFDAIBIAYJAgFuBwgAGa3OdqJoQCDrkOuF/8AAGa8d9qJoQBDrkOuFj8ACAUgKCwAXsyX7UTQcdch1wsfgABGyYvtRNDXCgCAAGb5fD2omhAgKDrkPoCwBAvIOAR4g1wsfghBzaWduuvLgin8PAeaO8O2i7fsh"
        "gwjXIgKDCNcjIIAg1yHTH9Mf0x/tRNDSANMfINMf0//XCgAK+QFAzPkQmiiUXwrbMeHywIffArNQB7Dy0IRRJbry4IVQNrry4Ib4I7vy0IgikvgA3gGkf8jKAMsfAc8Wye1UIJL4D95w2zzYEAP27aLt+wL0BCFukmwhjkwCIdc5MHCUIccA"
        "s44tAdcoIHYeQ2wg10nACPLgkyDXSsAC8uCTINcdBscSwgBSMLDy0InXTNc5MAGk6GwShAe78uCT10rAAPLgk+1V4tIAAcAAkVvg69csCBQgkXCWAdcsCBwS4lIQseMPINdKERITAJYB+kAB+kT4KPpEMFi68uCR7UTQgQFB1xj0BQSdf8jK"
        "AEAEgwf0U/Lgi44UA4MH9Fvy4Iwi1woAIW4Bs7Dy0JDiyFADzxYS9ADJ7VQAcjDXLAgkji0h8uCS0gDtRNDSAFETuvLQj1RQMJExnAGBAUDXIdcKAPLgjuLIygBYzxbJ7VST8sCN4gAQk1vbMeHXTNC01sNe"
    ),
}
#: how many messages each signs at once
_MESSAGES = {"v4r2": 4, "v5r1": 255}
_MODE = 3  # the fees apart from the amounts, one message that cannot go does not stop the others


def to_boc(root: Cell) -> bytes:
    """a cell and everything under it as one bag, with a checksum"""
    order: "list[Cell]" = []
    state: "dict[bytes, int]" = {}
    stack = [(root, False)]
    while stack:  # (every cell after all that refer to it: the reverse of the order in which the walk leaves them)
        c, done = stack.pop()
        if done:
            state[c.hash] = 2
            order.append(c)
        elif c.hash not in state:
            state[c.hash] = 1
            stack.append((c, True))
            stack.extend((r, False) for r in reversed(c.refs) if isinstance(r, Cell) and r.hash not in state)
    order.reverse()
    at, size, body = {c.hash: i for i, c in enumerate(order)}, 1 if len(order) < 256 else 2, bytearray()
    for c in order:
        full, n = c.bits >> 3, (c.bits + 7) >> 3
        data = bytearray(c.data[:n])
        if c.bits & 7:
            data[-1] = (data[-1] & (0xFF << (8 - (c.bits & 7))) & 0xFF) | (0x80 >> (c.bits & 7))
        body += bytes((len(c.refs) + (8 if c.exotic else 0), full + n)) + data + b"".join(at[r.hash].to_bytes(size, "big") for r in c.refs)
    off = max(1, (len(body).bit_length() + 7) // 8)
    out = bytes.fromhex("b5ee9c72") + bytes((0x40 | size, off)) + len(order).to_bytes(size, "big") + (1).to_bytes(size, "big") + bytes(size) + len(body).to_bytes(off, "big") + bytes(size) + bytes(body)
    return out + _crc32c(out).to_bytes(4, "little")


def key_of(words: Union[str, Sequence[str]]) -> bytes:
    """The seed of the key behind the words of a TON wallet (24 of them; a password is not supported). Whatever stands between them, large letters and small ones do not matter; a word that is none is named by its number
    alone."""

    def no(why: str) -> OneShotError:
        return OneShotError("invalid_request", why, details={"field": "words"})

    try:
        w = (words if isinstance(words, str) else " ".join(map(str, words))).lower().split()
    except TypeError:
        w = []
    for i, x in enumerate(w if len(w) == 24 else (), 1):
        if x not in _listed():
            raise no(f"word {i} of the 24 is not one of TON's 2048 words")
    entropy = hmac.new(" ".join(w).encode(), b"", hashlib.sha512).digest()
    if len(w) != 24 or hashlib.pbkdf2_hmac("sha512", entropy, b"TON seed version", max(1, 100_000 // 256), 64)[0] != 0:
        raise no("these are not the 24 words of a TON wallet")
    return hashlib.pbkdf2_hmac("sha512", entropy, b"TON default seed", 100_000, 64)[:32]


@lru_cache(maxsize=None)
def _listed() -> "frozenset[str]":
    """the 2048 words that TON wallets are made of (BIP-39's English list). One phrase in 256 of any other words passes the check after this one, and opens a wallet that is nobody's"""
    return frozenset((Path(__file__).parent / "ton_words.txt").read_text("ascii").split())


def _signer(seed: bytes) -> "tuple[bytes, Callable[[bytes], bytes]]":
    if not isinstance(seed, (bytes, bytearray)) or len(seed) != 32:
        raise OneShotError("invalid_request", "a seed is 32 bytes", details={"field": "seed"})
    seed = bytes(seed)
    try:
        from cryptography.hazmat.primitives import serialization
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

        k = Ed25519PrivateKey.from_private_bytes(seed)
        return k.public_key().public_bytes(serialization.Encoding.Raw, serialization.PublicFormat.Raw), k.sign
    except ImportError:
        pass
    try:
        from nacl.signing import SigningKey

        s = SigningKey(seed)
        return bytes(s.verify_key), lambda m: s.sign(m).signature
    except ImportError as e:
        raise ImportError('a signature needs cryptography or PyNaCl: pip install "pepegun-1shot[ton]"') from e


def _put(b: Bits, c: Cell) -> Bits:
    """a cell's own content into a builder"""
    b.uint(int.from_bytes(c.data[: (c.bits + 7) >> 3], "big") >> (-c.bits % 8), c.bits)
    for r in c.refs:
        b.ref(r)
    return b


def _for_people(raw: str) -> str:
    """a wallet's address without the bounce flag: money sent to a wallet that is not on the chain yet arrives all the same"""
    b = bytes((0x51, 0)) + bytes.fromhex(raw.partition(":")[2])
    return base64.urlsafe_b64encode(b + binascii.crc_hqx(b, 0).to_bytes(2, "big")).decode()


def _words(e: BaseException) -> str:
    return " ".join(str(e).split())[:200] or type(e).__name__


def message_of(m: "dict[str, Any]") -> Cell:
    """one message of a TonConnect transaction as the wallet sends it; the bounce flag stands in its address"""
    to, bounce = friendly(m["address"])
    body = any_bag(bytes_of(m["payload"])) if m.get("payload") else Bits().cell()
    b = Bits().uint(0, 1).uint(1, 1).uint(int(bounce), 1).uint(0, 1).addr(None).addr(to).coins(int(m["amount"])).uint(0, 1 + 4 + 4 + 64 + 32)
    if m.get("stateInit"):
        b.uint(1, 1)
        init = any_bag(bytes_of(m["stateInit"]))
        if b.bits_left - 2 >= init.bits:
            _put(b.uint(0, 1), init)
        else:
            b.uint(1, 1).ref(init)
    else:
        b.uint(0, 1)
    if b.bits_left - 1 >= body.bits and b.refs_used + len(body.refs) <= 4 and not body.exotic:
        return _put(b.uint(0, 1), body).cell()
    return b.uint(1, 1).ref(body).cell()


class _Turn:
    """one after another, in the order they came: from threads and from asyncio alike, and nobody's loop stands still for it"""

    def __init__(self) -> None:
        self._gate = threading.Lock()  # (held for a moment)
        self._line: "list[concurrent.futures.Future[None]]" = []

    def join(self) -> "concurrent.futures.Future[None]":
        """a place in the line: done when it is its turn"""
        f: "concurrent.futures.Future[None]" = concurrent.futures.Future()
        with self._gate:
            self._line.append(f)
            self._call()
        return f

    def leave(self, f: "concurrent.futures.Future[None]") -> None:
        with self._gate:
            self._line.remove(f)
            self._call()

    def _call(self) -> None:
        if self._line and not self._line[0].done():
            try:
                self._line[0].set_result(None)
            except concurrent.futures.InvalidStateError:  # (it has just been cancelled: it leaves by itself)
                pass


class KeyWallet:
    """``words`` (24) or ``seed`` (32 bytes) · ``version``: ``v5r1`` or ``v4r2`` · ``toncenter_key``, ``endpoint``: where the network is asked and told (TON Center's API v2; a server of your own speaks it too)"""

    def __init__(self, words: "Union[str, Sequence[str], None]" = None, *, seed: Optional[bytes] = None, version: str = "v5r1", toncenter_key: Optional[str] = None, endpoint: Optional[str] = None,
                 transport: Optional[Transport] = None, async_transport: Optional[AsyncTransport] = None, signer: "Optional[tuple[bytes, Callable[[bytes], bytes]]]" = None) -> None:  # fmt: skip
        if version not in _CODES:
            raise OneShotError("invalid_request", f"a wallet of version v5r1 or v4r2, not {version}")
        if signer is None and words is None and seed is None:
            raise OneShotError("invalid_request", "whose wallet? KeyWallet(words)")
        self.public_key, self._sign = signer or _signer(seed if seed is not None else key_of(words or ""))
        self.version, self.max_messages = version, _MESSAGES[version]
        data = Bits()
        if version == "v4r2":
            self._id = 698_983_191
            data.uint(0, 32).uint(self._id, 32).uint(int.from_bytes(self.public_key, "big"), 256).uint(0, 1)
        else:
            self._id = 0x7FFFFF11  # (the main network, the basechain, the first wallet of a key)
            data.uint(1, 1).uint(0, 32).uint(self._id, 32).uint(int.from_bytes(self.public_key, "big"), 256).uint(0, 1)
        self._init = Bits().uint(0b00110, 5).ref(any_bag(bytes_of(_CODES[version]))).ref(data.cell()).cell()
        #: ``0:<hex>``, as programs have it
        self.raw_address = address_of(*self._init.refs)
        #: ``UQ…``, as people know it: the same one that TypeScript and Go name
        self.address = _for_people(self.raw_address)
        self._net = _Center(endpoint or "https://toncenter.com/api/v2/jsonRPC", {"x-api-key": toncenter_key} if toncenter_key else {}, not toncenter_key and not endpoint, 10.0)
        self._plain, self._async = Driver(transport or urllib_transport), Driver(async_transport or thread_transport)
        self._turn = _Turn()
        self._last: "Optional[tuple[int, int]]" = None

    def __repr__(self) -> str:
        return f"KeyWallet({self.version}, {self.address})"

    def body(self, transaction: "dict[str, Any]", seqno: int) -> Cell:
        """all messages of the transaction, signed"""
        messages, until = transaction["messages"], int(transaction["validUntil"])
        if not 0 < len(messages) <= self.max_messages:
            raise OneShotError("wallet_message_limit", f"this wallet signs {self.max_messages} messages at once, not {len(messages)}")
        if self.version == "v4r2":
            b = Bits().uint(self._id, 32).uint(until, 32).uint(seqno, 32).uint(0, 8)
            for m in messages:
                b.uint(_MODE, 8).ref(message_of(m))
            plain = b.cell()
            return _put(Bits().uint(int.from_bytes(self._sign(plain.hash), "big"), 512), plain).cell()
        out = Bits().cell()
        for m in messages:
            out = Bits().uint(0x0EC3C86D, 32).uint(_MODE, 8).ref(out).ref(message_of(m)).cell()

        def order() -> Bits:
            return Bits().uint(0x7369676E, 32).uint(self._id, 32).uint(until, 32).uint(seqno, 32).uint(1, 1).ref(out).uint(0, 1)

        return order().uint(int.from_bytes(self._sign(order().cell().hash), "big"), 512).cell()

    def external(self, transaction: "dict[str, Any]", seqno: int) -> Cell:
        """the message for the network; the first one of a wallet carries its code"""
        body, b = self.body(transaction, seqno), Bits().uint(0b10, 2).addr(None).addr(self.raw_address).uint(0, 4)
        if seqno == 0:
            b.uint(1, 1)
            if b.bits_left - 2 >= self._init.bits + body.bits:
                _put(b.uint(0, 1), self._init)
            else:
                b.uint(1, 1).ref(self._init)
        else:
            b.uint(0, 1)
        if b.bits_left - 1 >= body.bits and b.refs_used + len(body.refs) <= 4:
            return _put(b.uint(0, 1), body).cell()
        return b.uint(1, 1).ref(body).cell()

    # ── the network ──
    def _seqno(self) -> Flow:
        r = yield from self._net._call("getAddressInformation", {"address": self.raw_address})
        if r.get("state") != "active":
            return 0
        s = yield from self._net._run(self.raw_address, "seqno", [])
        if not s or s[0][0] != "num":
            raise ValueError("not a wallet's answer")
        return number(s[0][1])

    def _send(self, transaction: "dict[str, Any]") -> Flow:
        if not signable(transaction):
            raise OneShotError("invalid_request", "not a transaction that can be signed")
        if raw_address(transaction.get("from") or self.raw_address) != self.raw_address:
            raise OneShotError("invalid_request", "this transaction is another wallet's", details={"field": "from"})
        if len(transaction["messages"]) > self.max_messages:
            raise OneShotError("wallet_message_limit", f"this wallet signs {self.max_messages} messages at once, not {len(transaction['messages'])}")
        # (the one before has to be on the chain first: two with one number, and one of them is lost)
        while self._last and time.time() < self._last[1]:
            try:
                if (yield from self._seqno()) > self._last[0]:
                    break
            except Exception:  # noqa: BLE001, S110 (asked again)
                pass
            yield Sleep(1.5)
        for again in range(3):
            try:
                seqno = yield from self._seqno()
                break
            except Exception as e:  # noqa: BLE001
                if again == 2:
                    raise OneShotError("network_error", f"the wallet's number could not be read, nothing was signed: {_words(e)}") from e
            yield Sleep(1)
        if time.time() >= transaction["validUntil"]:
            raise OneShotError("quote_expired", "the time of this transaction is over: nothing was signed")
        try:
            boc = base64.b64encode(to_boc(self.external(transaction, seqno))).decode()
        except (ValueError, TypeError, OverflowError) as e:  # (an address, a bag of cells or an amount that is none: nothing is signed)
            raise OneShotError("invalid_request", f"not a transaction that can be signed: {_words(e)}") from e
        self._last = (seqno, min(int(transaction["validUntil"]), int(time.time()) + 60))
        for again in range(3):  # (the same bytes again are the same message: the wallet takes it once)
            try:
                yield from self._net.json("POST", self._net.url, {"id": 1, "jsonrpc": "2.0", "method": "sendBoc", "params": {"boc": boc}})
                return {"boc": boc}
            except Exception as e:  # noqa: BLE001
                if again == 2:
                    raise OneShotError("send_failed", f"no server took the signed message: {_words(e)}", details={"boc": boc}) from e
            yield Sleep(1)

    def sign(self, transaction: "dict[str, Any]") -> "dict[str, str]":
        """signs and sends; ``OneShot.swap(wallet=…)`` calls it"""
        mine = self._turn.join()
        try:
            mine.result()
            return self._plain.run(self._send(transaction))
        finally:
            self._turn.leave(mine)

    async def asign(self, transaction: "dict[str, Any]") -> "dict[str, str]":
        """the same for ``AsyncOneShot``"""
        mine = self._turn.join()
        try:
            await asyncio.wrap_future(mine)
            return await self._async.arun(self._send(transaction))
        finally:
            self._turn.leave(mine)
