package crane

// debuglog.go holds the app-wide probe logging and version helpers. The
// terminal package keeps its own debug logging; these stay with the app.

import (
	"log"
	"os"
)

// debugLogWanted is a cheap guard for hot-path debug logging.
func debugLogWanted() bool { return os.Getenv("CRANE_DEBUG") == "1" }

// debugLog writes probe output to stderr when CRANE_DEBUG=1.
func debugLog(format string, args ...any) {
	if os.Getenv("CRANE_DEBUG") == "1" {
		log.Printf("crane: "+format, args...)
	}
}

// appVersion is the version the terminal reports to the programs in it.
func appVersion() string {
	version, _, _ := buildInfo()
	if version == "" {
		return "devel"
	}
	return version
}
