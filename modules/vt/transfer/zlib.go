package transfer

import (
	"compress/zlib"
	"errors"
	"io"
)

const zlibChunk = 16 * 1024

type zlibSinkWriter struct{ c *zlibCompressor }

func (w zlibSinkWriter) Write(p []byte) (int, error) {
	w.c.pending = append(w.c.pending, p...)
	return len(p), nil
}

// zlibCompressor produces one RFC 1950 stream incrementally, flushing per protocol chunk.
type zlibCompressor struct {
	w        *zlib.Writer
	pending  []byte
	finished bool
}

func newZlibCompressor() *zlibCompressor {
	c := &zlibCompressor{}
	c.w = zlib.NewWriter(zlibSinkWriter{c: c})
	return c
}

func (c *zlibCompressor) compress(input []byte, out *[]byte) {
	if c.finished {
		return
	}
	_, _ = c.w.Write(input) // memory sink cannot fail
	_ = c.w.Flush()         // memory sink cannot fail
	*out = append(*out, c.pending...)
	c.pending = c.pending[:0]
}

func (c *zlibCompressor) finish(out *[]byte) {
	if c.finished {
		return
	}
	_ = c.w.Close() // memory sink cannot fail
	*out = append(*out, c.pending...)
	c.pending = nil
	c.finished = true
}

// zlibDecompressor inflates one RFC 1950 stream fed in arbitrary chunks.
type zlibDecompressor struct {
	req         chan []byte
	need        chan struct{}
	result      chan error
	sink        func([]byte) error
	needPending bool
	reqClosed   bool
	resultSeen  bool
	done        bool
	err         error
}

func newZlibDecompressor() *zlibDecompressor {
	d := &zlibDecompressor{
		req:    make(chan []byte),
		need:   make(chan struct{}, 1),
		result: make(chan error, 1),
	}
	go d.run()
	return d
}

type zlibChunkReader struct {
	d   *zlibDecompressor
	cur []byte
	eof bool
}

func (r *zlibChunkReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.cur) == 0 {
		if r.eof {
			return 0, io.EOF
		}
		select {
		case r.d.need <- struct{}{}:
		default:
		}
		chunk, ok := <-r.d.req
		if !ok {
			r.eof = true
			return 0, io.EOF
		}
		r.cur = chunk
	}
	n := copy(p, r.cur)
	r.cur = r.cur[n:]
	return n, nil
}

func (d *zlibDecompressor) run() {
	zr, err := zlib.NewReader(&zlibChunkReader{d: d})
	if err != nil {
		d.result <- zlibReadError(err)
		return
	}
	defer zr.Close() // nolint:errcheck // best-effort cleanup
	buf := make([]byte, zlibChunk)
	for {
		n, er := zr.Read(buf)
		if n > 0 && d.sink != nil {
			if err := d.sink(buf[:n]); err != nil {
				d.result <- err
				return
			}
		}
		if er != nil {
			if er == io.EOF {
				d.result <- nil
				return
			}
			d.result <- zlibReadError(er)
			return
		}
	}
}

func zlibReadError(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return kindErr(kindInvalid, "truncated zlib stream")
	}
	return kindErr(kindInvalid, "zlib inflate error "+err.Error())
}

func (d *zlibDecompressor) closeReq() {
	if !d.reqClosed {
		close(d.req)
		d.reqClosed = true
	}
}

func (d *zlibDecompressor) waitOutcome() error {
	select {
	case err := <-d.result:
		d.resultSeen = true
		d.done = true
		d.err = err
		return err
	case <-d.need:
		d.needPending = true
		return nil
	}
}

func (d *zlibDecompressor) decompress(input []byte, last bool, sink func([]byte) error) error {
	if d.done {
		return d.err
	}
	if d.err != nil {
		return d.err
	}
	if len(input) == 0 && !last {
		return nil
	}
	d.sink = sink
	if len(input) > 0 {
		if !d.needPending {
			if err := d.waitOutcome(); err != nil || d.done {
				return err
			}
		}
		select {
		case d.req <- input:
			d.needPending = false
		case err := <-d.result:
			d.resultSeen = true
			d.done = true
			d.err = err
			return err
		}
		if last {
			d.closeReq()
			err := <-d.result
			d.resultSeen = true
			d.done = true
			d.err = err
			return err
		}
		return d.waitOutcome()
	}
	if !d.needPending {
		if err := d.waitOutcome(); err != nil || d.done {
			return err
		}
	}
	d.closeReq()
	err := <-d.result
	d.resultSeen = true
	d.done = true
	d.err = err
	return err
}

func (d *zlibDecompressor) Close() {
	if d == nil || d.done {
		return
	}
	d.closeReq()
	if !d.resultSeen {
		err := <-d.result
		d.resultSeen = true
		d.err = err
	}
	d.done = true
}
