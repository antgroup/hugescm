//go:build amd64

#include "textflag.h"

// func findNonPrintableSSE2(p *byte, n int) int
// Leaf scanner: 8-byte SWAR word first (short runs), then 16-byte SSE2 blocks and a scalar tail.
TEXT ·findNonPrintableSSE2(SB), NOSPLIT, $0-24
	MOVQ	p+0(FP), SI
	MOVQ	n+8(FP), CX
	XORQ	R8, R8
	CMPQ	CX, $8
	JB	tail
	MOVQ	$0x8080808080808080, DX
	MOVQ	$0x7f7f7f7f7f7f7f7f, R9
	MOVQ	$0x0101010101010101, R10
	MOVQ	$0x2020202020202020, R11
	MOVQ	(SI), AX
	MOVQ	AX, R12
	MOVQ	AX, BX
	SUBQ	R11, BX
	NOTQ	AX
	ANDQ	AX, BX
	ANDQ	DX, BX			// lt20
	XORQ	R9, R12
	MOVQ	R12, R13
	SUBQ	R10, R13
	NOTQ	R12
	ANDQ	R12, R13
	ANDQ	DX, R13			// eq7f
	ORQ	R13, BX
	MOVQ	(SI), AX
	ANDQ	DX, AX			// b >= 0x80
	ORQ	AX, BX
	TESTQ	BX, BX
	JNZ	found8
	MOVQ	$8, R8
	MOVQ	$·asciiScanLo(SB), R10
	MOVOU	(R10), X4
	MOVQ	$·asciiScanHi(SB), R10
	MOVOU	(R10), X2
loop:
	LEAQ	16(R8), R9
	CMPQ	R9, CX
	JA	tail
	MOVOU	(SI)(R8*1), X0
	MOVOU	X0, X3
	MOVOU	X4, X1
	PCMPGTB	X0, X1			// X1 = 0x20 > b (signed)
	PCMPGTB	X2, X3			// X3 = b > 0x7E (signed)
	PMOVMSKB	X1, AX
	PMOVMSKB	X3, BX
	ORL	BX, AX
	PMOVMSKB	X0, BX			// b >= 0x80
	ORL	BX, AX
	TESTL	AX, AX
	JNZ	found
	MOVQ	R9, R8
	JMP	loop
found:
	BSFL	AX, AX
	ADDQ	R8, AX
	MOVQ	AX, ret+16(FP)
	RET
found8:
	BSFQ	BX, AX
	SHRQ	$3, AX
	MOVQ	AX, ret+16(FP)
	RET
tail:
	CMPQ	R8, CX
	JAE	done
	MOVBLZX	(SI)(R8*1), AX
	CMPL	AX, $0x20
	JB	tailfound
	CMPL	AX, $0x7E
	JA	tailfound
	INCQ	R8
	JMP	tail
tailfound:
	MOVQ	R8, ret+16(FP)
	RET
done:
	MOVQ	CX, ret+16(FP)
	RET

// func findNonPrintableBlocks(p *byte, n int) int
// Leaf scanner: 16-byte SSE2 blocks and a scalar tail; returns n if all printable.
TEXT ·findNonPrintableBlocks(SB), NOSPLIT, $0-24
	MOVQ	p+0(FP), SI
	MOVQ	n+8(FP), CX
	MOVQ	$·asciiScanLo(SB), R10
	MOVOU	(R10), X4
	MOVQ	$·asciiScanHi(SB), R10
	MOVOU	(R10), X2
	XORQ	R8, R8
bloop:
	LEAQ	16(R8), R9
	CMPQ	R9, CX
	JA	btail
	MOVOU	(SI)(R8*1), X0
	MOVOU	X0, X3
	MOVOU	X4, X1
	PCMPGTB	X0, X1			// X1 = 0x20 > b (signed)
	PCMPGTB	X2, X3			// X3 = b > 0x7E (signed)
	PMOVMSKB	X1, AX
	PMOVMSKB	X3, BX
	ORL	BX, AX
	PMOVMSKB	X0, BX			// b >= 0x80
	ORL	BX, AX
	TESTL	AX, AX
	JNZ	bfound
	MOVQ	R9, R8
	JMP	bloop
bfound:
	BSFL	AX, AX
	ADDQ	R8, AX
	MOVQ	AX, ret+16(FP)
	RET
btail:
	CMPQ	R8, CX
	JAE	bdone
	MOVBLZX	(SI)(R8*1), AX
	CMPL	AX, $0x20
	JB	btailfound
	CMPL	AX, $0x7E
	JA	btailfound
	INCQ	R8
	JMP	btail
btailfound:
	MOVQ	R8, ret+16(FP)
	RET
bdone:
	MOVQ	CX, ret+16(FP)
	RET
