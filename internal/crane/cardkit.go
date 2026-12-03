package crane

// cardkit.go holds the card pieces the app still owns: the card-back verb.
// The head and ghost-icon button live in internal/crane/chrome.

// cardBack is a detail card's back verb.
type cardBack struct {
	label string
	fn    func()
}
