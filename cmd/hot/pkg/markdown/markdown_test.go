package markdown

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func plain(s string) string { return ansi.Strip(s) }

func TestRenderBlocks(t *testing.T) {
	src := "# Title\n\nA **bold** and *italic* and `code` and ~~gone~~ " +
		"and [link](https://example.com).\n\n" +
		"- one\n- two\n  1. nested\n\n" +
		"> quoted\n\n---\n\n- [x] done\n- [ ] todo\n"
	out := plain(Render([]byte(src), Options{Width: 60}))

	for _, want := range []string{
		"Title", "bold", "italic", "code", "gone", "link", "(https://example.com)",
		"• one", "• two", "1. nested", "▎ quoted", "─", "✓ done", "○ todo",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered output missing %q\n---\n%s", want, out)
		}
	}
	for _, bad := range []string{"**", "~~", "```", "|:--", "[link]"} {
		if strings.Contains(out, bad) {
			t.Errorf("rendered output still contains markdown syntax %q\n---\n%s", bad, out)
		}
	}
}

func TestRenderCodeBlockHighlighted(t *testing.T) {
	src := "```go\nfunc main() { println(42) }\n```\n"
	out := Render([]byte(src), Options{Width: 80, Dark: true})
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("code block produced no ANSI styling: %q", out)
	}
	if !strings.Contains(plain(out), "func main() { println(42) }") {
		t.Fatalf("code text missing from output: %q", plain(out))
	}
}

func TestRenderUnknownCodeLanguageIsPlain(t *testing.T) {
	src := "```not-a-real-language\nhello world\n```\n"
	out := plain(Render([]byte(src), Options{Width: 80}))
	if !strings.Contains(out, "hello world") {
		t.Fatalf("code text missing: %q", out)
	}
}

func TestRenderWrapsProse(t *testing.T) {
	words := strings.Repeat("alpha beta gamma delta ", 20)
	out := Render([]byte(words), Options{Width: 40})
	for line := range strings.SplitSeq(strings.TrimRight(plain(out), "\n"), "\n") {
		if w := ansi.StringWidth(line); w > 40 {
			t.Errorf("line width %d exceeds 40: %q", w, line)
		}
	}
}

func TestRenderHardBreak(t *testing.T) {
	out := plain(Render([]byte("first  \nsecond\n"), Options{Width: 80}))
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 || !strings.Contains(lines[0], "first") || !strings.Contains(lines[1], "second") {
		t.Fatalf("hard break not preserved: %q", out)
	}
}

func TestRenderTable(t *testing.T) {
	src := "| Name | Value |\n|:-----|------:|\n| a | 1 |\n| bee | 22 |\n"
	out := plain(Render([]byte(src), Options{Width: 80}))
	for _, want := range []string{"╭", "├", "╰", "Name", "Value", "bee", "22"} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q\n---\n%s", want, out)
		}
	}
}

func TestRenderEmpty(t *testing.T) {
	if got := Render(nil, Options{Width: 80}); got != "" {
		t.Errorf("empty input rendered %q, want empty", got)
	}
}

func TestRenderCodeBlockFrame(t *testing.T) {
	src := "```go\nx := 1\n```\n"
	out := Render([]byte(src), Options{Width: 80, Dark: true})
	p := plain(out)
	for _, want := range []string{"╭", "╮", "╰", "╯", "│", "go", "x := 1"} {
		if !strings.Contains(p, want) {
			t.Errorf("framed code block missing %q\n---\n%s", want, p)
		}
	}
}

func TestRenderCodeBlockWideFallsBackToBar(t *testing.T) {
	long := strings.Repeat("x", 200)
	src := "```\n" + long + "\n```\n"
	p := plain(Render([]byte(src), Options{Width: 40}))
	if strings.Contains(p, "╭") {
		t.Errorf("wide code block should fall back to a bar, got frame:\n%s", p)
	}
	if !strings.Contains(p, "▎ "+long) {
		t.Errorf("wide code block missing accent bar fallback:\n%s", p)
	}
}

func TestRenderLinkOSC8(t *testing.T) {
	out := Render([]byte("[x](https://example.com/a)\n"), Options{Width: 80})
	if !strings.Contains(out, "\x1b]8;;https://example.com/a\x07") {
		t.Errorf("link was not wrapped in an OSC 8 hyperlink: %q", out)
	}
	if !strings.Contains(out, "\x1b]8;;\x07") {
		t.Errorf("OSC 8 hyperlink was not reset: %q", out)
	}
}

func TestRenderUnsafeLinkNotClickable(t *testing.T) {
	out := Render([]byte("[x](javascript:alert(1))\n"), Options{Width: 80})
	if strings.Contains(out, "\x1b]8;;") {
		t.Errorf("unsafe link must not become an OSC 8 hyperlink: %q", out)
	}
}

func TestRenderTaskListDropsBullet(t *testing.T) {
	p := plain(Render([]byte("- [x] done\n- [ ] todo\n"), Options{Width: 80}))
	if !strings.Contains(p, "✓ done") || !strings.Contains(p, "○ todo") {
		t.Fatalf("task glyphs missing:\n%s", p)
	}
	if strings.Contains(p, "• ✓") || strings.Contains(p, "• ○") {
		t.Errorf("task items should not also render a bullet:\n%s", p)
	}
}

func TestRenderCodeBlockExpandsTabs(t *testing.T) {
	p := Render([]byte("```go\nif x {\n\ty()\n}\n```\n"), Options{Width: 80})
	if strings.Contains(p, "\t") {
		t.Errorf("code block still contains a literal tab: %q", p)
	}
}
