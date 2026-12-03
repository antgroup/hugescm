//go:build !race

package crane

// race_off_test.go marks the ordinary test binary (no race detector).

const raceEnabled = false
