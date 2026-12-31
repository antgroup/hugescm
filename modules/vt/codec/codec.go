// Package codec is the stdlib-only compression capability leaf: implementations register by ID; the core has no codec dependency.
package codec

import (
	"errors"
	"sync"
)

// ID identifies a compressed block codec; Raw is the implicit uncompressed id (0).
type ID uint8

const (
	Raw   ID = 0
	Flate ID = 1
	Zstd  ID = 2
)

// ErrOutputLimit reports decoded output exceeding the caller's byte limit.
var ErrOutputLimit = errors.New("codec: decoded output exceeds limit")

// ErrUnavailable reports a codec without a usable decoder.
var ErrUnavailable = errors.New("codec: decoder unavailable")

// Codec is one compressed block codec; EncodeAll and DecodeAll mirror klauspost/compress/zstd.
type Codec struct {
	ID        ID
	EncodeAll func(src, dst []byte) []byte
	DecodeAll func(src, dst []byte) ([]byte, error)
	// DecodeAllBounded rejects output larger than limit before allocating past it.
	DecodeAllBounded func(src, dst []byte, limit int) ([]byte, error)
}

// DecodeBounded decodes src into dst under a hard output-byte limit; codecs without DecodeAllBounded decode in full before the limit check.
func DecodeBounded(c Codec, src, dst []byte, limit int) ([]byte, error) {
	if limit < 0 {
		limit = 0
	}
	if c.DecodeAllBounded != nil {
		return c.DecodeAllBounded(src, dst, limit)
	}
	if c.DecodeAll == nil {
		return nil, ErrUnavailable
	}
	out, err := c.DecodeAll(src, dst)
	if err != nil {
		return nil, err
	}
	if len(out)-len(dst) > limit {
		return nil, ErrOutputLimit
	}
	return out, nil
}

var (
	mu         sync.RWMutex
	registered = map[ID]Codec{}
	preference = []ID{Zstd, Flate}
)

// Register installs codec; a nil EncodeAll/DecodeAll or Raw ID is ignored, a duplicate ID replaces.
func Register(c Codec) {
	if c.ID == Raw || c.EncodeAll == nil || c.DecodeAll == nil {
		return
	}
	mu.Lock()
	registered[c.ID] = c
	mu.Unlock()
}

// Get returns the codec registered under id.
func Get(id ID) (Codec, bool) {
	mu.RLock()
	c, ok := registered[id]
	mu.RUnlock()
	return c, ok
}

// Best returns the preferred registered codec for new pages (Zstd over Flate, then the smallest registered ID).
func Best() (Codec, bool) {
	mu.RLock()
	defer mu.RUnlock()
	for _, id := range preference {
		if c, ok := registered[id]; ok {
			return c, true
		}
	}
	var best ID
	found := false
	for id := range registered {
		if !found || id < best {
			best = id
			found = true
		}
	}
	if !found {
		return Codec{}, false
	}
	return registered[best], true
}
