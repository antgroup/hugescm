//go:build amd64

#include "textflag.h"

// func findNonPrintableSSE2(p *byte, n int) int
// n is a multiple of 16; returns the first index outside 0x20..0x7E, or n.
TEXT ·findNonPrintableSSE2(SB), NOSPLIT, $0-24
	MOVQ	p+0(FP), SI
	MOVQ	n+8(FP), CX
	MOVQ	$·asciiScanLo(SB), R10
	MOVOU	(R10), X4
	MOVQ	$·asciiScanHi(SB), R10
	MOVOU	(R10), X2
	XORQ	R8, R8
loop:
	LEAQ	16(R8), R9
	CMPQ	R9, CX
	JA	done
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
	ADDQ	$16, R8
	JMP	loop
found:
	BSFL	AX, AX
	ADDQ	R8, AX
	MOVQ	AX, ret+16(FP)
	RET
done:
	MOVQ	CX, ret+16(FP)
	RET
