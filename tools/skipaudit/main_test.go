package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		reason string
		want   string
	}{
		{"git not installed", classEnv},
		{"no shell on this machine", classEnv},
		{"gopls unavailable", classEnv},
		{"symlink creation is unreliable on windows", classEnv},
		{"blob.png not on this box", classEnv},
		{"inner-slash judgement is the linux leg's glibc parity; darwin passes the name verbatim", classEnv},
		{"png capture", classTier},
		{"stress tier: skipped in -short", classTier},
		{"set SEROW_GOLDEN=1 to compare golden frames", classTier},
		{"the shell could not start here", classConditional},
		{"the pane scrolled 3 rows into history — occlusion pin needs a fresh band", classConditional},
		{"known issue: renderFooter() always wraps to 2 lines; re-enable after footer fix", classGap},
		{"a message nobody classified", classUnknown},
		{"", classUnknown},
	}
	for _, c := range cases {
		if got := classify(c.reason); got != c.want {
			t.Errorf("classify(%q) = %q, want %q", c.reason, got, c.want)
		}
	}
}

// stream is a test2json run with one skip per class, the messages
// arriving as output lines before each skip action.
const stream = `{"Action":"output","Package":"p/one","Test":"TestEnv","Output":"    a_test.go:12: git not installed\n"}
{"Action":"skip","Package":"p/one","Test":"TestEnv","Elapsed":0}
{"Action":"output","Package":"p/one","Test":"TestTier","Output":"    a_test.go:30: png capture\n"}
{"Action":"skip","Package":"p/one","Test":"TestTier","Elapsed":0}
{"Action":"output","Package":"p/one","Test":"TestCond","Output":"    a_test.go:44: the shell could not start here\n"}
{"Action":"skip","Package":"p/one","Test":"TestCond","Elapsed":0}
{"Action":"output","Package":"p/two","Test":"TestGap","Output":"    b_test.go:7: known issue: re-enable after footer fix\n"}
{"Action":"skip","Package":"p/two","Test":"TestGap","Elapsed":0}
{"Action":"output","Package":"p/two","Test":"TestMystery","Output":"    b_test.go:9: something new\n"}
{"Action":"skip","Package":"p/two","Test":"TestMystery","Elapsed":0}
{"Action":"skip","Package":"p/none","Elapsed":0}
`

func TestAudit(t *testing.T) {
	skips, err := audit(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if len(skips) != 5 {
		t.Fatalf("skips = %d, want 5", len(skips))
	}
	want := map[string]string{
		"TestEnv":     classEnv,
		"TestTier":    classTier,
		"TestCond":    classConditional,
		"TestGap":     classGap,
		"TestMystery": classUnknown,
	}
	for _, s := range skips {
		if s.Class != want[s.Test] {
			t.Errorf("%s class = %q, want %q (reason %q)", s.Test, s.Class, want[s.Test], s.Reason)
		}
	}
}

func TestReportGates(t *testing.T) {
	skips, err := audit(strings.NewReader(stream))
	if err != nil {
		t.Fatalf("audit: %v", err)
	}

	var out bytes.Buffer
	if code := report(&out, skips, -1); code != 1 {
		t.Errorf("report with an unclassified skip = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "unclassified skip: p/two TestMystery") {
		t.Errorf("report did not name the unclassified skip:\n%s", out.String())
	}

	// Drop the mystery; the remaining gap exceeds a budget of zero.
	known := skips[:len(skips)-1]
	out.Reset()
	if code := report(&out, known, 0); code != 1 {
		t.Errorf("report over the gap budget = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "gap skip: p/two TestGap") {
		t.Errorf("report did not name the gap skip:\n%s", out.String())
	}

	// A budget of one lets the tracked gap through.
	out.Reset()
	if code := report(&out, known, 1); code != 0 {
		t.Errorf("report within the gap budget = %d, want 0\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "skip audit: 4 skipped") {
		t.Errorf("report summary missing:\n%s", out.String())
	}
}
