package vt

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type transferRecorder struct {
	DefaultSurfaceDelegate
	mu      sync.Mutex
	asks    []TransferAskAction
	dones   []TransferDoneAction
	output  []byte
	onAsk   func(TransferAskAction)
	actions []Action
}

func (r *transferRecorder) Action(_ SurfaceID, a Action) {
	r.mu.Lock()
	r.actions = append(r.actions, a)
	switch v := a.(type) {
	case TransferAskAction:
		r.asks = append(r.asks, v)
		cb := r.onAsk
		r.mu.Unlock()
		if cb != nil {
			cb(v)
		}
		return
	case TransferDoneAction:
		r.dones = append(r.dones, v)
	}
	r.mu.Unlock()
}

func (r *transferRecorder) Output(_ SurfaceID, b []byte) {
	r.mu.Lock()
	r.output = append(r.output, b...)
	r.mu.Unlock()
}

func (r *transferRecorder) takeOutput() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]byte(nil), r.output...)
	r.output = nil
	return out
}

func transferB64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func osc5113(fields ...string) []byte {
	return []byte("\x1b]5113;" + strings.Join(fields, ";") + "\x1b\\")
}

func kv5113(k, v string) string { return k + "=" + v }

func newTransferSurface(t *testing.T, rec *transferRecorder, dir string) *Surface {
	t.Helper()
	eng := NewEngine(rec)
	s, err := eng.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 100})
	if err != nil {
		t.Fatal(err)
	}
	s.EnableTransfers(true)
	s.SetTransferHome(dir)
	return s
}

func TestTransfersDisabledByDefault(t *testing.T) {
	dir := t.TempDir()
	rec := &transferRecorder{}
	eng := NewEngine(rec)
	s, err := eng.CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24, Scrollback: 10})
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "never")
	s.Inject(osc5113(kv5113("ac", "send"), kv5113("id", "s1")))
	if len(rec.asks) != 0 || len(rec.dones) != 0 || len(rec.output) != 0 {
		t.Fatalf("disabled transfers had effects: asks=%v dones=%v output=%q", rec.asks, rec.dones, rec.output)
	}
	if reply := s.AnswerTransfer("s1", true); len(reply) != 0 {
		t.Fatalf("disabled AnswerTransfer replied %q", reply)
	}
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "s1"), kv5113("fid", "f1"), kv5113("n", transferB64(dest))))
	if _, err := os.Lstat(dest); err == nil {
		t.Fatal("disabled transfer touched the filesystem")
	}
}

func TestSurfaceIncomingTransferFlow(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "out.txt")
	rec := &transferRecorder{}
	s := newTransferSurface(t, rec, dir)

	s.Inject(osc5113(kv5113("ac", "send"), kv5113("id", "s1")))
	rec.mu.Lock()
	if len(rec.asks) != 1 || rec.asks[0].Request.ID != "s1" || rec.asks[0].Request.Direction != TransferIncoming {
		t.Fatalf("asks %+v", rec.asks)
	}
	if len(rec.output) != 0 {
		t.Fatalf("output before answer: %q", rec.output)
	}
	rec.mu.Unlock()

	reply := s.AnswerTransfer("s1", true)
	if !bytes.Contains(reply, []byte("ac=status")) || !bytes.Contains(reply, []byte("st=T0s=")) {
		t.Fatalf("allow reply %q", reply)
	}
	s.Write(reply)
	if got := string(rec.takeOutput()); !bytes.Contains([]byte(got), []byte("ac=status")) {
		t.Fatalf("host-written reply not forwarded: %q", got)
	}

	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "s1"), kv5113("fid", "f1"), kv5113("n", transferB64(dest))))
	out := string(rec.takeOutput())
	if !strings.Contains(out, "ac=status") || !strings.Contains(out, "st=U1RBUlRFRA==") {
		t.Fatalf("start reply %q", out)
	}
	s.Inject(osc5113(kv5113("ac", "end_data"), kv5113("id", "s1"), kv5113("fid", "f1"), kv5113("d", transferB64("hello transfer"))))
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello transfer" {
		t.Fatalf("file content %q", data)
	}
	s.Inject(osc5113(kv5113("ac", "finish"), kv5113("id", "s1")))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.dones) != 1 || rec.dones[0] != (TransferDoneAction{ID: "s1", OK: true}) {
		t.Fatalf("dones %+v", rec.dones)
	}
}

func TestSurfaceIncomingDeny(t *testing.T) {
	dir := t.TempDir()
	rec := &transferRecorder{}
	s := newTransferSurface(t, rec, dir)
	s.Inject(osc5113(kv5113("ac", "send"), kv5113("id", "s2")))
	reply := s.AnswerTransfer("s2", false)
	if !bytes.Contains(reply, []byte("st=")) {
		t.Fatalf("deny reply %q", reply)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.dones) != 1 || rec.dones[0] != (TransferDoneAction{ID: "s2", OK: false}) {
		t.Fatalf("dones %+v", rec.dones)
	}
}

func decodeTransferChunks(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out []byte
	rest := raw
	prefix := []byte("\x1b]5113;")
	suffix := []byte("\x1b\\")
	for {
		idx := bytes.Index(rest, prefix)
		if idx < 0 {
			break
		}
		rest = rest[idx+len(prefix):]
		end := bytes.Index(rest, suffix)
		if end < 0 {
			t.Fatalf("truncated OSC 5113 reply %q", rest)
		}
		body := string(rest[:end])
		rest = rest[end+len(suffix):]
		var ac, fid, d string
		for part := range strings.SplitSeq(body, ";") {
			k, v, ok := strings.Cut(part, "=")
			if !ok {
				continue
			}
			switch k {
			case "ac":
				ac = v
			case "fid":
				fid = v
			case "d":
				d = v
			}
		}
		if (ac == "data" || ac == "end_data") && fid == "c1" {
			decoded, err := base64.StdEncoding.DecodeString(d)
			if err != nil {
				t.Fatalf("bad chunk base64: %v", err)
			}
			out = append(out, decoded...)
		}
	}
	return out
}

func TestSurfaceOutgoingTransferFlow(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("0123456789abcdef"), 1000)
	path := filepath.Join(dir, "payload.bin")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &transferRecorder{}
	s := newTransferSurface(t, rec, dir)

	s.Inject(osc5113(kv5113("ac", "receive"), kv5113("id", "r1"), kv5113("sz", "1")))
	rec.mu.Lock()
	if len(rec.asks) != 0 {
		t.Fatalf("asked before specs: %+v", rec.asks)
	}
	rec.mu.Unlock()
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "r1"), kv5113("fid", "c1"), kv5113("n", transferB64(path))))
	rec.mu.Lock()
	if len(rec.asks) != 1 {
		t.Fatalf("asks %+v", rec.asks)
	}
	ask := rec.asks[0].Request
	rec.mu.Unlock()
	if ask.Direction != TransferOutgoing || ask.ExpectedPaths != 1 || len(ask.Paths) != 1 ||
		ask.Paths[0].Requested != path || ask.Paths[0].Resolved != path {
		t.Fatalf("ask %+v", ask)
	}
	reply := s.AnswerTransfer("r1", true)
	if !bytes.Contains(reply, []byte("ac=status")) || !bytes.Contains(reply, []byte("ac=file")) {
		t.Fatalf("allow reply missing status/listing: %q", reply)
	}

	rec.takeOutput()
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "r1"), kv5113("fid", "c1"), kv5113("n", transferB64(path))))
	got := decodeTransferChunks(t, rec.takeOutput())
	if !bytes.Equal(got, content) {
		t.Fatalf("outgoing payload mismatch: %d bytes want %d", len(got), len(content))
	}
	s.Inject(osc5113(kv5113("ac", "finish"), kv5113("id", "r1")))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.dones) != 1 || rec.dones[0] != (TransferDoneAction{ID: "r1", OK: true}) {
		t.Fatalf("dones %+v", rec.dones)
	}
}

func TestSurfaceAnswerTransferInsideAskCallback(t *testing.T) {
	dir := t.TempDir()
	rec := &transferRecorder{}
	var s *Surface
	rec.onAsk = func(ask TransferAskAction) {
		reply := s.AnswerTransfer(ask.Request.ID, true)
		if !bytes.Contains(reply, []byte("ac=status")) {
			t.Errorf("reply from callback %q", reply)
		}
		s.Write(reply)
	}
	s = newTransferSurface(t, rec, dir)
	s.Inject(osc5113(kv5113("ac", "send"), kv5113("id", "s3")))
	out := string(rec.takeOutput())
	if !strings.Contains(out, "ac=status") {
		t.Fatalf("callback answer not written: %q", out)
	}
	dest := filepath.Join(dir, "cb")
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "s3"), kv5113("fid", "f1"), kv5113("n", transferB64(dest))))
	s.Inject(osc5113(kv5113("ac", "end_data"), kv5113("id", "s3"), kv5113("fid", "f1"), kv5113("d", transferB64("ok"))))
	data, err := os.ReadFile(dest)
	if err != nil || string(data) != "ok" {
		t.Fatalf("content %q err=%v", data, err)
	}
}

func TestSurfaceTransferByPass(t *testing.T) {
	dir := t.TempDir()
	rec := &transferRecorder{}
	s := newTransferSurface(t, rec, dir)
	s.SetTransferBypassPassword("mypassword")
	digest := "sha256:192bd215915eeaa8c2b2a4c0f8f851826497d12b30036d8b5b1b4fc4411caf2c"
	s.Inject(osc5113(kv5113("ac", "send"), kv5113("id", "mysession"), kv5113("pw", transferB64(digest))))
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.asks) != 0 {
		t.Fatalf("bypass asked: %+v", rec.asks)
	}
	out := string(rec.output)
	if !strings.Contains(out, "ac=status") || !strings.Contains(out, "id=mysession") {
		t.Fatalf("bypass output %q", rec.output)
	}
}

func TestSurfaceOutgoingPollBatches(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("0123456789abcdef"), 50_000) // 800KB > 3 bulk batches
	path := filepath.Join(dir, "payload.bin")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &transferRecorder{}
	s := newTransferSurface(t, rec, dir)
	s.Inject(osc5113(kv5113("ac", "receive"), kv5113("id", "r1"), kv5113("sz", "1")))
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "r1"), kv5113("fid", "c1"), kv5113("n", transferB64(path))))
	s.AnswerTransfer("r1", true)
	rec.takeOutput()
	s.Inject(osc5113(kv5113("ac", "file"), kv5113("id", "r1"), kv5113("fid", "c1"), kv5113("n", transferB64(path))))
	got := decodeTransferChunks(t, rec.takeOutput())
	if !bytes.Equal(got, content) {
		t.Fatalf("batched payload mismatch: %d bytes want %d", len(got), len(content))
	}
}
