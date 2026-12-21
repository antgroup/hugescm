package settings

// vocab.go maps the stored config words to the selects' display strings
// and back.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/internal/config"
)

// systemWord maps the select label back to the empty config value.
func systemWord(family string) string {
	if family == "System default" {
		return ""
	}
	return family
}

// fontOptionsWith adds the config's current family when the platform
// list no longer carries it (an uninstalled or renamed face): the
// select must show the stored value, not a blank that silently rewrites
// it on the next click.
func fontOptionsWith(base []string, current string) []string {
	opts := base
	if current != "" && !slices.Contains(opts, current) {
		opts = append(opts, current)
	}
	return opts
}

// languageDisplay maps the stored word to the select's display value.
func languageDisplay(word string) string {
	switch word {
	case "en":
		return "English"
	case "zh-CN":
		return "简体中文"
	}
	return "System default"
}

// languageWord maps the select's display value back to the config word.
func languageWord(display string) string {
	switch display {
	case "English":
		return "en"
	case "简体中文":
		return "zh-CN"
	}
	return "auto"
}

// shellDisplay maps the config's empty shell to its "Default" handle.
func shellDisplay(shell string) string {
	if strings.TrimSpace(shell) == "" {
		return "Default ($SHELL)"
	}
	return strings.TrimSpace(shell)
}

// shellWord maps the handle back to the config's empty shell.
func shellWord(display string) string {
	if display == "Default ($SHELL)" {
		return ""
	}
	return strings.TrimSpace(display)
}

// cwdDisplay/cwdWord map the startup-dir vocabulary; a literal stays a
// config-file value the list carries when it is the current choice.
func cwdDisplay(word string) string {
	switch config.NormalizeCWDWord(word) {
	case "":
		return "Repository root"
	case "home":
		return "Home directory"
	case "inherit":
		return "Inherit launch dir"
	}
	return strings.TrimSpace(word)
}

func cwdWord(display string) string {
	switch display {
	case "Repository root":
		return ""
	case "Home directory":
		return "home"
	case "Inherit launch dir":
		return "inherit"
	}
	return strings.TrimSpace(display)
}

// cwdOptions is the two enum handles (plus the current literal, if any).
func cwdOptions(current string) []string {
	out := []string{"Repository root", "Home directory", "Inherit launch dir"}
	if d := cwdDisplay(current); d != "" && !slices.Contains(out, d) {
		out = append(out, d)
	}
	return out
}

// splitCWDDisplay maps the split_cwd policy to the select's words.
func splitCWDDisplay(word string) string {
	switch config.NormalizeSplitCWD(word) {
	case "initial":
		return "Starting directory"
	case "repo":
		return "Repository root"
	}
	return "Current directory"
}

// splitCWDOptions lists the split_cwd choices.
func splitCWDOptions() []string {
	return []string{"Current directory", "Starting directory", "Repository root"}
}

// splitCWDWord maps the option label back to the config word.
func splitCWDWord(display string) string {
	switch display {
	case "Starting directory":
		return "initial"
	case "Repository root":
		return "repo"
	}
	return ""
}

// boldColorDisplay maps the config's bold color to the select's words.
func boldColorDisplay(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "":
		return "Auto"
	case "bright":
		return "bright"
	}
	return "Custom"
}

// boldColorWord maps the select back to a config value; choosing Custom
// seeds a usable hex when the stored value is still Auto/bright.
func boldColorWord(display, current string) string {
	switch display {
	case "Auto":
		return ""
	case "bright":
		return "bright"
	}
	if config.IsHexColor(strings.TrimSpace(current)) {
		return strings.TrimSpace(current)
	}
	return "#FFCC00"
}

// scrollbackDisplay maps the config's cap to the preset list's words.
func scrollbackDisplay(n int) string {
	if n == 0 {
		return "Unlimited"
	}
	return strconv.Itoa(n)
}

// scrollbackWord maps the preset word back to the config value.
func scrollbackWord(display string) int {
	if display == "Unlimited" {
		return 0
	}
	n, err := strconv.Atoi(display)
	if err != nil {
		return config.DefaultScrollback
	}
	return config.ClampScrollback(n)
}

// scrollbackOptions lists the presets plus any custom value.
func scrollbackOptions(current int) []string {
	out := []string{"1000", "5000", "10000", "50000", "Unlimited"}
	if d := scrollbackDisplay(current); !slices.Contains(out, d) {
		out = append(out, d)
	}
	return out
}

// clipboardOptions lists the OSC 52 clipboard policies in kosca's order.
func clipboardOptions() []string {
	return []string{"Write only (default)", "Read only", "Read & write", "Off"}
}

// clipboardDisplay maps the stored policy word to its option label.
func clipboardDisplay(word string) string {
	switch config.NormalizeClipboardOSC52(word) {
	case config.OSC52Read:
		return "Read only"
	case config.OSC52RW:
		return "Read & write"
	case config.OSC52Off:
		return "Off"
	}
	return "Write only (default)"
}

// clipboardWord maps the option label back to the config word.
func clipboardWord(display string) string {
	switch display {
	case "Read only":
		return config.OSC52Read
	case "Read & write":
		return config.OSC52RW
	case "Off":
		return config.OSC52Off
	}
	return config.OSC52Write
}

// stepDecimals answers the printf precision a step implies.
func stepDecimals(step float64) int {
	if s := strconv.FormatFloat(step, 'f', -1, 64); strings.Contains(s, ".") {
		return len(s) - strings.IndexByte(s, '.') - 1
	}
	return 0
}
