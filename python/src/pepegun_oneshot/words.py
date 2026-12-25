"""Sentences for people, English or Russian: what to tell them of a quote before they agree, of an error, of how a swap ended.

    from pepegun_oneshot import explain
    explain(quote, "ru")    # every risk and every warning, one sentence each; nothing to know: []
    explain(quote, "ru", before)    # … and first of all how the price has changed since the quote before it
    explain(error, "ru")    # ["Самый маленький обмен здесь 0.1 GRAM."]
    explain(result, "ru")   # ["Готово: 1 208.4 NOT."]

What nobody has words for comes back as it is, never as nothing. Names of coins are strangers' words: they stand in a sentence as ``name_of`` has them.
"""

from __future__ import annotations

import json
import re
from pathlib import Path
from typing import Any, Iterable, Optional, Union

from .errors import OneShotError
from .models import Build, Quote, Received, SwapResult, Track
from .units import GRAM, fit, format_amount, name_of, word_of

_WORDS: "dict[str, Any]" = {}


def _say(group: str, keys: "Iterable[Optional[str]]", lang: str, values: "Optional[dict[str, Optional[str]]]" = None) -> Optional[str]:
    """the first of these there are words for, in its first form whose numbers are all known"""
    if not _WORDS:
        _WORDS.update(json.loads(Path(__file__).with_name("words.json").read_text("utf-8")))
    v, language = values or {}, "ru" if str(lang).lower().startswith("ru") else "en"
    for k in keys:
        forms = _WORDS[group].get(k, {}).get(language, ()) if k else ()
        for form in (forms,) if isinstance(forms, str) else forms:
            if all(v.get(x) for x in re.findall(r"\{(\w+)\}", form)):
                return re.sub(r"\{(\w+)\}", lambda m: str(v[m.group(1)]), form)
    return None


def _pct(bps: Any) -> Optional[str]:
    return f"{round(bps / 100, 2):g}%" if isinstance(bps, (int, float)) and not isinstance(bps, bool) else None


def _whole(x: Any) -> bool:
    return (isinstance(x, int) and not isinstance(x, bool) and x >= 0) or (isinstance(x, str) and re.fullmatch(r"[0-9]+", x) is not None)


def _gram(nano: Any) -> Optional[str]:
    return format_amount(nano, GRAM) if _whole(nano) else None


def _amount(units: Any, of: Any) -> Optional[str]:
    return format_amount(units, of) if of is not None and _whole(units) else None


def _sum(received: "Optional[list[Received]]") -> Optional[str]:
    return " + ".join(("" if x.exact else "≈ ") + format_amount(x.amount, x) for x in received) if received else None


def _since_then(q: Quote, before: Quote, lang: str) -> "list[str]":
    """what is different since the quote a person saw last"""
    from ._core import further

    now, was = _amount(q.amount_out, q.to), _amount(before.amount_out, before.to)
    out: "list[str]" = []
    if (q.amount_out, q.min_amount_out) != (before.amount_out, before.min_amount_out):
        out.append(str(_say("warnings", ["price_changed"], lang, {} if now == was else {"now": now, "was": was})))
    if further(q, before):
        out.append(str(_say("warnings", ["impact_changed"], lang, {"impact": _pct(q.price_impact_bps), "impact_was": _pct(before.price_impact_bps)})))
    return out


def _of_quote(q: Union[Quote, Build], lang: str, before: Optional[Quote]) -> "list[str]":
    from_, to, launch = getattr(q, "from_", None), getattr(q, "to", None), getattr(q, "launch", None)
    coin = from_ if q.side == "sell" else to
    hub = next((leg.stop for leg in (q.route.legs if q.route else ()) if leg.stop), None)
    imitates, check = getattr(coin, "imitates", None), getattr(coin, "check", None)
    v = {
        "in": _amount(q.amount_in, from_), "to": fit(to.symbol) if to else None, "most": _amount(launch.per_wallet, to) if launch else None, "hub": fit(hub.symbol) if hub else None, "stop": _amount(hub.min_amount, hub) if hub else None,
        "buy": _pct(check.buy_tax_bps) if check else None, "sell": _pct(check.sell_tax_bps) if check else None, "slippage": _pct(getattr(q, "slippage_bps", None)), "impact": _pct(q.price_impact_bps),
        "original": fit(imitates.symbol) if imitates else None,
    }  # fmt: skip
    out = _since_then(q, before, lang) if before is not None and isinstance(q, Quote) else []
    if imitates:
        out.append(str(_say("risks", ["imitates"], lang, v)))
    if check and check.verdict == "unknown":  # (nobody has looked: an empty list would say that there is nothing to know)
        out.append(str(_say("risks", ["unchecked"], lang)))
    for w in dict.fromkeys([*getattr(q, "must_accept", ()), *q.warnings]):
        out.append(_say("risks", [f"{w}:sell" if q.side == "sell" else None, w], lang, v) or _say("warnings", [f"{w}:{launch.cut}" if w == "amount_clamped" and launch and launch.cut else None, w], lang, v) or w)
    return out


def _of_error(e: OneShotError, lang: str) -> str:
    if e.track_id:
        return str(_say("errors", ["after"], lang))
    d = e.details
    q, close = d.get("quote"), d.get("close")
    return str(_say("errors", [f"{e.code}:{e.reason}" if e.reason else None, e.code, "?:none"], lang, {
        "min": _gram(d.get("minNano")), "max": _gram(d.get("maxNano")), "need": _gram(d.get("requiredNano")), "have": _gram(d.get("balanceNano")), "text": word_of(d["text"]) if isinstance(d.get("text"), str) else None, "close": ", ".join(name_of({"symbol": x}) for x in close) if close else None,
        "least": _amount(q.min_amount_out, q.to) if isinstance(q, Quote) else None, "impact": _pct(q.price_impact_bps) if isinstance(q, Quote) else None,
    }))  # fmt: skip


def _of_end(x: Union[Track, SwapResult], lang: str) -> str:
    """a result knows the fees of a sale, a track does not: each says which GRAM it means, for the two numbers differ"""
    result, t = isinstance(x, SwapResult), x.track if isinstance(x, SwapResult) else x
    came, late, s = x.net if isinstance(x, SwapResult) else x.received, x.sign_error, t.status
    key: Optional[str] = None
    if s == "refunded" and any(leg.reason == "graduated" for leg in t.legs):
        key = "refunded:graduated"
    elif s in ("unknown", "pending"):
        key = f"{s}:sent" if t.tx_hash else f"{s}:none"
    elif s == "expired" and late is not None:
        key = "expired:send_failed" if isinstance(late, OneShotError) and late.code == "send_failed" else "expired:error"
    got = _sum(came)
    told = _say("ends", [key, s], lang, {"got": got, "back": _sum(t.returned)}) or s
    sale = got is not None and s in ("success", "partial") and any(r.asset == GRAM for r in came)
    return f"{told} {_say('ends', ['note:net' if result else 'note:gross'], lang)}" if sale else told


def explain(x: "Union[Quote, Build, SwapResult, Track, Exception, str]", lang: str = "en", before: Optional[Quote] = None) -> "list[str]":
    """What to tell a person of a quote (or a build), an error, a result (or a track), or a bare code. ``lang``: ``"en"`` or ``"ru"``. ``before``: the quote they saw last (the second argument of ``confirm``), so that
    the first sentence says how the price has changed since."""
    if isinstance(x, str):
        return [next((s for s in (_say(g, [x], lang) for g in ("risks", "warnings", "errors", "ends")) if s), x)]
    if isinstance(x, OneShotError):
        return [_of_error(x, lang)]
    if isinstance(x, BaseException):
        if isinstance(x.__cause__, OneShotError):
            return [_of_error(x.__cause__, lang)]
        return [str(_say("errors", ["?"], lang))]
    return _of_quote(x, lang, before) if isinstance(x, (Quote, Build)) else [_of_end(x, lang)]
