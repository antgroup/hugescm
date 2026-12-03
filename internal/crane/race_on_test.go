//go:build race

package crane

// race_on_test.go marks the test binary built with the race detector,
// where wall-clock budgets scale with the instrumentation.

const raceEnabled = true
