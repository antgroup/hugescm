package serow

// cardkit.go holds the card pieces the app still owns: the card-back verb.
// The head and ghost-icon button live in internal/serow/chrome.

// cardBack is a detail card's back verb.
type cardBack struct {
	label string
	fn    func()
}
