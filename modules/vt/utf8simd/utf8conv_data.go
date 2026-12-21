//go:build amd64 || arm64

//nolint:unused // shared NEON/AVX2 data; each arch references a subset
package utf8simd

// Constants and shuffle data shared by the NEON and AVX2 UTF-8 kernels.

const (
	tooShort     = 1 << 0
	tooLong      = 1 << 1
	overlong3    = 1 << 2
	tooLarge     = 1 << 3
	surrogate    = 1 << 4
	overlong2    = 1 << 5
	tooLarge1000 = 1 << 6
	overlong4    = 1 << 6
	twoConts     = 1 << 7
	carry        = tooShort | tooLong | twoConts
)

var (
	utf8CJKShuf   = [16]uint8{2, 1, 0, 255, 5, 4, 3, 255, 8, 7, 6, 255, 11, 10, 9, 255}
	utf8EmojiShuf = [16]uint8{3, 2, 1, 0, 7, 6, 5, 4, 11, 10, 9, 8, 255, 255, 255, 255}
	utf8PairShuf  = [16]uint8{1, 0, 3, 2, 5, 4, 7, 6, 9, 8, 11, 10, 13, 12, 15, 14}

	utf8Mask7f32     = [4]uint32{0x7f, 0x7f, 0x7f, 0x7f}
	utf8Mask3f00     = [4]uint32{0x3f00, 0x3f00, 0x3f00, 0x3f00}
	utf8Mask0f0000   = [4]uint32{0x0f0000, 0x0f0000, 0x0f0000, 0x0f0000}
	utf8Mask3f0000   = [4]uint32{0x3f0000, 0x3f0000, 0x3f0000, 0x3f0000}
	utf8Mask400000   = [4]uint32{0x400000, 0x400000, 0x400000, 0x400000}
	utf8Mask07000000 = [4]uint32{0x07000000, 0x07000000, 0x07000000, 0x07000000}
	utf8Mask7f16     = [8]uint16{0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f, 0x7f}
	utf8Mask1f00     = [8]uint16{0x1f00, 0x1f00, 0x1f00, 0x1f00, 0x1f00, 0x1f00, 0x1f00, 0x1f00}
)
