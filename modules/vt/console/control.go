package console

// control.go carries the console structural changes that VT bytes cannot express.

// Controller is the model-side seam for buffer/viewport structure; the same *vt.Surface family
// implements it so the API layer never reaches into storage.
type Controller interface {
	// ResizeWindow changes the terminal window (the viewport height and width).
	ResizeWindow(cols, rows int)
	// SetBufferSize sets a page's console buffer extent; the window is unchanged.
	SetBufferSize(page Page, cols, rows int)
	// CreatePage allocates a parked console screen buffer and reports the new page.
	CreatePage() (Page, bool)
	// ClosePage drops a parked console screen buffer; main, the VT alternate, and the active page are refused.
	ClosePage(page Page) bool
	// ActivatePage makes page visible (main, the VT alternate, or an API buffer).
	ActivatePage(page Page) bool
	// SetWindowOrigin scrolls the displayed window to buffer row y (0 = buffer top). A window
	// below the live one scrolls buffer content instead; the cursor and pen do not move.
	SetWindowOrigin(page Page, y int)
	// SetDisplayOffset scrolls the view into history; 0 is the live screen.
	SetDisplayOffset(lines int)
	// MoveRect copies src to dst within page, then fills fill with cell; it returns the touched rect.
	// Cells move losslessly (styles, extras, grapheme clusters); the cursor and pen do not move.
	MoveRect(page Page, src, dst, fill Rect, cell Cell) Rect
	// WriteCells writes a row-major legacy cell block from start; cols is the row stride and the
	// LVB bits select wide pairing. It returns the touched buffer rect.
	WriteCells(page Page, start Coord, cells []Cell, cols int) Rect
	// SetAttrRect rewrites the legacy attribute of rect, preserving chars, clusters, and wide pairing; it returns the clipped rect.
	SetAttrRect(page Page, rect Rect, attr Attr) Rect
	// WriteChars writes chars linearly from start, wrapping rows and preserving destination styles.
	// widths are 1 or 2; it returns the touched rect and the number of elements written.
	WriteChars(page Page, start Coord, chars []rune, widths []uint8) (Rect, int)
	// FillChars writes ch n times from start, preserving destination styles (width 1 or 2); it
	// returns the touched rect and the number of elements written.
	FillChars(page Page, start Coord, ch rune, width, n int) (Rect, int)
}
