package chrome

// signals.go holds the signal helpers the settings and diagnostics faces
// share.

import "github.com/egoist/mygo/ui"

// WatchChange runs fn on the signal's changes after the first read.
func WatchChange[T comparable](sig *ui.Signal[T], fn func(T)) {
	first := true
	ui.Watch(sig.Get, func(v, _ T) {
		if first {
			first = false
			return
		}
		fn(v)
	})
}
