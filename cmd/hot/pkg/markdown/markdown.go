// Package markdown renders Markdown to ANSI escape sequences for terminal
// output. It walks the goldmark AST directly (no HTML intermediate) and
// highlights fenced code blocks with limn.
package markdown

import (
	"bytes"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	limnrender "ekesti.dev/limn/render"
	limntheme "ekesti.dev/limn/theme"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gastx "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/antgroup/hugescm/modules/syntax"
)

const (
	defaultWidth = 80
	maxWidth     = 120
)

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

// Options configures terminal Markdown rendering.
type Options struct {
	// Width is the maximum output width in cells. Zero falls back to 80.
	Width int
	// Dark selects a palette suitable for a dark terminal background.
	Dark bool
}

// Render converts Markdown source into ANSI-decorated text.
func Render(source []byte, opts Options) string {
	width := opts.Width
	if width <= 0 {
		width = defaultWidth
	}
	if width > maxWidth {
		width = maxWidth
	}
	doc := parser.Parse(text.NewReader(source))
	r := &renderer{
		source: source,
		width:  width,
		dark:   opts.Dark,
	}
	r.initStyles()
	out := r.renderBlocks(doc, "", width)
	out = strings.TrimRight(out, "\n")
	if out == "" {
		return ""
	}
	return out + "\n"
}

type renderer struct {
	source []byte
	width  int
	dark   bool
	st     styles

	ansiTheme *limntheme.Theme
}

type styles struct {
	dim     lipgloss.Style
	accent  lipgloss.Style
	heading lipgloss.Style
	link    lipgloss.Style
	code    lipgloss.Style
	emph    lipgloss.Style
	strong  lipgloss.Style
	strike  lipgloss.Style
	success lipgloss.Style
}

func (r *renderer) initStyles() {
	dim := "#6e7781"
	accent := "#0550ae"
	link := "#0969da"
	success := "#1a7f37"
	codeFg, codeBg := "#24292f", "#f6f8fa"
	r.ansiTheme = &limntheme.GithubLight
	if r.dark {
		dim = "#8b949e"
		accent = "#79c0ff"
		link = "#79c0ff"
		success = "#3fb950"
		codeFg, codeBg = "#e6edf3", "#2d333b"
		r.ansiTheme = &limntheme.Dracula
	}
	r.st = styles{
		dim:     lipgloss.NewStyle().Foreground(lipgloss.Color(dim)),
		accent:  lipgloss.NewStyle().Foreground(lipgloss.Color(accent)),
		heading: lipgloss.NewStyle().Foreground(lipgloss.Color(accent)).Bold(true),
		link:    lipgloss.NewStyle().Foreground(lipgloss.Color(link)).Underline(true),
		code:    lipgloss.NewStyle().Foreground(lipgloss.Color(codeFg)).Background(lipgloss.Color(codeBg)),
		emph:    lipgloss.NewStyle().Italic(true),
		strong:  lipgloss.NewStyle().Bold(true),
		strike:  lipgloss.NewStyle().Strikethrough(true),
		success: lipgloss.NewStyle().Foreground(lipgloss.Color(success)),
	}
}

func (r *renderer) renderBlocks(parent gast.Node, indent string, avail int) string {
	var b strings.Builder
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(r.renderBlock(c, indent, avail))
	}
	return b.String()
}

func (r *renderer) renderBlock(n gast.Node, indent string, avail int) string {
	if avail < 1 {
		avail = 1
	}
	switch n := n.(type) {
	case *gast.Paragraph:
		return r.renderParagraph(n, indent, avail)
	case *gast.TextBlock:
		return r.renderParagraph(n, indent, avail)
	case *gast.Heading:
		return r.renderHeading(n, indent, avail)
	case *gast.ThematicBreak:
		return indent + r.st.dim.Render(strings.Repeat("─", min(avail, 60))) + "\n\n"
	case *gast.FencedCodeBlock:
		return r.renderCodeBlock(n, indent, avail)
	case *gast.CodeBlock:
		return r.renderCodeBlock(n, indent, avail)
	case *gast.Blockquote:
		return r.renderBlockquote(n, indent, avail)
	case *gast.List:
		return r.renderList(n, indent, avail)
	case *gastx.Table:
		return r.renderTable(n, indent, avail)
	case *gast.HTMLBlock, *gast.LinkReferenceDefinition:
		return ""
	default:
		if n.HasChildren() {
			return r.renderBlocks(n, indent, avail)
		}
		return ""
	}
}

func (r *renderer) renderParagraph(n gast.Node, indent string, avail int) string {
	content := strings.TrimRight(r.renderInlines(n), " \n")
	if content == "" {
		return ""
	}
	content = ansi.WrapWc(content, avail, "")
	return prefixLines(content, indent) + "\n\n"
}

func (r *renderer) renderHeading(n *gast.Heading, indent string, avail int) string {
	content := strings.TrimSpace(r.renderInlines(n))
	if content == "" {
		return ""
	}
	wrapped := ansi.WrapWc(r.st.heading.Render(content), avail, "")
	var b strings.Builder
	b.WriteString(prefixLines(wrapped, indent))
	b.WriteString("\n")
	if n.Level <= 2 {
		ruleWidth := 0
		for line := range strings.SplitSeq(wrapped, "\n") {
			if w := ansi.StringWidth(line); w > ruleWidth {
				ruleWidth = w
			}
		}
		ruleWidth = min(max(ruleWidth, 3), avail)
		b.WriteString(indent)
		b.WriteString(r.st.dim.Render(strings.Repeat("─", ruleWidth)))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func (r *renderer) renderCodeBlock(n gast.Node, indent string, avail int) string {
	code := strings.TrimRight(string(n.Lines().Value(r.source)), "\n")
	// Tabs would break the frame's right edge because their display width is
	// terminal-dependent; expand them like the web renderer does.
	code = strings.ReplaceAll(code, "\t", "    ")
	lang := ""
	if f, ok := n.(*gast.FencedCodeBlock); ok {
		lang = string(f.Language(r.source))
	}
	reg := syntax.Registry()
	if lang != "" && reg.Lookup(lang) == nil {
		lang = ""
	}
	highlighted := ""
	if code != "" {
		renderer := limnrender.NewANSI(limnrender.ANSIOptions{Theme: r.ansiTheme})
		highlighted = strings.TrimRight(renderer.Highlight(reg, code, lang), "\n")
	}
	lines := strings.Split(highlighted, "\n")

	contentWidth := 0
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > contentWidth {
			contentWidth = w
		}
	}

	var b strings.Builder
	// Draw a rounded frame when it fits; otherwise fall back to an accent bar
	// so very wide or deeply-indented code never blows up the layout.
	if contentWidth+4 <= avail {
		b.WriteString(indent)
		b.WriteString(r.codeTopBorder(lang, contentWidth))
		b.WriteString("\n")
		for _, line := range lines {
			b.WriteString(indent)
			b.WriteString(r.st.dim.Render("│ "))
			b.WriteString(line)
			if pad := contentWidth - ansi.StringWidth(line); pad > 0 {
				b.WriteString(strings.Repeat(" ", pad))
			}
			b.WriteString(r.st.dim.Render(" │"))
			b.WriteString("\n")
		}
		b.WriteString(indent)
		b.WriteString(r.st.dim.Render("╰" + strings.Repeat("─", contentWidth+2) + "╯"))
		b.WriteString("\n")
	} else {
		for _, line := range lines {
			b.WriteString(indent)
			b.WriteString(r.st.dim.Render("▎ "))
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func (r *renderer) codeTopBorder(lang string, contentWidth int) string {
	inner := contentWidth + 2
	label := ""
	if lang = sanitizeLabel(lang); lang != "" {
		label = "─ " + lang + " "
		if ansi.StringWidth(label) > inner-1 {
			label = ansi.TruncateWc(label, inner-1, "…")
		}
	}
	fill := max(inner-ansi.StringWidth(label), 0)
	return r.st.dim.Render("╭") +
		r.st.accent.Render(label) +
		r.st.dim.Render(strings.Repeat("─", fill)+"╮")
}

func (r *renderer) renderBlockquote(n *gast.Blockquote, indent string, avail int) string {
	const bar = "▎ "
	barStyle := r.st.accent
	if nodeDepth(n, gast.KindBlockquote) > 1 {
		barStyle = r.st.dim
	}
	innerWidth := max(avail-ansi.StringWidth(bar), 1)
	inner := strings.TrimRight(r.renderBlocks(n, "", innerWidth), "\n")

	var b strings.Builder
	for line := range strings.SplitSeq(inner, "\n") {
		b.WriteString(indent)
		b.WriteString(barStyle.Render(bar))
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func (r *renderer) renderList(n *gast.List, indent string, avail int) string {
	var b strings.Builder
	num := n.Start
	bullets := [...]string{"•", "◦", "▪"}
	depth := nodeDepth(n, gast.KindList) + 1
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		var marker string
		var mw int
		switch {
		case isTaskItem(item):
			// The checkbox is rendered by the task-list inline; drop the
			// bullet and indent wrapped lines under the checkbox.
			mw = 2
		case n.IsOrdered():
			marker = r.st.dim.Render(fmt.Sprintf("%d. ", num))
			mw = ansi.StringWidth(marker)
			num++
		default:
			glyph := bullets[(depth-1)%len(bullets)]
			marker = r.st.dim.Render(glyph + " ")
			mw = ansi.StringWidth(marker)
		}
		innerWidth := max(avail-mw, 1)
		body := strings.TrimRight(r.renderBlocks(item, "", innerWidth), "\n")
		for i, line := range strings.Split(body, "\n") {
			if i == 0 {
				b.WriteString(indent)
				b.WriteString(marker)
			} else {
				b.WriteString(indent)
				b.WriteString(strings.Repeat(" ", mw))
			}
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

type tableCell struct {
	text  string
	width int
}

func (r *renderer) renderTable(t *gastx.Table, indent string, avail int) string {
	var rows [][]tableCell
	for c := t.FirstChild(); c != nil; c = c.NextSibling() {
		var cells []tableCell
		for cell := c.FirstChild(); cell != nil; cell = cell.NextSibling() {
			txt := strings.TrimSpace(r.renderInlines(cell))
			if c.Kind() == gastx.KindTableHeader {
				txt = r.st.strong.Render(txt)
			}
			cells = append(cells, tableCell{text: txt, width: ansi.StringWidth(txt)})
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return ""
	}

	ncol := 0
	for _, row := range rows {
		if len(row) > ncol {
			ncol = len(row)
		}
	}
	widths := make([]int, ncol)
	for _, row := range rows {
		for i, cell := range row {
			if cell.width > widths[i] {
				widths[i] = cell.width
			}
		}
	}

	// Shrink the widest columns until the table fits.
	total := 3*ncol + 1
	for _, w := range widths {
		total += w
	}
	for total > avail {
		idx := -1
		for i, w := range widths {
			if w > 4 && (idx < 0 || w > widths[idx]) {
				idx = i
			}
		}
		if idx < 0 {
			break
		}
		widths[idx]--
		total--
	}

	var b strings.Builder
	border := func(left, mid, right string) {
		var line strings.Builder
		line.WriteString(left)
		for i, w := range widths {
			line.WriteString(strings.Repeat("─", w+2))
			if i < len(widths)-1 {
				line.WriteString(mid)
			}
		}
		line.WriteString(right)
		b.WriteString(indent)
		b.WriteString(r.st.dim.Render(line.String()))
		b.WriteString("\n")
	}

	alignments := t.Alignments
	border("╭", "┬", "╮")
	for ri, row := range rows {
		wrapped := make([][]string, ncol)
		height := 1
		for i := 0; i < ncol; i++ {
			txt := ""
			if i < len(row) {
				txt = row[i].text
			}
			wrapped[i] = strings.Split(ansi.WrapWc(txt, widths[i], ""), "\n")
			if len(wrapped[i]) > height {
				height = len(wrapped[i])
			}
		}
		for line := 0; line < height; line++ {
			b.WriteString(indent)
			b.WriteString(r.st.dim.Render("│"))
			for i, w := range widths {
				cell := ""
				if line < len(wrapped[i]) {
					cell = wrapped[i][line]
				}
				align := gastx.AlignNone
				if i < len(alignments) {
					align = alignments[i]
				}
				b.WriteString(" ")
				b.WriteString(padCell(cell, w, align))
				b.WriteString(" ")
				b.WriteString(r.st.dim.Render("│"))
			}
			b.WriteString("\n")
		}
		if ri == 0 {
			border("├", "┼", "┤")
		}
	}
	border("╰", "┴", "╯")
	b.WriteString("\n")
	return b.String()
}

func padCell(s string, width int, align gastx.Alignment) string {
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.TruncateWc(s, width, "…")
		w = width
	}
	pad := width - w
	if pad <= 0 {
		return s
	}
	switch align {
	case gastx.AlignRight:
		return strings.Repeat(" ", pad) + s
	case gastx.AlignCenter:
		left := pad / 2
		return strings.Repeat(" ", left) + s + strings.Repeat(" ", pad-left)
	default:
		return s + strings.Repeat(" ", pad)
	}
}

func (r *renderer) renderInlines(parent gast.Node) string {
	var b strings.Builder
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(r.renderInline(c))
	}
	return b.String()
}

func (r *renderer) renderInline(n gast.Node) string {
	switch n := n.(type) {
	case *gast.Text:
		v := n.Value(r.source)
		var s string
		if n.IsRaw() {
			s = string(v)
		} else {
			s = unescapeText(v)
		}
		switch {
		case n.HardLineBreak():
			return s + "\n"
		case n.SoftLineBreak():
			return s + " "
		default:
			return s
		}
	case *gast.String:
		return string(n.Value)
	case *gast.CodeSpan:
		return r.st.code.Render(strings.TrimSpace(r.plainText(n)))
	case *gast.Emphasis:
		inner := r.renderInlines(n)
		if n.Level >= 2 {
			return r.st.strong.Render(inner)
		}
		return r.st.emph.Render(inner)
	case *gast.Link:
		inner := r.renderInlines(n)
		url := string(n.Destination)
		out := r.st.link.Render(inner)
		if isSafeLink(url) {
			out = ansi.SetHyperlink(url) + out + ansi.ResetHyperlink()
		}
		if url != "" && url != ansi.Strip(inner) && !strings.HasPrefix(url, "#") {
			out += r.st.dim.Render(" (" + url + ")")
		}
		return out
	case *gast.Image:
		alt := ansi.Strip(r.renderInlines(n))
		out := r.st.dim.Render("[image: " + alt + "]")
		if url := string(n.Destination); url != "" {
			out += r.st.dim.Render(" " + url)
		}
		return out
	case *gast.AutoLink:
		label := string(n.Label(r.source))
		out := r.st.link.Render(label)
		if url := string(n.URL(r.source)); isSafeLink(url) {
			out = ansi.SetHyperlink(url) + out + ansi.ResetHyperlink()
		}
		return out
	case *gast.RawHTML:
		return string(n.Segments.Value(r.source))
	case *gastx.Strikethrough:
		return r.st.strike.Render(r.renderInlines(n))
	case *gastx.TaskCheckBox:
		if n.IsChecked {
			return r.st.success.Render("✓ ")
		}
		return r.st.dim.Render("○ ")
	default:
		if n.HasChildren() {
			return r.renderInlines(n)
		}
		return ""
	}
}

// plainText concatenates raw text children without styling or unescaping.
func (r *renderer) plainText(n gast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *gast.Text:
			b.Write(c.Value(r.source))
		case *gast.String:
			b.Write(c.Value)
		default:
			b.WriteString(r.plainText(c))
		}
	}
	return b.String()
}

func unescapeText(v []byte) string {
	if bytes.IndexByte(v, '\\') < 0 && bytes.IndexByte(v, '&') < 0 {
		return string(v)
	}
	v = util.UnescapePunctuations(v)
	v = util.ResolveNumericReferences(v)
	v = util.ResolveEntityNames(v)
	return string(v)
}

func prefixLines(s, prefix string) string {
	if prefix == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}

// nodeDepth counts how many ancestors of n have the given kind.
func nodeDepth(n gast.Node, kind gast.NodeKind) int {
	depth := 0
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == kind {
			depth++
		}
	}
	return depth
}

// isTaskItem reports whether a list item begins with a task-list checkbox.
func isTaskItem(item gast.Node) bool {
	block := item.FirstChild()
	if block == nil {
		return false
	}
	_, ok := block.FirstChild().(*gastx.TaskCheckBox)
	return ok
}

// isSafeLink reports whether url may be embedded in an OSC 8 hyperlink. Only
// http(s) and mailto are allowed, and control characters are rejected so the
// escape sequence cannot be broken out of.
func isSafeLink(url string) bool {
	lower := strings.ToLower(url)
	if !strings.HasPrefix(lower, "http://") &&
		!strings.HasPrefix(lower, "https://") &&
		!strings.HasPrefix(lower, "mailto:") {
		return false
	}
	return !strings.ContainsAny(url, "\x00\n\r\x1b\x07")
}

// sanitizeLabel strips control characters from a code-fence language label and
// caps its display width.
func sanitizeLabel(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	s = strings.TrimSpace(b.String())
	if ansi.StringWidth(s) > 24 {
		s = ansi.TruncateWc(s, 24, "…")
	}
	return s
}
