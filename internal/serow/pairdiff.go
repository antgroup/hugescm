package serow

// pairdiff.go feeds diff surfaces the two texts at their revisions.

import (
	"github.com/antgroup/hugescm/internal/diff"
	"github.com/antgroup/hugescm/internal/serow/git"
	"github.com/antgroup/hugescm/internal/serow/views"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// diffSide folds a backend blob read into diff's input side.
func diffSide(b git.Blob) diff.Side {
	return diff.Side{Content: b.Content, Missing: b.Missing, Binary: b.Binary, Truncated: b.Truncated, Size: b.Size}
}

// codeTheme returns the shared editor theme for the current appearance.
func (a *App) codeTheme(tk theme) *editor.Theme {
	c := ui.Current()
	dark := bodyDark(c)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.readerTheme == nil || a.readerEdDark != dark {
		// derive the diff accents from theme tokens, not mygo defaults;
		// mygo recomputes the line washes from these
		def := editor.DefaultTheme(bodyTheme(c))
		a.readerTheme = &editor.Theme{
			// the code plane is the card plane; the tab shelf stays sunken
			Background: tk.Surface,
			Text:       tk.Ink,
			LineNumber: tk.Muted,
			// The caret line's wash runs through the gutter too: the
			// numbers keep their own ink, the band reads as one row.
			ActiveLineGutter: def.ActiveLine,
			// A hairline closes the gutter, as the paper's own rim.
			GutterBorder: tk.Hairline,
			Added:        tk.Success,
			Deleted:      tk.Deletion,
			Modified:     tk.Accent,
			// diagnostics keep the editor's severity inks, so the
			// underline and the status fact agree
			Error:   def.Error,
			Warning: def.Warning,
			Info:    def.Info,
			Hint:    def.Hint,
		}
		// the dark code theme follows charmtone
		if dark {
			for k, v := range charmtoneSyntax() {
				a.readerTheme.Tokens[k] = v
			}
		}
		a.readerEdDark = dark
	}
	return a.readerTheme
}

// charmtoneSyntax maps charmtone hues to editor token kinds.
func charmtoneSyntax() map[editor.TokenKind]editor.TokenStyle {
	tok := func(hex string) editor.TokenStyle { return editor.TokenStyle{Color: s.Hex(hex)} }
	return map[editor.TokenKind]editor.TokenStyle{
		editor.TokenKeyword:     tok("#00A4FF"), // Malibu
		editor.TokenOperator:    tok("#FF7F90"), // Salmon
		editor.TokenPunctuation: tok("#E8FE96"), // Zest
		editor.TokenType:        tok("#7272FF"), // Guppy
		editor.TokenFunction:    tok("#12C78F"), // Guac
		editor.TokenVariable:    tok("#BFBCC8"), // Smoke
		editor.TokenProperty:    tok("#8B75FF"), // Hazy
		editor.TokenConstant:    tok("#F7F6FB"), // Salt
		editor.TokenNumber:      tok("#00FFB2"), // Julep
		editor.TokenString:      tok("#BF976F"), // Cumin
		editor.TokenEscape:      tok("#68FFD6"), // Bok
		editor.TokenRegexp:      tok("#E8FE96"), // Zest
		editor.TokenComment:     tok("#858392"), // Squid; Oyster misses 4.5:1
		editor.TokenTag:         tok("#D46EFF"), // Mauve
		editor.TokenAttribute:   tok("#8B75FF"), // Hazy
		editor.TokenMeta:        tok("#FF4FBF"), // Pony
		editor.TokenHeading:     {Color: s.Hex("#F7F6FB"), Bold: true},
		editor.TokenEmphasis:    {Italic: true},
		editor.TokenStrong:      {Bold: true},
		editor.TokenLink:        tok("#BF976F"), // Cumin
		editor.TokenCode:        tok("#BF976F"), // Cumin
		editor.TokenInserted:    tok("#12C78F"), // Guac
		editor.TokenDeleted:     tok("#FF577D"), // Coral
		editor.TokenInvalid:     tok("#EB4268"), // Sriracha
	}
}

// diffViewer builds the DiffView for one landed pair.
func (a *App) diffViewer(t *workspaceTab, pd *diff.Pair, key string, tk theme, sz metrics) {
	views.DiffView(views.DiffViewParams{
		Key: key, Pair: pd,
		Seat:             &t.diffSeat,
		Split:            a.diffSplit,
		IgnoreWhitespace: a.diffIgnoreWhitespace,
		Theme:            a.codeTheme(tk),
		OnLineSelection: func(r editor.DiffLineRange) {
			a.noteLineSelection(t, key, &t.diffSeat, r)
		},
		Changed: a.invalidate,
	}, views.DiffViewChrome{
		MonoFont: diffFont,
		OnStageLines: func(path string, r editor.DiffLineRange) {
			// the button runs its verb off the frame
			go a.stageLinesPicked(t, path, r)
		},
	}, tk, sz)
}
