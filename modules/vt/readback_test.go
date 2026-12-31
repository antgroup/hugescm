package vt

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/crosswords"
)

// osc_readback_test.go — the OSC readback: terminal-generated replies (OSC 4/10/11/12 color QUERY + OSC 52 load) flow back to the host → child via [SurfaceDelegate.Output] — the bytes a program asking "what's my bg/fg/clipboard" at startup receives. Deterministic, no PTY: Inject the query, read the captured Output. The host-supplied resolvers ([Surface.SetColorResolver] / [SetClipboardLoader]) supply the default-theme color / clipboard text; an override the program SET wins; no resolver → drop.

// readbackRecorder captures Output bytes + the host-installed data the resolvers return, so one fixture drives every test.
type readbackRecorder struct {
	outputTesterDelegate // Output capturing; Action/Wakeup/etc inherit no-ops

	colors map[int]*ColorRGB // the "host default-theme" colors the resolver returns
	clip   string            // the clipboard-load reply payload
}

func (r *readbackRecorder) colorResolver(i int) *ColorRGB { return r.colors[i] }
func (r *readbackRecorder) clipboardLoader(Kind ClipboardKind) string {
	_ = Kind
	return r.clip
}

func newReadbackSurface(t *testing.T) (*Surface, *readbackRecorder) {
	t.Helper()
	r := &readbackRecorder{colors: map[int]*ColorRGB{}}
	e := NewEngine(r)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s, r
}

// A BG color lifted from the serow default Nord theme (#2e3440), so the reply looks like a real default-theme readback.
var nordBG = ColorRGB{R: 0x2e, G: 0x34, B: 0x40}

// dupHex is the 16-bit XParseColor doubling the OSC reply emits (byte→"ww"), reimplemented here so the test asserts the exact reply string without reaching into crosswords.
func dupHex(v uint8) string {
	const hexd = "0123456789abcdef"
	hi, lo := hexd[v>>4], hexd[v&0x0f]
	return string([]byte{hi, lo, hi, lo})
}

func oscReply(prefix string, c ColorRGB, term string) string {
	return "\x1b]" + prefix + ";rgb:" + dupHex(c.R) + "/" + dupHex(c.G) + "/" + dupHex(c.B) + term
}

// TestOSCColorQuery_DefaultBgViaResolver: OSC 11;? with a resolver → reply is the resolver's default-theme bg, doubled-hex 16-bit form, BEL-terminated.
func TestOSCColorQuery_DefaultBgViaResolver(t *testing.T) {
	s, r := newReadbackSurface(t)
	r.colors[int(257)] = &nordBG // NamedBackground — but the resolver is keyed by raw index
	s.SetColorResolver(r.colorResolver)

	s.Inject([]byte("\x1b]11;?\x07"))

	want := oscReply("11", nordBG, "\x07")
	if got := r.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("OSC 11;? reply=%q want %q", got, want)
	}
}

// TestOSCColorQuery_Palette4ViaResolver: OSC 4;5;? routes the raw palette index (5) to the resolver and replies rgb:.. on the 4;5 prefix.
func TestOSCColorQuery_Palette4ViaResolver(t *testing.T) {
	s, r := newReadbackSurface(t)
	c := ColorRGB{R: 0x10, G: 0x20, B: 0x30}
	r.colors[5] = &c
	s.SetColorResolver(r.colorResolver)

	s.Inject([]byte("\x1b]4;5;?\x07"))

	want := oscReply("4;5", c, "\x07")
	if got := r.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("OSC 4;5;? reply=%q want %q", got, want)
	}
}

// TestOSCColorQuery_OverrideWinsOverResolver: a program-set OSC 4 override is queried back using the OVERRIDE, even though a resolver is installed and would answer index 0 differently — proves precedence.
func TestOSCColorQuery_OverrideWinsOverResolver(t *testing.T) {
	s, r := newReadbackSurface(t)
	s.SetColorResolver(r.colorResolver)

	// SET slot 0 to rgb:ab/cd/ef.
	s.Inject([]byte("\x1b]4;0;rgb:ab/cd/ef\x07"))
	if got := r.output(); len(got) != 0 {
		t.Fatalf("OSC SET should write no reply; got %q", got)
	}
	// QUERY slot 0 → replay overrides, and a resolver returning a different color.
	r.colors[0] = &ColorRGB{R: 0xff, G: 0xff, B: 0xff} // would-be wrong answer
	s.Inject([]byte("\x1b]4;0;?\x07"))

	want := oscReply("4;0", ColorRGB{R: 0xab, G: 0xcd, B: 0xef}, "\x07")
	if got := r.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("OSC 4;0;? reply=%q want override %q (resolver must NOT win)", got, want)
	}
}

// TestOSCColorQuery_NoResolverDrops: with no resolver installed, a default color query produces NO reply (the pre-resolver behavior preserved).
func TestOSCColorQuery_NoResolverDrops(t *testing.T) {
	s, r := newReadbackSurface(t)
	// deliberately no SetColorResolver.
	s.Inject([]byte("\x1b]11;?\x07"))
	if got := len(r.output()); got != 0 {
		t.Errorf("OSC 11;? with no resolver wrote %q — should drop (pre-resolver behavior)", r.output())
	}
}

// TestOSC52Load_ViaClipboardLoader: OSC 52;c;? asks for the clipboard; the host loader supplies the text, base64-encoded back as the reply.
func TestOSC52Load_ViaClipboardLoader(t *testing.T) {
	s, r := newReadbackSurface(t)
	r.clip = "clip"
	s.SetClipboardLoader(r.clipboardLoader)

	s.Inject([]byte("\x1b]52;c;?\x07"))

	want := "\x1b]52;c;Y2xpcA==\x07" // base64("clip") = Y2xpcA==
	if got := r.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("OSC 52 load reply=%q want %q", got, want)
	}
}

// TestOSC52Load_NoLoaderRepliesEmpty: with no loader, an OSC 52 load gets an empty (not hanging) reply — the pre-wiring behavior preserved.
func TestOSC52Load_NoLoaderRepliesEmpty(t *testing.T) {
	s, r := newReadbackSurface(t)
	// deliberately no SetClipboardLoader.
	s.Inject([]byte("\x1b]52;c;?\x07"))
	if got := r.output(); !bytes.Equal(got, []byte("\x1b]52;c;\x07")) {
		t.Errorf("OSC 52 load (no loader) reply=%q want %q (empty payload, not a hang)", got, "\x1b]52;c;\x07")
	}
}

// osc_color_readback_test.go — the OSC 5 / 13..19 color-family seam audit: terminal-generated replies flow back to the host → child via [SurfaceDelegate.Output] (the DA/OSC-4-query path), set/reset fan out as [SpecialColorAction], and [Surface.SetSpecialColorResolver] answers a `?` for a kind the program never overrode. The core semantics are unit-locked in crosswords; this file locks the SURFACE seam shape around them.

// colorReadbackDelegate records the Output reply stream + the special-color actions, with a host-side resolver standing in for the theme.
type colorReadbackDelegate struct {
	DefaultSurfaceDelegate
	mu      sync.Mutex
	buf     bytes.Buffer
	actions []SpecialColorAction
	// theme answers a `?` for the highlight kinds (as serow's App does); nil entries = visitor silence for that kind.
	theme map[crosswords.SpecialColor]ColorRGB
}

func (d *colorReadbackDelegate) Action(_ SurfaceID, a Action) {
	if sc, ok := a.(SpecialColorAction); ok {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.actions = append(d.actions, sc)
	}
}

func (d *colorReadbackDelegate) Output(_ SurfaceID, b []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.buf.Write(b)
}

func (d *colorReadbackDelegate) output() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.buf.String()
}

func (d *colorReadbackDelegate) fanouts() []SpecialColorAction {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]SpecialColorAction(nil), d.actions...)
}

func (d *colorReadbackDelegate) resolve(k crosswords.SpecialColor) *crosswords.ColorRGB {
	if d.theme == nil {
		return nil
	}
	if c, ok := d.theme[k]; ok {
		return &c
	}
	return nil
}

func newColorSurface(t *testing.T, d *colorReadbackDelegate) *Surface {
	t.Helper()
	e := NewEngine(d)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	s.SetSpecialColorResolver(d.resolve)
	return s
}

// TestOSCColorQueriesSilentWithoutHost: no override, no resolver → every probe of the family stays silent (a program must be able to poll for capability support and read absence as absence).
func TestOSCColorQueriesSilentWithoutHost(t *testing.T) {
	d := &colorReadbackDelegate{}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]5;0;?\x1b\\"))
	s.Inject([]byte("\x1b]13;?\x1b\\"))
	s.Inject([]byte("\x1b]17;?\x1b\\"))
	s.Inject([]byte("\x1b]19;?\x1b\\"))
	if got := d.output(); got != "" {
		t.Fatalf("unwired queries answered: %q", got)
	}
}

// TestOSCColorResolverAnswersHighlight: the host's theme answers a `?` for the kinds it can (the highlight pair = the selection overlay) and stays silent otherwise; the reply mirrors the request form with the doubled-hex rgb encoding.
func TestOSCColorResolverAnswersHighlight(t *testing.T) {
	d := &colorReadbackDelegate{theme: map[crosswords.SpecialColor]ColorRGB{
		crosswords.SpecialHighlightBackground: {R: 0x33, G: 0x33, B: 0x44},
		crosswords.SpecialHighlightForeground: {R: 0xee, G: 0xee, B: 0xff},
	}}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]17;?\x07"))
	s.Inject([]byte("\x1b]19;?\x07"))
	s.Inject([]byte("\x1b]13;?\x1b\\"))  // mouse fg: serow has no source — silence
	s.Inject([]byte("\x1b]5;0;?\x1b\\")) // bold special: ditto
	want := "\x1b]17;rgb:3333/3333/4444\x07" +
		"\x1b]19;rgb:eeee/eeee/ffff\x07"
	if got := d.output(); got != want {
		t.Fatalf("resolver replies=%q want %q", got, want)
	}
}

// TestOSCColorSetOverridesResolverThenResetRestores: a program's own value wins over the theme and the query echoes it; OSC 117/119/105 hand the slot back to the theme (or to silence when the host has none), with a fan-out for every transition.
func TestOSCColorSetOverridesResolverThenResetRestores(t *testing.T) {
	d := &colorReadbackDelegate{theme: map[crosswords.SpecialColor]ColorRGB{
		crosswords.SpecialHighlightBackground: {R: 0x33, G: 0x33, B: 0x44},
	}}
	s := newColorSurface(t, d)

	// Set + query → the program value.
	s.Inject([]byte("\x1b]17;rgb:aa/bb/cc\x07"))
	s.Inject([]byte("\x1b]17;?\x07"))
	if got, want := d.output(), "\x1b]17;rgb:aaaa/bbbb/cccc\x07"; got != want {
		t.Fatalf("post-set reply=%q want %q", got, want)
	}

	// Reset → the theme answers again.
	d.buf.Reset()
	s.Inject([]byte("\x1b]117\x07"))
	s.Inject([]byte("\x1b]17;?\x07"))
	if got, want := d.output(), "\x1b]17;rgb:3333/3333/4444\x07"; got != want {
		t.Fatalf("post-reset reply=%q want %q", got, want)
	}

	// 19: set → query, reset → silence (no theme FG configured).
	d.buf.Reset()
	s.Inject([]byte("\x1b]19;#010203\x07"))
	s.Inject([]byte("\x1b]19;?\x07"))
	if got, want := d.output(), "\x1b]19;rgb:0101/0202/0303\x07"; got != want {
		t.Fatalf("19 post-set reply=%q want %q", got, want)
	}
	d.buf.Reset()
	s.Inject([]byte("\x1b]119\x07"))
	s.Inject([]byte("\x1b]19;?\x07"))
	if got := d.output(); got != "" {
		t.Fatalf("19 post-reset must be silence: %q", got)
	}

	// 5;0: special attribute colors ride OSC 5 / the 105 list.
	d.buf.Reset()
	s.Inject([]byte("\x1b]5;0;rgb:11/22/33\x07"))
	s.Inject([]byte("\x1b]5;0;?\x07"))
	if got, want := d.output(), "\x1b]5;0;rgb:1111/2222/3333\x07"; got != want {
		t.Fatalf("5;0 post-set reply=%q want %q", got, want)
	}
	d.buf.Reset()
	s.Inject([]byte("\x1b]105\x07")) // empty body = the whole special family
	s.Inject([]byte("\x1b]5;0;?\x07"))
	if got := d.output(); got != "" {
		t.Fatalf("5;0 post-105 must be silence: %q", got)
	}

	// The fan-out saw set→reset pairs, starting with the highlight-bg pair.
	const wantKind = crosswords.SpecialHighlightBackground
	fa := d.fanouts()
	if len(fa) < 6 {
		t.Fatalf("fan-outs=%d (%+v), want ≥6", len(fa), fa)
	}
	if !fa[0].Set || fa[0].Kind != wantKind || fa[0].Color != (ColorRGB{R: 0xaa, G: 0xbb, B: 0xcc}) {
		t.Fatalf("first fan-out=%+v", fa[0])
	}
	if fa[1].Set || fa[1].Kind != wantKind {
		t.Fatalf("second fan-out (the 117 reset)=%+v", fa[1])
	}
}

// TestOSCColorSTTerminatedReply: the ST-terminated query form echoes ST as its terminator (BEL and ST are both live reply paths), riding the same OSC 4 replay plumbing.
func TestOSCColorSTTerminatedReply(t *testing.T) {
	d := &colorReadbackDelegate{theme: map[crosswords.SpecialColor]ColorRGB{
		crosswords.SpecialHighlightBackground: {R: 0x33, G: 0x33, B: 0x44},
	}}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]17;?\x1b\\"))
	if got, want := d.output(), "\x1b]17;rgb:3333/3333/4444\x1b\\"; got != want {
		t.Fatalf("ST query reply=%q want %q", got, want)
	}
}

// TestOSCColorNegativeFormsStaySilent: malformed specs and out-of-family indices change nothing and write nothing — an entry-less chain has no set to apply, and a reset that carries a body is refused outright, as is a junk spec AFTER a valid prefix (the prefix still applies).
func TestOSCColorNegativeFormsStaySilent(t *testing.T) {
	d := &colorReadbackDelegate{}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]17;rgb:zz/00/00\x07"))
	s.Inject([]byte("\x1b]17;\x07")) // empty body = no spec at all
	s.Inject([]byte("\x1b]5;0;#\x07"))
	s.Inject([]byte("\x1b]5;9;#ffffff\x07"))          // out of the 0..4 family
	s.Inject([]byte("\x1b]17;nope;rgb:44/55/66\x07")) // junk first, good second — still nothing
	s.Inject([]byte("\x1b]118;extra\x07"))            // reset with a body resets nothing
	if got := d.output(); got != "" {
		t.Fatalf("negative forms answered: %q", got)
	}
	if fa := d.fanouts(); len(fa) != 0 {
		t.Fatalf("negative forms fanned out: %+v", fa)
	}
}

// TestOSCColorAllInvalidResetListIsTotal: the ghostty exhaustion branch — a 105 list whose every token is skipped resets the WHOLE special family, the same as a bare OSC 105, applied after the skip-invalid leniency.
func TestOSCColorAllInvalidResetListIsTotal(t *testing.T) {
	d := &colorReadbackDelegate{}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]5;0;rgb:11/22/33\x07"))
	s.Inject([]byte("\x1b]5;1;#010203\x07"))
	d.buf.Reset()
	s.Inject([]byte("\x1b]105;300;9\x07"))
	if got := d.output(); got != "" {
		t.Fatalf("total reset wrote bytes: %q", got)
	}
	s.Inject([]byte("\x1b]5;0;?\x07"))
	s.Inject([]byte("\x1b]5;1;?\x07"))
	if got := d.output(); got != "" { // no resolver → reset slots answer silence
		t.Fatalf("105 reset left values over: %q", got)
	}
	fa := d.fanouts()
	// 2 sets + one reset fan-out per special-family kind (the whole 105 scope).
	if len(fa) != 7 {
		t.Fatalf("fan-outs=%+v, want 2 sets + 5 resets", fa)
	}
	if !fa[0].Set || fa[0].Kind != crosswords.SpecialBold {
		t.Fatalf("first set=%+v", fa[0])
	}
	for i, want := range []crosswords.SpecialColor{0, 1, 2, 3, 4} {
		if f := fa[len(fa)-5+i]; f.Set || f.Kind != want {
			t.Fatalf("total reset fan-out %d = %+v (want clear of kind %d)", i, f, want)
		}
	}
}

// TestOSCColorBadTailKeepsPrefix: the set/query stop-at-error contract — a valid spec before a junk one still lands (and the value is queryable right back), the junk one is dropped.
func TestOSCColorBadTailKeepsPrefix(t *testing.T) {
	d := &colorReadbackDelegate{}
	s := newColorSurface(t, d)
	s.Inject([]byte("\x1b]17;rgb:44/55/66;nope\x07"))
	s.Inject([]byte("\x1b]17;?\x07"))
	if got, want := d.output(), "\x1b]17;rgb:4444/5555/6666\x07"; got != want {
		t.Fatalf("prefix-after-junk reply=%q want %q", got, want)
	}
}

// xtgettcap_readback_test.go — the XTGETTCAP readback: terminal-generated capability replies flow back to the host -> child via [SurfaceDelegate.Output] (the same path DA/DSR/OSC-52 replies take). Deterministic, no PTY. The cap-table semantics are unit-locked in crosswords; this file locks the SURFACE seams around them: the reply reaches the Output sink, hex case does not matter to the caller, and TN only answers once the host installs the name ([Surface.SetTerminfoName]).

func newXTSurface(t *testing.T, d *outputTesterDelegate) *Surface {
	t.Helper()
	e := NewEngine(d)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 100})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

// TestXTGETTCAPTableReplyReachesOutput: a probe for Co (hex 436F) answers with the full `DCS 1+r436F=323536 ST` on the Output sink.
func TestXTGETTCAPTableReplyReachesOutput(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newXTSurface(t, d)

	s.Inject([]byte("\x1bP+q436F\x1b\\"))

	want := "\x1bP1+r436F=323536\x1b\\"
	if got := d.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("XTGETTCAP Co reply=%q want %q", got, want)
	}
}

// TestXTGETTCAPUnknownIsSilence: a name outside the table (and an empty ';'-slot) writes nothing — a nack would make probe callers fall back at zero information.
func TestXTGETTCAPUnknownIsSilence(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newXTSurface(t, d)

	s.Inject([]byte("\x1bP+q4E4F5045;616d;;\x1b\\")) // NOPE, am (mixed case), empty, empty

	want := "\x1bP1+r616D\x1b\\" // only the `am` hit answers
	if got := d.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("probe reply=%q want %q", got, want)
	}
}

// TestXTGETTCAPTNNeedsSetName: without [Surface.SetTerminfoName] the TN probe is unanswered (an unnamed embedder must not be reported as some terminal); after it, the reply carries the host-set name hex-encoded.
func TestXTGETTCAPTNNeedsSetName(t *testing.T) {
	d := &outputTesterDelegate{}
	s := newXTSurface(t, d)

	s.Inject([]byte("\x1bP+q544E\x1b\\")) // hex("TN")
	if got := d.output(); len(got) != 0 {
		t.Fatalf("unset TN answered: %q", got)
	}

	s.SetTerminfoName("xterm-256color")
	s.Inject([]byte("\x1bP+q544e\x1b\\"))
	want := "\x1bP1+r544E=787465726D2D323536636F6C6F72\x1b\\"
	if got := d.output(); !bytes.Equal(got, []byte(want)) {
		t.Errorf("TN reply=%q want %q", got, want)
	}
}

// size_report_test.go — the mode-2048 / mode-2031 chain AT the Surface seam: the crosswords-level shapes are pinned in crosswords' terminal_notify_test.go; this file proves the Surface plumbing around them — parser replies spool, the host-resize report replays OUTSIDE [Surface.mu], and the host's color-scheme feed reaches the child through the same sink as every other reply.

func sinkAll(rec *replyRecorder) string {
	return strings.Join(rec.all(), "")
}

func TestResize2048ReportThroughSurface(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)
	s.SetCellSize(9, 18, 720, 432, 1)

	// Mode off: a resize reports nothing (Resize gained no unconditional emission).
	s.Resize(80, 24, 720, 432)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("unarmed resize reported: %q", got)
	}

	// Arming reports the already-committed geometry immediately (mode-2048 enable reports current geometry): 24 rows × 18px = 432 hpx, 80 cols × 9px = 720 wpx.
	s.Inject([]byte("\x1b[?2048h"))
	if got := sinkAll(rec); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("enable report = %q, want \\x1b[48;24;80;432;720t", got)
	}
	rec.clear()

	// Armed resize: the NEW geometry (report after the resize applies).
	s.Resize(40, 12, 360, 216)
	if got := sinkAll(rec); got != "\x1b[48;12;40;216;360t" {
		t.Fatalf("armed resize report = %q, want \\x1b[48;12;40;216;360t", got)
	}
	rec.clear()

	// Disarm → silent again.
	s.Inject([]byte("\x1b[?2048l"))
	rec.clear()
	s.Resize(50, 14, 450, 252)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("disarmed resize reported: %q", got)
	}
}

// TestResize2048WithoutCellSizeSilent pins the no-geometry tolerance at the Surface level: without a fed SetCellSize the mode still arms (the enable is silent) and resizes stay silent — never a report with guessed pixels.
func TestResize2048WithoutCellSizeSilent(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 6, 100)
	s.Inject([]byte("\x1b[?2048h"))
	rec.clear() // enable silent: geometry uncommitted
	s.Resize(20, 3, 100, 50)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("resize without cell size reported: %q", got)
	}
}

func TestSetColorSchemeReportThroughSurface(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)

	// First feed: the shadow arms, nothing reports (no prior value).
	s.SetColorScheme(true)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("first SetColorScheme reported: %q", got)
	}

	// 2031 off: a real flip records silently.
	s.SetColorScheme(false)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("unarmed flip reported: %q", got)
	}

	// Armed flip: the report spools inside the locked advance and replays to the Output sink (light → 2).
	s.Inject([]byte("\x1b[?2031h"))
	rec.clear()
	s.SetColorScheme(false)
	if got := sinkAll(rec); got != "" {
		t.Fatalf("armed same-value reported: %q", got)
	}
	// Flip to dark now — the armed report lands as ?997;1n.
	s.SetColorScheme(true)
	if got := sinkAll(rec); got != "\x1b[?997;1n" {
		t.Fatalf("armed flip report = %q, want \\x1b[?997;1n", got)
	}
	rec.clear()

	// The ?996 n query answers the recorded scheme through the same spool (mode-independent — the query works with 2031 already armed here).
	s.Inject([]byte("\x1b[?996n"))
	if got := sinkAll(rec); got != "\x1b[?997;1n" {
		t.Fatalf("996n answer = %q, want \\x1b[?997;1n", got)
	}
}

// TestGlyphQuery_SystemProbe: the surface-installed Glyph Protocol probe contributes §5.2's `system` bit through the APC reply stream; without a probe the reply keeps the glossary-only empty floor.
func TestGlyphQuery_SystemProbe(t *testing.T) {
	s, r := newReadbackSurface(t)
	s.SetGlyphSystemProbe(func(rr rune) bool { return rr == 0x100000 })
	s.Inject([]byte("\x1b_25a1;q;cp=100000\x1b\\"))
	if got := r.output(); !bytes.Equal(got, []byte("\x1b_25a1;q;cp=100000;status=system\x1b\\")) {
		t.Errorf("probed q reply=%q want system coverage", got)
	}
	r.buf.Reset()
	s.Inject([]byte("\x1b_25a1;q;cp=100001\x1b\\"))
	if got := r.output(); !bytes.Equal(got, []byte("\x1b_25a1;q;cp=100001;status=\x1b\\")) {
		t.Errorf("probe-miss q reply=%q want empty coverage", got)
	}
	s2, r2 := newReadbackSurface(t)
	s2.Inject([]byte("\x1b_25a1;q;cp=100000\x1b\\"))
	if got := r2.output(); !bytes.Equal(got, []byte("\x1b_25a1;q;cp=100000;status=\x1b\\")) {
		t.Errorf("probe-less q reply=%q want glossary-only floor", got)
	}
}

func TestResize2048RearmAfterDisableReportsGeometry(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 1000)
	s.SetCellSize(9, 18, 720, 432, 1)
	s.Inject([]byte("\x1b[?2048h"))
	if got := sinkAll(rec); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("enable report = %q", got)
	}
	rec.clear()
	s.Resize(80, 24, 720, 432) // latch the current report
	if got := sinkAll(rec); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("same-size resize report = %q", got)
	}
	rec.clear()

	s.Inject([]byte("\x1b[?2048l"))
	rec.clear()
	s.Resize(40, 12, 360, 216) // mode off: silent, geometry changes
	if got := sinkAll(rec); got != "" {
		t.Fatalf("disarmed resize reported: %q", got)
	}
	s.Inject([]byte("\x1b[?2048h"))
	if got := sinkAll(rec); got != "\x1b[48;12;40;216;360t" {
		t.Fatalf("re-enable report = %q, want new geometry", got)
	}
	rec.clear()
	s.Resize(80, 24, 720, 432) // back to the pre-disable geometry must report again
	if got := sinkAll(rec); got != "\x1b[48;24;80;432;720t" {
		t.Fatalf("post-rearm resize report = %q, want the pre-disable geometry report", got)
	}
}

func TestResizeReportsDeviceGridPixels(t *testing.T) {
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 80, 24, 100)
	s.SetCellSize(9, 18, 720, 432, 2)
	rec.clear()
	s.Resize(60, 20, 900, 540)
	s.Inject([]byte("\x1b[14t\x1b[16t"))
	if got := sinkAll(rec); got != "\x1b[4;720;1080t\x1b[6;36;18t" {
		t.Fatalf("14t/16t after Resize = %q, want device grid 720x1080 and cell 36x18", got)
	}
}

func TestCreateSurfaceRejectsZeroCells(t *testing.T) {
	e := NewEngine(nil)
	for _, desc := range []*SurfaceDesc{{}, {Cols: 80}, {Rows: 24}} {
		if _, err := e.CreateSurface(desc); err == nil {
			t.Fatalf("CreateSurface(%+v) succeeded, want zero-cell error", desc)
		}
	}
	if _, err := e.CreateSurface(nil); err != nil {
		t.Fatalf("CreateSurface(nil) = %v, want default surface", err)
	}
}

func TestCreateSurfaceRejectsOversizedCells(t *testing.T) {
	e := NewEngine(nil)
	if _, err := e.CreateSurface(&SurfaceDesc{Cols: 0xffff, Rows: 0xffff}); !errors.Is(err, errSurfaceTooLarge) {
		t.Fatalf("oversized surface err = %v, want errSurfaceTooLarge", err)
	}
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 20, Rows: 4})
	if err != nil {
		t.Fatal(err)
	}
	s.Resize(0xffff, 0xffff, 0, 0)
	if cols, rows := s.Dims(); cols != 20 || rows != 4 {
		t.Fatalf("oversized Resize applied %dx%d, want 20x4", cols, rows)
	}
}

// TestResizeTrimsHistoryWithinCellBudget pins that resize still applies with large scrollback: history is trimmed to fit the reflow cell budget instead of rejecting the resize.
func TestResizeTrimsHistoryWithinCellBudget(t *testing.T) {
	old := maxSurfaceCells
	maxSurfaceCells = 1000
	t.Cleanup(func() { maxSurfaceCells = old })

	e := NewEngine(nil)
	s, err := e.CreateSurface(&SurfaceDesc{Cols: 10, Rows: 2, Scrollback: 200})
	if err != nil {
		t.Fatal(err)
	}
	s.Inject(bytes.Repeat([]byte("\n"), 150))
	_, before, _ := s.ViewportScroll()
	if before < 100 {
		t.Fatalf("setup history=%d, want >= 100", before)
	}
	s.Resize(20, 2, 0, 0)
	if cols, rows := s.Dims(); cols != 20 || rows != 2 {
		t.Fatalf("Resize applied %dx%d, want 20x2", cols, rows)
	}
	if _, after, _ := s.ViewportScroll(); after > 48 {
		t.Fatalf("history after resize=%d, want <= 48", after)
	}
}
