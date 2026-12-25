package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	oneshot "github.com/pepegunlab/1shot/go"
)

func TestWatch(t *testing.T) {
	var door struct{ URL, Key, Coin string }
	if json.Unmarshal([]byte(os.Getenv("ONESHOT_DOOR")), &door) != nil {
		t.Skip("no service on this machine: ONESHOT_DOOR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for amount, want := range map[oneshot.Amount]string{"10000000000": "10 GRAM → 400 JURY   (the best exchange alone: dedust 400 JURY)\n", "10000000005": "oneshot: no_market: "} {
		r, w := io.Pipe()
		one, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = watch(one, oneshot.New(door.Key, oneshot.WithBaseURL(door.URL)), door.Coin, amount, w)
			w.Close()
		}()
		said := ""
		b := make([]byte, 1000)
		for !strings.Contains(said, want) {
			n, err := r.Read(b)
			if said += strings.ReplaceAll(string(b[:n]), "\u00a0", " "); err != nil {
				t.Errorf("%q is not in %q", want, said)
				break
			}
		}
		stop()
		go func() { _, _ = io.Copy(io.Discard, r) }()
		<-done
	}
	if err := watch(ctx, oneshot.New(door.Key, oneshot.WithBaseURL(door.URL)), door.Coin, "0", io.Discard); err == nil || !strings.Contains(err.Error(), "above zero") {
		t.Error("nothing is no amount: ", err)
	}
}
