package vt

// clipboard_5522_stress_test.go — the OSC 5522 large-stream tier (real wire
// bytes through the Surface parser): a multi-MB chunked write reassembles
// byte-identical, a packet past the parser's 8MB accumulator cap drops whole
// while the transaction survives, and a multi-MB read streams every 4096-byte
// DATA chunk. -short skips like the other stress tiers.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

// stressPayload mints a deterministic non-repeating byte spread (all 256 byte
// values, no run-length a base64 stream could hide).
func stressPayload(total int) []byte {
	p := make([]byte, total)
	x := uint64(0x9E3779B97F4A7C15)
	for i := range p {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		p[i] = byte(x >> 56)
	}
	return p
}

func TestStressKittyClip5522BigWriteStream(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	const total = 12 << 20
	payload := stressPayload(total)
	var got *KittyClipWriteRequest
	s.SetKittyClipboardWriter(func(req KittyClipWriteRequest) KittyClipStatus {
		got = &req
		return KittyClipStatusDONE
	})

	// 64KiB chunks — not a base64-quantum multiple, so every padding seam
	// exercises mid-stream; each packet re-carries the mime metadata.
	b64 := base64.StdEncoding.EncodeToString(payload)
	var wire bytes.Buffer
	wire.WriteString("\x1b]5522;type=write:id=1\x1b\\")
	const chunk = 64 << 10
	for first, off := true, 0; off < len(b64); off += chunk {
		end := min(off+chunk, len(b64))
		if first {
			fmt.Fprintf(&wire, "\x1b]5522;type=wdata:mime=%s;", base64.StdEncoding.EncodeToString([]byte("text/plain")))
			first = false
		} else {
			wire.WriteString("\x1b]5522;type=wdata:mime=")
			wire.WriteString(base64.StdEncoding.EncodeToString([]byte("text/plain")))
			wire.WriteString(";")
		}
		wire.WriteString(b64[off:end])
		wire.WriteString("\x1b\\")
	}
	wire.WriteString("\x1b]5522;type=wdata\x1b\\")
	s.Inject(wire.Bytes())

	if got == nil {
		t.Fatal("the big stream never reached the host arm")
	}
	if len(got.Contents) != 1 || got.Contents[0].Mime != "text/plain" {
		t.Fatalf("contents = %+v, want one text/plain", got.Contents)
	}
	if !bytes.Equal(got.Contents[0].Data, payload) {
		t.Fatalf("reassembly mismatch: got %d bytes, want %d", len(got.Contents[0].Data), total)
	}
	replies := strings.Join(rec.all(), "")
	if !strings.Contains(replies, "type=write:status=DONE:id=1") {
		t.Fatalf("missing DONE reply: %q", replies[:min(200, len(replies))])
	}
}

func TestStressKittyClip5522OversizePacketDropsWhole(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	var asks int
	s.SetKittyClipboardWriter(func(req KittyClipWriteRequest) KittyClipStatus {
		asks++
		return KittyClipStatusDONE
	})

	// The transaction opens, then one packet busts the parser's 8MB
	// accumulator: the sequence is rejected whole (no half payload may act),
	// so no status answers and the transaction stays open.
	s.Inject([]byte("\x1b]5522;type=write:id=2\x1b\\"))
	big := strings.Repeat("A", (8<<20)+64)
	s.Inject([]byte("\x1b]5522;type=wdata:mime=" + base64.StdEncoding.EncodeToString([]byte("text/plain")) + ";" + big + "\x1b\\"))
	if replies := strings.Join(rec.all(), ""); replies != "" {
		t.Fatalf("the dropped packet answered: %q", replies)
	}
	if asks != 0 {
		t.Fatalf("the dropped packet asked the host %d times", asks)
	}

	// The survivor: a small wdata + commit completes normally.
	s.Inject([]byte("\x1b]5522;type=wdata:mime=" + base64.StdEncoding.EncodeToString([]byte("text/plain")) + ";aGVsbG8=\x1b\\" +
		"\x1b]5522;type=wdata\x1b\\"))
	if asks != 1 {
		t.Fatalf("asks = %d, want the one commit", asks)
	}
	replies := strings.Join(rec.all(), "")
	if !strings.Contains(replies, "type=write:status=DONE:id=2") {
		t.Fatalf("the surviving commit did not answer DONE: %q", replies)
	}
}

func TestStressKittyClip5522BigReadStream(t *testing.T) {
	if testing.Short() {
		t.Skip("stress tier: skipped in -short")
	}
	rec := &replyRecorder{}
	s := newTestSurfaceWith(t, rec, 40, 4, 10)
	const total = 4 << 20
	payload := stressPayload(total)
	s.SetKittyClipboardReader(func(KittyClipReadRequest) KittyClipReadReply {
		return KittyClipReadReply{Contents: []KittyClipContent{{Mime: "text/plain", Data: payload}}}
	})
	s.Inject([]byte("\x1b]5522;type=read:id=3;" + base64.StdEncoding.EncodeToString([]byte("text/plain")) + "\x07"))

	// Reassemble the DATA payloads out of the whole reply stream (Output may
	// split a packet across Write calls — per-call parsing would decode halves).
	stream := strings.Join(rec.all(), "")
	reassembled := []byte{}
	for _, pkt := range strings.Split(stream, "\x1b]5522;")[1:] {
		if !strings.Contains(pkt, "status=DATA") {
			continue
		}
		_, payloadB64, ok := strings.Cut(pkt, ";") // metadata|payload — base64 never carries ';'
		if !ok {
			t.Fatalf("DATA packet without a payload split: %q", pkt[:min(80, len(pkt))])
		}
		payloadB64 = strings.TrimRight(payloadB64, "\x07")
		payloadB64 = strings.TrimSuffix(payloadB64, "\x1b\\")
		raw, err := base64.StdEncoding.DecodeString(payloadB64)
		if err != nil {
			t.Fatalf("DATA payload decode: %v", err)
		}
		reassembled = append(reassembled, raw...)
	}
	if !bytes.Equal(reassembled, payload) {
		t.Fatalf("read reassembly mismatch: got %d bytes, want %d", len(reassembled), total)
	}
	if !strings.Contains(stream, "type=read:status=DONE:id=3") {
		t.Fatal("missing DONE after the chunk stream")
	}
}
