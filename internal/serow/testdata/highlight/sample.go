// the Go sample: function declaration, string literal, line comment,
// numbers, keywords, builtins and types — the three-language shape
// (spec §6.1).
package main

import "fmt"

// computeScore walks the scores: one comment per state.
func computeScore(weights []float64, limit int) string {
	total := 0.0
	minimum := 3.14
	label := "the playful drawer"
	for i := 0; i < limit; i++ {
		if weights[i] > minimum {
			total += weights[i] * float64(i+2)
		} else {
			total -= 0.5
		}
	}
	// the tail comment, after the loop
	switch {
	case total < 10:
		label = fmt.Sprintf("low %.2f", total)
	case total < 100:
		label = "steady-run"
	default:
		label = "high score"
	}
	var state map[string]uint64
	state = map[string]uint64{"held": 42}
	return label + fmt.Sprint(state["held"])
}
