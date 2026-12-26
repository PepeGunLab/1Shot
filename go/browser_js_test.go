package oneshot

import (
	"io"
	"net/http"
	"strings"
	"syscall/js"
	"testing"
)

// GOOS=js GOARCH=wasm go test -exec "$(go env GOROOT)/lib/wasm/go_js_wasm_exec" -run Browser .
func TestASecretKeyInABrowser(t *testing.T) {
	for _, x := range []string{"window", "document"} {
		js.Global().Set(x, map[string]any{"a": 1})
		defer js.Global().Delete(x)
	}
	if _, err := New(testKey).Tokens(ctx, TokensParams{}); codeOf(err) != CodeUnsafeKey {
		t.Error(err)
	}
	// without a secret key it asks. (Go's own transport in Node takes no header of the browser's: that one is put there for the browser's sake is what is looked at here)
	if _, err := New("p1s_pk_x", WithHTTPClient(&http.Client{Transport: page{t}})).Track(ctx, "t", Signed{}); err != nil {
		t.Error("without a secret key it asks: ", err)
	}
}

// page answers as a browser does, and looks at how it was asked: a browser follows redirects by itself unless it is told not to.
type page struct{ t *testing.T }

func (p page) RoundTrip(q *http.Request) (*http.Response, error) {
	if l := q.Header["js.fetch:redirect"]; len(l) != 1 || l[0] != "manual" || q.Header.Get("User-Agent") != "" {
		p.t.Error(q.Header)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"status": "pending", "final": false}`))}, nil
}

// A worker of a page is a page's program too; a server's own worker is not: Cloudflare's and Deno's have names of their own.
func TestASecretKeyInAWorker(t *testing.T) {
	was := js.Global().Get("Object").Call("getOwnPropertyDescriptor", js.Global(), "navigator")
	defer func() {
		js.Global().Delete("WorkerGlobalScope")
		if js.Global().Delete("navigator"); was.Truthy() {
			js.Global().Get("Object").Call("defineProperty", js.Global(), "navigator", was)
		}
	}()
	js.Global().Set("WorkerGlobalScope", js.Global().Get("Object"))
	for name, unsafe := range map[string]bool{"Mozilla/5.0 (X11; Linux x86_64) Chrome/141.0": true, "Cloudflare-Workers": false, "Deno/2.5.0": false} {
		js.Global().Get("Object").Call("defineProperty", js.Global(), "navigator", map[string]any{"value": map[string]any{"userAgent": name}, "configurable": true})
		_, err := New(testKey, WithRetries(0), WithHTTPClient(&http.Client{Transport: nobody{}})).Tokens(ctx, TokensParams{})
		if (codeOf(err) == CodeUnsafeKey) != unsafe {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type nobody struct{}

func (nobody) RoundTrip(*http.Request) (*http.Response, error) { return nil, io.EOF }

// A browser tells of a redirect with the status 0 and nothing else.
func TestARedirectInABrowser(t *testing.T) {
	_, err := New("", WithHTTPClient(&http.Client{Transport: opaque{}})).Tokens(ctx, TokensParams{})
	if codeOf(err) != CodeBadResponse || !strings.Contains(err.Error(), "a redirect, and none is followed") {
		t.Error(err)
	}
}

type opaque struct{}

func (opaque) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 0, Header: http.Header{}, Body: http.NoBody}, nil
}
