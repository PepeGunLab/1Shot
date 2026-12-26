package server

import (
	"strings"
	"syscall/js"
)

func init() {
	InBrowser = func() bool {
		g := js.Global()
		if g.Get("window").Truthy() && g.Get("document").Truthy() {
			return true
		}
		// (a worker of a page: every browser calls itself Mozilla. Servers have workers as well, and those have names of their own)
		n := g.Get("navigator")
		return g.Get("WorkerGlobalScope").Type() == js.TypeFunction && n.Truthy() && n.Get("userAgent").Type() == js.TypeString && strings.HasPrefix(n.Get("userAgent").String(), "Mozilla/")
	}
}
