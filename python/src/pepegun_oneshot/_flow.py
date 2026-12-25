"""One text for the plain and the asyncio client: the library's work is written as generators that yield what they need done (a request, a wait, a call of the user's own function, a question about the chain); one
of the two drivers below does it and sends the outcome back."""

from __future__ import annotations

import asyncio
import inspect
import time
from dataclasses import dataclass, field
from typing import Any, Awaitable, Callable, Generator, Mapping, Optional, Protocol


@dataclass
class Http:
    method: str
    url: str
    headers: Mapping[str, str]
    body: Optional[str]
    timeout: float


@dataclass
class Answer:
    status: int
    headers: Mapping[str, str]  # (names in lower case)
    text: str


@dataclass
class Sleep:
    seconds: float


@dataclass
class Call:
    f: Callable[..., Any]
    args: "tuple[Any, ...]" = ()


Flow = Generator[Any, Any, Any]


class GivenAsync(TypeError):
    """an ``async`` function where nobody can wait for it: it has not run, so nothing of it has happened"""


@dataclass
class Beside:
    """a call of the user's function, and what goes on beside it when it has said nothing for ``after`` seconds → ``(True, what the call gave)`` or ``(False, what the flow gave)``, whichever is there first. Without
    asyncio a call holds everything: there the call alone"""

    call: Call
    after: float
    flow: Callable[[], Flow]


class Transport(Protocol):
    def __call__(self, request: Http, /) -> Answer: ...


class AsyncTransport(Protocol):
    def __call__(self, request: Http, /) -> Awaitable[Answer]: ...


class OwnWallet(Protocol):
    """A wallet that signs by itself: ``ton.KeyWallet``, or an object of your own. ``asign`` is its coroutine for ``AsyncOneShot``; without one ``sign`` is called."""

    @property
    def address(self) -> str: ...

    @property
    def max_messages(self) -> int: ...

    def sign(self, transaction: "dict[str, Any]") -> Any: ...


@dataclass
class Driver:
    transport: Any
    #: (tests) the waits
    sleep: Any = None
    data: "dict[str, Any]" = field(default_factory=dict)

    def run(self, flow: Flow) -> Any:
        value: Any = None
        error: Optional[BaseException] = None
        while True:
            try:
                step = flow.throw(error) if error is not None else flow.send(value)
            except StopIteration as end:
                return end.value
            value, error = None, None
            try:
                if isinstance(step, Http):
                    value = self.transport(step)
                elif isinstance(step, Sleep):
                    (self.sleep or time.sleep)(step.seconds)
                elif isinstance(step, Beside):
                    value = (True, self._call(step.call))
                else:
                    value = self._call(step)
            except Exception as e:  # (the flow decides what it means)
                error = e
            except BaseException:  # (Ctrl-C: the generator is closed, so that nobody waits behind it)
                flow.close()
                raise

    def _call(self, step: Call) -> Any:
        value = step.f(*step.args)
        if inspect.iscoroutine(value):
            value.close()
            raise GivenAsync("an async function given to OneShot: use AsyncOneShot")
        if inspect.isawaitable(value):
            raise TypeError("something to await given back to OneShot: use AsyncOneShot")
        return value

    async def _acall(self, step: Call) -> Any:
        value = step.f(*step.args)
        return await value if inspect.isawaitable(value) else value

    async def _both(self, step: Beside) -> "tuple[bool, Any]":
        tasks = [asyncio.ensure_future(self._acall(step.call))]
        try:
            if not (await asyncio.wait(tasks, timeout=step.after))[0]:
                tasks.append(asyncio.ensure_future(self.arun(step.flow())))
                await asyncio.wait(tasks, return_when=asyncio.FIRST_COMPLETED)
            return (True, tasks[0].result()) if tasks[0].done() else (False, tasks[1].result())
        finally:
            for t in tasks:
                if not t.done():
                    t.cancel()
                    t.add_done_callback(lambda x: x.cancelled() or x.exception())  # (what it says later nobody listens to)

    async def arun(self, flow: Flow) -> Any:
        value: Any = None
        error: Optional[BaseException] = None
        while True:
            try:
                step = flow.throw(error) if error is not None else flow.send(value)
            except StopIteration as end:
                return end.value
            value, error = None, None
            try:
                if isinstance(step, Http):
                    value = await self.transport(step)
                elif isinstance(step, Sleep):
                    await (self.sleep or asyncio.sleep)(step.seconds)
                elif isinstance(step, Beside):
                    value = await self._both(step)
                else:
                    value = await self._acall(step)
            except Exception as e:
                error = e
            except BaseException:  # (cancelled: the generator is closed, nothing goes on behind it)
                flow.close()
                raise
