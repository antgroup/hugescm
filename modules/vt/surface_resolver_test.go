package vt

import (
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// Resolver setters race with queries during Inject; the atomic swap must keep both sides clean.
func TestColorResolverSwapConcurrentWithQuery(t *testing.T) {
	s := newTestSurface(t, 8, 4)
	listener := surfaceDelegateListener{s: s}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 2000 {
			s.SetColorResolver(func(int) *crosswords.ColorRGB { return nil })
		}
	}()
	for range 2000 {
		if got := listener.OnColorQuery(1); got != nil {
			t.Fatalf("OnColorQuery returned %+v", got)
		}
	}
	<-done
	s.SetColorResolver(nil)
	if got := listener.OnColorQuery(1); got != nil {
		t.Fatalf("cleared resolver returned %+v", got)
	}
}
