package transfer

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The transfer tests are ported from Tern lib/term/src/transfer (MIT).

func b64(text string) string { return base64Encode([]byte(text)) }

func payload(fields ...string) []byte { return []byte(strings.Join(fields, ";")) }

func kv(key, value string) string { return key + "=" + value }

func replies(actions []TransferAction) []*ftc {
	var out []*ftc
	for _, action := range actions {
		reply, ok := action.(TransferReply)
		if !ok {
			continue
		}
		body, ok := bytes.CutPrefix(reply.Bytes, []byte(oscPrefix))
		if !ok {
			panic("reply missing OSC prefix")
		}
		body, ok = bytes.CutSuffix(body, []byte(oscSuffix))
		if !ok {
			panic("reply missing ST")
		}
		parsed, ok := parseFtc(body)
		if !ok {
			panic("reply did not parse")
		}
		out = append(out, parsed)
	}
	return out
}

type statusRow struct {
	fileID, status string
	size           int64
}

func statuses(actions []TransferAction) []statusRow {
	var out []statusRow
	for _, f := range replies(actions) {
		if f.action == actStatus {
			out = append(out, statusRow{f.fileID, f.status, f.size})
		}
	}
	return out
}

func oneStatus(t *testing.T, actions []TransferAction) string {
	t.Helper()
	all := statuses(actions)
	if len(all) != 1 {
		t.Fatalf("expected exactly one status, got %+v", all)
	}
	return all[0].status
}

func asks(actions []TransferAction) []TransferRequest {
	var out []TransferRequest
	for _, action := range actions {
		if ask, ok := action.(TransferAsk); ok {
			out = append(out, ask.Request)
		}
	}
	return out
}

type doneRow struct {
	id string
	ok bool
}

func dones(actions []TransferAction) []doneRow {
	var out []doneRow
	for _, action := range actions {
		if done, ok := action.(TransferDone); ok {
			out = append(out, doneRow{done.ID, done.OK})
		}
	}
	return out
}

type chunkRow struct {
	action act
	fileID string
	data   []byte
}

func chunks(actions []TransferAction) []chunkRow {
	var out []chunkRow
	for _, f := range replies(actions) {
		if f.action == actData || f.action == actEndData {
			out = append(out, chunkRow{f.action, f.fileID, f.data})
		}
	}
	return out
}

func payloads(actions []TransferAction) []byte {
	var out []byte
	for _, c := range chunks(actions) {
		out = append(out, c.data...)
	}
	return out
}

func drainAll(t *Transfers, actions []TransferAction) []TransferAction {
	for {
		more := t.Poll()
		if len(more) == 0 {
			return actions
		}
		actions = append(actions, more...)
	}
}

func step(t *Transfers, fields ...string) []TransferAction {
	actions := t.Handle(payload(fields...))
	return drainAll(t, actions)
}

func answer(t *Transfers, id string, allowed bool) []TransferAction {
	return drainAll(t, t.Permit(id, allowed))
}

func machine(t *testing.T, dir string) *Transfers {
	t.Helper()
	tr := New()
	tr.SetHomeDir(dir)
	return tr
}

func sendFileData(t *testing.T, tr *Transfers, id, fileID string, data []byte) []TransferAction {
	t.Helper()
	var actions []TransferAction
	if len(data) == 0 {
		return step(tr, kv("ac", "end_data"), kv("id", id), kv("fid", fileID))
	}
	for offset := 0; offset < len(data); offset += maxChunk {
		end := min(offset+maxChunk, len(data))
		action := "data"
		if end == len(data) {
			action = "end_data"
		}
		encoded := b64Bytes(data[offset:end])
		actions = append(actions, step(tr,
			kv("ac", action), kv("id", id), kv("fid", fileID), kv("d", encoded),
		)...)
	}
	return actions
}

func listed(t *testing.T, actions []TransferAction, name string) *ftc {
	t.Helper()
	for _, f := range replies(actions) {
		if f.action == actFile && f.name == name {
			return f
		}
	}
	t.Fatalf("no listing entry for %s", name)
	return nil
}

func approvedSend(t *testing.T, tr *Transfers, id string, specs []string) {
	t.Helper()
	step(tr, kv("ac", "receive"), kv("id", id), kv("sz", strconv.Itoa(len(specs))))
	for i, spec := range specs {
		step(tr,
			kv("ac", "file"), kv("id", id), kv("fid", "c"+strconv.Itoa(i)), kv("n", b64(spec)),
		)
	}
	answer(tr, id, true)
}

func request(t *testing.T, tr *Transfers, id, fileID, name string) []TransferAction {
	t.Helper()
	return step(tr, kv("ac", "file"), kv("id", id), kv("fid", fileID), kv("n", b64(name)))
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWireFormatRoundTrips(t *testing.T) {
	f := statusFtc("s1", "f1", "OK", "/tmp/x", 12, transmissionRsync)
	f.mtime = 123_456_789
	f.permissions = 0o640
	f.quiet = 2
	f.parent = "p1"
	f.bypass = "sha256:abc"
	raw := f.serialize()
	body, ok := bytes.CutPrefix(raw, []byte(oscPrefix))
	if !ok {
		t.Fatal("missing prefix")
	}
	body, ok = bytes.CutSuffix(body, []byte(oscSuffix))
	if !ok {
		t.Fatal("missing suffix")
	}
	parsed, ok := parseFtc(body)
	if !ok {
		t.Fatal("serialized command did not parse")
	}
	if parsed.action != actStatus || parsed.id != "s1" || parsed.fileID != "f1" || parsed.status != "OK" ||
		parsed.name != "/tmp/x" || parsed.size != 12 || parsed.ttype != transmissionRsync ||
		parsed.mtime != 123_456_789 || parsed.permissions != 0o640 || parsed.quiet != 2 ||
		parsed.parent != "p1" || parsed.bypass != "sha256:abc" {
		t.Fatalf("round trip mismatch: %+v", parsed)
	}
}

func TestWireFormatFieldOrder(t *testing.T) {
	f := statusFtc("s", "f", "OK", "/tmp/x", 12, transmissionRsync)
	expected := "\x1b]5113;ac=status;tt=rsync;id=s;fid=f;sz=12;n=" + b64("/tmp/x") + ";st=" + b64("OK") + "\x1b\\"
	if got := string(f.serialize()); got != expected {
		t.Fatalf("got %q want %q", got, expected)
	}
	bare := newFtc(actFinish, "x")
	if got := string(bare.serialize()); got != "\x1b]5113;ac=finish;id=x\x1b\\" {
		t.Fatalf("bare got %q", got)
	}
}

func TestParsesDocumentedExample(t *testing.T) {
	f, ok := parseFtc([]byte("ac=send;id=test;n=c29tZWZpbGU=;sz=3;d=AQID"))
	if !ok {
		t.Fatal("documented example did not parse")
	}
	if f.action != actSend || f.id != "test" || f.name != "somefile" || f.size != 3 || !bytes.Equal(f.data, []byte{1, 2, 3}) {
		t.Fatalf("parsed %+v", f)
	}
}

func TestParsingIgnoresUnknownAndMalformed(t *testing.T) {
	f, ok := parseFtc([]byte("ac=send;id=x;unknown=1;;tail"))
	if !ok || f.id != "x" || f.action != actSend {
		t.Fatalf("unknown keys: %+v ok=%v", f, ok)
	}
	if _, ok := parseFtc([]byte("id=x")); ok {
		t.Fatal("an action is required")
	}
	if _, ok := parseFtc([]byte("ac=nonsense;id=x")); ok {
		t.Fatal("unknown action accepted")
	}
	if _, ok := parseFtc([]byte("ac=send;zip=gzip")); ok {
		t.Fatal("unknown zip accepted")
	}
	if _, ok := parseFtc([]byte("ac=send;sz=abc")); ok {
		t.Fatal("malformed int accepted")
	}
	if _, ok := parseFtc([]byte("ac=send;n=!!!")); ok {
		t.Fatal("malformed base64 accepted")
	}
	if _, ok := parseFtc([]byte("ac=send;id=x;d=")); !ok {
		t.Fatal("empty payload rejected")
	}
	if f, ok := parseFtc([]byte("ac=send;id=a b!c")); !ok || f.id != "abc" {
		t.Fatalf("ids are safe strings: %+v ok=%v", f, ok)
	}
}

func TestBypassUsesDocumentedHash(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	password := "mypassword"
	tr.SetBypassPassword(&password)
	digest := "sha256:192bd215915eeaa8c2b2a4c0f8f851826497d12b30036d8b5b1b4fc4411caf2c"
	actions := step(tr, kv("ac", "send"), kv("id", "mysession"), kv("pw", b64(digest)))
	if len(asks(actions)) != 0 {
		t.Fatal("valid bypass asked the user")
	}
	if got := oneStatus(t, actions); got != "OK" {
		t.Fatalf("status %q", got)
	}
}

func TestWrongBypassRefuses(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	password := "mypassword"
	tr.SetBypassPassword(&password)
	actions := step(tr, kv("ac", "send"), kv("id", "mysession"), kv("pw", b64("sha256:00")))
	if len(asks(actions)) != 0 {
		t.Fatal("wrong bypass asked the user")
	}
	if got := oneStatus(t, actions); got != "EPERM:User refused the transfer" {
		t.Fatalf("status %q", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"mysession", false}) {
		t.Fatalf("done %+v", got)
	}
}

func TestPermissionAskedAndDenied(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	actions := step(tr, kv("ac", "send"), kv("id", "s1"))
	asked := asks(actions)
	if len(asked) != 1 || asked[0].ID != "s1" || asked[0].Direction != Incoming || asked[0].ExpectedPaths != 0 || len(asked[0].Paths) != 0 {
		t.Fatalf("asked %+v", asked)
	}
	if len(replies(actions)) != 0 {
		t.Fatal("replied before permission")
	}
	actions = answer(tr, "s1", false)
	if got := oneStatus(t, actions); got != "EPERM:User refused the transfer" {
		t.Fatalf("status %q", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s1", false}) {
		t.Fatalf("done %+v", got)
	}
	dest := filepath.Join(dir, "never")
	actions = step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	if len(actions) != 0 {
		t.Fatalf("refused session not gone: %+v", actions)
	}
	if _, err := os.Lstat(dest); err == nil {
		t.Fatal("refused transfer created a file")
	}
}

func TestIncomingRegularFileChunked(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "out.bin")
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	if got := oneStatus(t, answer(tr, "s1", true)); got != "OK" {
		t.Fatalf("permission status %q", got)
	}
	const mtime = int64(1_600_000_000_123_456_789)
	actions := step(tr,
		kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)),
		kv("prm", "420"), kv("mod", strconv.FormatInt(mtime, 10)),
	)
	if got := statuses(actions); len(got) != 1 || got[0] != (statusRow{"f1", "STARTED", -1}) {
		t.Fatalf("start statuses %+v", got)
	}
	data := make([]byte, 10_000)
	for i := range data {
		data[i] = byte(i % 251)
	}
	actions = sendFileData(t, tr, "s1", "f1", data)
	if got := mustRead(t, dest); !bytes.Equal(got, data) {
		t.Fatalf("written data mismatch len=%d", len(got))
	}
	statuses := statuses(actions)
	if len(statuses) <= 1 {
		t.Fatalf("large file not acknowledged as it goes: %+v", statuses)
	}
	last := statuses[len(statuses)-1]
	if last.status != "OK" || last.size != int64(len(data)) {
		t.Fatalf("last status %+v", last)
	}
	progress := 0
	for _, st := range statuses[:len(statuses)-1] {
		if st.status == "PROGRESS" {
			progress++
		}
	}
	if progress != len(statuses)-1 {
		t.Fatalf("expected all earlier statuses PROGRESS: %+v", statuses)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("mode %o", info.Mode().Perm())
		}
		if info.ModTime().UnixNano() != mtime {
			t.Fatalf("mtime %d want %d", info.ModTime().UnixNano(), mtime)
		}
	}
	actions = step(tr, kv("ac", "finish"), kv("id", "s1"))
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s1", true}) {
		t.Fatalf("done %+v", got)
	}
}

func TestIncomingRegularFileCompressed(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "compressed.bin")
	data := make([]byte, 20_000)
	for i := range data {
		data[i] = byte(i % 97)
	}
	var compressed []byte
	c := newZlibCompressor()
	for offset := 0; offset < len(data); offset += 1000 {
		end := min(offset+1000, len(data))
		c.compress(data[offset:end], &compressed)
	}
	c.finish(&compressed)
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)), kv("zip", "zlib"))
	actions := sendFileData(t, tr, "s1", "f1", compressed)
	if got := mustRead(t, dest); !bytes.Equal(got, data) {
		t.Fatalf("decompressed data mismatch len=%d", len(got))
	}
	statuses := statuses(actions)
	if got := statuses[len(statuses)-1].size; got != int64(len(data)) {
		t.Fatalf("reported size %d want %d", got, len(data))
	}
}

func TestIncomingDirectoriesLinksMetadata(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("symlink/hardlink semantics differ on windows")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "made", "dir")
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "d1"), kv("n", b64(sub)), kv("ft", "directory"))
	if got := statuses(actions); len(got) != 1 || got[0] != (statusRow{"d1", "OK", -1}) {
		t.Fatalf("directory status %+v", got)
	}
	info, err := os.Stat(sub)
	if err != nil || !info.IsDir() {
		t.Fatalf("directory not created: %v", err)
	}
	file := filepath.Join(sub, "file")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(file)))
	actions = sendFileData(t, tr, "s1", "f1", []byte("link payload"))
	if got := oneStatus(t, actions); got != "OK" {
		t.Fatalf("file status %q", got)
	}
	hard := filepath.Join(sub, "hard")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "l1"), kv("n", b64(hard)), kv("ft", "link"))
	actions = sendFileData(t, tr, "s1", "l1", []byte("fid:f1"))
	if got := mustRead(t, hard); string(got) != "link payload" {
		t.Fatalf("hard link content %q", got)
	}
	hardInfo, err := os.Lstat(hard)
	if err != nil {
		t.Fatal(err)
	}
	if linkCount(hardInfo) != 2 {
		t.Fatalf("hard link count %d", linkCount(hardInfo))
	}
	st := statuses(actions)
	if got := st[len(st)-1].size; got != int64(len("fid:f1")) {
		t.Fatalf("link status size %d", got)
	}
	sym := filepath.Join(sub, "sym")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "l2"), kv("n", b64(sym)), kv("ft", "symlink"))
	sendFileData(t, tr, "s1", "l2", []byte("path:/etc/hosts"))
	if target, err := os.Readlink(sym); err != nil || target != "/etc/hosts" {
		t.Fatalf("symlink target %q err=%v", target, err)
	}
	rel := filepath.Join(sub, "rel")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "l3"), kv("n", b64(rel)), kv("ft", "symlink"))
	sendFileData(t, tr, "s1", "l3", []byte("fid:f1"))
	if target, err := os.Readlink(rel); err != nil || target != "file" {
		t.Fatalf("relative symlink target %q err=%v", target, err)
	}
	bad := filepath.Join(sub, "bad")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "l4"), kv("n", b64(bad)), kv("ft", "symlink"))
	actions = sendFileData(t, tr, "s1", "l4", []byte("nonsense"))
	if got := oneStatus(t, actions); !strings.HasPrefix(got, "EINVAL:Unknown link target type") {
		t.Fatalf("bad link status %q", got)
	}
	actions = step(tr, kv("ac", "data"), kv("id", "s1"), kv("fid", "d1"), kv("d", ""))
	if got := oneStatus(t, actions); got != "EISDIR:Cannot write data to a directory entry" {
		t.Fatalf("dir data status %q", got)
	}
	empty := filepath.Join(sub, "empty")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f2"), kv("n", b64(empty)))
	actions = step(tr, kv("ac", "end_data"), kv("id", "s1"), kv("fid", "f2"))
	if got := oneStatus(t, actions); got != "OK" {
		t.Fatalf("empty status %q", got)
	}
	if got := mustRead(t, empty); len(got) != 0 {
		t.Fatalf("empty file has %d bytes", len(got))
	}
	actions = step(tr, kv("ac", "finish"), kv("id", "s1"))
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s1", true}) {
		t.Fatalf("done %+v", got)
	}
}

func TestIncomingReplacesSymlink(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("symlink semantics differ on windows")
	}
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	mustWrite(t, outside, []byte("untouched"))
	dest := filepath.Join(dir, "dest")
	if err := os.Symlink(outside, dest); err != nil {
		t.Fatal(err)
	}
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	sendFileData(t, tr, "s1", "f1", []byte("new content"))
	if got := string(mustRead(t, dest)); got != "new content" {
		t.Fatalf("dest content %q", got)
	}
	info, err := os.Lstat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("dest is still a symlink")
	}
	if got := string(mustRead(t, outside)); got != "untouched" {
		t.Fatalf("symlink target modified: %q", got)
	}
}

func TestIncomingRsyncReplacesSymlinkWithoutReadingTarget(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("symlink semantics differ on windows")
	}
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	mustWrite(t, outside, []byte("untouched"))
	dest := filepath.Join(dir, "dest")
	if err := os.Symlink(outside, dest); err != nil {
		t.Fatal(err)
	}
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)), kv("tt", "rsync"))
	if len(payloads(actions)) != 0 {
		t.Fatalf("symlink target signature sent: %d bytes", len(payloads(actions)))
	}
	sendFileData(t, tr, "s1", "f1", []byte("new content"))
	if got := string(mustRead(t, dest)); got != "new content" {
		t.Fatalf("dest content %q", got)
	}
	info, err := os.Lstat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("dest is still a symlink")
	}
	if got := string(mustRead(t, outside)); got != "untouched" {
		t.Fatalf("symlink target modified: %q", got)
	}
}

func TestIncomingRsyncPatchesExistingFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	old := make([]byte, 20_000)
	for i := range old {
		old[i] = byte(i % 251)
	}
	mustWrite(t, target, old)
	want := append([]byte(nil), old...)
	for i := range 10 {
		want[i*500] = byte('x' + i)
	}
	src := filepath.Join(dir, "src.bin")
	mustWrite(t, src, want)
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(target)), kv("tt", "rsync"))
	var reply *ftc
	for _, f := range replies(actions) {
		if f.action == actStatus {
			reply = f
			break
		}
	}
	if reply == nil {
		t.Fatal("no status reply")
	}
	if reply.status != "STARTED" || reply.ttype != transmissionRsync || reply.size != int64(len(old)) {
		t.Fatalf("started reply %+v", reply)
	}
	sig := payloads(actions)
	if len(sig) <= 12 {
		t.Fatalf("signature too short: %d", len(sig))
	}
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	d := newDiffer(f)
	if err := d.addSignatureData(sig); err != nil {
		t.Fatal(err)
	}
	if err := d.finishSignatureData(); err != nil {
		t.Fatal(err)
	}
	var delta []byte
	for {
		var chunk []byte
		more, err := d.nextOp(&chunk)
		if err != nil {
			t.Fatal(err)
		}
		delta = append(delta, chunk...)
		if !more {
			break
		}
	}
	d.close()
	if len(delta) >= len(want) {
		t.Fatalf("delta not smaller: %d vs %d", len(delta), len(want))
	}
	actions = sendFileData(t, tr, "s1", "f1", delta)
	st := statuses(actions)
	if st[len(st)-1].status != "OK" {
		t.Fatalf("rsync statuses %+v", st)
	}
	if got := mustRead(t, target); !bytes.Equal(got, want) {
		t.Fatal("patched file mismatch")
	}
	actions = step(tr, kv("ac", "finish"), kv("id", "s1"))
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s1", true}) {
		t.Fatalf("done %+v", got)
	}
}

func TestIncomingRsyncBadDeltaKeepsFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.bin")
	old := bytes.Repeat([]byte{'a'}, 4096)
	mustWrite(t, target, old)
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(target)), kv("tt", "rsync"))
	actions := sendFileData(t, tr, "s1", "f1", []byte{1, 3, 0, 0, 0, 'x', 'y', 'z'})
	status := oneStatus(t, actions)
	if !strings.Contains(status, "checksum was not received") {
		t.Fatalf("status %q", status)
	}
	if got := mustRead(t, target); !bytes.Equal(got, old) {
		t.Fatal("failed patch changed target")
	}
	// No temp patch files left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".stencil-transfer-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestOutgoingListsAndSendsFiles(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("symlink/hardlink semantics differ on windows")
	}
	dir := t.TempDir()
	content := make([]byte, 10_000)
	for i := range content {
		content[i] = byte(i % 253)
	}
	reg := filepath.Join(dir, "reg.bin")
	mustWrite(t, reg, content)
	base := filepath.Join(dir, "base")
	mustWrite(t, base, []byte("base"))
	hard := filepath.Join(dir, "hard")
	if err := os.Link(base, hard); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(base, link); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling")
	if err := os.Symlink("/nowhere", dangling); err != nil {
		t.Fatal(err)
	}
	tr := machine(t, dir)
	actions := step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "5"))
	if len(asks(actions)) != 0 {
		t.Fatal("asked before complete path list")
	}
	paths := []string{reg, base, hard, link}
	for i, path := range paths {
		actions = step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c"+strconv.Itoa(i+1)), kv("n", b64(path)))
		if len(asks(actions)) != 0 {
			t.Fatalf("asked before list complete at %d", i)
		}
	}
	actions = step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c5"), kv("n", b64(dangling)))
	asked := asks(actions)
	if len(asked) != 1 {
		t.Fatalf("asks %+v", asked)
	}
	if asked[0].Direction != Outgoing || asked[0].ExpectedPaths != 5 || len(asked[0].Paths) != 5 {
		t.Fatalf("ask %+v", asked[0])
	}
	if asked[0].Paths[0].FileID != "c1" || asked[0].Paths[0].Requested != reg || asked[0].Paths[0].Resolved != reg {
		t.Fatalf("ask path %+v", asked[0].Paths[0])
	}
	actions = answer(tr, "r1", true)
	st := statuses(actions)
	if len(st) == 0 || st[0] != (statusRow{"", "OK", -1}) {
		t.Fatalf("permission statuses %+v", st)
	}
	repliesList := replies(actions)
	last := repliesList[len(repliesList)-1]
	if last.action != actStatus || last.status != "OK" || last.name != dir {
		t.Fatalf("final listing reply %+v", last)
	}
	entry := listed(t, actions, reg)
	info, err := os.Stat(reg)
	if err != nil {
		t.Fatal(err)
	}
	if entry.fileID != "c1" || entry.size != int64(len(content)) || entry.mtime != info.ModTime().UnixNano() ||
		entry.permissions != int64(modeBits(info)) || entry.ftype != fileRegular {
		t.Fatalf("regular listing %+v", entry)
	}
	hardEntry := listed(t, actions, hard)
	if hardEntry.ftype != fileLink || !bytes.Equal(hardEntry.data, []byte(listed(t, actions, base).status)) {
		t.Fatalf("hard entry %+v", hardEntry)
	}
	linkEntry := listed(t, actions, link)
	if linkEntry.ftype != fileSymlink || !bytes.Equal(linkEntry.data, []byte(listed(t, actions, base).status)) {
		t.Fatalf("symlink entry %+v", linkEntry)
	}
	danglingEntry := listed(t, actions, dangling)
	if len(danglingEntry.data) != 0 {
		t.Fatalf("dangling data %q", danglingEntry.data)
	}
	actions = request(t, tr, "r1", "c1", reg)
	pieces := chunks(actions)
	if len(pieces) <= 1 {
		t.Fatalf("10KB file needs several commands, got %d", len(pieces))
	}
	for _, piece := range pieces[:len(pieces)-1] {
		if piece.action != actData || piece.fileID != "c1" || len(piece.data) > maxChunk {
			t.Fatalf("bad chunk %+v len=%d", piece.action, len(piece.data))
		}
	}
	lastChunk := pieces[len(pieces)-1]
	if lastChunk.action != actEndData || len(lastChunk.data) == 0 {
		t.Fatalf("bad final chunk %+v", lastChunk)
	}
	if got := payloads(actions); !bytes.Equal(got, content) {
		t.Fatal("outgoing content mismatch")
	}
	actions = request(t, tr, "r1", "c4", link)
	if got := string(payloads(actions)); got != base {
		t.Fatalf("symlink payload %q", got)
	}
	actions = step(tr, kv("ac", "finish"), kv("id", "r1"))
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"r1", true}) {
		t.Fatalf("done %+v", got)
	}
}

func TestOutgoingCompressed(t *testing.T) {
	dir := t.TempDir()
	content := make([]byte, 50_000)
	for i := range content {
		content[i] = byte(i % 13)
	}
	reg := filepath.Join(dir, "compressible")
	mustWrite(t, reg, content)
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(reg)))
	answer(tr, "r1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(reg)), kv("zip", "zlib"))
	encoded := payloads(actions)
	if len(encoded) >= len(content) {
		t.Fatalf("payload not compressed: %d", len(encoded))
	}
	d := newZlibDecompressor()
	defer d.Close()
	var decoded []byte
	sink := func(chunk []byte) error {
		decoded = append(decoded, chunk...)
		return nil
	}
	for offset := 0; offset < len(encoded); offset += 1000 {
		end := min(offset+1000, len(encoded))
		if err := d.decompress(encoded[offset:end], end == len(encoded), sink); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(decoded, content) {
		t.Fatal("decompressed payload mismatch")
	}
}

func TestOutgoingRefused(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg")
	mustWrite(t, reg, []byte("secret"))
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	actions := step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(reg)))
	if len(asks(actions)) != 1 {
		t.Fatal("expected ask")
	}
	actions = answer(tr, "r1", false)
	if got := oneStatus(t, actions); got != "EPERM:User refused the transfer" {
		t.Fatalf("status %q", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"r1", false}) {
		t.Fatalf("done %+v", got)
	}
}

func TestOutgoingReportsMissingPath(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	actions := step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64("~/definitely/not/here")))
	if len(asks(actions)) != 1 {
		t.Fatal("expected ask")
	}
	actions = answer(tr, "r1", true)
	var failure *statusRow
	for _, st := range statuses(actions) {
		if st.fileID == "c1" {
			row := st
			failure = &row
		}
	}
	if failure == nil || !strings.HasPrefix(failure.status, "ENOENT") {
		t.Fatalf("missing status %+v", statuses(actions))
	}
	st := statuses(actions)
	if st[len(st)-1] != (statusRow{"", "OK", -1}) {
		t.Fatalf("listing terminator %+v", st)
	}
}

func TestOutgoingDirectoryRequestError(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(dir)))
	answer(tr, "r1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c9"), kv("n", b64(sub)))
	if got := statuses(actions); len(got) != 1 || got[0] != (statusRow{"c9", "EINVAL:Cannot send a directory", -1}) {
		t.Fatalf("statuses %+v", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"r1", false}) {
		t.Fatalf("done %+v", got)
	}
}

func TestOutgoingListsDirectoryRecursively(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(filepath.Join(sub, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(sub, "a"), []byte("a"))
	mustWrite(t, filepath.Join(sub, "inner", "b"), []byte("bb"))
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(sub)))
	actions := answer(tr, "r1", true)
	var listing []*ftc
	for _, f := range replies(actions) {
		if f.action == actFile {
			listing = append(listing, f)
		}
	}
	if len(listing) != 4 {
		t.Fatalf("listing len %d: %+v", len(listing), listing)
	}
	var root, inner, file, nested *ftc
	for _, f := range listing {
		switch f.name {
		case sub:
			root = f
		case filepath.Join(sub, "inner"):
			inner = f
		case filepath.Join(sub, "a"):
			file = f
		case filepath.Join(sub, "inner", "b"):
			nested = f
		}
	}
	if root == nil || root.ftype != fileDirectory || root.parent != "" {
		t.Fatalf("root %+v", root)
	}
	if inner == nil || inner.parent != root.status {
		t.Fatalf("inner %+v", inner)
	}
	if file == nil || file.parent != root.status || file.fileID != "c1" {
		t.Fatalf("file %+v", file)
	}
	if nested == nil || nested.parent != inner.status {
		t.Fatalf("nested %+v", nested)
	}
}

func TestOutgoingServesOnlyListedNames(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	mustWrite(t, notes, []byte("notes"))
	secret := filepath.Join(dir, "id_ed25519")
	mustWrite(t, secret, []byte("private key"))
	tr := machine(t, dir)
	approvedSend(t, tr, "r1", []string{notes})
	actions := request(t, tr, "r1", "f1", notes)
	if got := string(payloads(actions)); got != "notes" {
		t.Fatalf("payload %q", got)
	}
	actions = request(t, tr, "r1", "f2", secret)
	if len(payloads(actions)) != 0 {
		t.Fatal("unlisted file sent")
	}
	refused := statuses(actions)
	if len(refused) != 1 || refused[0].fileID != "f2" || !strings.HasPrefix(refused[0].status, "EPERM:") {
		t.Fatalf("refused %+v", refused)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"r1", false}) {
		t.Fatalf("done %+v", got)
	}
	approvedSend(t, tr, "r2", []string{notes})
	actions = request(t, tr, "r2", "f2", filepath.Join(dir, "missing"))
	if got := statuses(actions); len(got) != 1 || got[0] != refused[0] {
		t.Fatalf("missing refusal differs: %+v vs %+v", got, refused)
	}
}

func TestOutgoingRefusesNamesLeavingListing(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("symlink path semantics differ on windows")
	}
	dir := t.TempDir()
	shared := filepath.Join(dir, "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(shared, "a"), []byte("a"))
	private := filepath.Join(dir, "private")
	if err := os.MkdirAll(private, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(private, "secret"), []byte("secret"))
	link := filepath.Join(shared, "link")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	sharedName := shared
	tr := machine(t, dir)
	approvedSend(t, tr, "r0", []string{shared})
	actions := request(t, tr, "r0", "f1", filepath.Join(shared, "a"))
	if got := string(payloads(actions)); got != "a" {
		t.Fatalf("listed file payload %q", got)
	}
	actions = request(t, tr, "r0", "f2", link)
	if got := string(payloads(actions)); got != private {
		t.Fatalf("symlink payload %q", got)
	}
	outside := []string{
		sharedName + "/../private/secret",
		filepath.Join(link, "secret"),
		filepath.Join(private, "secret"),
		sharedName + "/a/",
	}
	for i, name := range outside {
		id := "r" + strconv.Itoa(i+1)
		approvedSend(t, tr, id, []string{shared})
		actions := request(t, tr, id, "f1", name)
		if len(payloads(actions)) != 0 {
			t.Fatalf("%s sent", name)
		}
		refused := statuses(actions)
		if len(refused) != 1 || refused[0].fileID != "f1" || !strings.HasPrefix(refused[0].status, "EPERM:") {
			t.Fatalf("%s refused %+v", name, refused)
		}
		if got := dones(actions); len(got) != 1 || got[0] != (doneRow{id, false}) {
			t.Fatalf("%s done %+v", name, got)
		}
	}
}

func TestOutgoingRequestsBeforeApprovalReadNothing(t *testing.T) {
	dir := t.TempDir()
	notes := filepath.Join(dir, "notes.txt")
	mustWrite(t, notes, []byte("notes"))
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	actions := request(t, tr, "r1", "c1", notes)
	if len(asks(actions)) != 1 {
		t.Fatal("expected ask")
	}
	actions = request(t, tr, "r1", "c2", notes)
	if len(payloads(actions)) != 0 {
		t.Fatal("read before approval")
	}
	if got := oneStatus(t, actions); !strings.HasPrefix(got, "EINVAL:") {
		t.Fatalf("status %q", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"r1", false}) {
		t.Fatalf("done %+v", got)
	}
	step(tr, kv("ac", "receive"), kv("id", "r2"), kv("sz", "1"))
	request(t, tr, "r2", "c1", notes)
	answer(tr, "r2", false)
	if actions := request(t, tr, "r2", "c1", notes); len(actions) != 0 {
		t.Fatalf("refused session still live: %+v", actions)
	}
}

func TestCancelAcknowledgedAndEndsSession(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "cancel"), kv("id", "s1"))
	if got := oneStatus(t, actions); got != "CANCELED" {
		t.Fatalf("status %q", got)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s1", false}) {
		t.Fatalf("done %+v", got)
	}
	if actions := step(tr, kv("ac", "cancel"), kv("id", "s1")); len(actions) != 0 {
		t.Fatalf("cancel after drop: %+v", actions)
	}
}

func TestQuietSuppressesAcksNotErrors(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "quiet.bin")
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"), kv("q", "1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	if len(actions) != 0 {
		t.Fatalf("quiet=1 acked start: %+v", actions)
	}
	actions = sendFileData(t, tr, "s1", "f1", []byte("data"))
	if len(actions) != 0 {
		t.Fatalf("quiet=1 acked data: %+v", actions)
	}
	if got := string(mustRead(t, dest)); got != "data" {
		t.Fatalf("content %q", got)
	}
	actions = step(tr, kv("ac", "data"), kv("id", "s1"), kv("fid", "f1"), kv("d", ""))
	if got := oneStatus(t, actions); got != "EINVAL:Cannot write to a closed file" {
		t.Fatalf("status %q", got)
	}
	tr2 := machine(t, dir)
	step(tr2, kv("ac", "send"), kv("id", "s2"), kv("q", "2"))
	actions = answer(tr2, "s2", false)
	if len(replies(actions)) != 0 {
		t.Fatalf("quiet=2 replied: %+v", actions)
	}
	if got := dones(actions); len(got) != 1 || got[0] != (doneRow{"s2", false}) {
		t.Fatalf("done %+v", got)
	}
}

func TestMalformedPayloadsChangeNothing(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	for _, bad := range [][]byte{
		nil,
		[]byte("garbage"),
		[]byte("ac=nonsense"),
		[]byte("ac=send"),
		[]byte("ac=send;id="),
		[]byte("ac=send;id=x;n=!!"),
		[]byte("ac=send;id=x;sz=nope"),
	} {
		if actions := tr.Handle(bad); len(actions) != 0 {
			t.Fatalf("%q produced actions %+v", bad, actions)
		}
	}
	dest := filepath.Join(dir, "fine")
	actions := step(tr, kv("ac", "send"), kv("id", "ok"))
	if len(asks(actions)) != 1 {
		t.Fatal("expected ask")
	}
	answer(tr, "ok", true)
	step(tr, kv("ac", "file"), kv("id", "ok"), kv("fid", "f1"), kv("n", b64(dest)))
	sendFileData(t, tr, "ok", "f1", []byte("fine"))
	if got := string(mustRead(t, dest)); got != "fine" {
		t.Fatalf("content %q", got)
	}
}

func TestUnknownAndDuplicateFileErrors(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	actions := step(tr, kv("ac", "data"), kv("id", "s1"), kv("fid", "nope"), kv("d", b64("x")))
	if got := oneStatus(t, actions); got != "EINVAL:Cannot write to a file without first starting it" {
		t.Fatalf("status %q", got)
	}
	dest := filepath.Join(dir, "twice")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	actions = step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	if got := oneStatus(t, actions); got != "EINVAL:The file_id f1 already exists" {
		t.Fatalf("status %q", got)
	}
}

func TestTooManySessionsIgnored(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	for i := range maxActiveSessions {
		actions := step(tr, kv("ac", "send"), kv("id", "s"+strconv.Itoa(i)))
		if len(asks(actions)) != 1 {
			t.Fatalf("session %d not offered: %+v", i, actions)
		}
	}
	if actions := step(tr, kv("ac", "send"), kv("id", "one-too-many")); len(actions) != 0 {
		t.Fatalf("session limit not enforced: %+v", actions)
	}
}

func TestBulkRepliesBatched(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte{7}, maxBulkBytes*2+12_345)
	reg := filepath.Join(dir, "big")
	mustWrite(t, reg, content)
	tr := machine(t, dir)
	step(tr, kv("ac", "receive"), kv("id", "r1"), kv("sz", "1"))
	step(tr, kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(reg)))
	answer(tr, "r1", true)
	first := tr.Handle(payload(kv("ac", "file"), kv("id", "r1"), kv("fid", "c1"), kv("n", b64(reg))))
	if len(first) >= 128 {
		t.Fatalf("one call produced whole file: %d replies", len(first))
	}
	actions := drainAll(tr, first)
	if got := payloads(actions); !bytes.Equal(got, content) {
		t.Fatalf("drained payload mismatch len=%d", len(got))
	}
}

func TestPathsResolvedAgainstHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	abs := filepath.Join(filepath.Dir(home), "absolute", "path")
	cases := []struct {
		name string
		want string
	}{
		{abs, abs},
		{"relative", filepath.Join(home, "relative")},
		{"~/x", filepath.Join(home, "x")},
		{"~", home},
		{"../up", filepath.Join(home, "..", "up")},
		{filepath.Join(home, "a", ".", "b", "..", "c"), filepath.Join(home, "a", "c")},
		{filepath.Join(home, "..", "..", "etc"), filepath.Join(home, "..", "..", "etc")},
	}
	for _, c := range cases {
		got, err := resolvePath(c.name, home)
		if err != nil || got != c.want {
			t.Fatalf("%q -> %q err=%v want %q", c.name, got, err, c.want)
		}
	}
	if _, err := resolvePath("", home); err == nil || err.status() != "EINVAL:Empty path" {
		t.Fatalf("empty path: %v", err)
	}
	if _, err := resolvePath("/with\x00nul", home); err == nil || !strings.HasPrefix(err.status(), "EINVAL") {
		t.Fatalf("nul path: %v", err)
	}
	if _, err := resolvePath("/"+strings.Repeat("x", maxPath), home); err == nil || !strings.Contains(err.status(), "4096") {
		t.Fatalf("long path: %v", err)
	}
	if _, err := resolvePath("/"+strings.Repeat("y", maxPathComponent+1), home); err == nil || !strings.Contains(err.status(), "255") {
		t.Fatalf("long component: %v", err)
	}
}

func TestRelativePathLexical(t *testing.T) {
	cases := []struct{ target, base, want string }{
		{filepath.FromSlash("/a/b/c"), filepath.FromSlash("/a/b"), "c"},
		{filepath.FromSlash("/a/b/c"), filepath.FromSlash("/a/b/d"), filepath.FromSlash("../c")},
		{filepath.FromSlash("/a"), filepath.FromSlash("/a"), "."},
		{filepath.FromSlash("/x/y"), filepath.FromSlash("/a/b"), filepath.FromSlash("../../x/y")},
	}
	for _, c := range cases {
		if got := relativePath(c.target, c.base); got != c.want {
			t.Fatalf("relativePath(%q,%q)=%q want %q", c.target, c.base, got, c.want)
		}
	}
}

func TestSessionsExpire(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	now := time.Unix(1_700_000_000, 0)
	tr.setClock(func() time.Time { return now })
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	dest := filepath.Join(dir, "partial")
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)))
	sendFileData(t, tr, "s1", "f1", []byte("hello"))
	now = now.Add(expireTime + time.Second)
	actions := tr.Handle(payload(kv("ac", "send"), kv("id", "other")))
	var expired bool
	for _, d := range dones(actions) {
		if d == (doneRow{"s1", false}) {
			expired = true
		}
	}
	if !expired {
		t.Fatalf("expired session not reported: %+v", actions)
	}
	if _, ok := tr.receives["s1"]; ok {
		t.Fatal("expired session still present")
	}
}

func TestResetCleansSessionsAndTempFiles(t *testing.T) {
	dir := t.TempDir()
	tr := machine(t, dir)
	step(tr, kv("ac", "send"), kv("id", "s1"))
	answer(tr, "s1", true)
	dest := filepath.Join(dir, "dest")
	mustWrite(t, dest, []byte("old"))
	step(tr, kv("ac", "file"), kv("id", "s1"), kv("fid", "f1"), kv("n", b64(dest)), kv("tt", "rsync"))
	sendFileData(t, tr, "s1", "f1", []byte{1, 1, 0, 0, 0, 'x'})
	tr.Reset()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".stencil-transfer-") {
			t.Fatalf("temp file left after reset: %s", e.Name())
		}
	}
}
