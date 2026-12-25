package cell

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"strings"
)

const magic = 0xb5ee9c72

// Parse reads the bag of cells of a message's payload, base64, and gives its root.
//
// It is strict on purpose. A payload is read twice in its life, here and by the wallet that signs it, so a bag that two readers could understand in two ways must not pass. Exactly one form is taken, the one
// the common libraries write: no index, a checksum, one root that is the first cell, every cell used, references only forward, no cell twice, not a byte more, and the base64 in its one proper spelling.
func Parse(s string) (root *Cell, err error) {
	defer Catch(&err)
	b := unbase64(s)
	r := &reader{b: b}
	Need(binary.BigEndian.Uint32(r.bytes(4)) == magic, "cell: no bag of cells")
	flags := r.int(1)
	size, off := flags&7, r.int(1)
	Need(flags>>3 == 0b01000 && size >= 1 && size <= 2 && off >= 1 && off <= 4, "cell: another form of a bag")
	n, roots, absent, total := r.int(size), r.int(size), r.int(size), r.int(off)
	Need(roots == 1 && absent == 0 && r.int(size) == 0 && n >= 1 && n <= 4096 && (size == 1) == (n < 256), "cell: another form of a bag")
	end := len(b) - 4
	Need(end == r.at+total && crc32.Checksum(b[:end], castagnoli) == binary.LittleEndian.Uint32(b[end:]), "cell: a wrong length or checksum")
	raws := make([]raw, n)
	for i := range raws {
		raws[i] = r.cell(i, n, size, true)
	}
	Need(r.at == end, "cell: a wrong length")
	cells, used, seen := make([]*Cell, n), make([]bool, n), make(map[[32]byte]bool, n)
	used[0] = true
	for i := n - 1; i >= 0; i-- {
		for _, k := range raws[i].refs {
			used[k] = true
		}
		c := raws[i].cell(cells)
		Need(!seen[c.hash], "cell: a cell twice")
		seen[c.hash], cells[i] = true, c
	}
	for _, u := range used {
		Need(u, "cell: a cell nobody refers to")
	}
	return cells[0], nil
}

// ParseAny reads the cells of a contract as a server writes them: with an index, without a checksum, a cell twice. What it gives is proven by its hash where that matters; [Parse] is for what is going to be
// signed.
func ParseAny(b []byte) (root *Cell, err error) {
	defer Catch(&err)
	const no = "cell: no bag of cells"
	r := &reader{b: b}
	Need(binary.BigEndian.Uint32(r.bytes(4)) == magic, no)
	flags := r.int(1)
	size, off := flags&7, r.int(1)
	Need(flags&0x18 == 0 && size >= 1 && size <= 3 && off >= 1 && off <= 4, no)
	n, roots, absent := r.int(size), r.int(size), r.int(size)
	r.int(off)
	top := r.int(size)
	Need(roots == 1 && absent == 0 && top < n && n <= 20_000, no)
	if flags&0x80 != 0 {
		r.bytes(n * off)
	}
	raws := make([]raw, n)
	for i := range raws {
		raws[i] = r.cell(i, n, size, false)
	}
	cells := make([]*Cell, n)
	for i := n - 1; i >= 0; i-- {
		cells[i] = raws[i].cell(cells)
	}
	return cells[top], nil
}

// BoC writes a cell and everything under it as one bag, in the form [Parse] takes.
func (c *Cell) BoC() []byte {
	// each cell once, and after all that refer to it: the reverse of the order in which a walk leaves them
	var order []*Cell
	place := map[[32]byte]int{}
	var walk func(*Cell)
	walk = func(c *Cell) {
		if _, been := place[c.hash]; been {
			return
		}
		place[c.hash] = -1
		for i := len(c.refs) - 1; i >= 0; i-- {
			walk(c.refs[i])
		}
		order = append(order, c)
	}
	walk(c)
	for i := range order {
		place[order[len(order)-1-i].hash] = i
	}
	size := 1
	if len(order) >= 256 {
		size = 2
	}
	number := func(b []byte, v, n int) []byte {
		for n--; n >= 0; n-- {
			b = append(b, byte(v>>(8*n)))
		}
		return b
	}
	var body []byte
	for i := len(order) - 1; i >= 0; i-- {
		body = append(body, order[i].content()...)
		for _, r := range order[i].refs {
			body = number(body, place[r.hash], size)
		}
	}
	off := 1
	for len(body)>>(8*off) > 0 {
		off++
	}
	b := []byte{0xb5, 0xee, 0x9c, 0x72, byte(0x40 | size), byte(off)}
	b = number(number(number(b, len(order), size), 1, size), 0, size)
	b = append(number(number(b, len(body), off), 0, size), body...)
	return binary.LittleEndian.AppendUint32(b, crc32.Checksum(b, castagnoli))
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// raw is a cell of a bag before the ones it refers to are made.
type raw struct {
	data   []byte
	bits   int
	refs   []int
	exotic bool
}

func (x raw) cell(made []*Cell) *Cell {
	refs := make([]*Cell, len(x.refs))
	for i, k := range x.refs {
		refs[i] = made[k]
	}
	return newCell(x.data, x.bits, refs, x.exotic)
}

type reader struct {
	b  []byte
	at int
}

func (r *reader) bytes(n int) []byte {
	Need(n <= len(r.b)-r.at, "cell: too short")
	r.at += n
	return r.b[r.at-n : r.at]
}

// int reads up to four bytes, the highest first. What does not fit in an int is a length no bag has.
func (r *reader) int(n int) int {
	var v uint64
	for _, x := range r.bytes(n) {
		v = v<<8 | uint64(x)
	}
	Need(v < 1<<31, "cell: a wrong length")
	return int(v)
}

// cell reads the i-th of n cells. strict: an incomplete last byte with nothing in it but its end is a second way to write the same cell, and is not taken.
func (r *reader) cell(i, n, size int, strict bool) raw {
	d1, d2 := r.int(1), r.int(1)
	Need(d1&0xf0 == 0 && d1&7 <= 4, "cell: a cell of another form")
	x := raw{data: append([]byte(nil), r.bytes((d2+1)/2)...), bits: d2 / 2 * 8, refs: make([]int, d1&7), exotic: d1&8 != 0}
	if d2&1 == 1 {
		last := &x.data[len(x.data)-1]
		Need(*last != 0 && (!strict || *last&0x7f != 0), "cell: a cell without its end")
		k := 7
		for v := *last; v&1 == 0; v >>= 1 {
			k--
		}
		x.bits += k
		*last &= *last - 1
	}
	for j := range x.refs {
		k := r.int(size)
		Need(k > i && k < n, "cell: a reference that does not go forward")
		x.refs[j] = k
	}
	return x
}

// unbase64 takes the standard alphabet, padded, and of all spellings the proper one alone: what a text means and what it looks like must be one thing.
func unbase64(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	Need(err == nil && len(b) > 0 && base64.StdEncoding.EncodeToString(b) == s, "cell: not base64")
	return b
}

// Friendly reads an address as people pass it on ("EQ…", "UQ…"): "0:<hex>" or "-1:<hex>", and whether what is sent there comes back when nobody can take it. The checksum has to be right; an address of the
// test network is none.
func Friendly(s string) (raw string, bounce bool) {
	Need(len(s) == 48 && !(strings.ContainsAny(s, "-_") && strings.ContainsAny(s, "+/")) && !strings.Contains(s, "="), "cell: no address")
	b := unbase64(strings.NewReplacer("-", "+", "_", "/").Replace(s))
	Need(binary.BigEndian.Uint16(b[34:]) == crc16(b[:34]) && (b[0] == 0x11 || b[0] == 0x51) && (b[1] == 0 || b[1] == 255), "cell: no address of the main network")
	chain := "0:"
	if b[1] == 255 {
		chain = "-1:"
	}
	return chain + hex.EncodeToString(b[2:34]), b[0] == 0x11
}

// ForPeople writes an address as people know a wallet's: "UQ…", without a bounce.
func ForPeople(raw string) string { return shown(0x51, raw) }

// Contract writes an address as people know a coin's: "EQ…".
func Contract(raw string) string { return shown(0x11, raw) }

func shown(tag byte, raw string) string {
	b := append([]byte{tag}, new(Builder).Place(raw).data...)
	return base64.URLEncoding.EncodeToString(binary.BigEndian.AppendUint16(b, crc16(b)))
}

func crc16(b []byte) (crc uint16) {
	for _, x := range b {
		crc ^= uint16(x) << 8
		for i := 0; i < 8; i++ {
			carry := crc&0x8000 != 0
			if crc <<= 1; carry {
				crc ^= 0x1021
			}
		}
	}
	return crc
}

// Raw reads an address in any form as "0:<hex>" or "-1:<hex>".
func Raw(a string) (raw string, err error) {
	defer Catch(&err)
	a = strings.TrimSpace(a)
	if chain, hash, ok := strings.Cut(a, ":"); ok && (chain == "0" || chain == "-1") && len(hash) == 64 && strings.Trim(hash, "0123456789abcdefABCDEF") == "" {
		return strings.ToLower(a), nil
	}
	raw, _ = Friendly(a)
	return raw, nil
}
