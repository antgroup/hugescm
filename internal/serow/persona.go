package serow

// persona.go maps a terminal's live foreground identity onto its chrome:
// the tab tile's icon/colors and the pane header's glyph, name and
// directory. The shapes and colors are kosca's persona model.

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
)

// persona is a pane's display identity. Zero colors fall back to the shell
// rung (the dark tile and green glyph) or the chrome's own muted ink.
type persona struct {
	icon  string
	label string
	bg    s.Color // tab tile fill
	fg    s.Color // tab tile glyph
	ink   s.Color // pane header glyph
}

// personaSnapshot is one pane's foreground identity at the last beat.
type personaSnapshot struct {
	Program    string
	Agent      string
	Runtime    string
	Dir        string
	ProcessDir string
	Idle       bool
	Exited     bool
	Available  bool
}

// agentPersonas maps detected coding agents onto brand glyphs; agents
// outside the table fall back to the bot glyph.
var agentPersonas = map[string]persona{
	"claude":       {icon: "claude", label: "Claude Code", bg: s.Hex("#d97757"), fg: s.Hex("#ffffff"), ink: s.Hex("#d97757")},
	"codex":        {icon: "codex", label: "Codex", bg: s.Hex("#f7f7f7"), fg: s.Hex("#1a1a1a"), ink: s.Hex("#10a37f")},
	"gemini":       {icon: "gemini", label: "Gemini", bg: s.Hex("#3186ff"), fg: s.Hex("#ffffff"), ink: s.Hex("#3186ff")},
	"copilot":      {icon: "copilot", label: "Copilot", bg: s.Hex("#24292f"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
	"cursor":       {icon: "cursor", label: "Cursor", bg: s.Hex("#111111"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
	"cursor-agent": {icon: "cursor", label: "Cursor", bg: s.Hex("#111111"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
	"opencode":     {icon: "opencode", label: "OpenCode", bg: s.Hex("#111111"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
	"amp":          {icon: "amp", label: "Amp", bg: s.Hex("#f34e3f"), fg: s.Hex("#ffffff"), ink: s.Hex("#f34e3f")},
	"qwen":         {icon: "qwen", label: "Qwen", bg: s.Hex("#6f5ef2"), fg: s.Hex("#ffffff"), ink: s.Hex("#6f5ef2")},
	"kimi":         {icon: "kimi", label: "Kimi", bg: s.Hex("#1f6feb"), fg: s.Hex("#ffffff"), ink: s.Hex("#1f6feb")},
	"cline":        {icon: "cline", label: "Cline", bg: s.Hex("#4b5563"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
	"pi":           {icon: "pi", label: "Pi", bg: s.Hex("#111111"), fg: s.Hex("#ffffff"), ink: s.Hex("#8b949e")},
}

// programPersonas maps foreground programs onto glyphs; aliases (vi→vim,
// ssh→globe) share the canonical entry.
var programPersonas = map[string]persona{
	"node":    {icon: "node", label: "Node", bg: s.Hex("#5fa04e"), fg: s.Hex("#ffffff")},
	"bun":     {icon: "bun", label: "Bun", bg: s.Hex("#fbf0df"), fg: s.Hex("#3b2a20")},
	"deno":    {icon: "deno", label: "Deno", bg: s.Hex("#1b1b1b"), fg: s.Hex("#ffffff")},
	"python":  {icon: "python", label: "Python", bg: s.Hex("#3776ab"), fg: s.Hex("#ffd43b")},
	"python3": {icon: "python", label: "Python", bg: s.Hex("#3776ab"), fg: s.Hex("#ffd43b")},
	"vim":     {icon: "vim", label: "Vim", bg: s.Hex("#019733"), fg: s.Hex("#ffffff")},
	"vi":      {icon: "vim", label: "Vim", bg: s.Hex("#019733"), fg: s.Hex("#ffffff")},
	"view":    {icon: "vim", label: "Vim", bg: s.Hex("#019733"), fg: s.Hex("#ffffff")},
	"nvim":    {icon: "neovim", label: "Neovim", bg: s.Hex("#2b7a3d"), fg: s.Hex("#ffffff")},
	"git":     {icon: "git", label: "Git", bg: s.Hex("#f05032"), fg: s.Hex("#ffffff")},
	"docker":  {icon: "docker", label: "Docker", bg: s.Hex("#2496ed"), fg: s.Hex("#ffffff")},
	"ssh":     {icon: "globe", label: "SSH"},
	"mosh":    {icon: "globe", label: "Mosh"},
	"top":     {icon: "cpu", label: "Top"},
	"htop":    {icon: "cpu", label: "Htop"},
	"btop":    {icon: "cpu", label: "Btop"},
	"lazygit": {icon: "branch", label: "Lazygit"},
	"tig":     {icon: "branch", label: "Tig"},
	"man":     {icon: "terminal-file", label: "Man"},
	"less":    {icon: "terminal-file", label: "Less"},
}

// shellNames are the shells a pane stays on the shell glyph for.
var shellNames = map[string]bool{
	"bash": true, "zsh": true, "fish": true, "sh": true,
	"dash": true, "nu": true, "pwsh": true,
	"ksh": true, "csh": true, "tcsh": true,
}

// personaFor resolves Agent → Program → Runtime → shell; idle or
// unavailable panes stay on the shell glyph.
func personaFor(s personaSnapshot) persona {
	program := normalizeName(s.Program)
	if s.Idle || !s.Available {
		return shellPersona(program)
	}
	if agent := normalizeName(s.Agent); agent != "" {
		if p, ok := agentPersonas[agent]; ok {
			return p
		}
		return persona{icon: "bot", label: agent}
	}
	if p, ok := programPersonas[program]; ok {
		return p
	}
	if shellNames[program] {
		return persona{icon: termTabGlyph(program), label: program}
	}
	runtime := normalizeName(s.Runtime)
	if p, ok := programPersonas[runtime]; ok {
		return p
	}
	if program != "" {
		return persona{icon: "terminal", label: program}
	}
	if runtime != "" {
		return persona{icon: "terminal", label: runtime}
	}
	return persona{icon: "terminal"}
}

// shellPersona keeps a shell pane on its shell glyph, labelled by name.
func shellPersona(program string) persona {
	if program == "" {
		return persona{icon: "terminal"}
	}
	return persona{icon: termTabGlyph(program), label: program}
}

// personaInk is the pane-header glyph color: the brand ink when the
// persona carries one, the chrome's own muted ink otherwise.
func personaInk(per persona, fallback s.Color) s.Color {
	if per.ink.A == 0 {
		return fallback
	}
	return per.ink
}

// normalizeName lowercases, takes the basename on either separator and
// strips .exe.
func normalizeName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	s = filepath.Base(strings.ReplaceAll(s, `\`, "/"))
	return strings.TrimSuffix(s, ".exe")
}
