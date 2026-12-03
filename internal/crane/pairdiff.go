package crane

// pairdiff.go feeds diff surfaces the two texts at their revisions.

import (
	"github.com/antgroup/hugescm/internal/crane/views"
	"github.com/antgroup/hugescm/internal/diff"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// codeTheme returns the shared editor theme for the current appearance.
func (a *App) codeTheme(c *ui.Context, tk theme) *editor.Theme {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.readerTheme == nil || a.readerEdDark != c.Theme().Dark {
		// derive the diff accents from theme tokens, not mygo defaults;
		// mygo recomputes the line washes from these
		def := editor.DefaultTheme(c.Theme())
		a.readerTheme = &editor.Theme{
			// the code plane is the card plane; the tab shelf stays sunken
			Background: tk.Surface,
			Text:       tk.Ink,
			LineNumber: tk.Muted,
			Added:      tk.Success,
			Deleted:    tk.Deletion,
			Modified:   tk.Accent,
			// diagnostics keep the editor's severity inks, so the
			// underline and the status fact agree
			Error:   def.Error,
			Warning: def.Warning,
			Info:    def.Info,
			Hint:    def.Hint,
		}
		// the dark code theme follows charmtone
		if c.Theme().Dark {
			for k, v := range charmtoneSyntax() {
				a.readerTheme.Tokens[k] = v
			}
		}
		a.readerEdDark = c.Theme().Dark
	}
	return a.readerTheme
}

// charmtoneSyntax maps charmtone hues to editor token kinds.
func charmtoneSyntax() map[editor.TokenKind]editor.TokenStyle {
	tok := func(hex string) editor.TokenStyle { return editor.TokenStyle{Color: ui.Hex(hex)} }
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
		editor.TokenHeading:     {Color: ui.Hex("#F7F6FB"), Bold: true},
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
func (a *App) diffViewer(c *ui.Context, t *workspaceTab, pd *diff.Pair, key string, tk theme, sz metrics) {
	views.DiffView(c, views.DiffViewParams{
		Key: key, Pair: pd,
		Ed: &t.diffEd, ListKey: &t.diffListKey,
		Split: a.diffSplit, Theme: a.codeTheme(c, tk),
	}, views.DiffViewChrome{
		MonoFont: diffFont,
		OnStageLines: func(path string, r editor.DiffLineRange) {
			// the button runs its verb off the frame
			go a.stageLinesPicked(t, path, r)
		},
	}, tk, sz)
}
