"""Just enough of TON's cells for the check of a transaction, without a dependency.

``parse_boc`` is strict on purpose: a payload is read twice in its life, here and by the wallet, so a bag two readers could understand in two ways does not pass; exactly one form is taken, the one the common
libraries write (no index, a checksum, one root that is the first cell, every cell used, references only forward, no cell twice, not a byte more, base64 in its canonical spelling).
"""

from __future__ import annotations

import base64
import binascii
import hashlib
import re
from typing import Optional, Sequence, Union


class CellError(ValueError):
    """not the bag, the cell or the address it should be"""


def _bad(why: str) -> CellError:
    return CellError(f"cell: {why}")


class Known:
    """a cell known only by its hash and depth (a contract's code named in a constant): all an address needs of it"""

    __slots__ = ("hash", "depth")

    def __init__(self, hash_hex: str, depth: int) -> None:
        self.hash = bytes.fromhex(hash_hex)
        self.depth = depth


class Cell:
    __slots__ = ("data", "bits", "refs", "exotic", "hash", "depth")

    def __init__(self, data: bytes, bits: int, refs: "Sequence[CellLike]" = (), exotic: bool = False) -> None:
        self.data, self.bits, self.refs, self.exotic = data, bits, tuple(refs), exotic
        full, size = bits >> 3, (bits + 7) >> 3
        body = bytearray(data[:size])
        if bits & 7:  # the bit that ends an incomplete byte
            body[-1] = (body[-1] & (0xFF << (8 - (bits & 7))) & 0xFF) | (0x80 >> (bits & 7))
        head = bytes((len(self.refs) + (8 if exotic else 0), full + size))
        self.depth: int = max((r.depth for r in self.refs), default=-1) + 1
        self.hash: bytes = hashlib.sha256(head + bytes(body) + b"".join(r.depth.to_bytes(2, "big") for r in self.refs) + b"".join(r.hash for r in self.refs)).digest()

    def read(self) -> "Slice":
        if self.exotic:
            raise _bad("a library where data should be")
        return Slice(self)


CellLike = Union[Cell, Known]


class Slice:
    """reads a cell from its first bit on; every read past its end raises"""

    __slots__ = ("_v", "_size", "_p", "_cell", "_r")

    def __init__(self, cell: Cell) -> None:
        self._cell, self._v, self._size, self._p, self._r = cell, int.from_bytes(cell.data, "big"), 8 * len(cell.data), 0, 0

    @property
    def left(self) -> int:
        return self._cell.bits - self._p

    @property
    def refs_left(self) -> int:
        return len(self._cell.refs) - self._r

    def uint(self, n: int) -> int:
        if n > self.left:
            raise _bad("too short")
        self._p += n
        return (self._v >> (self._size - self._p)) & ((1 << n) - 1)

    def bit(self) -> bool:
        return self.uint(1) == 1

    def coins(self) -> int:
        n = self.uint(4)
        v = self.uint(8 * n)
        if n and v >> (8 * (n - 1)) == 0:
            raise _bad("an amount with a leading zero")
        return v

    def addr(self) -> Optional[str]:
        """a plain address of the basechain or the masterchain as ``wc:hex``; None: none. Any other form raises"""
        t = self.uint(2)
        if t == 0:
            return None
        if t != 2 or self.bit():
            raise _bad("an address of another form")
        wc = self.uint(8)
        return f"{-1 if wc == 255 else wc}:{self.uint(256):064x}"

    def ref(self) -> Cell:
        if not self.refs_left:
            raise _bad("a reference is missing")
        c = self._cell.refs[self._r]
        self._r += 1
        if not isinstance(c, Cell):
            raise _bad("a cut reference")
        return c

    def maybe(self) -> Optional[Cell]:
        return self.ref() if self.bit() else None

    def end(self) -> None:
        """nothing may be left: a field this reader does not know is a message it does not know"""
        if self.left or self.refs_left:
            raise _bad("something is left over")


_CRC32C = []
for _i in range(256):
    for _ in range(8):
        _i = (_i >> 1) ^ 0x82F63B78 if _i & 1 else _i >> 1
    _CRC32C.append(_i)


def _crc32c(b: bytes) -> int:
    c = 0xFFFFFFFF
    for x in b:
        c = _CRC32C[(c ^ x) & 255] ^ (c >> 8)
    return c ^ 0xFFFFFFFF


_B64 = re.compile(r"(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?")


def bytes_of(s: str) -> bytes:
    """base64 (the standard alphabet, padded, nothing else) → bytes"""
    if not isinstance(s, str) or not s or not _B64.fullmatch(s):
        raise _bad("not base64")
    try:
        b = base64.b64decode(s, validate=True)
    except binascii.Error as e:
        raise _bad("not base64") from e
    if base64.b64encode(b).decode() != s:
        raise _bad("base64 of another spelling")
    return b


class _Bytes:
    __slots__ = ("b", "p")

    def __init__(self, b: bytes) -> None:
        self.b, self.p = b, 0

    def number(self, n: int) -> int:
        if self.p + n > len(self.b):
            raise _bad("too short")
        self.p += n
        return int.from_bytes(self.b[self.p - n : self.p], "big")

    def take(self, n: int) -> bytes:
        if self.p + n > len(self.b):
            raise _bad("a cell of another form")
        self.p += n
        return self.b[self.p - n : self.p]


def _cells(r: _Bytes, n: int, size: int) -> "list[tuple[bytes, int, list[int], bool]]":
    raw = []
    for i in range(n):
        d1, d2 = r.number(1), r.number(1)
        k, length = d1 & 7, (d2 + 1) >> 1
        if d1 & 0xF0 or k > 4:
            raise _bad("a cell of another form")
        data, bits = r.take(length), 8 * length
        if d2 & 1:
            last = data[-1]
            if not last & 127:
                raise _bad("a cell without its end")
            bits -= (last & -last).bit_length()
            data = data[:-1] + bytes((last & (last - 1),))
        refs = [r.number(size) for _ in range(k)]
        if any(x <= i or x >= n for x in refs):
            raise _bad("a reference that does not go forward")
        raw.append((data, bits, refs, bool(d1 & 8)))
    return raw


def parse_boc(s: str) -> Cell:
    """one bag of cells, in the one form this module accepts (see above) → its root"""
    b = bytes_of(s)
    r = _Bytes(b)
    if r.number(4) != 0xB5EE9C72:
        raise _bad("no bag of cells")
    flags, off = r.number(1), r.number(1)
    size = flags & 7
    if flags >> 3 != 0b01000 or not 1 <= size <= 2 or not 1 <= off <= 4:
        raise _bad("another form of a bag")
    n, roots, absent, total = r.number(size), r.number(size), r.number(size), r.number(off)
    if roots != 1 or absent != 0 or r.number(size) != 0 or not 1 <= n <= 4096 or size != (1 if n < 256 else 2):
        raise _bad("another form of a bag")
    if len(b) != r.p + total + 4 or _crc32c(b[:-4]) != int.from_bytes(b[-4:], "little"):
        raise _bad("a wrong length or checksum")
    raw = _cells(r, n, size)
    if r.p != len(b) - 4:
        raise _bad("a wrong length")
    cells: "list[Optional[Cell]]" = [None] * n
    used, seen = {0}, set()
    for i in range(n - 1, -1, -1):
        data, bits, refs, exotic = raw[i]
        used.update(refs)
        c = cells[i] = Cell(data, bits, [cells[x] for x in refs], exotic)  # type: ignore[misc]
        if c.hash in seen:
            raise _bad("a cell twice")
        seen.add(c.hash)
    if len(used) != n:
        raise _bad("a cell nobody refers to")
    return cells[0]  # type: ignore[return-value]


def any_bag(b: bytes) -> Cell:
    """a contract's cells as a server writes them: with an index or without a checksum, a cell twice. (The strict reader is for the messages alone)"""
    r = _Bytes(b)
    if r.number(4) != 0xB5EE9C72:
        raise _bad("no bag of cells")
    flags, off = r.number(1), r.number(1)
    size = flags & 7
    if flags & 0x18 or not 1 <= size <= 3 or not 1 <= off <= 4:
        raise _bad("no bag of cells")
    n, roots, absent = r.number(size), r.number(size), r.number(size)
    r.number(off)
    root = r.number(size)
    if roots != 1 or absent != 0 or root >= n or n > 20_000:
        raise _bad("no bag of cells")
    if flags & 0x80:
        r.take(n * off)
    raw = []
    for i in range(n):
        d1, d2 = r.number(1), r.number(1)
        k, length = d1 & 7, (d2 + 1) >> 1
        if d1 & 0xF0 or k > 4:
            raise _bad("no bag of cells")
        data, bits = r.take(length), 8 * length
        if d2 & 1:
            last = data[-1]
            if not last:
                raise _bad("no bag of cells")
            bits -= (last & -last).bit_length()
            data = data[:-1] + bytes((last & (last - 1),))
        refs = [r.number(size) for _ in range(k)]
        if any(x <= i or x >= n for x in refs):
            raise _bad("no bag of cells")
        raw.append((data, bits, refs, bool(d1 & 8)))
    cells: "list[Optional[Cell]]" = [None] * n
    for i in range(n - 1, -1, -1):
        data, bits, refs, exotic = raw[i]
        cells[i] = Cell(data, bits, [cells[x] for x in refs], exotic)  # type: ignore[misc]
    return cells[root]  # type: ignore[return-value]


class Bits:
    """builds the few cells an address is derived from"""

    __slots__ = ("_v", "_n", "_refs")

    def __init__(self) -> None:
        self._v, self._n, self._refs = 0, 0, []  # type: ignore[var-annotated]

    def uint(self, v: int, n: int) -> "Bits":
        if v < 0 or v >> n:
            raise _bad("a number too large for its place")
        self._v, self._n = (self._v << n) | v, self._n + n
        return self

    def addr(self, a: Optional[str]) -> "Bits":
        """``wc:hex`` or none"""
        if a is None:
            return self.uint(0, 2)
        w, h = a.split(":")
        return self.uint(4, 3).uint(255 if w == "-1" else int(w), 8).uint(int(h, 16), 256)

    def coins(self, v: int) -> "Bits":
        n = (v.bit_length() + 7) // 8
        return self.uint(n, 4).uint(v, 8 * n)

    @property
    def bits_left(self) -> int:
        return 1023 - self._n

    @property
    def refs_used(self) -> int:
        return len(self._refs)

    def ref(self, c: CellLike) -> "Bits":
        self._refs.append(c)
        return self

    def cell(self) -> Cell:
        if self._n > 1023 or len(self._refs) > 4:
            raise _bad("too much for one cell")
        size = (self._n + 7) >> 3
        return Cell((self._v << (8 * size - self._n)).to_bytes(size, "big"), self._n, self._refs)


def address_of(code: CellLike, data: CellLike) -> str:
    """the basechain address of a contract deployed with this code and data"""
    return "0:" + Bits().uint(0b00110, 5).ref(code).ref(data).cell().hash.hex()


def friendly(s: str) -> "tuple[str, bool]":
    """``EQ… / UQ…`` → (raw, bounce): the checksum right, no test network, basechain or masterchain; anything else raises"""
    if not isinstance(s, str) or not (re.fullmatch(r"[A-Za-z0-9_-]{48}", s) or re.fullmatch(r"[A-Za-z0-9+/]{48}", s)):
        raise _bad("no address")
    b = bytes_of(s.replace("-", "+").replace("_", "/"))
    if binascii.crc_hqx(b[:34], 0) != int.from_bytes(b[34:36], "big") or b[0] not in (0x11, 0x51) or b[1] not in (0, 255):
        raise _bad("no address of the main network")
    return f"{-1 if b[1] == 255 else 0}:{b[2:34].hex()}", b[0] == 0x11


def raw_address(a: str) -> str:
    """any form of an address → ``wc:hex``"""
    x = a.strip()
    return x.lower() if re.fullmatch(r"(0|-1):[0-9a-fA-F]{64}", x) else friendly(x)[0]
