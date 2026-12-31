package conosta

import (
	"strings"
	"testing"
)

// fakeModel captures what the sink feeds the model; only ApplyVT is needed here.
type fakeModel struct {
	got     []byte
	onApply func([]byte)
}

func (m *fakeModel) ApplyVT(b []byte) {
	m.got = append(m.got, b...)
	if m.onApply != nil {
		m.onApply(b)
	}
}

// fakeSinkHost drives the sink's model and repaint hooks from test fields.
type fakeSinkHost struct {
	model     applier
	ground    func() bool
	altNow    func() bool
	altExitFn func() bool
	render    func() []byte
}

func (h *fakeSinkHost) applyVT(b []byte) {
	if h.model != nil {
		h.model.ApplyVT(b)
	}
}

func (h *fakeSinkHost) atGround() bool { return h.ground == nil || h.ground() }

func (h *fakeSinkHost) altActive() bool { return h.altNow != nil && h.altNow() }

func (h *fakeSinkHost) altExit() bool { return h.altExitFn != nil && h.altExitFn() }

func (h *fakeSinkHost) renderActive() []byte {
	if h.render == nil {
		return nil
	}
	return h.render()
}

// newTestSink builds a sink without a model; tests attach fakes as needed.
func newTestSink() (*outputSink, chan []byte) {
	out := make(chan []byte, 8)
	return newOutputSink(out, make(chan struct{}), false), out
}

// takeOut flushes the sink, returns everything buffered in one read, and recycles the batch.
func takeOut(t *testing.T, s *outputSink, out chan []byte) string {
	t.Helper()
	s.flush()
	select {
	case b := <-out:
		got := string(b)
		s.releaseBatch(b)
		return got
	default:
		t.Fatal("no output emitted")
		return ""
	}
}

// TestSinkForwardsRawAndFeedsModel pins raw-first: the bytes go out unchanged and reach the model synchronously.
func TestSinkForwardsRawAndFeedsModel(t *testing.T) {
	s, out := newTestSink()
	m := &fakeModel{}
	s.host = &fakeSinkHost{model: m}
	const input = "abc\x1b[31mred"
	if err := s.writeOut([]byte(input)); err != nil {
		t.Fatal(err)
	}
	if got := takeOut(t, s, out); got != input {
		t.Fatalf("emission = %q, want the original bytes", got)
	}
	if string(m.got) != input {
		t.Fatalf("model saw %q, want %q", m.got, input)
	}
}

// TestSinkTitleHook pins the OSC title scanner wiring.
func TestSinkTitleHook(t *testing.T) {
	s, out := newTestSink()
	var title string
	s.onTitle = func(t string) { title = t }
	if err := s.writeOut([]byte("x\x1b]0;hello\x07y")); err != nil {
		t.Fatal(err)
	}
	takeOut(t, s, out)
	if title != "hello" {
		t.Fatalf("title = %q, want hello", title)
	}
}

// TestSinkReassertsHostModesAfterApplicationReset pins corehost ConPTY mode_engine behavior.
func TestSinkReassertsHostModesAfterApplicationReset(t *testing.T) {
	s, out := newTestSink()
	m := &fakeModel{}
	modes := defaultPrivateModes()
	s.modes = newOutputModeScanner(&modes)
	s.host = &fakeSinkHost{model: m, ground: func() bool { return true }}
	if err := s.writeOut([]byte("\x1b[?1004l")); err != nil {
		t.Fatal(err)
	}
	got := takeOut(t, s, out)
	if got != "\x1b[?1004l\x1b[?1004h" {
		t.Fatalf("focus reset wire = %q", got)
	}
	if string(m.got) != got {
		t.Fatalf("model saw %q, want %q", m.got, got)
	}
	if modes.focusEvents {
		t.Fatal("application focus mode should remain off locally")
	}
	if err := s.writeOut([]byte("\x1bc")); err != nil {
		t.Fatal(err)
	}
	got = takeOut(t, s, out)
	if got != "\x1bc\x1b[?1004h\x1b[?9001h" {
		t.Fatalf("RIS wire = %q", got)
	}
}

// TestSinkDefersRenderUntilGround pins the deferred model repaint across a split shell sequence.
func TestSinkDefersRenderUntilGround(t *testing.T) {
	s, out := newTestSink()
	ground := false
	s.host = &fakeSinkHost{model: &fakeModel{}, ground: func() bool { return ground }}
	if err := s.writeOut([]byte("x")); err != nil {
		t.Fatal(err)
	}
	s.requestRender(func() []byte { return []byte("R") })
	if got := takeOut(t, s, out); got != "x" {
		t.Fatalf("pending batch = %q, want x only", got)
	}
	ground = true
	if err := s.writeOut([]byte("y")); err != nil {
		t.Fatal(err)
	}
	if got := takeOut(t, s, out); got != "yR" {
		t.Fatalf("resumed batch = %q, want yR", got)
	}
}

// TestSinkAltExitRendersParkedPage pins the alt-exit repaint trigger.
func TestSinkAltExitRendersParkedPage(t *testing.T) {
	s, out := newTestSink()
	alt := true
	m := &fakeModel{onApply: func(b []byte) {
		if strings.Contains(string(b), "?1049l") {
			alt = false
		}
	}}
	dirty := true
	s.host = &fakeSinkHost{
		model:  m,
		ground: func() bool { return true },
		altNow: func() bool { return alt },
		altExitFn: func() bool {
			d := dirty
			dirty = false
			return d
		},
		render: func() []byte { return []byte("REPAINT") },
	}
	if err := s.writeOut([]byte("x")); err != nil {
		t.Fatal(err)
	}
	takeOut(t, s, out)
	if err := s.writeOut([]byte("\x1b[?1049l")); err != nil {
		t.Fatal(err)
	}
	got := takeOut(t, s, out)
	if !strings.Contains(got, "\x1b[?1049l") || !strings.Contains(got, "REPAINT") {
		t.Fatalf("alt exit = %q, want the switch and the repaint", got)
	}
}
