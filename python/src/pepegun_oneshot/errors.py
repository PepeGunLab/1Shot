"""Everything this library raises."""

from __future__ import annotations

from typing import Any, Mapping, Optional

_AGAIN = frozenset({"rate_limited", "unavailable", "network_error"})
_REQUOTE = frozenset({"quote_moved", "quote_expired", "invalid_quote", "price_moved"})


class OneShotError(Exception):
    """``code`` says what happened, ``reason`` why in more detail, ``retryable`` and ``requote`` what helps.

    The service's codes: invalid_request, invalid_quote, unauthorized, forbidden, not_found, quote_moved, quote_expired, risk_not_accepted, unsupported_pair, unsupported_token, unknown_token, no_market,
    no_route, taxed_token, amount_too_small, amount_too_large, insufficient_funds, wallet_locked (``unlock()`` first), wallet_message_limit, rate_limited, internal, not_implemented, unavailable … new ones may
    appear.

    This library's own: ``network_error`` no answer came · ``bad_response`` an answer that is not the service's · ``not_buildable`` a quote that is only for showing · ``declined`` ``confirm`` said no ·
    ``price_moved`` a new quote gives less than what was agreed to (it is in ``details["quote"]``) · ``high_impact`` the swap moves the price further than ``max_impact_bps`` (15 % when there is no ``confirm``) · ``unverified`` the transaction could not be proven and was not given to the wallet · ``rejected`` the wallet
    said no, nothing was sent · ``send_failed`` a wallet with its own key signed, and no server took the message for certain; ``swap()`` never raises it: it asks the chain, and the result has it as ``sign_error`` ·
    ``track_lost`` the end of a swap could not be learnt · ``aborted`` an error of your own ``on_status`` or ``on_sign_error`` · ``closed`` a watch that is over was asked for something. After the wallet was asked
    every error has ``track_id``: ``wait(e.track_id)`` tells what became of the swap.
    """

    def __init__(self, code: str, message: str, *, status: int = 0, details: Optional[Mapping[str, Any]] = None, request_id: Optional[str] = None, retry_after: Optional[float] = None) -> None:
        super().__init__(message)
        self.code = code
        self.message = message
        #: the HTTP status; 0: no answer, or the error is this library's own
        self.status = status
        self.details: dict[str, Any] = dict(details or {})
        reason = self.details.get("reason")
        self.reason: Optional[str] = reason if isinstance(reason, str) else None
        #: for a question to us about this very request
        self.request_id = request_id
        #: seconds the server asks to wait
        self.retry_after = retry_after

    @property
    def retryable(self) -> bool:
        """The same request may work in a moment (this library has already asked again ``retries`` times)."""
        return self.code in _AGAIN and not self.requote

    @property
    def requote(self) -> bool:
        """A new quote helps; the same request again does not."""
        return self.code in _REQUOTE or (self.code == "unavailable" and self.reason == "build-check")

    @property
    def track_id(self) -> Optional[str]:
        """Set: the wallet was asked already and the swap may have gone out. Never swap again then: ``shot.wait(e.track_id)`` tells what became of it. None: nothing was sent."""
        t = self.details.get("track_id")
        return t if isinstance(t, str) else None

    def __str__(self) -> str:
        return f"{self.code}{f' ({self.reason})' if self.reason else ''}: {self.message}"

    def __repr__(self) -> str:
        return f"OneShotError(code={self.code!r}, reason={self.reason!r}, status={self.status}, message={self.message!r}, request_id={self.request_id!r})"
