package oneshot

import (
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
	if _, err := (script{}).serve(t).client().Track(ctx, "t", Signed{}); err != nil {
		t.Error("without a secret key it asks: ", err)
	}
}
