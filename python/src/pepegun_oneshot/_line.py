"""The line in which the requests of one class stand, so that a burst waits and does not fail. What it knows of the free places it has from the answers: a bucket seen from outside. Nothing here waits by itself: it is
arithmetic on a clock that is handed in (seconds), and whoever stands in the line asks again."""

from __future__ import annotations

import bisect
import math
from typing import Optional


class Room:
    """How many are worked on at once: the service takes so many of a key's quotes, tables and builds together, and so many of its small questions. Not known before it says «too much at once»."""

    def __init__(self) -> None:
        self.out, self._most, self._until = 0, math.inf, 0.0

    def full(self, now: float) -> bool:
        if now >= self._until:
            self._most = math.inf
        return self.out >= self._most

    def busy(self, now: float) -> None:
        """one more was refused: for a minute no more than are out there without it"""
        self._most, self._until = max(1, self.out), now + 60


class Line:
    def __init__(self, room: Room) -> None:
        self.room = room
        #: who stands here, by the order in which they came; the numbers of those on their way
        self._waiting: "list[int]" = []
        self._out: "set[int]" = set()
        self._came = self._sent = 0
        #: nobody goes before this: the service asked for it
        self._shut = 0.0
        #: the places known to be free (None: not known, or all of them), when the next one comes back, how far apart they come, when all are back; the youngest request that told it
        self._left: Optional[int] = None
        self._next = self._step = self._full = 0.0
        self._told = 0

    def join(self) -> int:
        self._came += 1
        self._waiting.append(self._came)
        return self._came

    def rejoin(self, me: int) -> None:
        """again, in the place it had: before all who came later"""
        bisect.insort(self._waiting, me)

    def leave(self, me: int) -> None:
        if me in self._waiting:
            self._waiting.remove(me)

    def due(self, me: int, now: float) -> float:
        """how long until its turn, as far as that can be told. (0 may still mean: somebody stands before it, or there is no room)"""
        if now >= self._full:
            self._left = None
        shut, before = max(0.0, self._shut - now), self._waiting.index(me)
        if self._left is None:
            return shut
        if self._left > 0:
            return shut + max(0, before - self._left + 1) * self._step
        return max(shut, self._next - now) + before * self._step

    def go(self, me: int, now: float) -> Optional[int]:
        """its number on the way; None: not yet"""
        if self._waiting[0] != me or self.due(me, now) > 0 or self.room.full(now):
            return None
        self._waiting.pop(0)
        self.room.out += 1
        if self._left is not None:
            self._left = max(0, self._left - 1)
            self._full += self._step
            if not self._left:
                self._next = now + self._step
        self._sent += 1
        self._out.add(self._sent)
        return self._sent

    def back(self, n: int) -> None:
        """its answer is there, or none will come"""
        if n in self._out:
            self._out.remove(n)
            self.room.out -= 1

    def hear(self, n: int, limit: int, remaining: int, reset: float, now: float) -> None:
        """what an answer says of the places: so many were left when it was counted, and those sent after it have taken theirs. An older word than the last one says nothing new"""
        if n < self._told or limit <= 0:
            return
        self._told, later = n, sum(1 for x in self._out if x > n)
        self._left, self._step = max(0, remaining - later), reset / max(1, limit - remaining)
        self._full = now + reset + later * self._step
        if not self._left:
            self._next = now + self._step

    def refused(self, now: float, seconds: float) -> None:
        """the whole line stands still for so long"""
        self._shut = max(self._shut, now + seconds)

    def tick(self, me: int) -> float:
        """how soon to look again when only somebody else has to be done first"""
        return 0.02 * (1 + min(40, self._waiting.index(me)))
