package cell

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"math/big"
	"strings"
	"testing"
)

func text(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// sealed is a bag with its right checksum, whatever is in it.
func sealed(h string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(h, " ", ""))
	if err != nil {
		panic(err)
	}
	return binary.LittleEndian.AppendUint32(b, crc32.Checksum(b, castagnoli))
}

const (
	// two cells: the first has the byte 0x05 and refers to the second with 0xff
	good = "b5ee9c72 41 01 02 01 00 07 00 | 01 02 05 01 | 00 02 ff"
)

func TestOnlyOneFormOfABagIsTaken(t *testing.T) {
	bag := func(h string) []byte { return sealed(strings.ReplaceAll(h, "|", "")) }
	c, err := Parse(text(bag(good)))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Read()
	if n, next := s.Uint(8), s.Ref().Read(); n != 5 || next.Uint(8) != 255 {
		t.Error("another content")
	}
	if !bytes.Equal(c.BoC(), bag(good)) {
		t.Errorf("written as %x", c.BoC())
	}
	for what, h := range map[string]string{
		"another magic":                  "b5ee9c73 41 01 02 01 00 07 00 | 01 02 05 01 | 00 02 ff",
		"with an index":                  "b5ee9c72 c1 01 02 01 00 07 00 04 07 | 01 02 05 01 | 00 02 ff",
		"said to be without a checksum":  "b5ee9c72 01 01 02 01 00 07 00 | 01 02 05 01 | 00 02 ff",
		"two roots":                      "b5ee9c72 41 01 02 02 00 07 00 | 01 02 05 01 | 00 02 ff",
		"absent cells":                   "b5ee9c72 41 01 02 01 01 07 00 | 01 02 05 01 | 00 02 ff",
		"a root that is not the first":   "b5ee9c72 41 01 02 01 00 07 01 | 01 02 05 01 | 00 02 ff",
		"no cells":                       "b5ee9c72 41 01 00 01 00 00 00",
		"numbers wider than they need":   "b5ee9c72 42 01 0002 0001 0000 08 0000 | 01 02 05 0001 | 00 02 ff",
		"a length that is wrong":         "b5ee9c72 41 01 02 01 00 08 00 | 01 02 05 01 | 00 02 ff",
		"a byte too much":                "b5ee9c72 41 01 02 01 00 08 00 | 01 02 05 01 | 00 02 ff 00",
		"a cell nobody refers to":        "b5ee9c72 41 01 02 01 00 06 00 | 00 02 05 | 00 02 ff",
		"a cell that refers to itself":   "b5ee9c72 41 01 01 01 00 04 00 | 01 02 05 00",
		"a cell that refers back":        "b5ee9c72 41 01 02 01 00 08 00 | 01 02 05 01 | 01 02 ff 00",
		"a reference to nothing":         "b5ee9c72 41 01 01 01 00 04 00 | 01 02 05 01",
		"a cell twice":                   "b5ee9c72 41 01 03 01 00 0b 00 | 02 02 05 01 02 | 00 02 ff | 00 02 ff",
		"five references":                "b5ee9c72 41 01 02 01 00 0b 00 | 05 02 05 01 01 01 01 01 | 00 02 ff",
		"a level":                        "b5ee9c72 41 01 01 01 00 03 00 | 20 02 05",
		"an incomplete byte without end": "b5ee9c72 41 01 01 01 00 03 00 | 00 01 00",
		"an incomplete byte with none":   "b5ee9c72 41 01 01 01 00 03 00 | 00 01 80",
		"data that is cut":               "b5ee9c72 41 01 01 01 00 03 00 | 00 08 05",
	} {
		if _, err := Parse(text(bag(h))); err == nil {
			t.Errorf("%s is taken", what)
		} else if errors.Is(err, ErrMistake) {
			t.Errorf("%s: %v", what, err)
		}
	}
	b := bag(good)
	b[len(b)-1] ^= 1
	for what, s := range map[string]string{
		"a wrong checksum": text(b), "nothing": "", "no base64": "!!!!", "without its end": strings.TrimRight(text(bag(good)), "="), "in the other alphabet": base64.URLEncoding.EncodeToString(append(bag(good), 0xff, 0xff)),
		"a line's end inside": text(bag(good))[:8] + "\n" + text(bag(good))[8:], "a space before": " " + text(bag(good)), "an end more": text(bag(good)) + "=",
	} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%s is taken", what)
		}
	}
	// the same bytes written with other last bits in the text
	one := text(bag(good))
	for i, x := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/" {
		at := strings.IndexByte(one, '=') - 1
		if at < 0 {
			break
		}
		other := one[:at] + string(x) + one[at+1:]
		if b, err := base64.StdEncoding.DecodeString(other); err == nil && bytes.Equal(b, bag(good)) && other != one {
			if _, err := Parse(other); err == nil {
				t.Errorf("a second spelling is taken (%d)", i)
			}
		}
	}
	// what servers write is taken by the other reader: an index, no checksum, a cell twice
	for _, h := range []string{"b5ee9c72 c1 01 02 01 00 07 00 04 07 | 01 02 05 01 | 00 02 ff", "b5ee9c72 01 01 02 01 00 07 00 | 01 02 05 01 | 00 02 ff", "b5ee9c72 41 01 03 01 00 0b 00 | 02 02 05 01 02 | 00 02 ff | 00 02 ff"} {
		if _, err := ParseAny(bag(h)); err != nil {
			t.Errorf("%s: %v", h, err)
		}
	}
}

func TestReadAndWrite(t *testing.T) {
	wallet, master := "0:"+strings.Repeat("5a", 32), "-1:"+strings.Repeat("33", 32)
	inner := new(Builder).Uint(1, 1).Cell()
	n := new(big.Int).Lsh(big.NewInt(0x1234), 60)
	c := new(Builder).Bit(true).Uint(0x0123456789abcdef, 64).Uint(7, 100).Addr(wallet).Addr("").Addr(master).Coins(n).Coins(new(big.Int)).Bytes([]byte{1, 2}).Bit(true).Ref(inner).Bit(false).Cell()
	d, err := Parse(text(c.BoC()))
	if err != nil {
		t.Fatal(err)
	}
	s := d.Read()
	if !s.Bit() || s.Uint(64) != 0x0123456789abcdef || s.Uint(36) != 0 || s.Uint(64) != 7 || s.Addr() != wallet || s.Addr() != "" || s.Addr() != master || s.Coins().Cmp(n) != 0 || s.Coins().Sign() != 0 || !bytes.Equal(s.Bytes(2), []byte{1, 2}) || s.Maybe().Hash() != inner.Hash() || s.Maybe() != nil {
		t.Error("read is another thing than was written")
	}
	s.End()
	if d.Hash() != c.Hash() || d.Bits() != c.Bits() {
		t.Error("another cell")
	}
	for what, f := range map[string]func(){
		"a bit past the end": func() { inner.Read().Uint(2) }, "bytes past it": func() { inner.Read().Bytes(1) }, "a reference that is not there": func() { inner.Read().Ref() }, "something left over": func() { inner.Read().End() },
		"a leading zero": func() { new(Builder).Uint(1, 4).Uint(0, 8).Cell().Read().Coins() }, "an address of a variable length": func() { new(Builder).Uint(0b11, 2).Uint(0, 300).Cell().Read().Addr() },
		"an address outside": func() { new(Builder).Uint(0b01, 2).Uint(0, 300).Cell().Read().Addr() }, "an anycast": func() { new(Builder).Uint(0b101, 3).Uint(0, 300).Cell().Read().Addr() },
		"a cell known by its hash": func() { new(Builder).Ref(Known(strings.Repeat("11", 32), 3)).Cell().Read().Ref() }, "more bits than a cell holds": func() { new(Builder).Uint(0, 1024).Cell() },
		"a hash that is none": func() { Known("11", 0) }, "an address that is none": func() { new(Builder).Addr("0:11") }, "an amount below nothing": func() { new(Builder).Coins(big.NewInt(-1)) },
	} {
		err := func() (err error) { defer Catch(&err); f(); return nil }()
		if err == nil || errors.Is(err, ErrMistake) {
			t.Errorf("%s: %v", what, err)
		}
	}
	b := new(Builder).Uint(0, 3)
	first := b.Cell()
	b.Uint(31, 5)
	if first.Read().Uint(3) != 0 || first.Hash() != new(Builder).Uint(0, 3).Cell().Hash() || first.data[0] != 0 {
		t.Error("a cell changes with the builder it came from")
	}
}

func TestDictionary(t *testing.T) {
	key := func(b byte) string { return strings.Repeat(hex.EncodeToString([]byte{b}), 32) }
	leaf := func(label *Builder, v uint64) *Cell { return label.Uint(v, 8).Cell() }
	long := func(k string, from int) *Builder { // hml_long: 10, the length, the bits
		width, bits := 0, ""
		for n := 256 - from; n > 0; n >>= 1 {
			width++
		}
		b, _ := hex.DecodeString(k)
		for i := from; i < 256; i++ {
			bits += string('0' + b[i/8]>>(7-i%8)&1)
		}
		l := new(Builder).Uint(0b10, 2).Uint(uint64(256-from), width)
		for _, x := range bits {
			l.Bit(x == '1')
		}
		return l
	}
	left, right := leaf(long(key(0x01), 1), 7), leaf(new(Builder).Uint(0b111, 3).Uint(255, 8), 9) // (the right one: 255 ones, written as one bit over and over)
	root := new(Builder).Uint(0, 2).Ref(left).Ref(right).Cell()                                   // (an empty label)
	for k, want := range map[string]uint64{key(0x01): 7, key(0xff): 9} {
		if s := LookUp(root, k); s == nil || s.Uint(8) != want {
			t.Errorf("%s is not found", k)
		}
	}
	for _, k := range []string{key(0x02), key(0xfe), key(0x00)} {
		if LookUp(root, k) != nil {
			t.Errorf("%s is found", k)
		}
	}
	if s := LookUp(leaf(long(key(0x33), 0), 5), key(0x33)); s == nil || s.Uint(8) != 5 {
		t.Error("a dictionary of one")
	}
}

func TestAddresses(t *testing.T) {
	const raw = "0:b113a994b5024a16719f69139328eb759596c38a25f59028b146fecdc3621dfe"
	for s, bounce := range map[string]bool{"EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDs": true, "EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id/sDs": true, ForPeople(raw): false} {
		if got, b := Friendly(s); got != raw || b != bounce {
			t.Errorf("%s: %s %v", s, got, b)
		}
	}
	for _, s := range []string{"EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDt", "kQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_nhm", "", strings.Repeat("x", 48), "EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sD=", "0:11", "1:" + raw[2:], raw + "0"} {
		if got, err := Raw(s); err == nil {
			t.Errorf("%q is taken for %s", s, got)
		} else if errors.Is(err, ErrMistake) {
			t.Error(err)
		}
	}
	if got, err := Raw(" " + strings.ToUpper(raw) + "\n"); err != nil || got != raw {
		t.Error(got, err)
	}
}

// Whatever comes, the reader does not break; what it takes is one thing for both readers and stays so when it is written again.
func FuzzParse(f *testing.F) {
	f.Add(sealed(strings.NewReplacer("|", "", " ", "").Replace(good)), true)
	f.Add(new(Builder).Uint(0, 1000).Ref(new(Builder).Uint(5, 3).Cell()).Cell().BoC(), false)
	f.Fuzz(func(t *testing.T, b []byte, seal bool) {
		if seal && len(b) > 4 { // (else the checksum alone would refuse nearly everything)
			b = append([]byte(nil), b...)
			binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.Checksum(b[:len(b)-4], castagnoli))
		}
		any, err := ParseAny(b)
		strict, err2 := Parse(text(b))
		if errors.Is(err, ErrMistake) || errors.Is(err2, ErrMistake) {
			t.Fatal(err, err2)
		}
		if err2 != nil {
			return
		}
		if err != nil || any.Hash() != strict.Hash() {
			t.Fatalf("the two readers differ: %v", err)
		}
		if again, err := Parse(text(strict.BoC())); err != nil || again.Hash() != strict.Hash() {
			t.Fatalf("written again it is another thing: %v", err)
		}
	})
}

func FuzzFriendly(f *testing.F) {
	f.Add("EQCxE6mUtQJKFnGfaROTKOt1lZbDiiX1kCixRv7Nw2Id_sDs")
	f.Add("0:b113a994b5024a16719f69139328eb759596c38a25f59028b146fecdc3621dfe")
	f.Fuzz(func(t *testing.T, s string) {
		raw, err := Raw(s)
		if errors.Is(err, ErrMistake) {
			t.Fatal(err)
		}
		if err == nil {
			if again, err := Raw(raw); err != nil || again != raw {
				t.Fatal(raw, again, err)
			}
		}
	})
}
