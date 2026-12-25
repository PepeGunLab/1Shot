package oneshot

import (
	"slices"
	"time"
)

// room is how many requests are worked on at once: the service takes so many of a key's quotes, tables and builds together, and so many of its small questions. That is not known before it says "too much at once".
type room struct {
	out, most int // most: 0 while it is not known
	until     time.Time
}

func (r *room) full(now time.Time) bool {
	if !now.Before(r.until) {
		r.most = 0
	}
	return r.most > 0 && r.out >= r.most
}

// busy: one more was refused. For a minute no more than are out there without it.
func (r *room) busy(now time.Time) { r.most, r.until = max(1, r.out), now.Add(time.Minute) }

// line is where the requests of one class stand, so that a burst waits and does not fail. What it knows of the free places it has from the answers: a bucket seen from outside. Nothing here waits by itself: it is
// arithmetic on a clock that is handed in, and whoever stands in the line asks again. The client's lock guards it.
type line struct {
	room *room
	// who stands here, by the order in which they came; the numbers of those on their way
	waiting    []int
	out        map[int]bool
	came, sent int
	// nobody goes before this: the service asked for it
	shut time.Time
	// the places known to be free (not known: all of them may be), when the next one comes back, how far apart they come, when all are back; the youngest request that told it
	known      bool
	left, told int
	next, full time.Time
	step       time.Duration
}

func (l *line) join() int {
	l.came++
	l.waiting = append(l.waiting, l.came)
	return l.came
}

// rejoin puts one back in the place it had: before all who came later.
func (l *line) rejoin(me int) {
	i, _ := slices.BinarySearch(l.waiting, me)
	l.waiting = slices.Insert(l.waiting, i, me)
}

func (l *line) leave(me int) {
	if i := slices.Index(l.waiting, me); i >= 0 {
		l.waiting = slices.Delete(l.waiting, i, i+1)
	}
}

// due is how long until its turn, as far as that can be told. (0 may still mean: somebody stands before it, or there is no room.)
func (l *line) due(me int, now time.Time) time.Duration {
	if !now.Before(l.full) {
		l.known = false
	}
	before, shut := slices.Index(l.waiting, me), max(0, l.shut.Sub(now))
	switch {
	case !l.known:
		return shut
	case l.left > 0:
		return shut + time.Duration(max(0, before-l.left+1))*l.step
	}
	return max(shut, l.next.Sub(now)) + time.Duration(before)*l.step
}

// leaves gives its number on the way; 0 for not yet.
func (l *line) leaves(me int, now time.Time) int {
	if l.waiting[0] != me || l.due(me, now) > 0 || l.room.full(now) {
		return 0
	}
	l.waiting = slices.Delete(l.waiting, 0, 1)
	l.room.out++
	if l.known {
		l.left, l.full = max(0, l.left-1), l.full.Add(l.step)
		if l.left == 0 {
			l.next = now.Add(l.step)
		}
	}
	l.sent++
	l.out[l.sent] = true
	return l.sent
}

// back: its answer is there, or none will come.
func (l *line) back(n int) {
	if l.out[n] {
		delete(l.out, n)
		l.room.out--
	}
}

// hear takes what an answer says of the places: so many were left when it was counted, and those sent after it have taken theirs. An older word than the last one says nothing new.
func (l *line) hear(n int, x Limits, now time.Time) {
	if n < l.told || x.Limit <= 0 {
		return
	}
	later := 0
	for o := range l.out {
		if o > n {
			later++
		}
	}
	l.told, l.known, l.left, l.step = n, true, max(0, x.Remaining-later), x.Reset/time.Duration(max(1, x.Limit-x.Remaining))
	l.full = now.Add(x.Reset + time.Duration(later)*l.step)
	if l.left == 0 {
		l.next = now.Add(l.step)
	}
}

// refused: the whole line stands still for so long.
func (l *line) refused(now time.Time, d time.Duration) {
	if t := now.Add(d); t.After(l.shut) {
		l.shut = t
	}
}

// tick is how soon to look again when only somebody else has to be done first.
func (l *line) tick(me int) time.Duration {
	return time.Duration(1+min(40, slices.Index(l.waiting, me))) * 20 * time.Millisecond
}
