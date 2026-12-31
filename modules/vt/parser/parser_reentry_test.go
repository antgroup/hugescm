package parser

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// parser_reentry_test.go pins the OscDispatch re-entry guard: the host contract is schedule-only, so a violating callback must get its chunk parsed in an isolated frame (the outer dispatch's references stay valid and unmodified), its own params, and a healthy parser afterwards — no panic, one-shot slog warning.

// reentryProber feeds a nested payload back into Advance from its first dispatches — deliberately violating the host contract to exercise the guard; a dispatch inside a violation's chunk triggers no further re-entry.
type reentryProber struct {
	PerformDefaults
	parser       *Parser
	nested       []byte // chunk re-entered per violation; nil = behave normally
	violationMax int    // how many outer dispatches may re-enter
	violations   int
	depth        int
	// calls records one deep copy of the params per dispatch, in order.
	calls [][][]byte
	// views records the LIVE params slices, un-copied, to observe silent crossing and post-re-entry stability of the parser-handed backing.
	views [][][]byte
}

func (r *reentryProber) OscDispatch(params [][]byte, bell bool) {
	call := make([][]byte, len(params))
	for i, p := range params {
		call[i] = append([]byte(nil), p...)
	}
	r.calls = append(r.calls, call)
	r.views = append(r.views, params)
	if r.nested != nil && r.depth == 0 && r.violations < r.violationMax {
		r.violations++
		r.depth++
		// The violation: Advance's isolated frame must keep the views handed out before this call intact across it.
		r.parser.Advance(r, r.nested)
		r.depth--
	}
}

// runReentry parses outer through pr with a prober that re-enters Advance on the first violationMax dispatches with the nested chunk.
func runReentry(t *testing.T, outer string, nested []byte, violationMax int) (*Parser, *reentryProber) {
	t.Helper()
	pr := New()
	p := &reentryProber{parser: pr, nested: nested, violationMax: violationMax}
	p.Self = p
	pr.Advance(p, []byte(outer))
	return pr, p
}

// TestOscReentryNestedDispatchIsolated checks the single-nested shape: the nested OSC dispatches exactly its own params (not the outer call's), the outer dispatch's live view survives unrewritten, and the parser stays healthy for a follow-up sequence.
func TestOscReentryNestedDispatchIsolated(t *testing.T) {
	pr, p := runReentry(t, "\x1b]2;outer\x07", []byte("\x1b]0;inner\x07"), 1)

	if len(p.calls) != 2 {
		t.Fatalf("dispatches = %d, want [outer, nested]", len(p.calls))
	}
	if got, want := p.calls[0], []string{"2", "outer"}; !stringParamsEqual(got, want) {
		t.Fatalf("outer params = %q, want %q", got, want)
	}
	if got, want := p.calls[1], []string{"0", "inner"}; !stringParamsEqual(got, want) {
		t.Fatalf("nested params = %q, want %q — outer slots must not leak into the nested dispatch", got, want)
	}
	if got, want := p.views[0], []string{"2", "outer"}; !stringParamsEqual(got, want) {
		t.Fatalf("outer live view = %q, want %q — the outer call's params were rewritten under it", got, want)
	}
	if got, want := p.views[1], []string{"0", "inner"}; !stringParamsEqual(got, want) {
		t.Fatalf("nested live view = %q, want %q — nested params must survive the frame restore", got, want)
	}

	// The parser is unimpaired afterwards.
	p.calls = nil
	pr.Advance(p, []byte("\x1b]9;tail\x07"))
	if len(p.calls) != 1 || !stringParamsEqual(p.calls[0], []string{"9", "tail"}) {
		t.Fatalf("post-reentry params = %q, want [9 tail]", p.calls)
	}
	if pr.inOscDispatch {
		t.Fatal("inOscDispatch left set")
	}
}

// TestOscReentryOuterParamsUnwritten is the silent-crossing case: one re-entrant Advance carrying TWO OSCs would, unguarded, clear and rebuild the shared accumulator — physically overwriting the outer dispatch's byte contents and rewriting its handed-out params slice to the nested values.
func TestOscReentryOuterParamsUnwritten(t *testing.T) {
	_, p := runReentry(t, "\x1b]2;outer\x07", []byte("\x1b]a;b\x07\x1b]c;d\x07"), 1)

	if len(p.calls) != 3 {
		t.Fatalf("dispatches = %d, want [outer, a, c]", len(p.calls))
	}
	if got, want := p.calls[1], []string{"a", "b"}; !stringParamsEqual(got, want) {
		t.Fatalf("nested#1 params = %q, want %q", got, want)
	}
	if got, want := p.calls[2], []string{"c", "d"}; !stringParamsEqual(got, want) {
		t.Fatalf("nested#2 params = %q, want %q", got, want)
	}
	if got, want := p.views[0], []string{"2", "outer"}; !stringParamsEqual(got, want) {
		t.Fatalf("outer live view = %q, want %q — re-entrance rewrote the outer params", got, want)
	}
	// views[1] is NOT asserted: within one re-entrant chunk the accumulator is reused across nested sequences exactly like in a normal stream — the copy-at-receive contract governs.
}

// TestOscReentryLastNestedViewStable checks that the nested dispatch's handed-out bytes stay valid through the frame restore: those params are privately copied at dispatch (aliased bytes would not survive the restore, which reinstalls the outer accumulator in place). Both accumulator phases are seen.
func TestOscReentryLastNestedViewStable(t *testing.T) {
	for _, payloadLen := range []int{100, 4096, oscRetainCap + 1} {
		name := "inline"
		if payloadLen > oscFixedLen {
			name = "spilled"
		}
		if payloadLen > oscRetainCap {
			name = "released"
		}
		t.Run(name, func(t *testing.T) {
			_, p := runReentry(t, "\x1b]2;outer\x07", []byte("\x1b]1;"+strings.Repeat("Z", payloadLen)+"\x07"), 1)
			if len(p.views) != 2 {
				t.Fatalf("dispatches = %d, want [outer, nested]", len(p.views))
			}
			if len(p.views[1]) != 2 {
				t.Fatalf("nested params = %q, want 2", p.views[1])
			}
			if !bytes.Equal(p.views[1][1], bytes.Repeat([]byte{'Z'}, payloadLen)) {
				t.Fatalf("nested param corrupted at dispatch time or by the restore: %.16q...", p.views[1][1])
			}
			if got, want := p.views[0], []string{"2", "outer"}; !stringParamsEqual(got, want) {
				t.Fatalf("outer live view = %q, want %q — nested release cleared it", got, want)
			}
		})
	}
}

// TestOscReentryWarnsOnce checks the one-shot slog warning: two violations on the same parser log once, and the second violation is still guarded.
func TestOscReentryWarnsOnce(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	pr := New()
	p := &reentryProber{parser: pr, violationMax: 2}
	p.Self = p
	p.nested = []byte("\x1b]0;one\x07")
	pr.Advance(p, []byte("\x1b]2;outer\x07"))
	p.nested = []byte("\x1b]0;two\x07")
	pr.Advance(p, []byte("\x1b]3;againe\x07"))

	if n := strings.Count(logs.String(), "re-entered Advance"); n != 1 {
		t.Fatalf("warnings = %d, want exactly 1 (one-shot)\nlog: %s", n, logs.String())
	}
	// Both violations were guarded, in dispatch order.
	want := [][]string{
		{"2", "outer"}, {"0", "one"},
		{"3", "againe"}, {"0", "two"},
	}
	if len(p.calls) != len(want) {
		t.Fatalf("dispatches = %v, want %v", p.calls, want)
	}
	for i, w := range want {
		if got := p.calls[i]; !stringParamsEqual(got, w) {
			t.Fatalf("dispatch %d params = %q, want %q", i, got, w)
		}
	}
}

// TestOscReentryUntouchedWhenNormal proves the guard is invisible to the normal path: a stream with no re-entry dispatches identically through the recycled slice, and the guard fields stay zero.
func TestOscReentryUntouchedWhenNormal(t *testing.T) {
	rec := &oscReuseRecorder{}
	rec.Self = rec
	pr := New()
	pr.Advance(rec, []byte("\x1b]1;a;b;c;d\x07"))
	pr.Advance(rec, []byte("\x1b]9;x\x07"))
	if len(rec.caps) != 2 || rec.firstEl[0] != rec.firstEl[1] {
		t.Fatalf("reuse broke: caps = %v", rec.caps)
	}
	if pr.inOscDispatch {
		t.Fatal("inOscDispatch left set")
	}
	if pr.oscReentryWarned {
		t.Fatal("warning flagged without a violation")
	}
}

func stringParamsEqual(got [][]byte, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if string(got[i]) != want[i] {
			return false
		}
	}
	return true
}
