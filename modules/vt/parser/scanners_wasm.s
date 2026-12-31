//go:build wasm && serow_simd

#include "textflag.h"

// func wasmFindNonPrintable(p *byte, n int) int
TEXT ·wasmFindNonPrintable(SB), NOSPLIT, $0-24
	I64Load p+0(FP)
	Set R0
	I64Load n+8(FP)
	Set R1
	Get R1
	Set R4
	I64Const $0
	Set R2
	I32Const $0x20
	I8x16Splat
	Set V1
	I32Const $0x7e
	I8x16Splat
	Set V2

	Block
		Loop
			Get R2
			Get R1
			I64GeU
			BrIf $1

			Get R0
			Get R2
			I64Add
			I32WrapI64
			V128Load $0
			Set V0

			Get V0
			Get V1
			I8x16LtU
			Get V0
			Get V2
			I8x16GtU
			V128Or
			I8x16Bitmask
			I64ExtendI32U
			Set R3

			Get R3
			I64Eqz
			If
				Get R2
				I64Const $16
				I64Add
				Set R2
				Br $1
			End

			Get R2
			Get R3
			I32WrapI64
			I32Ctz
			I64ExtendI32U
			I64Add
			Set R4
			Br $1
		End
	End

	Get SP
	Get R4
	I64Store ret+16(FP)
	RET

// func wasmFindOscBoundary(p *byte, n int) int
TEXT ·wasmFindOscBoundary(SB), NOSPLIT, $0-24
	I64Load p+0(FP)
	Set R0
	I64Load n+8(FP)
	Set R1
	Get R1
	Set R4
	I64Const $0
	Set R2
	I32Const $0x20
	I8x16Splat
	Set V1
	I32Const $0x3b
	I8x16Splat
	Set V2

	Block
		Loop
			Get R2
			Get R1
			I64GeU
			BrIf $1

			Get R0
			Get R2
			I64Add
			I32WrapI64
			V128Load $0
			Set V0

			Get V0
			Get V1
			I8x16LtU
			Get V0
			Get V2
			I8x16Eq
			V128Or
			I8x16Bitmask
			I64ExtendI32U
			Set R3

			Get R3
			I64Eqz
			If
				Get R2
				I64Const $16
				I64Add
				Set R2
				Br $1
			End

			Get R2
			Get R3
			I32WrapI64
			I32Ctz
			I64ExtendI32U
			I64Add
			Set R4
			Br $1
		End
	End

	Get SP
	Get R4
	I64Store ret+16(FP)
	RET

// func wasmFindStringC0(p *byte, n int) int
TEXT ·wasmFindStringC0(SB), NOSPLIT, $0-24
	I64Load p+0(FP)
	Set R0
	I64Load n+8(FP)
	Set R1
	Get R1
	Set R4
	I64Const $0
	Set R2
	I32Const $0x20
	I8x16Splat
	Set V1
	I32Const $0x9c
	I8x16Splat
	Set V2

	Block
		Loop
			Get R2
			Get R1
			I64GeU
			BrIf $1

			Get R0
			Get R2
			I64Add
			I32WrapI64
			V128Load $0
			Set V0

			Get V0
			Get V1
			I8x16LtU
			Get V0
			Get V2
			I8x16Eq
			V128Or
			I8x16Bitmask
			I64ExtendI32U
			Set R3

			Get R3
			I64Eqz
			If
				Get R2
				I64Const $16
				I64Add
				Set R2
				Br $1
			End

			Get R2
			Get R3
			I32WrapI64
			I32Ctz
			I64ExtendI32U
			I64Add
			Set R4
			Br $1
		End
	End

	Get SP
	Get R4
	I64Store ret+16(FP)
	RET

// func wasmFindDcsBoundary(p *byte, n int) int
TEXT ·wasmFindDcsBoundary(SB), NOSPLIT, $0-24
	I64Load p+0(FP)
	Set R0
	I64Load n+8(FP)
	Set R1
	Get R1
	Set R4
	I64Const $0
	Set R2
	I32Const $0x7f
	I8x16Splat
	Set V1
	I32Const $0x18
	I8x16Splat
	Set V2
	I32Const $0x1a
	I8x16Splat
	Set V3
	I32Const $0x1b
	I8x16Splat
	Set V4

	Block
		Loop
			Get R2
			Get R1
			I64GeU
			BrIf $1

			Get R0
			Get R2
			I64Add
			I32WrapI64
			V128Load $0
			Set V0

			Get V0
			Get V1
			I8x16Eq
			Get V0
			Get V2
			I8x16Eq
			V128Or
			Get V0
			Get V3
			I8x16Eq
			V128Or
			Get V0
			Get V4
			I8x16Eq
			V128Or
			I8x16Bitmask
			I64ExtendI32U
			Set R3

			Get R3
			I64Eqz
			If
				Get R2
				I64Const $16
				I64Add
				Set R2
				Br $1
			End

			Get R2
			Get R3
			I32WrapI64
			I32Ctz
			I64ExtendI32U
			I64Add
			Set R4
			Br $1
		End
	End

	Get SP
	Get R4
	I64Store ret+16(FP)
	RET
