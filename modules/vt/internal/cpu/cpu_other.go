//go:build !amd64

package cpu

// AVX2 reports whether AVX2 instructions are safe to execute.
func AVX2() bool { return false }

// SSE41 reports whether the SSE4.1 instruction set is available.
func SSE41() bool { return false }
