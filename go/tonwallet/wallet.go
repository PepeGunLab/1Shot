// Package tonwallet is a wallet whose key is yours: for a bot, a service, a script. It goes into a swap by itself:
//
//	mine, err := tonwallet.New(os.Getenv("WALLET_WORDS"), tonwallet.Options{TonCenterKey: os.Getenv("TONCENTER_KEY")})
//	…
//	res, err := shot.Swap(ctx, oneshot.SwapParams{From: oneshot.GRAM, To: coin, Amount: oneshot.MustParseGram("10"), Wallet: mine})
//
// All messages of a swap go in one signature, one swap after another. The key stays inside: it is not stored, sent or logged anywhere, and printing a [Wallet] does not show it.
//
// Make one Wallet for one wallet and share it: it may be used from many goroutines at once. Two of the same key would take the same number, and one of the two swaps would be lost.
package tonwallet

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha512"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/internal/cell"
	"github.com/pepegunlab/1shot/go/internal/server"
)

// Version is a kind of wallet. The same words have another address in each.
type Version string

const (
	V5R1 Version = "v5r1" // W5: up to 255 messages at once
	V4R2 Version = "v4r2" // the older one: four
)

// Options say more about a wallet. All of them may be left out.
type Options struct {
	// Version is V5R1 when left out.
	Version Version
	// TonCenterKey is your key at toncenter.com, where the wallet's number is asked and the signed messages go. Without one it is asked once a second at the most. Endpoint is another address of the same API (that of
	// its jsonRPC), HTTPClient another client than http.DefaultClient.
	TonCenterKey string
	Endpoint     string
	HTTPClient   *http.Client
	// Network is asked and told instead of TON Center: a node of your own, another library's client.
	Network Network
}

// Network is what a wallet needs of the network.
type Network interface {
	// Seqno is the wallet's number, how many transactions it has made with its key: 0 for a wallet that is not on the chain yet.
	Seqno(ctx context.Context, address string) (uint32, error)
	// Send hands a signed message over, a bag of cells. An error means that it is not certain to have been taken: the very same message is handed over again then.
	Send(ctx context.Context, message []byte) error
}

// Wallet signs with a key of its own. It is an oneshot.Wallet.
type Wallet struct {
	version Version
	raw     string
	address string
	most    int
	id      uint64
	code    *cell.Cell
	data    *cell.Cell
	sign    func([]byte) []byte // (the key is in here alone)
	net     Network

	turn chan struct{} // one swap after another
	last uint32        // the number of the one before, and until when it may still be on its way
	busy time.Time

	now   func() time.Time
	pause func(context.Context, time.Duration) error
}

var _ oneshot.Wallet = (*Wallet)(nil)

// New makes the wallet behind the 24 words of a TON wallet. Words with a password are not supported.
//
// The words are checked before anything is made of them, each against TON's list and all of them together: a mistyped one would open another wallet, an empty one, and nobody would be told. The error names a word that is
// none by its number alone.
func New(words string, o Options) (*Wallet, error) {
	seed, err := seedOf(words)
	if err != nil {
		return nil, err
	}
	return FromKey(ed25519.NewKeyFromSeed(seed), o)
}

// FromKey makes the wallet of a key.
func FromKey(key ed25519.PrivateKey, o Options) (*Wallet, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, invalid("a key of another length")
	}
	w := &Wallet{version: o.Version, net: o.Network, turn: make(chan struct{}, 1), now: time.Now, pause: server.Pause, sign: func(m []byte) []byte { return ed25519.Sign(key, m) }}
	public, code, b := key.Public().(ed25519.PublicKey), codeV5R1, new(cell.Builder)
	switch o.Version {
	case "", V5R1:
		w.version, w.most, w.id = V5R1, 255, 0x7fffff11 // (the main network, the basechain, the first wallet of a key)
		b.Bit(true)
	case V4R2:
		w.most, w.id, code = 4, 698_983_191, codeV4R2
	default:
		return nil, invalid(fmt.Sprintf("a wallet of version v5r1 or v4r2, not %.20q", o.Version))
	}
	bag, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(code), ""))
	if err != nil {
		return nil, err
	}
	if w.code, err = cell.ParseAny(bag); err != nil {
		return nil, err
	}
	w.data = b.Uint(0, 32).Uint(w.id, 32).Bytes(public).Uint(0, 1).Cell()
	w.raw = cell.AddressOf(w.code, w.data)
	w.address = cell.ForPeople(w.raw)
	if w.net == nil {
		at := "https://toncenter.com/api/v2/jsonRPC"
		if o.Endpoint != "" {
			at = o.Endpoint
		}
		w.net = center{server.New(at, server.Options{Header: "X-API-Key", Key: o.TonCenterKey, HTTPClient: o.HTTPClient, Timeout: 10 * time.Second, Slow: o.TonCenterKey == "" && o.Endpoint == ""})}
	}
	return w, nil
}

// seedOf is the key's seed behind the words: TON's own way, which is not the one of other chains. Whatever stands between them, large letters and small ones do not matter.
func seedOf(words string) ([]byte, error) {
	l := strings.Fields(strings.Map(func(r rune) rune {
		if r == 'İ' { // (Go alone makes a plain i of it)
			return r
		}
		return unicode.ToLower(r)
	}, words))
	for i, w := range l {
		if len(l) == 24 && !listed()[w] {
			return nil, noWords(fmt.Sprintf("word %d of the 24 is not one of TON's 2048 words", i+1))
		}
	}
	h := hmac.New(sha512.New, []byte(strings.Join(l, " ")))
	entropy := h.Sum(nil)
	if len(l) != 24 || pbkdf2(entropy, "TON seed version", 100_000/256)[0] != 0 {
		return nil, noWords("these are not the 24 words of a TON wallet")
	}
	return pbkdf2(entropy, "TON default seed", 100_000)[:ed25519.SeedSize], nil
}

//go:embed words.txt
var list string

// listed are the 2048 words that TON wallets are made of (BIP-39's English list). One phrase in 256 of any other words passes the check after this one, and opens a wallet that is nobody's.
var listed = sync.OnceValue(func() map[string]bool {
	all := map[string]bool{}
	for _, w := range strings.Fields(list) {
		all[w] = true
	}
	return all
})

func noWords(why string) error {
	return &oneshot.Error{Code: oneshot.CodeInvalidRequest, Message: why, Details: map[string]any{"field": "words"}}
}

// pbkdf2 with HMAC-SHA512, its first 64 bytes (RFC 8018). Go has it in crypto/pbkdf2 since 1.24.
func pbkdf2(password []byte, salt string, rounds int) []byte {
	h := hmac.New(sha512.New, password)
	h.Write([]byte(salt))
	h.Write([]byte{0, 0, 0, 1})
	u := h.Sum(nil)
	sum := append([]byte(nil), u...)
	for ; rounds > 1; rounds-- {
		h.Reset()
		h.Write(u)
		u = h.Sum(u[:0])
		for i := range sum {
			sum[i] ^= u[i]
		}
	}
	return sum
}

func invalid(why string) error {
	return &oneshot.Error{Code: oneshot.CodeInvalidRequest, Message: why}
}

// Address is the wallet's, as people know it ("UQ…").
func (w *Wallet) Address() string { return w.address }

// MaxMessages is how many messages it signs at once.
func (w *Wallet) MaxMessages() int { return w.most }

// String names the wallet for a log.
func (w *Wallet) String() string {
	return "tonwallet.Wallet(" + string(w.version) + ", " + w.address + ")"
}

// Sign signs all messages of a transaction in one and sends it. [oneshot.Client.Swap] calls it.
//
// The next one waits until the wallet's number has moved on, a minute at the most: two with one number, and one of them is lost. An error is an *oneshot.Error. All of them say that nothing was signed, but for
// send_failed: the same bytes were handed over three times and no server took them for certain, so the message may be on its way all the same.
func (w *Wallet) Sign(ctx context.Context, tx oneshot.Transaction) (oneshot.Signed, error) {
	var none oneshot.Signed
	stopped := func() error {
		return &oneshot.Error{Code: oneshot.CodeAborted, Message: "stopped by the caller, nothing was signed: " + ctx.Err().Error(), Err: ctx.Err()}
	}
	if tx.From != "" {
		if from, err := cell.Raw(tx.From); err != nil || from != w.raw {
			return none, invalid("this transaction is for another wallet")
		}
	}
	select {
	case w.turn <- struct{}{}:
		defer func() { <-w.turn }()
	case <-ctx.Done():
		return none, stopped()
	}
	for w.now().Before(w.busy) {
		if n, err := w.net.Seqno(ctx, w.address); err == nil && n > w.last {
			break
		}
		if w.pause(ctx, 1500*time.Millisecond) != nil {
			return none, stopped()
		}
	}
	var seqno uint32
	err := w.threeTimes(ctx, func() (err error) {
		seqno, err = w.net.Seqno(ctx, w.address)
		return err
	})
	if ctx.Err() != nil {
		return none, stopped()
	} else if err != nil {
		return none, &oneshot.Error{Code: oneshot.CodeNetworkError, Message: "the wallet's number could not be read, nothing was signed: " + err.Error(), Err: err}
	}
	if w.now().Unix() >= tx.ValidUntil {
		return none, &oneshot.Error{Code: oneshot.CodeQuoteExpired, Message: "the transaction's time is over, nothing was signed"}
	}
	message, err := w.External(tx, seqno)
	if err != nil {
		return none, err
	}
	w.last, w.busy = seqno, time.Unix(min(tx.ValidUntil, w.now().Unix()+60), 0)
	signed := oneshot.Signed{BOC: base64.StdEncoding.EncodeToString(message)}
	if err := w.threeTimes(ctx, func() error { return w.net.Send(ctx, message) }); err != nil {
		return signed, &oneshot.Error{Code: oneshot.CodeSendFailed, Message: "no server took the signed message for certain: " + err.Error(), Details: map[string]any{"boc": signed.BOC}, Err: err}
	}
	return signed, nil
}

// threeTimes tries something up to three times, a second apart.
func (w *Wallet) threeTimes(ctx context.Context, f func() error) error {
	for n := 1; ; n++ {
		err := f()
		if err == nil || n == 3 {
			return err
		}
		if w.pause(ctx, time.Second) != nil {
			return err
		}
	}
}

// External is the signed message for the network, a bag of cells, with this number of the wallet. It is not sent: for one who does that by himself.
func (w *Wallet) External(tx oneshot.Transaction, seqno uint32) (message []byte, err error) {
	defer func() {
		var r *cell.Refusal
		if errors.As(err, &r) {
			err = invalid("not a transaction that can be signed: " + r.Why)
		}
	}()
	defer cell.Catch(&err)
	body, err := w.body(tx, seqno)
	if err != nil {
		return nil, err
	}
	b := new(cell.Builder).Uint(0b10, 2).Addr("").Addr(w.raw).Uint(0, 4)
	if seqno == 0 { // the first message of a wallet carries its code
		init := cell.StateInit(w.code, w.data)
		if b.Bit(true); b.Fits(init, 2+body.Bits()) {
			b.Bit(false).Put(init)
		} else {
			b.Bit(true).Ref(init)
		}
	} else {
		b.Bit(false)
	}
	return with(b, body).BoC(), nil
}

// with writes the last thing of a message, its body: into the same cell if there is room, else into one of its own.
func with(b *cell.Builder, body *cell.Cell) *cell.Cell {
	if b.Fits(body, 1) {
		return b.Bit(false).Put(body).Cell()
	}
	return b.Bit(true).Ref(body).Cell()
}

// mode of every message: the network's fees are paid apart from the amounts, and one message that cannot go does not stop the others.
const mode = 3

// body is what the key signs, and the signature.
func (w *Wallet) body(tx oneshot.Transaction, seqno uint32) (*cell.Cell, error) {
	n := len(tx.Messages)
	if n == 0 || n > w.most {
		return nil, &oneshot.Error{Code: oneshot.CodeWalletMessageLimit, Message: fmt.Sprintf("this wallet signs up to %d messages at once, not %d", w.most, n)}
	}
	cell.Need(tx.ValidUntil > 0 && tx.ValidUntil < 1<<32, "a time that is none")
	order := func() *cell.Builder { // (the first message of a wallet ends as every later one does: a swap that did not go out must not go out next week)
		return new(cell.Builder).Uint(w.id, 32).Uint(uint64(tx.ValidUntil), 32).Uint(uint64(seqno), 32)
	}
	if w.version == V4R2 {
		b := order().Uint(0, 8)
		for _, m := range tx.Messages {
			b.Uint(mode, 8).Ref(messageOf(m))
		}
		c := b.Cell()
		hash := c.Hash()
		return new(cell.Builder).Bytes(w.sign(hash[:])).Put(c).Cell(), nil
	}
	// a list whose innermost cell goes first: the messages leave in the order of the transaction
	list := new(cell.Builder).Cell()
	for _, m := range tx.Messages {
		list = new(cell.Builder).Uint(0x0ec3c86d, 32).Uint(mode, 8).Ref(list).Ref(messageOf(m)).Cell()
	}
	b := new(cell.Builder).Uint(0x7369676e, 32).Put(order().Cell()).Bit(true).Ref(list).Bit(false)
	hash := b.Cell().Hash()
	return b.Bytes(w.sign(hash[:])).Cell(), nil
}

// messageOf is one message as the wallet sends it. Whether it bounces stands in its address.
func messageOf(m oneshot.Message) *cell.Cell {
	to, bounce := cell.Friendly(m.Address)
	amount := m.Amount.Int()
	cell.Need(amount != nil && amount.Sign() >= 0 && amount.Cmp(new(big.Int).Lsh(big.NewInt(1), 63)) < 0, "an amount that is none")
	b := new(cell.Builder).Bit(false).Bit(true).Bit(bounce).Bit(false).Addr("").Addr(to).Coins(amount).Uint(0, 1+4+4+64+32)
	if m.StateInit == "" {
		b.Bit(false)
	} else if init := parse(m.StateInit); b.Bit(true).Fits(init, 2) {
		b.Bit(false).Put(init)
	} else {
		b.Bit(true).Ref(init)
	}
	body := new(cell.Builder).Cell()
	if m.Payload != "" {
		body = parse(m.Payload)
	}
	return with(b, body)
}

func parse(s string) *cell.Cell {
	b, err := base64.StdEncoding.DecodeString(s)
	cell.Need(err == nil, "not base64")
	c, err := cell.ParseAny(b)
	cell.Need(err == nil, "no bag of cells")
	return c
}

// center is TON Center as a Network.
type center struct{ *server.Server }

func (c center) Seqno(ctx context.Context, address string) (uint32, error) {
	var x struct{ State string }
	if err := c.Call(ctx, "getAddressInformation", map[string]any{"address": address}, &x); err != nil {
		return 0, err
	}
	if x.State != "active" {
		if x.State == "" {
			return 0, server.ErrForm
		}
		return 0, nil
	}
	r, err := c.Run(ctx, address, "seqno", []any{})
	if err != nil {
		return 0, err
	}
	text, _ := r.Number(0)
	n, err := server.Number(text)
	if err != nil || !n.IsUint64() || n.Uint64() > 1<<32-1 {
		return 0, server.ErrForm
	}
	return uint32(n.Uint64()), nil
}

func (c center) Send(ctx context.Context, message []byte) error {
	return c.Call(ctx, "sendBoc", map[string]any{"boc": base64.StdEncoding.EncodeToString(message)}, nil)
}
