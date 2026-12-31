package transfer

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/internal/xxh3"
)

// Ported from Tern lib/term/src/transfer/rsync.rs tests.

func TestKittyHashVectors(t *testing.T) {
	if got := xxh3.Hash([]byte("abcd")); got != 7_248_448_420_886_124_688 {
		t.Fatalf("xxh3_64=%d", got)
	}
	sum := canonical128(xxh3.Hash128([]byte("abcd")))
	if got := hex.EncodeToString(sum[:]); got != "8d6b60383dfa90c21be79eecd1b1353d" {
		t.Fatalf("xxh3_128=%s", got)
	}
}

func TestRollingChecksumAgreesWithRecomputation(t *testing.T) {
	data := make([]byte, 500)
	for i := range data {
		data[i] = byte(i % 256)
	}
	const window = 17
	var r rolling
	if got, want := r.full(data[:window]), (&rolling{}).full(data[:window]); got != want {
		t.Fatalf("full %d %d", got, want)
	}
	for start := 1; start < len(data)-window; start++ {
		rolled := r.roll(data[start], data[start+window-1])
		var fresh rolling
		if want := fresh.full(data[start : start+window]); rolled != want {
			t.Fatalf("window at %d: %d want %d", start, rolled, want)
		}
	}
}

func TestBlockSizeFollowsFileSize(t *testing.T) {
	cases := []struct {
		size uint64
		want uint32
	}{
		{0, 6144}, {1, 1}, {100, 10}, {1_000_000, 1000}, {^uint64(0), maxBlockSize},
	}
	for _, c := range cases {
		if got := blockSizeForFileSize(c.size); got != c.want {
			t.Fatalf("blockSize(%d)=%d want %d", c.size, got, c.want)
		}
	}
}

func fileWith(t *testing.T, dir, name string, data []byte) *os.File {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func signatureOf(t *testing.T, data []byte, expectedSize uint64, dir string) ([]byte, uint32) {
	t.Helper()
	sig := newSignature(fileWith(t, dir, "signed", data), expectedSize)
	var out []byte
	var all []byte
	for {
		more, err := sig.nextChunk(&out)
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
		all = append(all, out...)
	}
	sig.close()
	return all, sig.blockSize
}

func deltaFor(t *testing.T, src, target []byte, dir string) ([]byte, uint32) {
	t.Helper()
	sig, blockSize := signatureOf(t, target, uint64(len(target)), dir)
	d := newDiffer(fileWith(t, dir, "src", src))
	for offset := 0; offset < len(sig); offset += 13 {
		end := min(offset+13, len(sig))
		if err := d.addSignatureData(sig[offset:end]); err != nil {
			t.Fatalf("sig add: %v", err)
		}
	}
	if err := d.finishSignatureData(); err != nil {
		t.Fatalf("sig finish: %v", err)
	}
	if d.blockSize != int(blockSize) {
		t.Fatalf("block size %d want %d", d.blockSize, blockSize)
	}
	var delta []byte
	var chunk []byte
	for {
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
	return delta, blockSize
}

func applyDelta(t *testing.T, delta, target []byte, blockSize uint32, dir, outName string) ([]byte, uint64) {
	t.Helper()
	outPath := filepath.Join(dir, outName)
	out, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	src := fileWith(t, dir, "target", target)
	p := newPatcher(src, out, blockSize)
	for offset := 0; offset < len(delta); {
		end := min(offset+11, len(delta))
		if err := p.update(delta[offset:end]); err != nil {
			t.Fatalf("patch update: %v", err)
		}
		offset = end
	}
	if err := p.finish(); err != nil {
		t.Fatalf("patch finish: %v", err)
	}
	total := p.totalDataBytes()
	p.close()
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	return data, total
}

func TestSignatureUsesDocumentedLayout(t *testing.T) {
	dir := t.TempDir()
	data := []byte("0123456789abcdef")
	sig, blockSize := signatureOf(t, data, 16, dir)
	if blockSize != 4 {
		t.Fatalf("block size %d", blockSize)
	}
	wantHeader := []byte{0, 0, 0, 0, 0, 0, 0, 0, 4, 0, 0, 0}
	if !bytes.Equal(sig[:12], wantHeader) {
		t.Fatalf("header %x", sig[:12])
	}
	if len(sig) != 12+4*blockHashSize {
		t.Fatalf("len %d", len(sig))
	}
	for i := range uint64(4) {
		record := sig[12+i*blockHashSize : 12+(i+1)*blockHashSize]
		if binary.LittleEndian.Uint64(record[:8]) != i {
			t.Fatalf("record %d index", i)
		}
		var fresh rolling
		if got, want := binary.LittleEndian.Uint32(record[8:12]), fresh.full(data[i*4:i*4+4]); got != want {
			t.Fatalf("record %d weak %d want %d", i, got, want)
		}
		if got, want := binary.LittleEndian.Uint64(record[12:]), xxh3.Hash(data[i*4:i*4+4]); got != want {
			t.Fatalf("record %d strong %d want %d", i, got, want)
		}
	}
}

func TestSignatureKeepsShortFinalBlock(t *testing.T) {
	dir := t.TempDir()
	sig, blockSize := signatureOf(t, []byte("abcdef"), 6, dir)
	if blockSize != 2 || len(sig) != 12+3*blockHashSize {
		t.Fatalf("block %d len %d", blockSize, len(sig))
	}
	last := sig[12+2*blockHashSize:]
	if got, want := binary.LittleEndian.Uint64(last[12:]), xxh3.Hash([]byte("ef")); got != want {
		t.Fatalf("last hash %d want %d", got, want)
	}
}

func TestSignatureEmptyFileHasHeaderOnly(t *testing.T) {
	dir := t.TempDir()
	sig, blockSize := signatureOf(t, nil, 0, dir)
	if blockSize != 6144 || len(sig) != 12 {
		t.Fatalf("block %d len %d", blockSize, len(sig))
	}
}

func TestRsyncRoundTripsLikeKitty(t *testing.T) {
	src := make([]byte, 2048)
	for i := range src {
		src[i] = byte(i % 251)
	}
	changed := append([]byte(nil), src...)
	changed[100] = '!'
	spliced := append(append([]byte(nil), changed[:1000]...), changed[1100:]...)
	targets := [][]byte{changed, src, src[16:], nil, changed[:2000], spliced}
	for i, target := range targets {
		dir := t.TempDir()
		delta, blockSize := deltaFor(t, src, target, dir)
		tail := delta[len(delta)-checksumSize-3:]
		if tail[0] != 2 || binary.LittleEndian.Uint16(tail[1:3]) != checksumSize {
			t.Fatalf("case %d tail %x", i, tail)
		}
		written, _ := applyDelta(t, delta, target, blockSize, dir, "patched")
		if !bytes.Equal(written, src) {
			t.Fatalf("case %d patched output mismatch", i)
		}
	}
}

func TestRsyncRoundTripsRandomSizes(t *testing.T) {
	state := uint64(0x2545_f491_4f6c_dd1d)
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}
	for tc := range 12 {
		size := int(next() % 9000)
		src := make([]byte, size)
		for i := range src {
			src[i] = byte(next() % 256)
		}
		target := append([]byte(nil), src...)
		changes := min(4, len(target))
		for range changes {
			at := int(next() % uint64(len(target)))
			target[at] = byte(next() % 256)
		}
		dir := t.TempDir()
		delta, blockSize := deltaFor(t, src, target, dir)
		written, literal := applyDelta(t, delta, target, blockSize, dir, "patched")
		if !bytes.Equal(written, src) {
			t.Fatalf("case %d size %d mismatch", tc, size)
		}
		if literal > uint64(len(src)) {
			t.Fatalf("case %d literal %d > %d", tc, literal, len(src))
		}
	}
}

func TestRsyncPatchOfUnchangedFile(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 1000)
	for i := range data {
		data[i] = byte(i % 253)
	}
	delta, blockSize := deltaFor(t, data, data, dir)
	written, literal := applyDelta(t, delta, data, blockSize, dir, "patched")
	if !bytes.Equal(written, data) {
		t.Fatal("identity patch mismatch")
	}
	if literal >= uint64(blockSize) {
		t.Fatalf("literal %d >= block %d", literal, blockSize)
	}
	if len(delta) >= 64 {
		t.Fatalf("unchanged delta too large: %d", len(delta))
	}
}

func TestRsyncRejectsMalformedSignatures(t *testing.T) {
	dir := t.TempDir()
	for _, offset := range []int{0, 2, 4, 6} {
		d := newDiffer(fileWith(t, dir, "src", []byte("x")))
		var header [12]byte
		header[offset] = 1
		binary.LittleEndian.PutUint32(header[8:], 16)
		if err := d.addSignatureData(header[:]); err == nil {
			t.Fatalf("header field %d accepted", offset)
		}
		d.close()
	}
	d := newDiffer(fileWith(t, dir, "src", []byte("x")))
	var header [12]byte
	binary.LittleEndian.PutUint32(header[8:], maxBlockSize+1)
	if err := d.addSignatureData(header[:]); err == nil {
		t.Fatal("oversized block size accepted")
	}
	d.close()
	d = newDiffer(fileWith(t, dir, "src", []byte("x")))
	if err := d.addSignatureData(make([]byte, 12)); err == nil {
		t.Fatal("zero block size accepted")
	}
	d.close()
}

func TestRsyncRejectsLeftoverSignatureBytes(t *testing.T) {
	dir := t.TempDir()
	d := newDiffer(fileWith(t, dir, "src", []byte("x")))
	var header [12]byte
	binary.LittleEndian.PutUint32(header[8:], 16)
	if err := d.addSignatureData(header[:]); err != nil {
		t.Fatal(err)
	}
	if err := d.addSignatureData(make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	if err := d.finishSignatureData(); err == nil {
		t.Fatal("partial record accepted")
	}
	d.close()
	d = newDiffer(fileWith(t, dir, "src", []byte("x")))
	if err := d.finishSignatureData(); err == nil {
		t.Fatal("missing header accepted")
	}
	d.close()
}

func TestRsyncRejectsBadDeltas(t *testing.T) {
	dir := t.TempDir()
	target := make([]byte, 64)
	for i := range target {
		target[i] = byte(i)
	}
	cases := [][]byte{
		{0, 9, 0, 0, 0, 0, 0, 0, 0},
		{9},
		{2, 15, 0},
		{3, 0, 0, 0, 0, 0, 0, 0, 0, 255, 255, 255, 255},
	}
	for i, delta := range cases {
		out, err := os.Create(filepath.Join(dir, "out"+string(rune('a'+i))))
		if err != nil {
			t.Fatal(err)
		}
		p := newPatcher(fileWith(t, dir, "target", target), out, 16)
		if err := p.update(delta); err == nil {
			t.Fatalf("case %d accepted", i)
		}
		p.close()
	}
}

func TestRsyncRejectsWrongOrMissingChecksum(t *testing.T) {
	dir := t.TempDir()
	target := make([]byte, 64)
	for i := range target {
		target[i] = byte(i)
	}
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	var delta []byte
	delta = append(delta, 0)
	var idx [8]byte
	binary.LittleEndian.PutUint64(idx[:], 0)
	delta = append(delta, idx[:]...)
	delta = append(delta, 2, 16, 0)
	delta = append(delta, make([]byte, 16)...)
	p := newPatcher(fileWith(t, dir, "target", target), out, 16)
	if err := p.update(delta); err == nil {
		t.Fatal("wrong checksum accepted")
	}
	p.close()

	out2, _ := os.Create(filepath.Join(dir, "out2"))
	p = newPatcher(fileWith(t, dir, "target", target), out2, 16)
	if err := p.update([]byte{0, 0}); err != nil {
		t.Fatal(err)
	}
	if err := p.finish(); err == nil {
		t.Fatal("missing checksum accepted")
	}
	p.close()

	out3, _ := os.Create(filepath.Join(dir, "out3"))
	p = newPatcher(fileWith(t, dir, "target", target), out3, 16)
	if err := p.update([]byte{1, 9, 0, 0, 0, 'a'}); err != nil {
		t.Fatal(err)
	}
	if err := p.finish(); err == nil {
		t.Fatal("truncated Data accepted")
	}
	p.close()
}

func TestRsyncPatcherCopiesBlocksRangesAndLiterals(t *testing.T) {
	dir := t.TempDir()
	target := []byte("0123456789abcdefghijklmnopqrstuv")
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	p := newPatcher(fileWith(t, dir, "target", target), out, 8)
	var delta []byte
	emitBlocks(&delta, blockRange{3, 3})
	emitData(&delta, []byte("-literal-"))
	emitBlocks(&delta, blockRange{0, 1})
	checksum := xxh3.New128()
	_, _ = checksum.Write([]byte("opqrstuv-literal-0123456789abcdef"))
	sum := checksum.Sum128()
	delta = append(delta, 2)
	var lenBuf [2]byte
	binary.LittleEndian.PutUint16(lenBuf[:], 16)
	delta = append(delta, lenBuf[:]...)
	canon := canonical128(sum)
	delta = append(delta, canon[:]...)
	if err := p.update(delta); err != nil {
		t.Fatal(err)
	}
	if err := p.finish(); err != nil {
		t.Fatal(err)
	}
	total := p.totalDataBytes()
	p.close()
	want := []byte("opqrstuv-literal-0123456789abcdef")
	got, err := os.ReadFile(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	if total != 9 {
		t.Fatalf("total data %d", total)
	}
}
