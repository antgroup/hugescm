package transfer

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/antgroup/hugescm/modules/vt/internal/xxh3"
)

func blockSizeForFileSize(size uint64) uint32 {
	bs := uint64(defaultBlockSize)
	if size != 0 {
		bs = max(uint64(math.Round(math.Sqrt(float64(size)))), 1)
	}
	if bs > maxBlockSize {
		bs = maxBlockSize
	}
	return uint32(bs)
}

func canonical128(v xxh3.Uint128) [checksumSize]byte {
	var out [checksumSize]byte
	binary.BigEndian.PutUint64(out[:8], v.Hi)
	binary.BigEndian.PutUint64(out[8:], v.Lo)
	return out
}

type rolling struct {
	alpha, beta, val uint32
	length           uint32
	first            byte
}

func (r *rolling) full(data []byte) uint32 {
	if len(data) == 0 {
		*r = rolling{}
		return 0
	}
	l := uint32(len(data))
	var alpha, beta uint32
	for i, b := range data {
		bb := uint32(b)
		alpha += bb
		beta += (l - uint32(i)) * bb
	}
	r.length = l
	r.first = data[0]
	r.alpha = alpha % rollingModulus
	r.beta = beta % rollingModulus
	r.val = r.alpha + rollingModulus*r.beta
	return r.val
}

func (r *rolling) roll(first, last byte) uint32 {
	r.alpha = (r.alpha - uint32(r.first) + uint32(last)) % rollingModulus
	r.beta = (r.beta - r.length*uint32(r.first) + r.alpha) % rollingModulus
	r.val = r.alpha + rollingModulus*r.beta
	r.first = first
	return r.val
}

// signature streams the block signature of an existing file.
type signature struct {
	file       *os.File
	blockSize  uint32
	index      uint64
	headerSent bool
	block      []byte
	rolling    rolling
	done       bool
}

func newSignature(file *os.File, expectedSize uint64) *signature {
	bs := blockSizeForFileSize(expectedSize)
	return &signature{file: file, blockSize: bs, block: make([]byte, bs)}
}

func (s *signature) close() {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
}

func (s *signature) nextChunk(out *[]byte) (bool, error) {
	*out = (*out)[:0]
	if s.done {
		return false, nil
	}
	if !s.headerSent {
		var header [headerSize]byte
		binary.LittleEndian.PutUint32(header[8:], s.blockSize)
		*out = append(*out, header[:]...)
		s.headerSent = true
	}
	for len(*out)+blockHashSize <= rsyncChunkSize {
		n, err := readUpTo(s.file, s.block)
		if err != nil {
			return false, err
		}
		if n == 0 {
			s.done = true
			break
		}
		block := s.block[:n]
		var record [blockHashSize]byte
		binary.LittleEndian.PutUint64(record[:8], s.index)
		binary.LittleEndian.PutUint32(record[8:12], s.rolling.full(block))
		binary.LittleEndian.PutUint64(record[12:], xxh3.Hash(block))
		*out = append(*out, record[:]...)
		s.index++
	}
	return len(*out) > 0, nil
}

type patchPhase uint8

const (
	patchOp patchPhase = iota
	patchBody
	patchData
	patchHash
)

// patcher applies a serialized delta to an existing file, writing a new one.
type patcher struct {
	src              *os.File
	out              *os.File
	blockSize        int
	srcBlocks        uint64
	block            []byte
	checksum         *xxh3.Hasher
	checksumVerified bool
	phase            patchPhase
	opType           byte
	body             [12]byte
	bodyLen          int
	bodyHave         int
	dataRemaining    uint64
	hashLen          int
	hashHave         int
	hash             [checksumSize]byte
	totalData        uint64
}

func newPatcher(src, out *os.File, blockSize uint32) *patcher {
	bs := max(int(blockSize), 1)
	var srcLen int64
	if info, err := src.Stat(); err == nil {
		srcLen = info.Size()
	}
	srcBlocks := uint64(0)
	if srcLen > 0 {
		srcBlocks = (uint64(srcLen) + uint64(bs) - 1) / uint64(bs)
	}
	return &patcher{
		src:       src,
		out:       out,
		blockSize: bs,
		srcBlocks: srcBlocks,
		block:     make([]byte, bs),
		checksum:  xxh3.New(),
	}
}

func (p *patcher) totalDataBytes() uint64 { return p.totalData }

func (p *patcher) update(delta []byte) error {
	rest := delta
	for len(rest) > 0 {
		var taken int
		var err error
		switch p.phase {
		case patchOp:
			taken, err = p.startOp(rest)
		case patchBody:
			taken, err = p.takeBody(rest)
		case patchData:
			taken, err = p.takeData(rest)
		case patchHash:
			taken, err = p.takeHash(rest)
		}
		if err != nil {
			return err
		}
		rest = rest[taken:]
	}
	return nil
}

func (p *patcher) finish() error {
	if p.phase != patchOp {
		return invalidError("There are leftover bytes in the delta")
	}
	if !p.checksumVerified {
		return invalidError("The checksum was not received at the end of the delta data")
	}
	return nil
}

func (p *patcher) close() {
	if p.out != nil {
		_ = p.out.Close()
		p.out = nil
	}
	if p.src != nil {
		_ = p.src.Close()
		p.src = nil
	}
}

func (p *patcher) startOp(rest []byte) (int, error) {
	p.opType = rest[0]
	switch p.opType {
	case 0:
		p.bodyLen = 8
	case 1:
		p.bodyLen = 4
	case 2:
		p.bodyLen = 2
	case 3:
		p.bodyLen = 12
	default:
		return 0, invalidError("Unknown operation type %d", p.opType)
	}
	p.bodyHave = 0
	p.phase = patchBody
	return 1, nil
}

func (p *patcher) takeBody(rest []byte) (int, error) {
	take := min(p.bodyLen-p.bodyHave, len(rest))
	copy(p.body[p.bodyHave:], rest[:take])
	p.bodyHave += take
	if p.bodyHave < p.bodyLen {
		return take, nil
	}
	if err := p.handleBody(); err != nil {
		return 0, err
	}
	return take, nil
}

func (p *patcher) takeData(rest []byte) (int, error) {
	take := min(p.dataRemaining, uint64(len(rest)))
	if err := p.writeOut(rest[:take]); err != nil {
		return 0, err
	}
	p.totalData += take
	p.dataRemaining -= take
	if p.dataRemaining == 0 {
		p.phase = patchOp
	}
	return int(take), nil
}

func (p *patcher) takeHash(rest []byte) (int, error) {
	take := min(p.hashLen-p.hashHave, len(rest))
	copy(p.hash[p.hashHave:], rest[:take])
	p.hashHave += take
	if p.hashHave == p.hashLen {
		actual := canonical128(p.checksum.Sum128())
		if actual != p.hash {
			return 0, invalidError("Failed to verify overall file checksum actual: %x != expected: %x", actual, p.hash)
		}
		p.checksumVerified = true
		p.phase = patchOp
	}
	return take, nil
}

func (p *patcher) handleBody() error {
	switch p.opType {
	case 0:
		index := binary.LittleEndian.Uint64(p.body[:8])
		if err := p.writeBlock(index); err != nil {
			return err
		}
		p.phase = patchOp
	case 3:
		index := binary.LittleEndian.Uint64(p.body[:8])
		count := uint64(binary.LittleEndian.Uint32(p.body[8:12]))
		last := index + count
		if last < index || last >= p.srcBlocks {
			sat := index + count
			if sat < index {
				sat = math.MaxUint64
			}
			return invalidError("Block range %d..%d is outside the file being patched", index, sat)
		}
		for i := index; i <= last; i++ {
			if err := p.writeBlock(i); err != nil {
				return err
			}
		}
		p.phase = patchOp
	case 1:
		p.dataRemaining = uint64(binary.LittleEndian.Uint32(p.body[:4]))
		if p.dataRemaining == 0 {
			p.phase = patchOp
		} else {
			p.phase = patchData
		}
	case 2:
		length := int(binary.LittleEndian.Uint16(p.body[:2]))
		if length != checksumSize {
			return invalidError("checksum digest not the correct size")
		}
		p.hashLen = length
		p.hashHave = 0
		p.phase = patchHash
	}
	return nil
}

func (p *patcher) writeBlock(index uint64) error {
	if index >= p.srcBlocks {
		return invalidError("block index %d is outside the file being patched", index)
	}
	if _, err := p.src.Seek(int64(index*uint64(p.blockSize)), io.SeekStart); err != nil {
		return err
	}
	n, err := readUpTo(p.src, p.block)
	if err != nil {
		return err
	}
	_, _ = p.checksum.Write(p.block[:n])
	return writeAll(p.out, p.block[:n])
}

func (p *patcher) writeOut(bytes []byte) error {
	_, _ = p.checksum.Write(bytes)
	return writeAll(p.out, bytes)
}

// differ consumes a peer's signature and produces a delta against a local file.
type differ struct {
	blockSize    int
	headerOK     bool
	pending      []byte
	lookup       map[uint32][]blockRef
	numBlocks    uint64
	src          *os.File
	buf          []byte
	bufLen       int
	eof          bool
	pos          int
	window       int
	dataPos      int
	dataSz       int
	rolling      rolling
	hasher       *xxh3.Hasher
	checksum     *xxh3.Hasher
	pendingBlock *blockRange
	finished     bool
}

type blockRef struct {
	index  uint64
	strong uint64
}

type blockRange struct {
	start, end uint64
}

func newDiffer(src *os.File) *differ {
	return &differ{
		lookup:   make(map[uint32][]blockRef),
		src:      src,
		hasher:   xxh3.New(),
		checksum: xxh3.New(),
	}
}

func (d *differ) close() {
	if d.src != nil {
		_ = d.src.Close()
		d.src = nil
	}
}

func (d *differ) addSignatureData(data []byte) error {
	d.pending = append(d.pending, data...)
	if !d.headerOK {
		if len(d.pending) < headerSize {
			return nil
		}
		if err := d.readHeader(); err != nil {
			return err
		}
	}
	return d.readBlocks()
}

func (d *differ) finishSignatureData() error {
	if len(d.pending) != 0 {
		return invalidError("There were %d leftover bytes in the signature data", len(d.pending))
	}
	if !d.headerOK {
		return invalidError("No header was found in the signature data")
	}
	d.buf = make([]byte, d.blockSize*(dataSizeMultiple+1)+1)
	return nil
}

func (d *differ) nextOp(out *[]byte) (bool, error) {
	*out = (*out)[:0]
	if d.finished {
		return false, nil
	}
	for {
		if d.window == 0 {
			ok, err := d.ensure(d.pos+d.blockSize, out)
			if err != nil {
				return false, err
			}
			if !ok {
				return d.finishUp(out), nil
			}
			d.window = d.blockSize
			d.rolling.full(d.buf[d.pos : d.pos+d.window])
		} else {
			ok, err := d.ensure(d.pos+d.window+1, out)
			if err != nil {
				return false, err
			}
			if !ok {
				return d.finishUp(out), nil
			}
			d.pos++
			d.dataSz++
			d.rolling.roll(d.buf[d.pos], d.buf[d.pos+d.window-1])
		}
		if len(*out) > 0 {
			return true, nil
		}
		if index, ok := d.matchedBlock(); ok {
			d.flushLiterals(out)
			d.pushMatch(index, out)
			d.pos += d.window
			d.dataPos = d.pos
			d.dataSz = 0
			d.window = 0
			return true, nil
		}
	}
}

func (d *differ) matchedBlock() (uint64, bool) {
	candidates := d.lookup[d.rolling.val]
	if len(candidates) == 0 {
		return 0, false
	}
	window := d.buf[d.pos : d.pos+d.window]
	d.hasher.Reset()
	_, _ = d.hasher.Write(window)
	strong := d.hasher.Sum64()
	for _, c := range candidates {
		if c.strong == strong {
			return c.index, true
		}
	}
	return 0, false
}

func (d *differ) pushMatch(index uint64, out *[]byte) {
	if d.pendingBlock != nil && d.pendingBlock.end != math.MaxUint64 && index == d.pendingBlock.end+1 {
		d.pendingBlock.end = index
		return
	}
	if d.pendingBlock != nil {
		emitBlocks(out, *d.pendingBlock)
	}
	d.pendingBlock = &blockRange{start: index, end: index}
}

func (d *differ) flushPending(out *[]byte) {
	if d.pendingBlock != nil {
		emitBlocks(out, *d.pendingBlock)
		d.pendingBlock = nil
	}
}

func (d *differ) flushLiterals(out *[]byte) {
	if d.dataSz == 0 {
		return
	}
	d.flushPending(out)
	run := d.buf[d.dataPos : d.dataPos+d.dataSz]
	emitData(out, run)
	d.dataPos += d.dataSz
	d.dataSz = 0
}

func (d *differ) finishUp(out *[]byte) bool {
	d.flushLiterals(out)
	d.flushPending(out)
	if d.bufLen > d.pos {
		emitData(out, d.buf[d.pos:d.bufLen])
	}
	*out = append(*out, 2)
	var lenBuf [2]byte
	binary.LittleEndian.PutUint16(lenBuf[:], checksumSize)
	*out = append(*out, lenBuf[:]...)
	sum := canonical128(d.checksum.Sum128())
	*out = append(*out, sum[:]...)
	d.finished = true
	return true
}

func (d *differ) ensure(need int, out *[]byte) (bool, error) {
	for d.bufLen < need {
		if d.eof {
			return false, nil
		}
		if d.bufLen == len(d.buf) {
			d.flushLiterals(out)
			drop := d.dataPos
			if drop == 0 {
				return false, invalidError("internal error: no room in the differ buffer")
			}
			copy(d.buf, d.buf[drop:d.bufLen])
			d.bufLen -= drop
			d.pos -= drop
			d.dataPos = 0
			need -= drop
		}
		start := d.bufLen
		n, err := d.src.Read(d.buf[start:])
		if n > 0 {
			_, _ = d.checksum.Write(d.buf[start : start+n])
			d.bufLen += n
			if err != nil && err != io.EOF {
				if isInterrupted(err) {
					continue
				}
				return false, err
			}
			if err == io.EOF {
				d.eof = true
			}
			continue
		}
		if err == io.EOF {
			d.eof = true
			return d.bufLen >= need, nil
		}
		if err != nil {
			if isInterrupted(err) {
				continue
			}
			return false, err
		}
		d.eof = true
		return d.bufLen >= need, nil
	}
	return true, nil
}

func (d *differ) readHeader() error {
	header := d.pending[:headerSize]
	if binary.LittleEndian.Uint16(header[0:2]) != 0 {
		return invalidError("Invalid version in signature header")
	}
	if binary.LittleEndian.Uint16(header[2:4]) != 0 {
		return invalidError("Invalid checksum_type in signature header")
	}
	if binary.LittleEndian.Uint16(header[4:6]) != 0 {
		return invalidError("Invalid strong_hash in signature header")
	}
	if binary.LittleEndian.Uint16(header[6:8]) != 0 {
		return invalidError("Invalid weak_hash in signature header")
	}
	blockSize := binary.LittleEndian.Uint32(header[8:12])
	if blockSize == 0 {
		return invalidError("rsync signature header has zero block size")
	}
	if blockSize > maxBlockSize {
		return invalidError("rsync signature header has too large block size %d > %d", blockSize, maxBlockSize)
	}
	d.pending = d.pending[headerSize:]
	d.blockSize = int(blockSize)
	d.headerOK = true
	return nil
}

func (d *differ) readBlocks() error {
	var err error
	used := 0
	for len(d.pending)-used >= blockHashSize {
		record := d.pending[used : used+blockHashSize]
		index := binary.LittleEndian.Uint64(record[0:8])
		weak := binary.LittleEndian.Uint32(record[8:12])
		strong := binary.LittleEndian.Uint64(record[12:20])
		d.lookup[weak] = append(d.lookup[weak], blockRef{index: index, strong: strong})
		used += blockHashSize
		d.numBlocks++
		if d.numBlocks > maxSignatureBlocks {
			err = invalidError("too many blocks in the signature data")
			break
		}
	}
	d.pending = d.pending[used:]
	return err
}

func emitBlocks(out *[]byte, r blockRange) {
	if r.start == r.end {
		*out = append(*out, 0)
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], r.start)
		*out = append(*out, buf[:]...)
		return
	}
	*out = append(*out, 3)
	var buf [12]byte
	binary.LittleEndian.PutUint64(buf[:8], r.start)
	binary.LittleEndian.PutUint32(buf[8:], uint32(r.end-r.start))
	*out = append(*out, buf[:]...)
}

func emitData(out *[]byte, data []byte) {
	*out = append(*out, 1)
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], uint32(len(data)))
	*out = append(*out, buf[:]...)
	*out = append(*out, data...)
}

func readUpTo(file *os.File, buf []byte) (int, error) {
	filled := 0
	for filled < len(buf) {
		n, err := file.Read(buf[filled:])
		if n > 0 {
			filled += n
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			if isInterrupted(err) {
				continue
			}
			return filled, err
		}
		if n == 0 {
			break
		}
	}
	return filled, nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return fmt.Errorf("short write")
		}
		data = data[n:]
	}
	return nil
}
