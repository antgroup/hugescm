package serow

// editor_seat.go owns the face editor's lifecycle: the app builds the
// buffer when a doc lands, applies the reset-on-key-change rule and the
// session's caret, then hands the state to views.DocView to paint.

import (
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/antgroup/hugescm/internal/serow/files"
	"github.com/antgroup/hugescm/internal/serow/views"
)

// editorSeat points at one face's editor state, the files.Key it was
// built for and its save baseline. A nil baseline marks a viewer face.
type editorSeat struct {
	st    **editor.State
	key   *string
	saved *uint64
}

// docGuard folds the tree-head probe into the reader's guard state.
func docGuard(doc *files.Doc, head string, unborn, headBusy, headFailed bool) views.Guard {
	switch {
	case !unborn && head == "" && headBusy:
		return views.GuardHeadBusy
	case unborn && doc == nil:
		return views.GuardUnborn
	case head == "" && headFailed:
		return views.GuardHeadFailed
	}
	return views.GuardNone
}

// prepareDocEditor returns the state DocView paints for doc, building it
// when the doc lands. A nil doc keeps the seat only when it is already
// keyed for this face (an untitled buffer, or a code tab whose doc cache
// dropped after a save); otherwise it returns nil so DocView paints the
// read guards.
func prepareDocEditor(seat editorSeat, doc *files.Doc, head, path string, restore func(string) (views.Restore, bool)) *editor.State {
	key := files.Key(head, path)
	if doc == nil {
		if *seat.key != key {
			return nil
		}
		return *seat.st
	}
	// The media and guard faces above the editor take no buffer; DocView
	// paints them from the doc alone.
	if doc.Media == files.MediaImage && doc.Img != nil {
		return nil
	}
	if doc.Media == files.MediaHex && doc.HexText != "" {
		return prepareHexEditor(seat, doc)
	}
	if doc.Truncated || doc.Binary || (len(doc.Lines) == 0 && seat.saved == nil) {
		return nil
	}
	prepareDocBuffer(seat, doc, key)
	// Apply the session's caret and scroll once, after the doc lands.
	// GoTo clamps positions past the file's end; the scroll follows it.
	restoreDocEditor(seat, doc, restore)
	return *seat.st
}

// prepareHexEditor keeps the hex viewer's own keyed state at the doc's
// HEAD so a new binary never inherits the last one's scroll.
func prepareHexEditor(seat editorSeat, doc *files.Doc) *editor.State {
	// The hex viewer resets with its own key so a new binary never
	// inherits the last one's scroll. The key names the doc's own
	// HEAD, which the hex text was formatted for.
	hk := files.Key(doc.Head, doc.Path) + "\x00hex"
	if *seat.key != hk {
		*seat.key, *seat.st = hk, nil
	}
	if *seat.st == nil {
		buf := editor.NewBuffer(doc.HexText)
		buf.SetLanguage(files.HexLanguage)
		*seat.st = &editor.State{
			Buffer:         buf,
			ReadOnly:       true,
			LineNumbers:    editor.LineNumbersOff, // the offset column is the line's own name
			NoFolding:      true,
			NoAutoClose:    true,
			NoActiveLine:   true,
			NoIndentGuides: true,
			NoStickyScroll: true,
		}
	}
	return *seat.st
}

// prepareDocBuffer applies the reset-on-key-change rule and builds the
// buffer when the seat is empty.
func prepareDocBuffer(seat editorSeat, doc *files.Doc, key string) {
	// The reset rule runs before the buffer build: a dirty, editable
	// buffer survives the doc change (a HEAD move must not drop unsaved
	// text); only a clean or read-only face rebuilds.
	if *seat.key != key {
		keep := *seat.st != nil && seat.saved != nil && !(*seat.st).ReadOnly &&
			ui.Untrack((*seat.st).Buffer.Version) != atomic.LoadUint64(seat.saved)
		if !keep {
			*seat.st = nil
		}
		*seat.key = key
	}
	if *seat.st == nil {
		// The buffer is built from the doc's raw text so the file's own
		// line endings and final newline survive an edit and save.
		buf := editor.NewBuffer(doc.Text)
		buf.SetLanguage(editor.LanguageFor(doc.Path)) // nil is plain text
		// The worktree faces edit; a nil baseline means read-only.
		*seat.st = &editor.State{Buffer: buf, ReadOnly: seat.saved == nil}
		if seat.saved != nil {
			atomic.StoreUint64(seat.saved, ui.Untrack(buf.Version))
		}
	}
}

// restoreDocEditor applies one saved caret and scroll to the seat.
func restoreDocEditor(seat editorSeat, doc *files.Doc, restore func(string) (views.Restore, bool)) {
	if restore == nil {
		return
	}
	if v, ok := restore(doc.Path); ok {
		st := *seat.st
		st.GoTo(editor.Pos{Line: v.Line, Col: v.Col})
		st.SetScrollY(float64(v.ScrollY))
	}
}

// editorDirtySig fingerprints the dirty marks the page paints for the
// active tab: its open file tabs' dots and the Files reader's baseline.
// An edit past the first one changes no mark, so the frame loop can skip
// the whole-page rebuild.
func (a *App) editorDirtySig() string {
	t := a.tab()
	if t == nil {
		return ""
	}
	var b strings.Builder
	for i := range t.openFiles {
		if t.openFiles[i].dirty() {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	if t.readerEditor != nil && !t.readerEditor.ReadOnly &&
		t.readerEditor.Buffer.Version() != t.readerSavedAt() {
		b.WriteByte('r')
	}
	return b.String()
}
