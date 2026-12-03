//go:build !crane_simd || !goexperiment.simd

package parser

// scanners_std.go — the DEFAULT find* entry points (findNonPrintable / findOscBoundary / findStringC0 / findDcsBoundary) for every build without BOTH the crane_simd tag and the goexperiment.simd experiment; the swar* bodies live in scanners_swar.go so the crane_simd build can test its vector scanners against them (scanners_simd_parity_test.go).

func findNonPrintable(bytes []byte) int { return swarFindNonPrintable(bytes) }

func findOscBoundary(bytes []byte) int { return swarFindOscBoundary(bytes) }

func findStringC0(bytes []byte) int { return swarFindStringC0(bytes) }

func findDcsBoundary(bytes []byte) int { return swarFindDcsBoundary(bytes) }
