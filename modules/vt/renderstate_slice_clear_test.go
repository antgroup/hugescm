package vt

import (
	"reflect"
	"testing"
)

func TestResetSliceClearsReusedTail(t *testing.T) {
	dst := []string{"a", "b", "c"}
	got := resetSlice(dst, []string{"x"})
	if len(got) != 1 || got[0] != "x" {
		t.Fatalf("resetSlice = %v", got)
	}
	full := got[:cap(got)]
	for i := len(got); i < len(full); i++ {
		if full[i] != "" {
			t.Fatalf("reused tail slot %d still holds %q", i, full[i])
		}
	}
	if !reflect.DeepEqual(got[:cap(got)][len(got):], make([]string, cap(got)-len(got))) {
		t.Fatal("tail not zeroed")
	}
}
