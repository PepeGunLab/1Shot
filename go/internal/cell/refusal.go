// Package cell is just enough of TON's cells for reading a transaction before it is signed, and for making one with a key of one's own.
//
// The one who reads takes some sixty fields one after another, and any of them may turn out to be another than it has to be. So reading panics with a [Refusal], and every door of the library that lets data in
// catches it with [Catch]: none ever leaves the library.
package cell

import (
	"errors"
	"fmt"
)

// Refusal is why something was not taken.
type Refusal struct {
	Why string
	// Err is the error behind it, if there is one: a question to the chain that failed.
	Err error
}

func (r *Refusal) Error() string { return r.Why }

// Unwrap gives the error behind it.
func (r *Refusal) Unwrap() error { return r.Err }

// Need refuses when something is not as it has to be.
func Need(ok bool, why string) {
	if !ok {
		panic(&Refusal{Why: why})
	}
}

// ErrMistake: something else than a refusal stopped the reading. That is a mistake of this library, and a refusal all the same.
var ErrMistake = errors.New("a mistake in the library itself")

// Catch, deferred, turns a refusal into an error.
func Catch(err *error) {
	switch x := recover().(type) {
	case nil:
	case *Refusal:
		*err = x
	default:
		*err = &Refusal{Why: fmt.Sprintf("%v: %v", ErrMistake, x), Err: ErrMistake}
	}
}
