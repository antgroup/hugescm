// Package i18n holds Crane's interface catalogs and the runtime language
// switch. English is the source language: T returns its key unchanged
// unless the active catalog carries a translation, so a missing entry
// degrades to English instead of a blank.
package i18n

import (
	"embed"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/antgroup/hugescm/modules/locale"
	"github.com/egoist/mygo/ui"
	"github.com/pelletier/go-toml/v2"
)

//go:embed catalogs/*.toml
var catalogFS embed.FS

// table is one loaded catalog: English source -> localized text.
type table struct {
	messages map[string]string
}

// active is the current catalog; nil means English (the source itself).
var active atomic.Pointer[table]

// language is the resolved tag the catalog was loaded for ("en" when nil).
var language atomic.Value

func init() { language.Store("en") }

// Language returns the active interface language.
func Language() string {
	if v, ok := language.Load().(string); ok {
		return v
	}
	return "en"
}

// SystemLanguage resolves "auto" through the platform locale: Chinese
// (any script) is zh-CN, everything else English.
func SystemLanguage() string {
	tag, err := locale.Detect()
	if err != nil {
		return "en"
	}
	base, _ := tag.Base()
	if base.String() == "zh" {
		return "zh-CN"
	}
	return "en"
}

// Resolve maps a config word to a supported language tag.
func Resolve(word string) string {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "", "auto", "system":
		return SystemLanguage()
	case "zh", "zh-cn", "zh-hans", "zh-sg", "chinese":
		return "zh-CN"
	case "en", "en-us", "en-gb", "english":
		return "en"
	}
	return SystemLanguage()
}

// SetLanguage installs a catalog by config word (auto/en/zh-CN) and
// reports the resolved tag. A load failure leaves English active.
func SetLanguage(word string) string {
	return SetTag(Resolve(word))
}

// SetTag installs a catalog by tag.
func SetTag(tag string) string {
	if tag != "zh-CN" {
		active.Store(nil)
		language.Store("en")
		return "en"
	}
	t, err := load("zh-CN")
	if err != nil {
		active.Store(nil)
		language.Store("en")
		return "en"
	}
	active.Store(t)
	language.Store("zh-CN")
	return "zh-CN"
}

// load reads one embedded catalog.
func load(tag string) (*table, error) {
	body, err := catalogFS.ReadFile("catalogs/" + tag + ".toml")
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := toml.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	return &table{messages: m}, nil
}

// T translates one English source string.
func T(s string) string {
	t := active.Load()
	if t == nil {
		return s
	}
	if v, ok := t.messages[s]; ok {
		return v
	}
	return s
}

// Has reports whether the active catalog carries a translation.
func Has(s string) bool {
	t := active.Load()
	if t == nil {
		return false
	}
	_, ok := t.messages[s]
	return ok
}

// Ts translates a slice, keeping order (select options, menu entries).
func Ts(list []string) []string {
	t := active.Load()
	if t == nil {
		return list
	}
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = T(s)
	}
	return out
}

// Text is ui.Text with its string translated.
func Text(c *ui.Context, s string) ui.Element { return ui.Text(c, T(s)) }

// Textf is ui.Textf with its format translated.
func Textf(c *ui.Context, format string, args ...any) ui.Element {
	return ui.Textf(c, T(format), args...)
}

// Sprintf translates a format string, then formats it. Catalogs may use
// indexed verbs (%[1]s) to move arguments into the language's order.
func Sprintf(format string, args ...any) string {
	return fmt.Sprintf(T(format), args...)
}

// Size reports how many entries the active catalog carries (tests and
// diagnostics).
func Size() int {
	t := active.Load()
	if t == nil {
		return 0
	}
	return len(t.messages)
}
