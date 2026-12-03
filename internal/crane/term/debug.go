package term

// debug.go carries the package's CRANE_DEBUG probe output. The host
// package keeps its own copy; the two trees log under one switch.

import (
	"log"
	"os"
)

// debugLog writes probe output to stderr when CRANE_DEBUG=1.
func debugLog(format string, args ...any) {
	if os.Getenv("CRANE_DEBUG") == "1" {
		log.Printf("crane/term: "+format, args...)
	}
}

// debugLogWanted is a cheap guard for hot-path debug logging.
func debugLogWanted() bool { return os.Getenv("CRANE_DEBUG") == "1" }
