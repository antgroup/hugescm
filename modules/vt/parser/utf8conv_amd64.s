//go:build amd64

#include "textflag.h"

// AVX2 UTF-8 validation and transcoding, ported from simdutf 9.5.1
// utf8_lookup4 / utf8_to_utf32 (MIT OR Apache-2.0).
// Go's CMPQ a, b sets flags for a-b; arm64's CMP a, b uses the reverse order.

// CHECKBYTES validates one 32-byte chunk against its predecessor.
#define CHECKBYTES(in, prev) \
	VPERM2I128 $0x21, in, prev, Y11; \
	VPALIGNR $15, Y11, in, Y12; \
	VPALIGNR $14, Y11, in, Y13; \
	VPALIGNR $13, Y11, in, Y14; \
	VPSRLW $4, Y12, Y15; \
	VPAND Y1, Y15, Y15; \
	VPSHUFB Y15, Y6, Y15; \
	VPAND Y1, Y12, Y11; \
	VPSHUFB Y11, Y7, Y11; \
	VPAND Y11, Y15, Y15; \
	VPSRLW $4, in, Y11; \
	VPAND Y1, Y11, Y11; \
	VPSHUFB Y11, Y8, Y11; \
	VPAND Y11, Y15, Y15; \
	VPMAXUB ·utf8ValE0(SB), Y13, Y11; \
	VPCMPEQB Y13, Y11, Y11; \
	VPAND Y2, Y11, Y11; \
	VPMAXUB ·utf8ValF0(SB), Y14, Y12; \
	VPCMPEQB Y14, Y12, Y12; \
	VPAND Y2, Y12, Y12; \
	VPXOR Y12, Y11, Y11; \
	VPXOR Y11, Y15, Y15; \
	VPOR Y15, Y3, Y3

#define CJKCOMP(perm, out) \
	VPAND X1, perm, out; \
	VPAND X2, perm, X12; \
	VPSRLD $2, X12, X12; \
	VPOR X12, out, out; \
	VPAND X3, perm, X12; \
	VPSRLD $4, X12, X12; \
	VPOR X12, out, out

#define EMOJICOMP(perm, out) \
	VPAND X4, perm, out; \
	VPAND X5, perm, X12; \
	VPSRLD $1, X12, X12; \
	VPXOR X12, out, out; \
	VPSRLD $4, out, out; \
	VPAND X1, perm, X12; \
	VPOR X12, out, out; \
	VPAND X2, perm, X12; \
	VPSRLD $2, X12, X12; \
	VPOR X12, out, out; \
	VPAND X6, perm, X12; \
	VPSRLD $6, X12, X12; \
	VPOR X12, out, out

// func simdValidateUTF8(src *byte, n int) bool
TEXT ·simdValidateUTF8(SB), NOSPLIT, $64-17
	MOVQ	src+0(FP), SI
	MOVQ	n+8(FP), R8
	ADDQ	SI, R8			// src end

	VPXOR	Y0, Y0, Y0		// zero
	VMOVDQU	·utf8Val0f(SB), Y1
	VMOVDQU	·utf8Val80(SB), Y2
	VPXOR	Y3, Y3, Y3		// error accumulator
	VPXOR	Y4, Y4, Y4		// prevIncomplete
	VPXOR	Y5, Y5, Y5		// prevInput
	VMOVDQU	·utf8ValT1h(SB), Y6
	VMOVDQU	·utf8ValT1l(SB), Y7
	VMOVDQU	·utf8ValT2h(SB), Y8

val_loop:
	LEAQ	64(SI), AX
	CMPQ	AX, R8
	JA	val_tail
	VMOVDQU	(SI), Y9
	VMOVDQU	32(SI), Y10

	VPOR	Y10, Y9, Y11
	VPMOVMSKB Y11, AX
	TESTL	AX, AX
	JNZ	val_nonascii
	VPOR	Y4, Y3, Y3
	JMP	val_full_done

val_nonascii:
	CHECKBYTES(Y9, Y5)
	CHECKBYTES(Y10, Y9)
	VPSUBUSB ·utf8ValMaxInc(SB), Y10, Y4
	VMOVDQA	Y10, Y5

val_full_done:
	ADDQ	$64, SI
	JMP	val_loop

val_tail:
	CMPQ	R8, SI
	JE	val_finish
	VPXOR	Y11, Y11, Y11
	VMOVDQU	Y11, 0(SP)
	VMOVDQU	Y11, 32(SP)
	MOVQ	R8, CX
	SUBQ	SI, CX
	MOVQ	SP, DI
	CLD
	REP; MOVSB

	VMOVDQU	0(SP), Y9
	VMOVDQU	32(SP), Y10
	VPOR	Y10, Y9, Y11
	VPMOVMSKB Y11, AX
	TESTL	AX, AX
	JNZ	val_tail_nonascii
	VPOR	Y4, Y3, Y3
	JMP	val_finish

val_tail_nonascii:
	CHECKBYTES(Y9, Y5)
	CHECKBYTES(Y10, Y9)
	VPSUBUSB ·utf8ValMaxInc(SB), Y10, Y4
	VMOVDQA	Y10, Y5

val_finish:
	VPOR	Y4, Y3, Y3
	VPTEST	Y3, Y3
	JNE	val_bad
	MOVB	$1, ret+16(FP)
	VZEROUPPER
	RET
val_bad:
	MOVB	$0, ret+16(FP)
	VZEROUPPER
	RET

// func simdConvertValid(dst *rune, src *byte, n int) (used, produced int)
TEXT ·simdConvertValid(SB), NOSPLIT, $0-40
	MOVQ	dst+0(FP), DI
	MOVQ	src+8(FP), SI
	MOVQ	n+16(FP), R8
	ADDQ	SI, R8			// src end
	MOVQ	DI, R9			// dst base

	VPXOR	X0, X0, X0
	VMOVDQU	·utf8Mask7f32(SB), X1
	VMOVDQU	·utf8Mask3f00(SB), X2
	VMOVDQU	·utf8Mask0f0000(SB), X3
	VMOVDQU	·utf8Mask3f0000(SB), X4
	VMOVDQU	·utf8Mask400000(SB), X5
	VMOVDQU	·utf8Mask07000000(SB), X6
	VMOVDQU	·utf8Mask7f16(SB), X7
	VMOVDQU	·utf8Mask1f00(SB), X8
	VMOVDQU	·utf8ConvC0(SB), Y15
	LEAQ	·utf8CJKShuf(SB), R13
	LEAQ	·utf8EmojiShuf(SB), R14
	LEAQ	·utf8PairShuf(SB), R15

conv_outer:
	LEAQ	80(SI), AX
	CMPQ	AX, R8
	JA	conv_finish
	VMOVDQU	(SI), Y9
	VMOVDQU	32(SI), Y10
	VPOR	Y10, Y9, Y11
	VPMOVMSKB Y11, AX
	TESTL	AX, AX
	JNZ	conv_nonascii

	VMOVDQU	(SI), X9
	VPMOVZXBW X9, Y10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 0(DI)
	VEXTRACTI128 $1, Y10, X10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 32(DI)
	VMOVDQU	16(SI), X9
	VPMOVZXBW X9, Y10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 64(DI)
	VEXTRACTI128 $1, Y10, X10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 96(DI)
	VMOVDQU	32(SI), X9
	VPMOVZXBW X9, Y10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 128(DI)
	VEXTRACTI128 $1, Y10, X10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 160(DI)
	VMOVDQU	48(SI), X9
	VPMOVZXBW X9, Y10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 192(DI)
	VEXTRACTI128 $1, Y10, X10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 224(DI)
	ADDQ	$64, SI
	ADDQ	$256, DI
	JMP	conv_outer

conv_nonascii:
	VPCMPGTB Y9, Y15, Y11
	VPMOVMSKB Y11, AX
	VPCMPGTB Y10, Y15, Y11
	VPMOVMSKB Y11, CX
	SHLQ	$32, CX
	ORQ	CX, AX
	NOTQ	AX
	SHRQ	$1, AX
	MOVQ	AX, R10		// endMask
	LEAQ	64(SI), R11		// block end
	LEAQ	-12(R11), R12		// largest safe start

conv_inner:
	CMPQ	SI, R12
	JAE	conv_outer

	MOVQ	R10, CX
	SHLQ	$16, CX
	SHRQ	$16, CX
	MOVQ	$0x924924924924, DX
	CMPQ	DX, CX
	JEQ	conv_maybe_cjk
	MOVQ	$0x888888888888, DX
	CMPQ	DX, CX
	JEQ	conv_maybe_emoji
	JMP	conv_dispatch

conv_maybe_cjk:
	LEAQ	48(SI), DX
	CMPQ	DX, R11
	JA	conv_dispatch
	JMP	conv_cjk_batch

conv_maybe_emoji:
	LEAQ	48(SI), DX
	CMPQ	DX, R11
	JA	conv_dispatch
	JMP	conv_emoji_batch

conv_dispatch:
	MOVQ	R10, CX
	SHLQ	$52, CX
	SHRQ	$52, CX		// endMask & 0xfff
	CMPQ	CX, $0xfff
	JEQ	conv_ascii12
	CMPQ	CX, $0x924
	JEQ	conv_cjk12
	CMPQ	CX, $0x888
	JEQ	conv_emoji12
	MOVQ	R10, DX
	SHLQ	$48, DX
	SHRQ	$48, DX
	CMPQ	DX, $0xaaaa
	JEQ	conv_pair16
	JMP	conv_generic

conv_ascii12:
	VMOVDQU	(SI), X9
	VPMOVZXBW X9, Y10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 0(DI)
	VEXTRACTI128 $1, Y10, X10
	VPMOVZXWD X10, Y11
	VMOVDQU	Y11, 32(DI)
	ADDQ	$12, SI
	ADDQ	$48, DI
	SHRQ	$12, R10
	JMP	conv_inner

conv_pair16:
	VMOVDQU	(SI), X9
	VPSHUFB	(R15), X9, X10
	VPAND	X7, X10, X11
	VPAND	X8, X10, X12
	VPSRLW	$2, X12, X12
	VPOR	X12, X11, X11
	VPMOVZXWD X11, Y12
	VMOVDQU	Y12, (DI)
	ADDQ	$16, SI
	ADDQ	$32, DI
	SHRQ	$16, R10
	JMP	conv_inner

conv_cjk12:
	VMOVDQU	(SI), X9
	VPSHUFB	(R13), X9, X10
	CJKCOMP(X10, X11)
	VMOVDQU	X11, (DI)
	ADDQ	$12, SI
	ADDQ	$16, DI
	SHRQ	$12, R10
	JMP	conv_inner

conv_emoji12:
	VMOVDQU	(SI), X9
	VPSHUFB	(R14), X9, X10
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, (DI)
	ADDQ	$12, SI
	ADDQ	$12, DI
	SHRQ	$12, R10
	JMP	conv_inner

conv_generic:
	LEAQ	·utf8BigIndex(SB), AX
	LEAQ	(AX)(CX*2), AX
	MOVBLZX	(AX), BX		// shuffle index
	MOVBLZX	1(AX), CX		// consumed
	CMPL	BX, $209
	JAE	conv_gen_skip
	LEAQ	·utf8Shuf(SB), AX
	MOVQ	BX, DX
	SHLQ	$4, DX
	ADDQ	DX, AX
	VMOVDQU	(SI), X9
	VPSHUFB	(AX), X9, X10
	CMPL	BX, $64
	JB	conv_gen_u16
	CMPL	BX, $145
	JB	conv_gen_u32_4
	JMP	conv_gen_u32_3

conv_gen_skip:
	ADDQ	CX, SI
	SHRQ	CX, R10
	JMP	conv_inner

conv_gen_u16:
	VPAND	X7, X10, X11
	VPAND	X8, X10, X12
	VPSRLW	$2, X12, X12
	VPOR	X12, X11, X11
	VPMOVZXWD X11, Y12
	VMOVDQU	Y12, (DI)
	ADDQ	CX, SI
	ADDQ	$24, DI
	SHRQ	CX, R10
	JMP	conv_inner

conv_gen_u32_4:
	CJKCOMP(X10, X11)
	VMOVDQU	X11, (DI)
	ADDQ	CX, SI
	ADDQ	$16, DI
	SHRQ	CX, R10
	JMP	conv_inner

conv_gen_u32_3:
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, (DI)
	ADDQ	CX, SI
	ADDQ	$12, DI
	SHRQ	CX, R10
	JMP	conv_inner

conv_cjk_batch:
	VMOVDQU	(SI), X9
	VPSHUFB	(R13), X9, X10
	CJKCOMP(X10, X11)
	VMOVDQU	X11, 0(DI)
	VMOVDQU	12(SI), X9
	VPSHUFB	(R13), X9, X10
	CJKCOMP(X10, X11)
	VMOVDQU	X11, 16(DI)
	VMOVDQU	24(SI), X9
	VPSHUFB	(R13), X9, X10
	CJKCOMP(X10, X11)
	VMOVDQU	X11, 32(DI)
	VMOVDQU	36(SI), X9
	VPSHUFB	(R13), X9, X10
	CJKCOMP(X10, X11)
	VMOVDQU	X11, 48(DI)
	ADDQ	$48, SI
	ADDQ	$64, DI
	SHRQ	$48, R10
	JMP	conv_inner

conv_emoji_batch:
	VMOVDQU	(SI), X9
	VPSHUFB	(R14), X9, X10
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, 0(DI)
	VMOVDQU	12(SI), X9
	VPSHUFB	(R14), X9, X10
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, 12(DI)
	VMOVDQU	24(SI), X9
	VPSHUFB	(R14), X9, X10
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, 24(DI)
	VMOVDQU	36(SI), X9
	VPSHUFB	(R14), X9, X10
	EMOJICOMP(X10, X11)
	VMOVDQU	X11, 36(DI)
	ADDQ	$48, SI
	ADDQ	$48, DI
	SHRQ	$48, R10
	JMP	conv_inner

conv_finish:
	MOVQ	src+8(FP), AX
	SUBQ	AX, SI
	MOVQ	SI, used+24(FP)
	MOVQ	DI, AX
	SUBQ	R9, AX
	SHRQ	$2, AX
	MOVQ	AX, produced+32(FP)
	VZEROUPPER
	RET

// func cpuid(eaxArg, ecxArg uint32) (eax, ebx, ecx, edx uint32)
TEXT ·cpuid(SB), NOSPLIT, $0-24
	MOVL	eaxArg+0(FP), AX
	MOVL	ecxArg+4(FP), CX
	CPUID
	MOVL	AX, eax+8(FP)
	MOVL	BX, ebx+12(FP)
	MOVL	CX, ecx+16(FP)
	MOVL	DX, edx+20(FP)
	RET

// func xgetbv0() (eax, edx uint32)
TEXT ·xgetbv0(SB), NOSPLIT, $0-8
	MOVL	$0, CX
	XGETBV
	MOVL	AX, eax+0(FP)
	MOVL	DX, edx+4(FP)
	RET
