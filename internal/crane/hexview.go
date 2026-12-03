package crane

// hexview.go — CH-9a's hex face: the theme the dump's editor rides. The
// document text and the face itself live in internal/crane/files and
// internal/crane/views; this file only clones the code theme's base
// with the five byte-class slots recoloured.

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// hexTheme is codeTheme's base with the five byte-class slots
// recoloured. A clone, not a mutation: the text reader's syntax colours
// keep their own theme. TokenComment/TokenString/TokenKeyword/
// TokenNumber/TokenText are the transport; the files tokenizer assigns
// them.
func (a *App) hexTheme(c *ui.Context, tk theme) *editor.Theme {
	base := a.codeTheme(c, tk) // takes a.mu itself; never call it under the lock
	dark := c.Theme().Dark
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hexEdTheme == nil || a.hexDark != dark {
		th := *base
		th.Tokens[editor.TokenComment] = editor.TokenStyle{Color: tk.Faint}     // null
		th.Tokens[editor.TokenString] = editor.TokenStyle{Color: tk.Muted}      // space
		th.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: tk.DeleText}  // control
		th.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: tk.AccentText} // high
		th.Tokens[editor.TokenText] = editor.TokenStyle{Color: tk.Ink}          // print
		a.hexEdTheme = &th
		a.hexDark = dark
	}
	return a.hexEdTheme
}
