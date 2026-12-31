// Package unicode handles parsing of Unicode data files for string width calculation
package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// UnicodeData contains all the parsed Unicode character properties
type UnicodeData struct {
	EastAsianWidth       map[rune]string // From EastAsianWidth.txt
	ExtendedPictographic map[rune]bool   // From emoji-data.txt (Extended_Pictographic property)
	EmojiPresentation    map[rune]bool   // From emoji-data.txt (Emoji_Presentation property)
	EmojiModifierBase    map[rune]bool   // From emoji-data.txt (Emoji_Modifier_Base property)
	VS16Eligible         map[rune]bool   // From emoji-variation-sequences.txt (base chars with valid FE0F sequence)
	RegionalIndicator    map[rune]bool   // From emoji-data.txt (Regional Indicator symbols, range 1F1E6..1F1FF)
	ControlChars         map[rune]bool   // From Go stdlib
	CombiningMarks       map[rune]bool   // From Go stdlib (Mn, Me only - Mc excluded for proper width)
	ZeroWidthChars       map[rune]bool   // Special zero-width characters
}

// property represents the properties of a character
type property uint8

// PropertyDefinition describes a single character property flag
type PropertyDefinition struct {
	Name    string
	Comment string
}

// PropertyDefinitions is the single source of truth for all character properties.
// The order matters - it defines the bit positions (via iota).
var PropertyDefinitions = []PropertyDefinition{
	{"Zero_Width", "Always 0 width, includes combining marks, control characters, non-printable, etc"},
	{"Wide", "Always 2 wide (East Asian Wide F/W, Emoji, Regional Indicator)"},
	{"East_Asian_Ambiguous", "Width depends on EastAsianWidth option"},
	{"VS16_Eligible", "Default width 1, but FE0F (VS16) requests emoji presentation (width 2)"},
	{"Emoji_Modifier_Base", "Emoji modifier base (UTS #51): a skin tone modifier widens the cluster"},
}

// these constants are used to build the property bitmap, internally.
// the external properties are above. Keep them in the same order!
const (
	// ZWSP, ZWJ, ZWNJ, etc.
	zero_Width property = 1 << iota
	// F, W (East Asian Wide), Emoji, Regional Indicator
	wide
	// A (East Asian Ambiguous)
	east_Asian_Ambiguous
	// Valid base for emoji variation sequence with VS16 (FE0F)
	vs16_Eligible
	// Emoji modifier base: a following skin tone modifier asks for the wide form
	emoji_Modifier_Base
)

// ParseUnicodeData downloads and parses all required Unicode data files
func ParseUnicodeData() (*UnicodeData, error) {
	data := &UnicodeData{
		EastAsianWidth:       make(map[rune]string),
		ExtendedPictographic: make(map[rune]bool),
		EmojiPresentation:    make(map[rune]bool),
		EmojiModifierBase:    make(map[rune]bool),
		VS16Eligible:         make(map[rune]bool),
		RegionalIndicator:    make(map[rune]bool),
		ControlChars:         make(map[rune]bool),
		CombiningMarks:       make(map[rune]bool),
		ZeroWidthChars:       make(map[rune]bool),
	}

	const unicodeVersion = "18.0.0"

	// Create data directory
	dataDir := filepath.Join("data", unicodeVersion)
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	eawFile := filepath.Join(dataDir, "EastAsianWidth.txt")
	if err := downloadFile(fmt.Sprintf("https://unicode.org/Public/%s/ucd/EastAsianWidth.txt", unicodeVersion), eawFile); err != nil {
		return nil, fmt.Errorf("failed to download EastAsianWidth.txt: %w", err)
	}
	if err := parseEastAsianWidth(eawFile, data); err != nil {
		return nil, fmt.Errorf("failed to parse EastAsianWidth.txt: %w", err)
	}

	emojiFile := filepath.Join(dataDir, "emoji-data.txt")
	if err := downloadFile(fmt.Sprintf("https://unicode.org/Public/%s/ucd/emoji/emoji-data.txt", unicodeVersion), emojiFile); err != nil {
		fmt.Printf("Warning: failed to download emoji-data.txt: %v\n", err)
		fmt.Println("Continuing with basic emoji detection from Go stdlib...")
	} else {
		if err := parseEmojiData(emojiFile, data); err != nil {
			fmt.Printf("Warning: failed to parse emoji-data.txt: %v\n", err)
			fmt.Println("Continuing with basic emoji detection from Go stdlib...")
		}
	}

	variationFile := filepath.Join(dataDir, "emoji-variation-sequences.txt")
	if err := downloadFile(fmt.Sprintf("https://unicode.org/Public/%s/ucd/emoji/emoji-variation-sequences.txt", unicodeVersion), variationFile); err != nil {
		return nil, fmt.Errorf("failed to download emoji-variation-sequences.txt: %w", err)
	}
	if err := parseEmojiVariationSequences(variationFile, data); err != nil {
		return nil, fmt.Errorf("failed to parse emoji-variation-sequences.txt: %w", err)
	}

	extractStdlibData(data)

	return data, nil
}

// downloadFile downloads a file from URL to local path
func downloadFile(url, filepath string) error {
	// Check if file already exists
	if _, err := os.Stat(filepath); err == nil {
		fmt.Printf("File %s already exists, skipping download\n", filepath)
		return nil
	}

	fmt.Printf("Downloading %s...\n", url)
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close() // nolint:errcheck // best-effort close

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status: %s", resp.Status)
	}

	out, err := os.Create(filepath)
	if err != nil {
		return err
	}
	defer out.Close() // nolint:errcheck // best-effort close

	_, err = io.Copy(out, resp.Body)
	if err != nil {
		return err
	}

	fmt.Printf("Downloaded %s\n", filepath)
	return nil
}

// parseEastAsianWidth parses the EastAsianWidth.txt file
func parseEastAsianWidth(filename string, data *UnicodeData) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close() // nolint:errcheck // best-effort close

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.Split(line, ";")
		if len(parts) < 2 {
			continue
		}

		rangeStr := strings.TrimSpace(parts[0])
		widthStr := strings.TrimSpace(parts[1])

		// Remove comments from width string
		if commentIndex := strings.Index(widthStr, "#"); commentIndex != -1 {
			widthStr = strings.TrimSpace(widthStr[:commentIndex])
		}

		// Parse range
		if strings.Contains(rangeStr, "..") {
			// Range of codepoints
			rangeParts := strings.Split(rangeStr, "..")
			if len(rangeParts) != 2 {
				continue
			}
			start, err1 := strconv.ParseInt(rangeParts[0], 16, 32)
			end, err2 := strconv.ParseInt(rangeParts[1], 16, 32)
			if err1 != nil || err2 != nil {
				continue
			}
			for r := rune(start); r <= rune(end); r++ {
				data.EastAsianWidth[r] = widthStr
			}
		} else {
			// Single codepoint
			codepoint, err := strconv.ParseInt(rangeStr, 16, 32)
			if err != nil {
				continue
			}
			data.EastAsianWidth[rune(codepoint)] = widthStr
		}
	}

	return scanner.Err()
}

// parseEmojiData parses the emoji-data.txt file for Extended_Pictographic and Emoji_Presentation
func parseEmojiData(filename string, data *UnicodeData) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close() // nolint:errcheck // best-effort close

	scanner := bufio.NewScanner(file)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse line format: <codepoint(s)> ; <property> # <comments>
		parts := strings.Split(line, ";")
		if len(parts) < 2 {
			continue
		}

		rangeStr := strings.TrimSpace(parts[0])
		propertyStr := strings.TrimSpace(parts[1])

		// Remove comments from property string
		if commentIndex := strings.Index(propertyStr, "#"); commentIndex != -1 {
			propertyStr = strings.TrimSpace(propertyStr[:commentIndex])
		}

		var r1, r2 rune

		// Parse range
		if strings.Contains(rangeStr, "..") {
			// Range of codepoints
			rangeParts := strings.Split(rangeStr, "..")
			if len(rangeParts) != 2 {
				continue
			}
			start, err1 := strconv.ParseInt(rangeParts[0], 16, 32)
			end, err2 := strconv.ParseInt(rangeParts[1], 16, 32)
			if err1 != nil || err2 != nil {
				continue
			}
			r1, r2 = rune(start), rune(end)
		} else {
			// Single codepoint
			codepoint, err := strconv.ParseInt(rangeStr, 16, 32)
			if err != nil {
				continue
			}
			r1, r2 = rune(codepoint), rune(codepoint)
		}

		// Skip characters below 0xFF (ASCII range is handled specially)
		if r2 < 0xFF {
			continue
		}

		// Check if this is a Regional Indicator character (range 1F1E6..1F1FF)
		// Regional Indicator characters can appear with any property, but we identify them by range
		const regionalIndicatorStart = 0x1F1E6
		const regionalIndicatorEnd = 0x1F1FF
		if r1 >= regionalIndicatorStart && r2 <= regionalIndicatorEnd {
			// Add all Regional Indicator characters to the RegionalIndicator map
			for r := r1; r <= r2; r++ {
				data.RegionalIndicator[r] = true
			}
			// Don't add them to ExtendedPictographic or EmojiPresentation maps
			continue
		}

		// We're only interested in Extended_Pictographic, Emoji_Presentation, and
		// Emoji_Modifier_Base for non-Regional Indicator characters.
		if propertyStr != "Extended_Pictographic" && propertyStr != "Emoji_Presentation" && propertyStr != "Emoji_Modifier_Base" {
			continue
		}

		// Add to the appropriate map
		for r := r1; r <= r2; r++ {
			switch propertyStr {
			case "Extended_Pictographic":
				data.ExtendedPictographic[r] = true
			case "Emoji_Presentation":
				data.EmojiPresentation[r] = true
			case "Emoji_Modifier_Base":
				data.EmojiModifierBase[r] = true
			}
		}
	}

	return scanner.Err()
}

// parseEmojiVariationSequences parses emoji-variation-sequences.txt and marks
// bases that have a valid emoji presentation sequence (base + FE0F).
//
// Any non-blank, non-comment line that does not match the expected
// "<base> <vs> ; <style> ; <comment>" grammar is treated as a fatal
// error: the upstream UCD format is stable, so a deviation indicates a
// corrupted or unexpected file and we must not silently emit a trie
// missing VS16-eligibility data.
func parseEmojiVariationSequences(filename string, data *UnicodeData) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close() // nolint:errcheck // best-effort close

	scanner := bufio.NewScanner(file)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.Split(line, ";")
		if len(parts) < 2 {
			return fmt.Errorf("%s:%d: expected at least two ';'-separated fields, got %q", filename, lineNum, line)
		}

		seq := strings.TrimSpace(parts[0])
		fields := strings.Fields(seq)
		if len(fields) != 2 {
			return fmt.Errorf("%s:%d: expected '<base> <vs>' in first field, got %q", filename, lineNum, seq)
		}

		base, err := strconv.ParseInt(fields[0], 16, 32)
		if err != nil {
			return fmt.Errorf("%s:%d: invalid base codepoint %q: %w", filename, lineNum, fields[0], err)
		}
		vs, err := strconv.ParseInt(fields[1], 16, 32)
		if err != nil {
			return fmt.Errorf("%s:%d: invalid variation selector codepoint %q: %w", filename, lineNum, fields[1], err)
		}

		// VS15 (FE0E) entries are valid data we intentionally ignore;
		// only VS16 (FE0F) bases affect width.
		if rune(vs) != 0xFE0F {
			continue
		}

		data.VS16Eligible[rune(base)] = true
	}

	return scanner.Err()
}

// extractStdlibData extracts character properties from Go's unicode package
func extractStdlibData(data *UnicodeData) {
	// Extract control characters
	// Skip 0x00-0x1F and 0x7F as they're handled by the fast path in width.go
	// Only add C1 controls (0x80-0x9F) which are multi-byte in UTF-8
	for r := rune(0x80); r <= 0x9F; r++ {
		data.ControlChars[r] = true // C1 controls
	}

	// Extract combining marks using range tables for efficiency
	// Mn: Nonspacing_Mark, Me: Enclosing_Mark
	// Note: Mc (Spacing Mark) characters are excluded so they get default width 1
	extractRunesFromRangeTable(unicode.Mn, data.CombiningMarks)
	extractRunesFromRangeTable(unicode.Me, data.CombiningMarks)

	// Cf (Other, format) is the official Unicode category for format characters
	// which are generally invisible and have zero width.
	extractRunesFromRangeTable(unicode.Cf, data.ZeroWidthChars)

	// Zl (Other, line separator) is the official Unicode category for line separator characters
	// which are generally invisible and have zero width.
	extractRunesFromRangeTable(unicode.Zl, data.ZeroWidthChars)

	// Zp (Other, paragraph separator) is the official Unicode category for paragraph separator characters
	// which are generally invisible and have zero width.
	extractRunesFromRangeTable(unicode.Zp, data.ZeroWidthChars)

	// Noncharacters (U+nFFFE and U+nFFFF)
	data.ZeroWidthChars[0xFFFE] = true
	data.ZeroWidthChars[0xFFFF] = true
}

// extractRunesFromRangeTable efficiently extracts all runes from a Unicode range table
func extractRunesFromRangeTable(table *unicode.RangeTable, target map[rune]bool) {
	// Iterate over 16-bit ranges
	for _, r16 := range table.R16 {
		for r := rune(r16.Lo); r <= rune(r16.Hi); r += rune(r16.Stride) {
			target[r] = true
		}
	}

	// Iterate over 32-bit ranges
	for _, r32 := range table.R32 {
		for r := rune(r32.Lo); r <= rune(r32.Hi); r += rune(r32.Stride) {
			target[r] = true
		}
	}
}

func buildPropertyBitmap(r rune, data *UnicodeData) property {
	var props property

	if data.CombiningMarks[r] {
		return zero_Width
	}
	if data.ControlChars[r] {
		return zero_Width
	}
	if data.ZeroWidthChars[r] {
		return zero_Width
	}

	// As a practical matter, we probably don't need separate properties for
	// Emoji and East Asian Wide, as I believe they lead to the same
	// result. I made this distinction for VS15 handling. However,
	// eventually I came to the conclusion that VS15 is a no-op for width
	// calculation. Keeping the distinction for now.

	// Check for Regional Indicator before emoji
	if data.RegionalIndicator[r] {
		props |= wide
	}

	if data.ExtendedPictographic[r] && data.EmojiPresentation[r] {
		props |= wide
	}

	if data.VS16Eligible[r] {
		props |= vs16_Eligible
	}

	if data.EmojiModifierBase[r] {
		props |= emoji_Modifier_Base
	}

	if eaw, exists := data.EastAsianWidth[r]; exists {
		switch eaw {
		case "F", "W":
			props |= wide
		case "A":
			props |= east_Asian_Ambiguous
			// H (Halfwidth), Na (Narrow), and N (Neutral) are not stored
			// as they all result in width 1 (default behavior)
		}
	}

	return props
}
