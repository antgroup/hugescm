//go:build (!serow_simd || !goexperiment.simd) && !(wasm && serow_simd)

package parser

// scanners_std.go — the DEFAULT find* entry points (findOscBoundary / findStringC0 / findDcsBoundary; findNonPrintable lives in the per-arch scanner files) for every build without an active vector scanner path (amd64 asm / serow_simd experiment / wasm asm); the swar* bodies live in scanners_swar.go so the serow_simd build can test its vector scanners against them (scanners_simd_parity_test.go).

func findOscBoundary(bytes []byte) int { return swarFindOscBoundary(bytes) }

func findStringC0(bytes []byte) int { return swarFindStringC0(bytes) }

func findDcsBoundary(bytes []byte) int { return swarFindDcsBoundary(bytes) }
