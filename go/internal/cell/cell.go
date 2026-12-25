package cell

import (
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"math/bits"
	"slices"
	"strconv"
	"strings"
)

// A Cell is up to 1023 bits and four references to others. It does not change after it is made, so many goroutines may read it.
type Cell struct {
	data   []byte
	bits   int
	refs   []*Cell
	exotic bool
	cut    bool // known by its hash and depth alone
	hash   [32]byte
	depth  int
}

func newCell(data []byte, bits int, refs []*Cell, exotic bool) *Cell {
	c := &Cell{data: data, bits: bits, refs: refs, exotic: exotic}
	m := c.content()
	for _, r := range refs {
		c.depth = max(c.depth, r.depth+1)
		m = append(m, byte(r.depth>>8), byte(r.depth))
	}
	for _, r := range refs {
		m = append(m, r.hash[:]...)
	}
	c.hash = sha256.Sum256(m)
	return c
}

// content is a cell as it is hashed and written down: two bytes about it and its data, with a bit that ends an incomplete last byte.
func (c *Cell) content() []byte {
	n := (c.bits + 7) / 8
	m := make([]byte, 2, 2+n+34*len(c.refs))
	m[0], m[1] = byte(len(c.refs)), byte(c.bits/8+n)
	if c.exotic {
		m[0] |= 8
	}
	m = append(m, c.data[:n]...)
	if k := c.bits % 8; k != 0 {
		m[1+n] = m[1+n]&(0xff<<(8-k)) | 0x80>>k
	}
	return m
}

// Known is a cell of which only the hash (in hex) and the depth are at hand, as of a contract's code named in a constant: all that an address needs of it.
func Known(hash string, depth int) *Cell {
	b, err := hex.DecodeString(hash)
	Need(err == nil && len(b) == 32, "cell: a hash that is none")
	return &Cell{cut: true, depth: depth, hash: [32]byte(b)}
}

// Hash is the cell's representation hash.
func (c *Cell) Hash() [32]byte { return c.hash }

// HexHash is the same in hex.
func (c *Cell) HexHash() string { return hex.EncodeToString(c.hash[:]) }

// Bits is how many bits it holds.
func (c *Cell) Bits() int { return c.bits }

// Read gives a reader of the cell's content.
func (c *Cell) Read() *Slice {
	Need(!c.exotic && !c.cut, "cell: a library where data should be")
	return &Slice{c: c}
}

// Slice reads a cell from its first bit on. A read past the end, or of something that is not there, is a refusal.
type Slice struct {
	c       *Cell
	at, ref int
}

// Left is how many bits are left, Refs how many references.
func (s *Slice) Left() int { return s.c.bits - s.at }
func (s *Slice) Refs() int { return len(s.c.refs) - s.ref }

// Bit reads one bit.
func (s *Slice) Bit() bool {
	Need(s.Left() > 0, "cell: too short")
	b := s.c.data[s.at/8]>>(7-s.at%8)&1 == 1
	s.at++
	return b
}

// Uint reads a number of up to 64 bits.
func (s *Slice) Uint(n int) uint64 {
	Need(n <= s.Left(), "cell: too short")
	var v uint64
	for ; n > 0; n-- {
		v = v<<1 | uint64(s.c.data[s.at/8]>>(7-s.at%8)&1)
		s.at++
	}
	return v
}

// Skip passes over n bits.
func (s *Slice) Skip(n int) {
	Need(n <= s.Left(), "cell: too short")
	s.at += n
}

// Bytes reads n whole bytes, from wherever the slice stands.
func (s *Slice) Bytes(n int) []byte {
	Need(8*n <= s.Left(), "cell: too short")
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(s.Uint(8))
	}
	return b
}

// text reads n bits as the characters 0 and 1.
func (s *Slice) text(n int) string {
	Need(n <= s.Left(), "cell: too short")
	b := make([]byte, n)
	for i := range b {
		b[i] = '0'
		if s.Bit() {
			b[i] = '1'
		}
	}
	return string(b)
}

// Coins reads an amount: four bits of length, then so many bytes.
func (s *Slice) Coins() *big.Int {
	b := s.Bytes(int(s.Uint(4)))
	Need(len(b) == 0 || b[0] != 0, "cell: an amount with a leading zero")
	return new(big.Int).SetBytes(b)
}

// Addr reads a plain address as "0:<hex>" or "-1:<hex>", "" for none. Any other form is a refusal.
func (s *Slice) Addr() string {
	kind := s.Uint(2)
	if kind == 0 {
		return ""
	}
	Need(kind == 2 && !s.Bit(), "cell: an address of another form")
	return s.Place()
}

// Place reads the workchain and the 256 bits of an address.
func (s *Slice) Place() string {
	chain := "-1"
	if wc := s.Uint(8); wc != 255 {
		chain = strconv.FormatUint(wc, 10)
	}
	return chain + ":" + hex.EncodeToString(s.Bytes(32))
}

// Ref reads a reference.
func (s *Slice) Ref() *Cell {
	Need(s.Refs() > 0, "cell: a reference is missing")
	c := s.c.refs[s.ref]
	s.ref++
	Need(!c.cut, "cell: a cut reference")
	return c
}

// Maybe reads a bit and, if it is set, a reference; nil when there is none.
func (s *Slice) Maybe() *Cell {
	if !s.Bit() {
		return nil
	}
	return s.Ref()
}

// End says that nothing may be left: a field this reader does not know makes a message it does not know.
func (s *Slice) End() { Need(s.Left() == 0 && s.Refs() == 0, "cell: something is left over") }

// LookUp finds the value of a 256-bit key (in hex) in a dictionary; nil when it is not there.
func LookUp(dict *Cell, key string) *Slice {
	b, err := hex.DecodeString(key)
	Need(err == nil && len(b) == 32, "cell: a key of another length")
	k := (&Slice{c: &Cell{data: b, bits: 256}}).text(256)
	for c := dict; ; {
		s, width, label := c.Read(), bits.Len(uint(len(k))), ""
		switch {
		case !s.Bit(): // a short label: its length in ones
			n := 0
			for s.Bit() {
				n++
			}
			label = s.text(n)
		case !s.Bit(): // a long one
			label = s.text(int(s.Uint(width)))
		default: // one bit over and over
			b := "0"
			if s.Bit() {
				b = "1"
			}
			label = strings.Repeat(b, int(s.Uint(width)))
		}
		if !strings.HasPrefix(k, label) {
			return nil
		}
		if k = k[len(label):]; k == "" {
			return s
		}
		left, right := s.Ref(), s.Ref()
		c = left
		if k[0] == '1' {
			c = right
		}
		k = k[1:]
	}
}

// Builder makes a cell. Its methods write one after another and give the builder back.
type Builder struct {
	data []byte
	bits int
	refs []*Cell
}

// Bit writes one bit.
func (b *Builder) Bit(v bool) *Builder {
	if b.bits%8 == 0 {
		b.data = append(b.data, 0)
	}
	if v {
		b.data[b.bits/8] |= 0x80 >> (b.bits % 8)
	}
	b.bits++
	return b
}

// Uint writes a number of n bits, up to 64 of them from the number, zeros before that.
func (b *Builder) Uint(v uint64, n int) *Builder {
	for i := n - 1; i >= 0; i-- {
		b.Bit(i < 64 && v>>i&1 == 1)
	}
	return b
}

// Bytes writes whole bytes.
func (b *Builder) Bytes(v []byte) *Builder {
	for _, x := range v {
		b.Uint(uint64(x), 8)
	}
	return b
}

// Place writes the workchain and the 256 bits of an address.
func (b *Builder) Place(a string) *Builder {
	chain, hash, _ := strings.Cut(a, ":")
	wc, err := strconv.ParseInt(chain, 10, 9)
	h, err2 := hex.DecodeString(hash)
	Need(err == nil && err2 == nil && len(h) == 32, "cell: no address")
	return b.Uint(uint64(byte(wc)), 8).Bytes(h)
}

// Addr writes an address as a message carries it, "" as none.
func (b *Builder) Addr(a string) *Builder {
	if a == "" {
		return b.Uint(0, 2)
	}
	return b.Uint(4, 3).Place(a)
}

// Coins writes an amount.
func (b *Builder) Coins(v *big.Int) *Builder {
	x := v.Bytes()
	Need(v.Sign() >= 0 && len(x) < 16, "cell: an amount that is none")
	return b.Uint(uint64(len(x)), 4).Bytes(x)
}

// Ref writes a reference.
func (b *Builder) Ref(c *Cell) *Builder {
	b.refs = append(b.refs, c)
	return b
}

// Put writes everything another cell holds.
func (b *Builder) Put(c *Cell) *Builder {
	for i := 0; i < c.bits; i++ {
		b.Bit(c.data[i/8]>>(7-i%8)&1 == 1)
	}
	b.refs = append(b.refs, c.refs...)
	return b
}

// Fits says whether everything another cell holds can still be written after so many bits more.
func (b *Builder) Fits(c *Cell, more int) bool {
	return !c.exotic && b.bits+more+c.bits <= 1023 && len(b.refs)+len(c.refs) <= 4
}

// Cell is what was written so far. The builder may go on afterwards.
func (b *Builder) Cell() *Cell {
	Need(b.bits <= 1023 && len(b.refs) <= 4, "cell: more than a cell holds")
	return newCell(slices.Clone(b.data), b.bits, slices.Clone(b.refs), false)
}

// AddressOf is the address in the basechain of a contract deployed with this code and this data.
func AddressOf(code, data *Cell) string { return "0:" + StateInit(code, data).HexHash() }

// StateInit is that contract's first state.
func StateInit(code, data *Cell) *Cell {
	return new(Builder).Uint(0b00110, 5).Ref(code).Ref(data).Cell()
}
