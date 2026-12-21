//go:build arm64

#include "textflag.h"

// func storeASCIIArm64(dst *grid.Cell, src *byte, n int, base uint64)
// n is a multiple of 16; each byte widens to one u64 cell.
TEXT ·storeASCIIArm64(SB), NOSPLIT, $0-32
	MOVD	dst+0(FP), R0
	MOVD	src+8(FP), R1
	MOVD	n+16(FP), R2
	ADD	R1, R2, R2
	MOVD	base+24(FP), R10
	VMOV	R10, V0.D2
loop:
	ADD	$16, R1, R9
	CMP	R9, R2
	BLO	done
	VLD1	(R1), [V1.B16]

	// Bytes 0..7 -> cells 0..7.
	VUSHLL	$0, V1.B8, V2.H8
	VUSHLL	$0, V2.H4, V3.S4
	VUSHLL2	$0, V2.H8, V4.S4
	VUSHLL	$0, V3.S2, V5.D2
	VUSHLL2	$0, V3.S4, V6.D2
	VUSHLL	$0, V4.S2, V7.D2
	VUSHLL2	$0, V4.S4, V8.D2
	VORR	V0.B16, V5.B16, V5.B16
	VORR	V0.B16, V6.B16, V6.B16
	VORR	V0.B16, V7.B16, V7.B16
	VORR	V0.B16, V8.B16, V8.B16
	VST1	[V5.D2, V6.D2, V7.D2, V8.D2], (R0)
	ADD	$64, R0

	// Bytes 8..15 -> cells 8..15.
	VUSHLL2	$0, V1.B16, V2.H8
	VUSHLL	$0, V2.H4, V3.S4
	VUSHLL2	$0, V2.H8, V4.S4
	VUSHLL	$0, V3.S2, V5.D2
	VUSHLL2	$0, V3.S4, V6.D2
	VUSHLL	$0, V4.S2, V7.D2
	VUSHLL2	$0, V4.S4, V8.D2
	VORR	V0.B16, V5.B16, V5.B16
	VORR	V0.B16, V6.B16, V6.B16
	VORR	V0.B16, V7.B16, V7.B16
	VORR	V0.B16, V8.B16, V8.B16
	VST1	[V5.D2, V6.D2, V7.D2, V8.D2], (R0)
	ADD	$64, R0

	ADD	$16, R1
	B	loop
done:
	RET
