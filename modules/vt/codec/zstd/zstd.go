// Package zstd registers the klauspost zstd codec for scrollback pages and exposes the process-wide coders sosta wire frames share.
package zstd

import (
	"errors"
	"sync"

	kzstd "github.com/klauspost/compress/zstd"

	"github.com/antgroup/hugescm/modules/vt/codec"
)

var errCodec = errors.New("zstd: codec unavailable")

const (
	// wireFrameMax mirrors pkg/sosta's wire frame cap so a hostile frame cannot make the decoder allocate past it.
	wireFrameMax = 16 << 20
	// pagePlaneMax covers one scrollback page plane (1024 slots × up to 65535 columns).
	pagePlaneMax = 256 << 20
)

type coders struct {
	snapshot *kzstd.Encoder
	fast     *kzstd.Encoder
	wireDec  *kzstd.Decoder
	pageDec  *kzstd.Decoder
}

var codecs = sync.OnceValue(func() coders {
	snapshot, err := kzstd.NewWriter(nil,
		kzstd.WithEncoderLevel(kzstd.SpeedDefault),
		kzstd.WithEncoderConcurrency(1))
	if err != nil {
		return coders{}
	}
	fast, err := kzstd.NewWriter(nil,
		kzstd.WithEncoderLevel(kzstd.SpeedFastest),
		kzstd.WithEncoderConcurrency(1))
	if err != nil {
		return coders{}
	}
	wireDec, err := kzstd.NewReader(nil,
		kzstd.WithDecoderConcurrency(1),
		kzstd.WithDecoderMaxMemory(wireFrameMax+64<<10))
	if err != nil {
		return coders{}
	}
	pageDec, err := kzstd.NewReader(nil,
		kzstd.WithDecoderConcurrency(1),
		kzstd.WithDecoderMaxMemory(pagePlaneMax))
	if err != nil {
		return coders{}
	}
	return coders{snapshot: snapshot, fast: fast, wireDec: wireDec, pageDec: pageDec}
})

func init() {
	c := codecs()
	if c.snapshot == nil || c.pageDec == nil {
		return
	}
	codec.Register(codec.Codec{
		ID:               codec.Zstd,
		EncodeAll:        func(src, dst []byte) []byte { return c.snapshot.EncodeAll(src, dst) },
		DecodeAll:        func(src, dst []byte) ([]byte, error) { return c.pageDec.DecodeAll(src, dst) },
		DecodeAllBounded: decodeAllBounded,
	})
}

const boundedDecoderCacheMax = 8

type boundedDecoderEntry struct {
	key     uint64
	dec     *kzstd.Decoder
	refs    int
	retired bool
}

type boundedDecoderCache struct {
	mu    sync.Mutex
	byKey map[uint64]*boundedDecoderEntry
	order []*boundedDecoderEntry
}

var boundedDecoders = boundedDecoderCache{byKey: make(map[uint64]*boundedDecoderEntry)}

// boundedDecoderBudget rounds a decode limit up to a power-of-two decoder budget so page-size jitter reuses one decoder.
func boundedDecoderBudget(limit int) uint64 {
	budget := uint64(limit) + 1<<20
	if uint64(limit) > 1<<62 {
		budget = 1 << 62
	}
	b := uint64(1)
	for b < budget && b < 1<<62 {
		b <<= 1
	}
	return min(b, uint64(1<<62))
}

// acquireBoundedDecoder returns a decoder plus its release; evicted decoders close once their last decode finishes.
func acquireBoundedDecoder(budget uint64) (*kzstd.Decoder, func(), error) {
	c := &boundedDecoders
	c.mu.Lock()
	if e, ok := c.byKey[budget]; ok {
		e.refs++
		c.mu.Unlock()
		return e.dec, func() { c.release(e) }, nil
	}
	dec, err := kzstd.NewReader(nil,
		kzstd.WithDecoderConcurrency(1),
		kzstd.WithDecoderMaxMemory(budget))
	if err != nil {
		c.mu.Unlock()
		return nil, nil, err
	}
	e := &boundedDecoderEntry{key: budget, dec: dec, refs: 1}
	c.byKey[budget] = e
	c.order = append(c.order, e)
	var toClose []*kzstd.Decoder
	for len(c.order) > boundedDecoderCacheMax {
		old := c.order[0]
		c.order = c.order[1:]
		if c.byKey[old.key] == old {
			delete(c.byKey, old.key)
		}
		old.retired = true
		if old.refs == 0 {
			toClose = append(toClose, old.dec)
		}
	}
	c.mu.Unlock()
	for _, d := range toClose {
		d.Close()
	}
	return dec, func() { c.release(e) }, nil
}

func (c *boundedDecoderCache) release(e *boundedDecoderEntry) {
	c.mu.Lock()
	e.refs--
	var closeDec bool
	if e.refs == 0 && e.retired {
		closeDec = true
	}
	c.mu.Unlock()
	if closeDec {
		e.dec.Close()
	}
}

func decodeAllBounded(src, dst []byte, limit int) ([]byte, error) {
	if limit < 0 {
		limit = 0
	}
	c := codecs()
	if c.pageDec == nil {
		return nil, errCodec
	}
	dec, release, err := acquireBoundedDecoder(boundedDecoderBudget(limit))
	if err != nil {
		return nil, err
	}
	defer release()
	out, err := dec.DecodeAll(src, dst)
	if err != nil {
		return nil, err
	}
	if len(out)-len(dst) > limit {
		return nil, codec.ErrOutputLimit
	}
	return out, nil
}

// EncodeSnapshot compresses with the default level (snapshot frames).
func EncodeSnapshot(src []byte) []byte {
	c := codecs()
	if c.snapshot == nil {
		return nil
	}
	return c.snapshot.EncodeAll(src, nil)
}

// EncodeFast compresses with the fastest level (live wire frames).
func EncodeFast(src []byte) []byte {
	c := codecs()
	if c.fast == nil {
		return nil
	}
	return c.fast.EncodeAll(src, nil)
}

// DecodeWire decompresses a wire frame body under the wire allocation cap.
func DecodeWire(src []byte) ([]byte, error) {
	c := codecs()
	if c.wireDec == nil {
		return nil, errCodec
	}
	return c.wireDec.DecodeAll(src, nil)
}
