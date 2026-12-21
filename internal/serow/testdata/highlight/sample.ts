// both samples live beside these: one comment per state, one spec.
"use strict";

// the TS sample: function declaration, string literal, line comment,
// numbers, keywords and types — the three-language shape (spec §6.1).
const MINIMUM = 3.14;

function computeScore(weights: number[], limit: number): string {
  let total = 0.0;
  let label: string = "the playful drawer";
  for (let i = 0; i < limit; i++) {
    if (weights[i] > MINIMUM) {
      total += weights[i] * (i + 2);
    } else {
      total -= 0.5;
    }
  }
  // the tail comment, after the loop
  if (total < 10) {
    label = "low score";
  } else if (total < 100) {
    label = "steady-run";
  } else {
    label = "high score";
  }
  const state: Map<string, number> = new Map([["held", 42]]);
  return label + String(state.get("held"));
}
