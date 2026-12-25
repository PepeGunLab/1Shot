package check

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"slices"
	"testing"

	"github.com/pepegunlab/1shot/go/internal/cell"
)

func TestTheConstantsAreTheOnesOfAllLibraries(t *testing.T) {
	b, err := os.ReadFile("../../../vectors/constants.json")
	if err != nil {
		t.Skip("the constants are not here: they live beside the libraries, not in this module")
	}
	if !bytes.Equal(b, constantsFile) {
		t.Error("constants.json is not the one in vectors")
	}
	k := known()
	if len(k.StonfiRouters) < 51 || k.StonfiRouters[24].venue != "stonfi-v1" || len(k.Tonco) != 2 || k.Tonco[1].venue != "tonco-v2" || len(k.Hubs) != 3 || k.Hubs[0].pools[2][0] != hubSTONfi || k.CarryCurves[42] != (carry{489, 419}) || k.MaxGas != 600_000_000 || len(k.CpmmCodes) != 5 || len(k.RangeBorn) != 2 {
		t.Errorf("%+v", k)
	}
}

// A payload with changed bytes, its checksum made right again: the check does not break, and what it still takes promises what was agreed to the one it was agreed with.
func FuzzCheck(f *testing.F) {
	cases := load(f).Cases
	for i := range cases {
		f.Add(uint16(i), uint8(0), uint16(40+i), byte(1), uint16(3*i), byte(0x80), true)
	}
	table := crc32.MakeTable(crc32.Castagnoli)
	f.Fuzz(func(t *testing.T, which uint16, message uint8, at uint16, flip byte, at2 uint16, flip2 byte, seal bool) {
		c := &cases[int(which)%len(cases)]
		ask, q := askOf(c), requestOf(t, c.Request)
		m := &q.Messages[int(message)%len(q.Messages)]
		b, _ := base64.StdEncoding.DecodeString(m.Payload)
		b[int(at)%len(b)] ^= flip
		b[int(at2)%len(b)] ^= flip2
		if seal {
			binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.Checksum(b[:len(b)-4], table))
		}
		same := m.Payload
		m.Payload = base64.StdEncoding.EncodeToString(b)
		r, err := Check(context.Background(), q, ask, &answers{Case: c, t: t})
		if errors.Is(err, cell.ErrMistake) {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if err != nil {
			if r != nil {
				t.Fatal("refused, and a result all the same")
			}
			return
		}
		if m.Payload == same {
			return
		}
		if !seal {
			t.Fatalf("%s: a wrong checksum passes", c.Name)
		}
		// what may change and still pass: a number, a text, a limit beside the least amount, a little more asked for. Never what goes in, where, and to whom
		if len(r.Legs) != len(c.Expect.Legs) {
			t.Fatalf("%s: another number of legs passes", c.Name)
		}
		for i, l := range r.Legs {
			w := c.Expect.Legs[i]
			if l.AmountIn.String() != w.AmountIn || l.Venue != w.Venue || l.Pool != w.Pool || l.Hub != w.Hub || l.Gas.String() != w.GasNano {
				t.Fatalf("%s: another leg passes: %+v", c.Name, l)
			}
		}
		slices.Sort(r.Accounts)
		if !slices.Equal(r.Accounts, c.Expect.Accounts) {
			t.Fatalf("%s: other contracts pass", c.Name)
		}
	})
}
