package oneshot

import "syscall/js"

func init() {
	inBrowser = func() bool { return js.Global().Get("window").Truthy() && js.Global().Get("document").Truthy() }
}
