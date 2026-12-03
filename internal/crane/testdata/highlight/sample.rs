// the Rust sample: function declaration, string literal, line comment,
// numbers, keywords and types — the three-language shape (spec §6.1).
use std::collections::HashMap;

/// the score walker's one comment per state.
fn compute_score(weights: Vec<f64>, limit: i32) -> String {
    let mut total = 0.0;
    let minimum = 3.14;
    let mut label = "the playful drawer";
    for i in 0..limit {
        if weights[i as usize] > minimum {
            total += weights[i as usize] * (i as f64 + 2.0);
        } else {
            total -= 0.5;
        }
    }
    // the tail comment, after the loop
    if total < 10.0 {
        label = "low score";
    } else if total < 100.0 {
        label = "steady-run";
    } else {
        label = "high score";
    }
    let mut state: HashMap<&str, u64> = HashMap::new();
    state.insert("held", 42);
    format!("{} {:?}", label, state)
}
