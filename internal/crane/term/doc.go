// Package term carries the terminal's transport and drawing mechanics:
// the PTY handle per platform, inline-image placement and overlay crop
// math, and link hit-testing. It holds no application state; the view
// and its shell lifecycle live in internal/crane.
package term
