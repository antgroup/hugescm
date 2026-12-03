package parser

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// csiRunSnapshot captures dispatch state for parity reports.
func csiRunSnapshot(pr *Parser) string {
	return fmt.Sprintf("state=%d param=%d ignoring=%v params=%v", pr.state, pr.param, pr.ignoring, pr.params.Groups())
}

// csiRunPerByte drives the CSI body through the per-byte handlers only.
func csiRunPerByte(pr *Parser, p Perform, b []byte) int {
	if len(b) == 0 {
		return 0
	}
	pr.advanceCsiEntry(p, b[0])
	i := 1
	for i < len(b) && pr.state == stateCsiParam {
		pr.advanceCsiParam(p, b[i])
		i++
	}
	return i
}

// diffCsiRun compares the batched entry+param run against per-byte dispatch.
func diffCsiRun(t *testing.T, body []byte) {
	t.Helper()
	batched, batchedRec := New(), &refRecorder{}
	ref, refRec := New(), &refRecorder{}
	batched.state, ref.state = stateCsiEntry, stateCsiEntry
	n := batched.advanceCsiFromEntry(batchedRec, body)
	m := csiRunPerByte(ref, refRec, body)
	if n != m || csiRunSnapshot(batched) != csiRunSnapshot(ref) {
		t.Fatalf("input %q: consumed %d/%d\n batched %s\n perbyte %s", body, n, m, csiRunSnapshot(batched), csiRunSnapshot(ref))
	}
	if len(batchedRec.evs) != len(refRec.evs) {
		t.Fatalf("input %q: %d events != %d\n batched %v\n perbyte %v", body, len(batchedRec.evs), len(refRec.evs), batchedRec.evs, refRec.evs)
	}
	for k := range batchedRec.evs {
		if !evEqual(batchedRec.evs[k], refRec.evs[k]) {
			t.Fatalf("input %q: event %d %v != %v", body, k, batchedRec.evs[k], refRec.evs[k])
		}
	}
}

// TestCsiRunParity pins batched entry/param/final dispatch to per-byte truth.
func TestCsiRunParity(t *testing.T) {
	alphabet := []byte{'0', '1', '9', ';', ':', '?', '<', '=', ' ', '!', 'm', 'H', '~', 0x00, 0x18, 0x1A, 0x7F, 0x1B}
	buf := make([]byte, 0, 4)
	var walk func(depth int)
	walk = func(depth int) {
		for _, x := range alphabet {
			buf = append(buf, x)
			diffCsiRun(t, buf)
			if depth > 0 {
				walk(depth - 1)
			}
			buf = buf[:len(buf)-1]
		}
	}
	walk(2)

	rng := rand.New(rand.NewSource(20261202))
	for range 20000 {
		body := make([]byte, 1+rng.Intn(12))
		for k := range body {
			body[k] = alphabet[rng.Intn(len(alphabet))]
		}
		diffCsiRun(t, body)
	}
}

// satDigits is the reference: clamp the digit run to 0xFFFF without overflow.
func satDigits(digits []byte) uint16 {
	v := uint32(0)
	for _, c := range digits {
		if v == 0xFFFF {
			continue
		}
		v = min(v*10+uint32(c-'0'), 0xFFFF)
	}
	return uint16(v)
}

// firstCsiParam returns the first parameter of the first CSI in the trace.
func firstCsiParam(t *testing.T, evs []sequence) uint16 {
	t.Helper()
	for _, ev := range evs {
		if ev.kind == seqCsi && len(ev.params) > 0 && len(ev.params[0]) > 0 {
			return ev.params[0][0]
		}
	}
	t.Fatal("no CSI event recorded")
	return 0
}

// TestCsiDigitSaturation pins batched digit accumulation to the reference clamp across every split.
func TestCsiDigitSaturation(t *testing.T) {
	runs := []string{
		"", "0", "00", "1", "0000000000000000001",
		"65534", "65535", "65536", "99999", "655359",
		"65535" + strings.Repeat("0", 100) + "1",
		"00065536", strings.Repeat("9", 64),
	}
	for _, run := range runs {
		stream := []byte("\x1b[" + run + "m")
		want := satDigits([]byte(run))
		for k := 0; k <= len(stream); k++ {
			got, _ := engineWalk(stream, splitAt{k})
			if v := firstCsiParam(t, got); v != want {
				t.Fatalf("run %q split %d: param %d, want %d", run, k, v, want)
			}
		}
	}
}

// TestFindNonPrintableFirstByteGuard pins the fast path: a non-printable first byte scans to itself.
func TestFindNonPrintableFirstByteGuard(t *testing.T) {
	for x := range 256 {
		printable := x >= 0x20 && x <= 0x7E
		n := findNonPrintable([]byte{byte(x)})
		if printable != (n == 1) {
			t.Fatalf("byte %#02x: findNonPrintable=%d, printable=%v", x, n, printable)
		}
	}
}
