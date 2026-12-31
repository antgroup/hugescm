//go:build wasm && serow_simd

#include "textflag.h"

// func asciiWidenRun(dst *rune, src *byte, n int) (used, produced int)
TEXT ·asciiWidenRun(SB), NOSPLIT, $0-40
	I64Load dst+0(FP)
	Set R0
	I64Load src+8(FP)
	Set R1
	I64Load n+16(FP)
	Set R2
	I64Const $0
	Set R3
	I64Const $0
	Set R4
	I32Const $0x80
	I8x16Splat
	Set V1

	Block
		Loop
			Get R2
			Get R3
			I64Sub
			I64Const $16
			I64LtS
			BrIf $1

			Get R1
			Get R3
			I64Add
			I32WrapI64
			V128Load $0
			Set V0

			Get V0
			Get V1
			I8x16LtU
			I8x16Bitmask
			I64ExtendI32U
			Set R5

			Get R5
			I64Const $0xffff
			I64Eq
			If
				I64Const $16
				Set R6
			Else
				Get R5
				I64Const $-1
				I64Xor
				I32WrapI64
				I32Const $0xffff
				I32And
				I32Ctz
				I64ExtendI32U
				Set R6
			End

			Get R6
			I64Eqz
			BrIf $1

			Get V0
			I16x8ExtendLowI8x16U
			Set V2
			Get V0
			I16x8ExtendHighI8x16U
			Set V3

			Get R0
			I32WrapI64
			Get V2
			I32x4ExtendLowI16x8U
			V128Store $0

			Get R0
			I64Const $16
			I64Add
			I32WrapI64
			Get V2
			I32x4ExtendHighI16x8U
			V128Store $0

			Get R0
			I64Const $32
			I64Add
			I32WrapI64
			Get V3
			I32x4ExtendLowI16x8U
			V128Store $0

			Get R0
			I64Const $48
			I64Add
			I32WrapI64
			Get V3
			I32x4ExtendHighI16x8U
			V128Store $0

			Get R3
			Get R6
			I64Add
			Set R3
			Get R4
			Get R6
			I64Add
			Set R4
			Get R0
			Get R6
			I64Const $4
			I64Mul
			I64Add
			Set R0

			Get R6
			I64Const $16
			I64LtS
			BrIf $1
			Br $0
		End
	End

	Get SP
	Get R3
	I64Store used+24(FP)
	Get SP
	Get R4
	I64Store produced+32(FP)
	RET
