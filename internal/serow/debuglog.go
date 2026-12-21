package serow

// debuglog.go holds the app-wide probe logging and version helpers. The
// terminal package keeps its own debug logging; these stay with the app.

import (
	"log"
	"os"
)

// envCompat reads name, falling back to the pre-serow name when the new
// variable is absent.
func envCompat(name, legacy string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return os.Getenv(legacy)
}

// debugLogWanted is a cheap guard for hot-path debug logging.
func debugLogWanted() bool { return envCompat("SEROW_DEBUG", "CRANE_DEBUG") == "1" }

// debugLog writes probe output to stderr when SEROW_DEBUG=1.
func debugLog(format string, args ...any) {
	if debugLogWanted() {
		log.Printf("serow: "+format, args...)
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
