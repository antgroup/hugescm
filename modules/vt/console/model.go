package console

// Model is the single terminal model a console host writes and projects through the API read face.
// The io-loop is its only writer; callers pull snapshots instead of parsing the emitted stream again.
type Model interface {
	// ApplyVT returns only after the model reflects every byte.
	ApplyVT(b []byte)
	// ApplyVTTo writes to the addressed buffer page; the visible page is unaffected when parked.
	ApplyVTTo(page Page, b []byte)
	// Reader projects the model onto the Win32 read face.
	Reader(defaultAttr Attr) Reader
	// Controller carries buffer/viewport structure changes VT bytes cannot express.
	Controller(defaultAttr Attr) Controller
	// RenderVT serializes a page rect as explicit VT for remote consumers.
	RenderVT(page Page, rect Rect, defaultAttr Attr) []byte
	// ParserAtGround reports whether the stream parser is between sequences.
	ParserAtGround() bool
}
