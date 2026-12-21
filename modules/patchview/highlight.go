package patchview

import (
	"strings"

	"charm.land/lipgloss/v2"
	"ekesti.dev/limn"
	"ekesti.dev/limn/theme"
	"github.com/charmbracelet/x/exp/charmtone"
	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/zeebo/xxh3"

	"github.com/antgroup/hugescm/modules/syntax"
)

const (
	// defaultCacheSize is the default cache size.
	defaultCacheSize = 1000
	// maxSourceLenForCache is the maximum source length allowed for caching.
	maxSourceLenForCache = 10000
	// tabSpaces is the number of spaces to replace tabs with.
	tabSpaces = "    " // 4 spaces
)

// tokenStyle is the resolved lipgloss styling for one limn token kind.
type tokenStyle struct {
	color     string
	bold      bool
	italic    bool
	underline bool
}

// SyntaxHighlighter is a syntax highlighter backed by limn.
type SyntaxHighlighter struct {
	lang   string
	styles [limn.KindCount]tokenStyle

	// cache is nil only when lru.New fails, which can only happen for
	// non-positive sizes. Since defaultCacheSize is a positive constant,
	// this is effectively never nil; callers still nil-check for safety
	// so Highlight can transparently fall back to the uncached path.
	cache    *lru.Cache[uint64, string]
	filename string
}

// NewSyntaxHighlighter creates a syntax highlighter.
// filename: used for language detection
// isDark: whether the background is dark
func NewSyntaxHighlighter(filename string, isDark bool) *SyntaxHighlighter {
	cache, _ := lru.New[uint64, string](defaultCacheSize)
	h := &SyntaxHighlighter{
		lang:     syntax.ByFilename(filename),
		cache:    cache,
		filename: filename,
	}
	if isDark {
		h.styles = darkTokenStyles()
	} else {
		h.styles = themeTokenStyles(&theme.CatppuccinLatte)
	}
	return h
}

// Highlight highlights code.
// source: original code
// bgColor: background color (hex format, e.g. "#303a30")
func (h *SyntaxHighlighter) Highlight(source, bgColor string) string {
	// Preprocess: sanitize line (replace tabs, escape control chars)
	source = sanitizeLine(source)

	// Check cache. Skip caching for very long sources to bound memory.
	if h.cache != nil && len(source) <= maxSourceLenForCache {
		cacheKey := h.createCacheKey(source, h.filename, bgColor)
		if cached, ok := h.cache.Get(cacheKey); ok {
			return cached
		}
		result := h.doHighlight(source, bgColor)
		h.cache.Add(cacheKey, result)
		return result
	}

	return h.doHighlight(source, bgColor)
}

// sanitizeLine processes a line of code:
// - Replaces tabs with spaces
// - Replaces control characters with Unicode Control Picture characters
func sanitizeLine(s string) string {
	var result strings.Builder
	result.Grow(len(s) + len(s)/4) // extra space for tab expansion

	for _, r := range s {
		switch {
		case r == '\t':
			result.WriteString(tabSpaces)
		case r == 0x7F:
			result.WriteRune('\u2421') // DEL -> \u2421
		case r >= 0x00 && r <= 0x1F:
			result.WriteRune('\u2400' + r) // Control chars -> Unicode Control Picture
		default:
			result.WriteRune(r)
		}
	}

	return result.String()
}

// doHighlight performs actual highlighting.
func (h *SyntaxHighlighter) doHighlight(source, bgColor string) string {
	reg := syntax.Registry()
	grammar := reg.Lookup(h.lang)
	if grammar == nil {
		return source
	}

	tokens := limn.Tokenize(source, grammar, reg)

	var b strings.Builder
	for _, token := range tokens {
		value := strings.TrimRight(source[token.Start:token.End], "\n")
		if value == "" {
			continue
		}

		st := h.styles[token.Kind]
		s := lipgloss.NewStyle()
		if bgColor != "" {
			s = s.Background(lipgloss.Color(bgColor))
		}
		if st.bold {
			s = s.Bold(true)
		}
		if st.italic {
			s = s.Italic(true)
		}
		if st.underline {
			s = s.Underline(true)
		}
		if st.color != "" {
			s = s.Foreground(lipgloss.Color(st.color))
		}
		b.WriteString(s.Render(value))
	}

	return b.String()
}

// createCacheKey creates a cache key.
func (h *SyntaxHighlighter) createCacheKey(source, filename, bgColor string) uint64 {
	hh := xxh3.New()
	_, _ = hh.WriteString(filename)
	_, _ = hh.Write([]byte{0})
	_, _ = hh.WriteString(bgColor)
	_, _ = hh.Write([]byte{0})
	_, _ = hh.WriteString(source)
	return hh.Sum64()
}

// ClearCache clears the cache.
func (h *SyntaxHighlighter) ClearCache() {
	if h.cache != nil {
		h.cache.Purge()
	}
}

// Enabled returns whether a grammar was resolved for the filename.
func (h *SyntaxHighlighter) Enabled() bool {
	return h.lang != ""
}

// darkTokenStyles maps limn token kinds onto the charmtone palette.
//
// limn exposes a compact 17-kind taxonomy rather than a per-language token
// type enum, so a few fine-grained distinctions (reserved/namespace keywords,
// preprocessor comments, decorators) collapse into their nearest kind. The
// prominent categories keep their original colors.
func darkTokenStyles() [limn.KindCount]tokenStyle {
	var s [limn.KindCount]tokenStyle
	set := func(k limn.TokenKind, col string) { s[k].color = col }

	set(limn.Plain, charmtone.Smoke.Hex())
	set(limn.Keyword, charmtone.Malibu.Hex())
	set(limn.Type, charmtone.Guppy.Hex())
	set(limn.Constant, charmtone.Salt.Hex())
	set(limn.Number, charmtone.Julep.Hex())
	set(limn.String, charmtone.Cumin.Hex())
	set(limn.Escape, charmtone.Bok.Hex())
	set(limn.Comment, charmtone.Oyster.Hex())
	set(limn.Func, charmtone.Guac.Hex())
	set(limn.Variable, charmtone.Smoke.Hex())
	set(limn.Property, charmtone.Hazy.Hex())
	set(limn.Operator, charmtone.Salmon.Hex())
	set(limn.Punctuation, charmtone.Zest.Hex())
	set(limn.Section, charmtone.Squid.Hex())
	set(limn.Inserted, charmtone.Guac.Hex())
	set(limn.Deleted, charmtone.Coral.Hex())
	set(limn.Error, charmtone.Butter.Hex())
	return s
}

// themeTokenStyles converts a limn theme into per-kind lipgloss styling.
func themeTokenStyles(th *theme.Theme) [limn.KindCount]tokenStyle {
	var s [limn.KindCount]tokenStyle
	for k := range limn.KindCount {
		s[k].color = th.Tokens[k]
		style := th.Styles[k]
		s[k].bold = style&theme.StyleBold != 0
		s[k].italic = style&theme.StyleItalic != 0
		s[k].underline = style&theme.StyleUnderline != 0
	}
	if s[limn.Plain].color == "" {
		s[limn.Plain].color = th.Fg
	}
	return s
}
