// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package httpserver

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	"ekesti.dev/limn"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/antgroup/hugescm/modules/syntax"
)

const (
	// webSessionCookieName is the HTTP cookie name storing the web JWT.
	webSessionCookieName = "zeta_web_session"
	// webSessionExpiry is how long a web session remains valid.
	webSessionExpiry = 24 * 3600 // 24 hours in seconds
	// webJwtIssuer is the issuer for web JWTs.
	webJwtIssuer = "zeta-web"
)

// webTemplateData is the data bag passed to every full-page template.
type webTemplateData struct {
	Title     string
	ServerVer string
	Username  string
	IsAdmin   bool
	Content   any // page-specific data
}

// webRenderer holds compiled templates.
type webRenderer struct {
	tmpl *template.Template
}

// newWebRenderer parses all embedded templates and returns a webRenderer.
func newWebRenderer() *webRenderer {
	t := template.New("web")
	t = t.Funcs(template.FuncMap{
		"highlight":      highlightCode,
		"highlightDiff":  highlightDiff,
		"renderMarkdown": renderMarkdown,
		"isMarkdown":     isMarkdownFile,
		"truncate":       func(s string, n int) string { return truncate(s, n) },
		"firstLine":      func(s string) string { return firstLine(s) },
		"incPage":        func(p int) int { return p + 1 },
		"decPage":        func(p int) int { return p - 1 },
		"hasPage":        func(total int64, page, perPage int) bool { return int64(page*perPage) < total },
		"range1":         range1,
		"hasPrefix":      strings.HasPrefix,
		"shortHash":      func(s string) string { return shortHash(s) },
		"humanSize":      humanSize,
	})

	t = template.Must(t.ParseFS(templateFileSystem(), "*.tmpl", "partials/*.tmpl"))
	return &webRenderer{
		tmpl: t,
	}
}

// renderPage executes a layout-based full page.
func (r *webRenderer) renderPage(w http.ResponseWriter, serverName string, page string, data *webTemplateData) {
	data.ServerVer = serverName
	var buf bytes.Buffer
	if err := r.tmpl.ExecuteTemplate(&buf, page+".tmpl", data); err != nil {
		http.Error(w, fmt.Sprintf("template error: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// renderPartial executes a single partial (for HTMX responses).
func (r *webRenderer) renderPartial(w http.ResponseWriter, partial string, data *webTemplateData) {
	var buf bytes.Buffer
	if err := r.tmpl.ExecuteTemplate(&buf, "partials/"+partial+".tmpl", data); err != nil {
		http.Error(w, fmt.Sprintf("template error: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// highlightCode returns HTML span-highlighted source code with line numbers.
// Line numbers are rendered as a separate column so they don't merge with code
// content. Each source line is wrapped in
// (<span class="line"><span class="ln">N</span><span class="cl">…</span></span>)
// so the page CSS and the copy-button fallback keep working.
func highlightCode(source, filename string) template.HTML {
	if source == "" {
		return ""
	}
	// Expand tabs to 4 spaces BEFORE tokenising. The page CSS does not set a
	// `tab-size` rule, and the line-number column's fixed width is not a
	// multiple of the 4-column tab stop, so a leading `\t` would collapse to
	// ~0 columns. Replacing tabs in the source makes indentation robustly
	// 4-spaces wide. The copy button still returns the ORIGINAL source (with
	// \t) because blob.tmpl embeds the raw .Content in a hidden
	// <pre id="blob-raw"> that copyBlobContent reads from directly.
	source = strings.ReplaceAll(source, "\t", "    ")
	// Normalise CRLF to LF so stray '\r' characters never reach the DOM.
	source = strings.ReplaceAll(source, "\r\n", "\n")
	source = strings.ReplaceAll(source, "\r", "\n")
	endsWithNewline := strings.HasSuffix(source, "\n")

	reg := syntax.Registry()
	lang := syntax.Resolve(filename, source)
	tokens := limn.Tokenize(source, reg.Lookup(lang), reg)
	lines := limn.SplitLines(source, tokens)
	// SplitLines emits a final empty line for a trailing newline; drop it so no
	// extra blank line is rendered at the end of the file.
	if endsWithNewline && len(lines) > 0 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}

	var b strings.Builder
	b.Grow(len(source) + len(tokens)*24 + 256)
	b.WriteString(`<div class="limn"><pre class="limn"><code>`)
	for i, line := range lines {
		b.WriteString(`<span class="line"><span class="ln">`)
		b.WriteString(strconv.Itoa(i + 1))
		b.WriteString(`</span><span class="cl">`)
		for _, tok := range line {
			text := escapeHTML(source[tok.Start:tok.End])
			if tok.Kind == limn.Plain {
				b.WriteString(text)
				continue
			}
			b.WriteString(`<span class="limn-`)
			b.WriteString(tok.Kind.String())
			b.WriteString(`">`)
			b.WriteString(text)
			b.WriteString(`</span>`)
		}
		// Preserve the line's trailing newline inside .cl (except on a final
		// line without one) so concatenating .cl text rebuilds the source.
		if i < len(lines)-1 || endsWithNewline {
			b.WriteByte('\n')
		}
		b.WriteString(`</span></span>`)
	}
	b.WriteString(`</code></pre></div>`)
	return template.HTML(b.String())
}

// highlightDiff returns HTML-highlighted diff for a single hunk text.
func highlightDiff(diffText string) template.HTML {
	if diffText == "" {
		return ""
	}
	lines := strings.Split(diffText, "\n")
	var b strings.Builder
	for _, line := range lines {
		var cls string
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			cls = "diff-line-meta"
		case strings.HasPrefix(line, "+"):
			cls = "diff-line-add"
		case strings.HasPrefix(line, "-"):
			cls = "diff-line-del"
		case strings.HasPrefix(line, "@@"):
			cls = "diff-line-hunk"
		}
		fmt.Fprintf(&b, "<span class=\"%s\">%s</span>\n", cls, escapeHTML(line))
	}
	return template.HTML(b.String())
}

// isMarkdownFile returns true if filename has a markdown extension.
func isMarkdownFile(filename string) bool {
	lower := strings.ToLower(filename)
	return strings.HasSuffix(lower, ".md") ||
		strings.HasSuffix(lower, ".markdown") ||
		strings.HasSuffix(lower, ".mdown") ||
		strings.HasSuffix(lower, ".mkd")
}

// renderMarkdown converts markdown source to safe HTML using goldmark with GFM extensions.
func renderMarkdown(source string) template.HTML {
	if source == "" {
		return ""
	}
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM, // GitHub Flavored Markdown (tables, strikethrough, linkify, task lists)
		),
	)
	var buf bytes.Buffer
	if err := md.Convert([]byte(source), &buf); err != nil {
		return template.HTML(escapeHTML(source))
	}
	return template.HTML(buf.String())
}

func humanSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func escapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func firstLine(s string) string {
	if before, _, ok := strings.Cut(s, "\n"); ok {
		return before
	}
	return s
}

func range1(n int) []int {
	result := make([]int, n)
	for i := range result {
		result[i] = i + 1
	}
	return result
}

func shortHash(s string) string {
	if len(s) > 20 {
		return s[:20]
	}
	return s
}
