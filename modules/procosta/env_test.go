package procosta

import (
	"slices"
	"testing"
)

func TestDedupEnv(t *testing.T) {
	in := []string{"a=1", "b=2", "a=1", "a=3", "a=1", "B=4", "A=5", "E=", "x=1", "a=6"}
	if got, want := dedupEnv(in, false), []string{"b=2", "B=4", "A=5", "E=", "x=1", "a=6"}; !slices.Equal(got, want) {
		t.Errorf("dedupEnv(in, false) = %q, want %q", got, want)
	}
	in = []string{"a=1", "b=2", "A=3", "b=4", "=C:=C:\\x", "=D:=D:\\", "a=5", "E="}
	if got, want := dedupEnv(in, true), []string{"b=4", "=C:=C:\\x", "=D:=D:\\", "a=5", "E="}; !slices.Equal(got, want) {
		t.Errorf("dedupEnv(in, true) = %q, want %q", got, want)
	}
}
