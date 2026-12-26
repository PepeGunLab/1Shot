"""Whether an answer holds together, before anything is made of it."""

from __future__ import annotations

import re
from typing import Any

from .models import Quote


def unsound(q: Quote, parts: int) -> str:
    """What is wrong with a quote's own numbers; "" when they hold together. The exchanges are asked for its least amount, so a small one beside a small slippage would be a guard that is not there: it is something, not
    above what is expected, and not lower than the slippage allows. On a sale the fees are looked at together with it, for the slippage is taken off before them. ``parts``: how many the swap is made of, each rounded
    down by itself (two units of room for each, and a hundredth of a per cent of the whole)."""
    amounts = (q.amount_in, q.amount_out, q.min_amount_out, q.fees.platform_fee_nano, q.fees.partner_fee_nano)
    if not all(isinstance(x, int) and not isinstance(x, bool) and 0 <= x < 10**40 for x in amounts):
        return "an amount that is no whole number"
    slip = q.slippage_bps
    if not isinstance(slip, int) or isinstance(slip, bool) or not 1 <= slip <= 10_000:
        return "a slippage that is none"
    fees = q.fees.platform_fee_nano + q.fees.partner_fee_nano if q.side == "sell" else 0
    out, least = q.amount_out + fees, q.min_amount_out + fees
    if least == fees:
        return "it promises nothing"
    if least > out:
        return "it promises more than it expects"
    floor = out * (10_000 - slip) // 10_000
    return "it promises less than its slippage allows" if least + 2 * max(1, parts) + floor // 10_000 < floor else ""


def signable(t: Any) -> bool:
    """a transaction as far as its form goes: a time, and messages with an address and an amount each"""
    if not isinstance(t, dict) or type(t.get("validUntil")) is not int or not isinstance(t.get("messages"), list) or not t["messages"]:
        return False
    return all(isinstance(m, dict) and isinstance(m.get("address"), str) and isinstance(m.get("amount"), str) and re.fullmatch(r"[0-9]{1,40}", m["amount"]) for m in t["messages"])
