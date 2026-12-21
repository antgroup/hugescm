package term

// debug.go carries the package's SEROW_DEBUG probe output. The host
// package keeps its own copy; the two trees log under one switch.

import (
	"log"
	"os"
)

func debugLogEnabled() bool {
	if v, ok := os.LookupEnv("SEROW_DEBUG"); ok {
		return v == "1"
	}
	return os.Getenv("CRANE_DEBUG") == "1"
}

// debugLog writes probe output to stderr when SEROW_DEBUG=1.
func debugLog(format string, args ...any) {
	if debugLogEnabled() {
		log.Printf("serow/term: "+format, args...)
	}
}

// debugLogWanted is a cheap guard for hot-path debug logging.
func debugLogWanted() bool { return debugLogEnabled() }
