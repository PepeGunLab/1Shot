"""A person's numbers and the smallest unit, exactly."""

from __future__ import annotations

import base64
import binascii
import operator
import re
from decimal import Decimal
from typing import Any, Mapping, Optional, Union

from .errors import OneShotError

#: GRAM, the network's own coin, as the service names it
GRAM = "native"
GRAM_DECIMALS = 9


def asset_of(a: str) -> str:
    """``"GRAM"``, ``"TON"`` in any letters → ``"native"``; anything else as it is"""
    return GRAM if isinstance(a, str) and a.strip().lower() in ("gram", "ton", "toncoin", "native") else a


def _bad(message: str, field: Optional[str] = None) -> OneShotError:
    return OneShotError("invalid_request", message, details={"field": field} if field else None)


#: an amount in letters: no coin has more
_LONGEST = 300


def _places(decimals: int) -> int:
    if isinstance(decimals, bool) or not isinstance(decimals, int) or not 0 <= decimals <= 255:
        raise _bad("decimals must be a whole number from 0 to 255")
    return decimals


def _whole(units: Any) -> int:
    if isinstance(units, str) and len(units) <= _LONGEST and re.fullmatch(r"-?[0-9]+", units):
        return int(units)
    try:
        n = 10**_LONGEST if isinstance(units, (bool, str)) else operator.index(units)
    except TypeError:
        n = 10**_LONGEST
    if abs(n) < 10**_LONGEST:
        return n
    raise _bad(f"not a whole number of units: {units[:60] if isinstance(units, str) else type(units).__name__!r}")


def parse_units(amount: Union[str, int, Decimal], decimals: int) -> int:
    """``"12.5"`` of a coin with so many decimals → its smallest units, exactly. More decimals than the coin has is an error, not a rounding. Takes a string, a Decimal or whole coins as an int, never a float.

    The decimals have to be named: five USD₮ (6) counted with GRAM's nine are five thousand. ``shot.amount(coin, "5")`` asks for them; for GRAM there is ``parse_gram``."""
    d = _places(decimals)
    if isinstance(amount, bool) or isinstance(amount, float):
        raise _bad('an amount is a string, a Decimal or an int: parse_gram("12.5")')
    if isinstance(amount, int):
        if amount < 0:
            raise _bad("an amount is not below zero")
        if amount >= 10**_LONGEST:
            raise _bad(f"an amount of more than {_LONGEST} digits")
        return amount * 10**d
    # (a Decimal of ten letters, 1E+1000000, would be a text of a million)
    text = ("" if not amount.is_finite() or abs(amount.adjusted()) > _LONGEST or len(amount.as_tuple().digits) > _LONGEST else format(amount, "f")) if isinstance(amount, Decimal) else str(amount).strip()
    m = re.fullmatch(r"([0-9]+)(?:\.([0-9]*))?", text) if len(text) <= _LONGEST else None
    if not m:
        raise _bad(f"not a plain decimal number: {text[:60] or str(amount)[:60]!r}")
    part = (m.group(2) or "").rstrip("0")
    if len(part) > d:
        raise _bad(f"{text[:60]!r} has more than {d} decimals")
    return int(m.group(1)) * 10**d + int(part.ljust(d, "0") or "0")


def parse_gram(amount: Union[str, int, Decimal]) -> int:
    """``"12.5"`` GRAM → ``12500000000`` nanoGRAM"""
    return parse_units(amount, GRAM_DECIMALS)


def format_gram(units: Union[int, str], digits: Optional[int] = None) -> str:
    """``12500000000`` nanoGRAM → ``"12.5"``"""
    return format_units(units, GRAM_DECIMALS, digits)


def format_units(units: Union[int, str], decimals: int, digits: Optional[int] = None) -> str:
    """``12500000000, 9`` → ``"12.5"``. ``digits``: at most so many decimals, cut off, never rounded up."""
    d, v = _places(decimals), _whole(units)
    whole, rest = divmod(abs(v), 10**d)
    part = str(rest).rjust(d, "0") if d else ""
    if digits is not None:
        part = part[: max(0, digits)]
    part = part.rstrip("0")
    minus = "-" if v < 0 and (whole or part) else ""
    return f"{minus}{whole}{'.' + part if part else ''}"


def amount_text(x: Union[int, str]) -> str:
    """what the wire takes: a whole number above zero, as text"""
    if not isinstance(x, (bool, float)) and not (isinstance(x, int) and x >= 10**40):
        s = str(x) if isinstance(x, int) else x
        if isinstance(s, str) and re.fullmatch(r"[0-9]{1,40}", s) and s.strip("0"):
            return s
    raise _bad('an amount is a whole number of the smallest unit above zero: parse_gram("10")', "amount")


def _named(of: Any, *names: str) -> Any:
    for n in names:
        v = of.get(n) if isinstance(of, Mapping) else getattr(of, n, None)
        if v is not None:
            return v
    return None


def _friendly(a: str) -> str:
    """``0:<64 hex>`` → ``EQ…``, as people know a coin's address; anything else as it is"""
    r = re.fullmatch(r"(0|-1):([0-9a-fA-F]{64})", a)
    if not r:
        return a
    b = bytes((0x11, 0 if r.group(1) == "0" else 255)) + bytes.fromhex(r.group(2))
    return base64.urlsafe_b64encode(b + binascii.crc_hqx(b, 0).to_bytes(2, "big")).decode()


#: what nobody sees: control characters, marks that turn the writing direction, zero-width and other invisible ones, halves of a character
_UNSEEN = re.compile(
    "[\u0000-\u0008\u000e-\u001f\u007f-\u0084\u0086-\u009f\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180b-\u180f\u200b-\u200f\u202a-\u202e\u2060-\u206f\u3164\ufeff\uffa0\ufff0-\ufffb"
    "\U0001bca0-\U0001bca3\U0001d173-\U0001d17a\U000e0000-\U000e0fff\ud800-\udfff]"
)
_SPACES = re.compile("[\t-\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+")


def fit(name: Any) -> str:
    """A name fit for a sentence. Whoever makes a coin gives it any ticker, one with a line of its own in it too: one line, nothing hidden, 24 characters at the most."""
    s = _SPACES.sub(" ", _UNSEEN.sub("", "" if name is None else str(name))).strip(" ")
    return s if len(s) <= 24 else s[:23].rstrip(" ") + "…"


def _ends(a: str) -> str:
    """the two ends of an address, as people know it"""
    return f"{a[:4]}…{a[-4:]}" if len(a) > 12 else a


def word_of(text: str) -> str:
    """what somebody typed, for a sentence: an address by its ends, anything else as ``fit`` has it"""
    from .verify.cell import raw_address

    try:
        raw_address(text)
    except ValueError:
        return fit(text)
    return _ends(_friendly(text.strip()))


def name_of(of: Any) -> str:
    """A coin's name for a person, fit for a sentence: its ticker, on one line and at most 24 characters long, else the two ends of its address. (``symbol`` itself is a stranger's text: anything may stand in it.)
    ``of``: a token, ``quote.to``, something received, or an address"""
    at = asset_of(of if isinstance(of, str) else _named(of, "asset", "address") or "")
    if at == GRAM:
        return "GRAM"
    known = None if isinstance(of, str) else _named(of, "friendly")
    return ("" if isinstance(of, str) else fit(_named(of, "symbol"))) or _ends(str(known or _friendly(at))) or "?"


def format_amount(units: Union[int, str], of: Any, digits: Optional[int] = None) -> str:
    """An amount for a person: ``"12 500.25 NOT"``. ``of``: whatever names the coin and its decimals: ``quote.from_``, ``quote.to``, something received, a token, or ``GRAM``.

    Cut off, never rounded up: two decimals from a thousand on, four from one, below that four digits that count; ``digits`` names another number of them. A coin whose decimals nobody knows is told in its smallest
    units: ``"12500 units of EQ…"``."""
    at = asset_of(of if isinstance(of, str) else _named(of, "asset", "address") or "")
    d = GRAM_DECIMALS if at == GRAM else None if isinstance(of, str) else _named(of, "decimals")
    if d is None:
        return f"{_whole(units)} units of {name_of(of)}"
    text = format_units(units, d)
    whole, _, part = text.lstrip("-").partition(".")
    keep = part[: max(0, digits if digits is not None else 2 if len(whole) > 3 else 4 if whole != "0" else len(part) - len(part.lstrip("0")) + 4)].rstrip("0")
    return f"{'-' if text.startswith('-') else ''}{int(whole):,}".replace(",", "\u00a0") + (f".{keep}" if keep else "") + "\u00a0" + name_of(of)


def worth_gram(units: Union[int, str], coin: Any) -> Optional[float]:
    """About how many GRAM a sale of ``units`` of a coin (a ``Token``) would bring now, to show what a wallet's coins are worth; None: nobody knows its price or its decimals. A pool gives no more than it holds, so it
    is less than ``amount * price_gram``, much less for a holding as large as the pool; the coin's own tax is taken off, and one that cannot be sold is worth 0. A number to show: a trade asks for a quote."""
    if asset_of(str(_named(coin, "address", "asset") or "")) == GRAM:
        return float(format_gram(units))
    check, decimals, price = _named(coin, "check"), _named(coin, "decimals"), _named(coin, "price_gram", "priceGram")
    if check is not None and _named(check, "verdict") == "honeypot":
        return 0.0
    if decimals is None or price is None:
        return None
    tax = 0 if check is None else _named(check, "sell_tax_bps", "sellTaxBps") or 0
    whole, deep = float(format_units(units, decimals)) * price * (1 - tax / 10_000), int(_named(coin, "gram_liquidity_nano", "gramLiquidityNano") or 0) / 1e9
    return whole / (1 + whole / deep) if whole > 0 and deep > 0 else 0.0


def ticker_of(s: Optional[str]) -> str:
    """``"Not"``, ``"$NOT"``, ``"USD₮"`` → what two tickers are compared by"""
    t = (s or "").strip()
    return (t[1:] if t.startswith("$") else t).replace("₮", "T").upper()
