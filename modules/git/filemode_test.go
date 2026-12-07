package git

import (
	"encoding/json"
	"testing"
)

func TestFileModeJSON(t *testing.T) {
	for _, want := range []FileMode{Empty, Dir, Regular, Deprecated, Executable, Symlink, Submodule} {
		b, err := json.Marshal(want)
		if err != nil {
			t.Fatalf("marshal %v: %v", want, err)
		}
		var got FileMode
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("unmarshal %s: %v", b, err)
		}
		if got != want {
			t.Errorf("round trip of %v = %v", want, got)
		}
	}
	// Negative and oversized octal values must fail instead of truncating
	// on the uint32 cast.
	for _, bad := range []string{`"-1"`, `"-100644"`, `"77777777777"`} {
		var got FileMode
		if err := json.Unmarshal([]byte(bad), &got); err == nil {
			t.Errorf("mode %s was accepted as %v, want a parse error", bad, got)
		}
	}
}
