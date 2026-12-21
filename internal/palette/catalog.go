package palette

// catalog.go loads the embedded terminal theme catalog.

import (
	"bytes"
	"embed"
	"fmt"
	"log"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/pelletier/go-toml/v2"
)

//go:embed themes/*.toml
var themeAssets embed.FS

// themeTOML is one theme sheet; every slot is required.
type themeTOML struct {
	Label         string `toml:"label"`
	Background    string `toml:"background"`
	Foreground    string `toml:"foreground"`
	Cursor        string `toml:"cursor"`
	CursorAccent  string `toml:"cursorAccent"`
	Selection     string `toml:"selection"`
	Black         string `toml:"black"`
	Red           string `toml:"red"`
	Green         string `toml:"green"`
	Yellow        string `toml:"yellow"`
	Blue          string `toml:"blue"`
	Magenta       string `toml:"magenta"`
	Cyan          string `toml:"cyan"`
	White         string `toml:"white"`
	BrightBlack   string `toml:"brightBlack"`
	BrightRed     string `toml:"brightRed"`
	BrightGreen   string `toml:"brightGreen"`
	BrightYellow  string `toml:"brightYellow"`
	BrightBlue    string `toml:"brightBlue"`
	BrightMagenta string `toml:"brightMagenta"`
	BrightCyan    string `toml:"brightCyan"`
	BrightWhite   string `toml:"brightWhite"`
}

type themeCatalog struct {
	byName map[string]Theme
	names  []string
}

var (
	themeCatalogOnce sync.Once
	themeCatalogV    themeCatalog
)

// catalogData loads the embedded assets once.
func catalogData() themeCatalog {
	themeCatalogOnce.Do(func() {
		themeCatalogV = loadTerminalThemes()
	})
	return themeCatalogV
}

func loadTerminalThemes() themeCatalog {
	cat := themeCatalog{byName: map[string]Theme{}}
	entries, err := themeAssets.ReadDir("themes")
	if err != nil {
		log.Printf("serow: embedded theme dir unread: %v", err)
		return cat
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), path.Ext(e.Name()))
		if e.IsDir() || path.Ext(e.Name()) != ".toml" || name == "" {
			continue
		}
		body, err := themeAssets.ReadFile("themes/" + e.Name())
		if err != nil {
			log.Printf("serow: theme %s unread: %v", name, err)
			continue
		}
		th, err := parseThemeTOML(name, body)
		if err != nil {
			log.Printf("serow: theme %s dropped: %v", name, err)
			continue
		}
		cat.byName[name] = th
		cat.names = append(cat.names, name)
	}
	sort.Strings(cat.names)
	return cat
}

// parseThemeTOML decodes one theme and requires every slot.
func parseThemeTOML(name string, body []byte) (Theme, error) {
	// unknown fields reject the whole file
	var sheet themeTOML
	dec := toml.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sheet); err != nil {
		return Theme{}, err
	}
	const slots = 21
	hexes := [slots]*string{
		&sheet.Background, &sheet.Foreground, &sheet.Cursor, &sheet.CursorAccent, &sheet.Selection,
		&sheet.Black, &sheet.Red, &sheet.Green, &sheet.Yellow,
		&sheet.Blue, &sheet.Magenta, &sheet.Cyan, &sheet.White,
		&sheet.BrightBlack, &sheet.BrightRed, &sheet.BrightGreen, &sheet.BrightYellow,
		&sheet.BrightBlue, &sheet.BrightMagenta, &sheet.BrightCyan, &sheet.BrightWhite,
	}
	// only background and selection may carry an alpha tail
	rgbForms := [slots]string{}
	structure := [slots]bool{}
	for i, h := range hexes {
		rgbForms[i] = *h
		structure[i] = i == 0 || i == 4
		if structure[i] && len(*h) == 9 && (*h)[0] == '#' {
			rgbForms[i] = (*h)[:7]
		}
	}
	rgbs := make([]uint32, slots)
	for i, h := range rgbForms {
		v, err := parseThemeHex(name, h, i)
		if err != nil {
			return Theme{}, err
		}
		rgbs[i] = v
	}
	if strings.TrimSpace(sheet.Label) == "" {
		return Theme{}, fmt.Errorf("no label")
	}
	th := Theme{Name: name, Label: strings.TrimSpace(sheet.Label)}
	// the background's optional alpha makes the pane translucent
	if a, ok := parseThemeSlotAlpha(sheet.Background); ok {
		th.BG = style.RGBA(uint8(rgbs[0]>>16), uint8(rgbs[0]>>8), uint8(rgbs[0]), a)
	} else {
		th.BG = style.RGB(uint8(rgbs[0]>>16), uint8(rgbs[0]>>8), uint8(rgbs[0]))
	}
	th.FG = style.RGB(uint8(rgbs[1]>>16), uint8(rgbs[1]>>8), uint8(rgbs[1]))
	th.Cursor = style.RGBA(uint8(rgbs[2]>>16), uint8(rgbs[2]>>8), uint8(rgbs[2]), 0.45)
	// an explicit selection alpha is kept as authored
	if a, ok := parseThemeSlotAlpha(sheet.Selection); ok {
		th.Sel = style.RGBA(uint8(rgbs[4]>>16), uint8(rgbs[4]>>8), uint8(rgbs[4]), a)
		th.SelDeclared = true
	} else {
		th.Sel = style.RGBA(uint8(rgbs[4]>>16), uint8(rgbs[4]>>8), uint8(rgbs[4]), 0.35)
	}
	for i := range 16 {
		v := rgbs[5+i]
		th.ANSI[i] = style.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
	}
	return th, nil
}

// parseThemeSlotAlpha reads a #rrggbbaa slot's alpha tail.
func parseThemeSlotAlpha(s string) (float32, bool) {
	if len(s) != 9 || s[0] != '#' {
		return 0, false
	}
	aa, err := strconv.ParseUint(s[7:], 16, 8)
	if err != nil {
		return 0, false
	}
	return float32(aa) / 255.0, true
}

// parseThemeHex reads a #rrggbb value.
func parseThemeHex(name, s string, slot int) (uint32, error) {
	if len(s) != 7 || s[0] != '#' {
		return 0, fmt.Errorf("%s: slot %d: %q is not #rrggbb", name, slot, s)
	}
	var v uint32
	for _, c := range s[1:] {
		var d uint32
		switch {
		case c >= '0' && c <= '9':
			d = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint32(c-'A') + 10
		default:
			return 0, fmt.Errorf("%s: slot %d: %q is not a hex digit", name, slot, c)
		}
		v = v<<4 | d
	}
	return v, nil
}

// Names lists the embedded catalog names.
func Names() []string {
	return catalogData().names
}

// Known reports whether name names an embedded theme.
func Known(name string) bool {
	_, ok := catalogData().byName[name]
	return ok
}

// ByName resolves a theme name, falling back to default.
func ByName(name string) Theme {
	cat := catalogData()
	if th, ok := cat.byName[name]; ok {
		return th
	}
	return cat.byName["default"]
}
