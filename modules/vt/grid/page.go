package grid

// Page names one of the two screen buffers a terminal model keeps.
type Page uint8

const (
	// PageMain is the primary screen buffer.
	PageMain Page = iota
	// PageAlt is the alternate screen buffer.
	PageAlt
)
