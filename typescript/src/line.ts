/**
 * The line in which the requests of one class stand, so that a burst waits and does not fail. What it knows of the free places it has from the answers: a bucket seen from outside. Nothing here waits by itself: it
 * is arithmetic on a clock that is handed in (ms), and whoever stands in the line asks again.
 */

/** How many are worked on at once: the service takes so many of a key's quotes, tables and builds together, and so many of its small questions. Not known before it says «too much at once» */
export class Room {
  out = 0; private most = Infinity; private until = 0;
  full(now: number): boolean { if (now >= this.until) this.most = Infinity; return this.out >= this.most; }
  /** one more was refused: for a minute no more than are out there without it */
  busy(now: number): void { this.most = Math.max(1, this.out); this.until = now + 60_000; }
}

export class Line {
  /** who stands here, by the order in which they came; the numbers of those on their way */
  private readonly waiting: number[] = []; private readonly out = new Set<number>(); private came = 0; private sent = 0;
  /** nobody goes before this: the service asked for it */ private shut = 0;
  /** the places known to be free (null: not known, or all of them), when the next one comes back, how far apart they come, when all are back; the youngest request that told it */
  private left: number | null = null; private next = 0; private step = 0; private full = 0; private told = 0;
  constructor(readonly room: Room) {}

  join(): number { const me = ++this.came; this.waiting.push(me); return me; }
  /** … again, in the place it had: before all who came later */
  rejoin(me: number): void { const i = this.waiting.findIndex((x) => x > me); this.waiting.splice(i < 0 ? this.waiting.length : i, 0, me); }
  leave(me: number): void { const i = this.waiting.indexOf(me); if (i >= 0) this.waiting.splice(i, 1); }

  /** how long until its turn, as far as that can be told. (0 may still mean: somebody stands before it, or there is no room) */
  due(me: number, now: number): number {
    if (now >= this.full) this.left = null;
    const { left } = this, before = this.waiting.indexOf(me), shut = Math.max(0, this.shut - now);
    return left === null ? shut : left > 0 ? shut + Math.max(0, before - left + 1) * this.step : Math.max(shut, this.next - now) + before * this.step;
  }
  /** its number on the way; null: not yet */
  go(me: number, now: number): number | null {
    if (this.waiting[0] !== me || this.due(me, now) > 0 || this.room.full(now)) return null;
    this.waiting.shift(); this.room.out++;
    if (this.left !== null) { this.left = Math.max(0, this.left - 1); this.full += this.step; if (!this.left) this.next = now + this.step; }
    this.out.add(++this.sent);
    return this.sent;
  }
  /** its answer is there, or none will come */
  back(n: number): void { if (this.out.delete(n)) this.room.out--; }
  /** what an answer says of the places: so many were left when it was counted, and those sent after it have taken theirs. An older word than the last one says nothing new */
  hear(n: number, t: { limit: number; remaining: number; reset: number }, now: number): void {
    if (n < this.told || !(t.limit > 0)) return;
    this.told = n;
    const later = [...this.out].filter((x) => x > n).length;
    this.left = Math.max(0, t.remaining - later);
    this.step = (t.reset * 1_000) / Math.max(1, t.limit - t.remaining);
    this.full = now + t.reset * 1_000 + later * this.step;
    if (!this.left) this.next = now + this.step;
  }
  /** refused: the whole line stands still for so long */
  refused(now: number, ms: number): void { this.shut = Math.max(this.shut, now + ms); }
  /** how soon to look again when only somebody else has to be done first */
  tick(me: number): number { return 20 * (1 + Math.min(40, Math.max(0, this.waiting.indexOf(me)))); }
}
