package tonwallet

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
	"github.com/pepegunlab/1shot/go/internal/cell"
)

// What @ton/ton makes of the same words, accepted by the wallets' real code: addresses, first and later messages of both versions.
type recordedWallets struct {
	Words, Seed, PublicKey string
	Refused                []struct{ Name, Words, Why string }
	Taken                  []string
	Codes                  map[string]string
	Signed                 []struct {
		Version           Version
		Address, Friendly string
		Seqno             uint32
		Transaction       oneshot.Transaction
		Body, External    string
	}
}

func load(t *testing.T) *recordedWallets {
	t.Helper()
	b, err := os.ReadFile("../../vectors/wallets.json")
	if err != nil {
		t.Skip("the recorded wallets are not here: they live beside the libraries, not in this module")
	}
	w := new(recordedWallets)
	if err := json.Unmarshal(b, w); err != nil {
		t.Fatal(err)
	}
	return w
}

func (r *recordedWallets) key(t *testing.T) ed25519.PrivateKey {
	seed, err := hex.DecodeString(r.Seed)
	if err != nil {
		t.Fatal(err)
	}
	return ed25519.NewKeyFromSeed(seed)
}

func hashOf(t *testing.T, bag string) [32]byte {
	t.Helper()
	c, err := cell.Parse(bag)
	if err != nil {
		t.Fatal(err)
	}
	return c.Hash()
}

func TestWords(t *testing.T) {
	r := load(t)
	seed, err := seedOf(r.Words)
	if err != nil || hex.EncodeToString(seed) != r.Seed {
		t.Fatalf("another key: %v", err)
	}
	if again, err := seedOf("  " + strings.ToUpper(r.Words) + "\n"); err != nil || string(again) != string(seed) {
		t.Errorf("large letters and spaces around: %v", err)
	}
	if public := r.key(t).Public().(ed25519.PublicKey); hex.EncodeToString(public) != r.PublicKey {
		t.Error("another public key")
	}
	for _, same := range r.Taken {
		if again, err := seedOf(same); err != nil || string(again) != string(seed) {
			t.Errorf("%q: %v", same, err)
		}
	}
	// the very words of all three libraries: a word that is none is named by its number, never by itself. Four of these open another wallet for who does not look the words up
	for _, x := range r.Refused {
		w, err := New(x.Words, Options{})
		var e *oneshot.Error
		if w != nil || !errors.As(err, &e) || e.Code != oneshot.CodeInvalidRequest || e.Message != x.Why || e.Details["field"] != "words" {
			t.Errorf("%s: %v, not %q", x.Name, err, x.Why)
		}
	}
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(list))); len(r.Refused) < 19 || len(listed()) != 2048 || sum != "2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda" { // (BIP-39's english.txt, and the list of @ton/crypto)
		t.Error(len(r.Refused), len(listed()), sum)
	}
	for _, bad := range []string{"", "one two three", strings.Repeat("abandon ", 24), r.Words + " more"} {
		var e *oneshot.Error
		if _, err := New(bad, Options{}); !errors.As(err, &e) || e.Code != oneshot.CodeInvalidRequest {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := New(r.Words, Options{Version: "v3r2"}); err == nil {
		t.Error("a version nobody knows")
	}
}

// The signed messages are the recorded ones to the last bit.
func TestSignedMessages(t *testing.T) {
	r := load(t)
	if len(r.Signed) < 5 {
		t.Fatalf("%d signed messages in the record", len(r.Signed))
	}
	for _, x := range r.Signed {
		name := fmt.Sprint(x.Version, " ", x.Seqno, " ", len(x.Transaction.Messages), " messages")
		w, err := FromKey(r.key(t), Options{Version: x.Version})
		if err != nil {
			t.Fatal(err)
		}
		if w.raw != x.Address || w.Address() != x.Friendly {
			t.Errorf("%s: another address: %s", name, w.Address())
		}
		if w.code.Hash() != hashOf(t, r.Codes[string(x.Version)]) {
			t.Errorf("%s: another code", name)
		}
		body, err := w.body(x.Transaction, x.Seqno)
		if err != nil || body.Hash() != hashOf(t, x.Body) {
			t.Errorf("%s: another body (%v)", name, err)
		}
		got, err := w.External(x.Transaction, x.Seqno)
		if err != nil {
			t.Fatal(err)
		}
		if text := base64.StdEncoding.EncodeToString(got); hashOf(t, text) != hashOf(t, x.External) || text != x.External {
			t.Errorf("%s: another message", name)
		}
	}
}

func TestTooManyMessages(t *testing.T) {
	r := load(t)
	tx := r.Signed[0].Transaction
	w, _ := FromKey(r.key(t), Options{Version: V4R2})
	for _, messages := range [][]oneshot.Message{nil, append(tx.Messages[:len(tx.Messages):len(tx.Messages)], tx.Messages...)} {
		tx.Messages = messages
		if _, err := w.External(tx, 1); !errors.Is(err, oneshot.CodeWalletMessageLimit) {
			t.Errorf("%d messages: %v", len(messages), err)
		}
	}
	w, _ = FromKey(r.key(t), Options{})
	for _, m := range []oneshot.Message{{Address: "nobody", Amount: "1"}, {Address: r.Signed[0].Friendly, Amount: "-1"}, {Address: r.Signed[0].Friendly, Amount: "1", Payload: "x"}, {Address: r.Signed[0].Friendly, Amount: "1", StateInit: "AAAA"}} {
		if _, err := w.External(oneshot.Transaction{ValidUntil: 2_000_000_000, Messages: []oneshot.Message{m}}, 1); !errors.Is(err, oneshot.CodeInvalidRequest) {
			t.Errorf("%+v: %v", m, err)
		}
	}
}

// node is a network of a few lines: TON Center's API with one wallet.
type node struct {
	mu            sync.Mutex
	seqno         int
	active        bool
	polls         int // how often it was asked since the last message
	moves         int // … and after how many the message is on the chain; 0: never
	dead, refuses int // how many questions about the wallet, how many messages it fails on
	asked         []string
	sent          []string
}

func (n *node) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	var x struct {
		Method string
		Params struct{ Boc string }
	}
	b, _ := io.ReadAll(q.Body)
	_ = json.Unmarshal(b, &x)
	n.asked = append(n.asked, x.Method)
	fail := func() {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, `{"ok": false, "error": "LITE_SERVER_UNKNOWN: inbound external message rejected by transaction: exitcode=33", "code": 500}`)
	}
	say := func(result string) { _, _ = io.WriteString(w, `{"ok": true, "result": `+result+`}`) }
	switch x.Method {
	case "sendBoc":
		n.sent = append(n.sent, x.Params.Boc)
		if n.refuses > 0 {
			n.refuses--
			fail()
			return
		}
		n.polls = 0
		say(`{"@type": "ok"}`)
	case "getAddressInformation":
		if n.dead > 0 {
			n.dead--
			fail()
			return
		}
		if n.polls++; n.moves > 0 && n.polls == n.moves && len(n.sent) > 0 {
			n.active, n.seqno = true, n.seqno+1
		}
		if n.active {
			say(`{"state": "active"}`)
		} else {
			say(`{"state": "uninitialized"}`)
		}
	default:
		say(fmt.Sprintf(`{"exit_code": 0, "stack": [["num", "%#x"]]}`, n.seqno))
	}
}

func (r *recordedWallets) wallet(t *testing.T, n *node, o Options) *Wallet {
	t.Helper()
	s := httptest.NewServer(n)
	t.Cleanup(s.Close)
	o.Endpoint = s.URL
	w, err := FromKey(r.key(t), o)
	if err != nil {
		t.Fatal(err)
	}
	w.pause = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return w
}

func (r *recordedWallets) transaction() oneshot.Transaction {
	tx := r.Signed[0].Transaction
	tx.ValidUntil, tx.From = 4_000_000_000, ""
	return tx
}

// Two swaps at once: the second one takes the next number, after the first is on the chain.
func TestOneAfterAnother(t *testing.T) {
	r := load(t)
	n := &node{moves: 4}
	w, tx := r.wallet(t, n, Options{}), r.transaction()
	var all sync.WaitGroup
	for i := 0; i < 2; i++ {
		all.Add(1)
		go func() {
			defer all.Done()
			if _, err := w.Sign(context.Background(), tx); err != nil {
				t.Error(err)
			}
		}()
	}
	all.Wait()
	if len(n.sent) != 2 {
		t.Fatalf("%d messages sent", len(n.sent))
	}
	for i, boc := range n.sent {
		want, _ := w.External(tx, uint32(i))
		if boc != base64.StdEncoding.EncodeToString(want) {
			t.Errorf("the message %d has another number", i)
		}
	}
	// one that never gets there holds the next one up for a minute at the most
	n = &node{active: true, seqno: 7}
	w = r.wallet(t, n, Options{})
	now := time.Unix(1_800_000_000, 0)
	w.now = func() time.Time { return now }
	w.pause = func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
	for i := 0; i < 2; i++ {
		if _, err := w.Sign(context.Background(), tx); err != nil {
			t.Fatal(err)
		}
	}
	if waited := now.Unix() - 1_800_000_000; waited < 59 || waited > 62 {
		t.Errorf("waited %d s for a message that never got there", waited)
	}
	if n.sent[0] != n.sent[1] {
		t.Error("the number has not moved, so it is the same message")
	}
}

func TestWhatIsSureAndWhatIsNot(t *testing.T) {
	r := load(t)
	ctx, tx := context.Background(), r.transaction()
	var e *oneshot.Error

	n := &node{active: true, seqno: 5, dead: 2, refuses: 2} // asked again; the very same bytes again
	signed, err := r.wallet(t, n, Options{}).Sign(ctx, tx)
	if err != nil || len(n.sent) != 3 || n.sent[0] != n.sent[1] || n.sent[1] != n.sent[2] || signed.BOC != n.sent[0] {
		t.Errorf("a server that fails twice: %v, %d sent", err, len(n.sent))
	}
	n = &node{active: true, dead: 3}
	signed, err = r.wallet(t, n, Options{}).Sign(ctx, tx)
	if !errors.As(err, &e) || e.Code != oneshot.CodeNetworkError || len(n.sent) != 0 || signed != (oneshot.Signed{}) {
		t.Errorf("no number: %v, %d sent", err, len(n.sent))
	}
	n = &node{active: true, refuses: 3}
	signed, err = r.wallet(t, n, Options{}).Sign(ctx, tx)
	if !errors.As(err, &e) || e.Code != oneshot.CodeSendFailed || !strings.Contains(err.Error(), "exitcode=33") || len(n.sent) != 3 || signed.BOC != n.sent[0] || e.Details["boc"] != signed.BOC {
		t.Errorf("nobody takes it: %v, %d sent", err, len(n.sent))
	}
	n = &node{active: true}
	for what, x := range map[string]func(*oneshot.Transaction){
		"another wallet's": func(tx *oneshot.Transaction) { tx.From = "0:" + strings.Repeat("11", 32) },
		"too late":         func(tx *oneshot.Transaction) { tx.ValidUntil = 1_700_000_000 },
		"too many":         func(tx *oneshot.Transaction) { tx.Messages = make([]oneshot.Message, 256) },
	} {
		tx := tx
		x(&tx)
		if _, err := r.wallet(t, n, Options{}).Sign(ctx, tx); !errors.As(err, &e) || e.Code == oneshot.CodeSendFailed || len(n.sent) != 0 {
			t.Errorf("%s: %v, %d sent", what, err, len(n.sent))
		}
	}
	// stopped: before the signature nothing is sent; while another one signs, one does not wait for it
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	w := r.wallet(t, n, Options{})
	if _, err := w.Sign(stopped, tx); !errors.Is(err, oneshot.CodeAborted) || !errors.Is(err, context.Canceled) || len(n.sent) != 0 {
		t.Errorf("stopped before: %v", err)
	}
	w.turn <- struct{}{}
	if _, err := w.Sign(stopped, tx); !errors.Is(err, oneshot.CodeAborted) {
		t.Errorf("stopped in the line: %v", err)
	}
}

func TestTheKeyIsInNoText(t *testing.T) {
	r := load(t)
	w, _ := New(r.Words, Options{TonCenterKey: "toncenter-secret"})
	seed, _ := hex.DecodeString(r.Seed)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		s := fmt.Sprintf(verb, w) + fmt.Sprintf(verb, *w) //nolint:govet // (somebody will)
		for _, secret := range []string{r.Seed[:16], strings.ToUpper(r.Seed[:16]), "toncenter-secret", strings.Fields(r.Words)[0], fmt.Sprint(seed[:4])[1:10], hex.EncodeToString([]byte("toncenter-secret"))} {
			if strings.Contains(s, secret) {
				t.Errorf("%s shows a secret", verb)
			}
		}
	}
	if s := w.String(); s != "tonwallet.Wallet(v5r1, "+w.Address()+")" {
		t.Error(s)
	}
}
