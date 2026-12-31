package vt

// deps_pin_test.go — the copy-out closure pin promised by README §Copying: modules/vt imports nothing beyond stdlib, its own subtree, and the three named helper packages.

import (
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestVtClosureMatchesCopyOutSet — non-test closure must equal the README §Copying set exactly (modules/graphics + modules/graphemes + displaywidth + modules/vt subtree).
func TestVtClosureMatchesCopyOutSet(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".", "./parser", "./crosswords", "./grid", "./console").Output()
	if err != nil {
		ee := &exec.ExitError{}
		if errors.As(err, &ee) {
			t.Fatalf("go list -deps: %v\n%s", err, ee.Stderr)
		}
		t.Skipf("go tool unavailable (%v) — the closure pin needs it (repo gate ships it)", err)
	}
	pkgs := strings.Fields(string(out))
	if len(pkgs) == 0 {
		t.Fatal("go list -deps answered no packages — cannot vouch for the closure")
	}
	const (
		moduleRoot = "github.com/antgroup/hugescm/"
		graphics   = moduleRoot + "modules/graphics"
		uax29      = moduleRoot + "modules/graphemes"
		dw         = moduleRoot + "modules/displaywidth"
	)
	self := false
	for _, d := range pkgs {
		if strings.HasPrefix(d, moduleRoot) {
			// repo-internal deps fall through to the whitelist check below
		} else {
			// Std paths carry no dot after any vendor/ prefix; anything dotted is a third-party leak (break check: import "github.com/x/y" in a non-test file — this pin must fail).
			first := strings.TrimPrefix(d, "vendor/")
			if i := strings.Index(first, "/"); i >= 0 {
				first = first[:i]
			}
			if strings.Contains(first, ".") {
				t.Fatalf("vt closure imports third-party %s (README §Copying is stdlib-only outside the repo)", d)
			}
			continue
		}
		switch {
		case d == moduleRoot+"modules/vt" || strings.HasPrefix(d, moduleRoot+"modules/vt/"):
			self = true
		case d == graphics || d == uax29 || d == dw:
		default:
			t.Fatalf("vt closure carries an unlisted module dep: %s (README §Copying is now stale, %d packages total)", d, len(pkgs))
		}
	}
	if !self {
		t.Fatal("modules/vt absent from its own closure — the go list call is mis-aimed")
	}
	for _, want := range []string{graphics, uax29, dw} {
		if !slices.Contains(pkgs, want) {
			t.Fatalf("expected dep %s missing from the closure", want)
		}
	}
}
