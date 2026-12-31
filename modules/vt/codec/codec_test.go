package codec

import (
	"errors"
	"testing"
)

func resetRegistry(t *testing.T) {
	t.Helper()
	mu.Lock()
	registered = map[ID]Codec{}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		registered = map[ID]Codec{}
		mu.Unlock()
	})
}

func TestRegistryAndBestPreference(t *testing.T) {
	resetRegistry(t)
	if _, ok := Best(); ok {
		t.Fatal("empty registry reported a codec")
	}
	enc := func(src, dst []byte) []byte { return append(dst, src...) }
	dec := func(src, dst []byte) ([]byte, error) { return append(dst, src...), nil }
	Register(Codec{ID: 11, EncodeAll: enc, DecodeAll: dec})
	Register(Codec{ID: 10, EncodeAll: enc, DecodeAll: dec})
	Register(Codec{ID: 12})
	Register(Codec{ID: Raw, EncodeAll: enc, DecodeAll: dec})
	Register(Codec{ID: 13, EncodeAll: enc})
	if _, ok := Get(12); ok {
		t.Fatal("nil codec registered")
	}
	if _, ok := Get(Raw); ok {
		t.Fatal("raw id registered")
	}
	if _, ok := Get(13); ok {
		t.Fatal("partial codec registered")
	}
	best, ok := Best()
	if !ok || best.ID != 10 {
		t.Fatalf("best = %v, %v; want id 10", best.ID, ok)
	}
	// Preference order beats numeric id once a known codec is registered.
	Register(Codec{ID: Flate, EncodeAll: enc, DecodeAll: dec})
	Register(Codec{ID: Zstd, EncodeAll: enc, DecodeAll: dec})
	best, ok = Best()
	if !ok || best.ID != Zstd {
		t.Fatalf("best = %v, %v; want zstd", best.ID, ok)
	}
	// Duplicate registration replaces.
	called := false
	Register(Codec{ID: Zstd, EncodeAll: func(src, dst []byte) []byte { called = true; return enc(src, dst) }, DecodeAll: dec})
	best, ok = Get(Zstd)
	if !ok {
		t.Fatal("zstd missing after replace")
	}
	if got := best.EncodeAll([]byte("x"), nil); !called || string(got) != "x" {
		t.Fatalf("replacement encode = %q called=%v", got, called)
	}
}

func TestDecodeErrorPropagates(t *testing.T) {
	want := errors.New("bad")
	c := Codec{ID: 20, EncodeAll: func(src, dst []byte) []byte { return dst }, DecodeAll: func(src, dst []byte) ([]byte, error) { return nil, want }}
	Register(c)
	got, ok := Get(20)
	if !ok {
		t.Fatal("codec missing")
	}
	if _, err := got.DecodeAll(nil, nil); !errors.Is(err, want) {
		t.Fatalf("decode err = %v", err)
	}
	mu.Lock()
	delete(registered, 20)
	mu.Unlock()
}

func TestDecodeBoundedFallback(t *testing.T) {
	if _, err := DecodeBounded(Codec{}, nil, nil, 8); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty codec err = %v, want ErrUnavailable", err)
	}
	c := Codec{DecodeAll: func(src, dst []byte) ([]byte, error) { return append(dst, src...), nil }}
	if _, err := DecodeBounded(c, make([]byte, 9), nil, 8); !errors.Is(err, ErrOutputLimit) {
		t.Fatalf("oversize err = %v, want ErrOutputLimit", err)
	}
	out, err := DecodeBounded(c, []byte("ok"), nil, 2)
	if err != nil || string(out) != "ok" {
		t.Fatalf("bounded fallback = %q, %v", out, err)
	}
}
