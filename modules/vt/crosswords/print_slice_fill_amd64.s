//go:build amd64

#include "textflag.h"

// func storeASCIISSE41(dst *grid.Cell, src *byte, n int, base uint64)
// n is a multiple of 8; two bytes widen to two u64 cells per store.
TEXT ·storeASCIISSE41(SB), NOSPLIT, $0-32
	MOVQ	dst+0(FP), DI
	MOVQ	src+8(FP), SI
	MOVQ	n+16(FP), CX
	MOVQ	base+24(FP), R10
	MOVQ	R10, X0
	PUNPCKLQDQ	X0, X0
	XORQ	R8, R8
loop:
	LEAQ	8(R8), R9
	CMPQ	R9, CX
	JA	done
	MOVQ	(SI)(R8*1), R9
	MOVQ	R9, X1
	PMOVZXBQ	X1, X2
	POR	X0, X2
	MOVOU	X2, (DI)(R8*8)
	MOVOU	X1, X3
	PSRLDQ	$2, X3
	PMOVZXBQ	X3, X2
	POR	X0, X2
	MOVOU	X2, 16(DI)(R8*8)
	MOVOU	X1, X3
	PSRLDQ	$4, X3
	PMOVZXBQ	X3, X2
	POR	X0, X2
	MOVOU	X2, 32(DI)(R8*8)
	MOVOU	X1, X3
	PSRLDQ	$6, X3
	PMOVZXBQ	X3, X2
	POR	X0, X2
	MOVOU	X2, 48(DI)(R8*8)
	ADDQ	$8, R8
	JMP	loop
done:
	RET
