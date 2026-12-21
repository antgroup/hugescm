// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package search runs workspace text searches through ripgrep and
// rewrites literal matches in a file. The worktree is the source of
// truth: ripgrep reads the disk, honoring .gitignore and skipping hidden
// and binary files as it does by default.
package search

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// ErrNotInstalled reports that ripgrep could not be found.
var ErrNotInstalled = errors.New("ripgrep (rg) is not installed")

// DefaultMaxHits is the hit ceiling one search collects before it stops
// the scan; the UI caps what it draws below this.
const DefaultMaxHits = 2000

// Span is a byte range of a match inside Hit.Text.
type Span struct{ Start, End int }

// Hit is one matched line, in editor coordinates: a zero-based line and
// a byte column of the first match. Text is the line without its
// trailing newline; Spans index into Text.
type Hit struct {
	Path       string
	Line       int
	Col        int
	Text       string
	Submatches []Span
}

// Ready reports whether ripgrep can be found, with a human sentence and
// an install hint when it cannot.
func Ready() (note, hint string, ok bool) {
	if _, found := resolve(); !found {
		return "ripgrep (rg) is not installed",
			"Install it with: brew install ripgrep / apt install ripgrep / winget install BurntSushi.ripgrep.MSVC",
			false
	}
	return "", "", true
}

// resolve finds the rg binary. A GUI app often lacks the shell's PATH,
// so the usual install locations are tried after it.
func resolve() (string, bool) {
	if p, err := exec.LookPath("rg"); err == nil {
		return p, true
	}
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".cargo", "bin"), filepath.Join(home, ".local", "bin"))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	if runtime.GOOS == "windows" {
		if app := os.Getenv("LOCALAPPDATA"); app != "" {
			dirs = append(dirs, filepath.Join(app, "Microsoft", "WinGet", "Links"))
		}
		if app := os.Getenv("ProgramData"); app != "" {
			dirs = append(dirs, filepath.Join(app, "chocolatey", "bin"))
		}
	}
	name := "rg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, dir := range dirs {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p, true
		}
	}
	return "", false
}

// MatchOptions is the query grammar Search and Replace share. The zero
// value is the historical rule: a smart-case literal (case-insensitive
// unless the query holds an uppercase rune).
type MatchOptions struct {
	CaseSensitive bool // force case sensitivity; false keeps smart case
	WholeWord     bool // matches must sit on word boundaries
	Regex         bool // the query is an RE2 pattern, not a literal
}

// Options narrow one search: the hit ceiling, ripgrep globs and the
// query grammar. Include and Exclude are comma-separated; empty means no
// filter.
type Options struct {
	Max     int
	Include string
	Exclude string
	Match   MatchOptions
}

// Search runs a literal, smart-case search under root and returns at
// most limit hits, ordered by path, line and column. capped reports that
// the scan stopped at the cap. A canceled context returns its error.
func Search(ctx context.Context, root, query string, limit int) ([]Hit, bool, error) {
	return SearchWith(ctx, root, query, Options{Max: limit})
}

// SearchWith is Search with glob filters.
func SearchWith(ctx context.Context, root, query string, opt Options) ([]Hit, bool, error) {
	if strings.TrimSpace(query) == "" {
		return nil, false, nil
	}
	limit := opt.Max
	if limit <= 0 {
		limit = DefaultMaxHits
	}
	rg, found := resolve()
	if !found {
		return nil, false, ErrNotInstalled
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, rg, rgArgs(query, opt)...)
	cmd.Dir = root
	// A killed rg can leave its children holding the pipe; the delay
	// turns that into an error instead of a hang.
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}
	hits, capped, scanErr := readRGMatches(out, limit, cancel)
	waitErr := cmd.Wait()
	if capped {
		sortHits(hits)
		return hits, true, nil
	}
	if err := rgResultError(ctx, waitErr, scanErr, stderr.String()); err != nil {
		return nil, false, err
	}
	sortHits(hits)
	return hits, false, nil
}

// rgArgs builds ripgrep's argument list for one search.
func rgArgs(query string, opt Options) []string {
	args := []string{"--json", "--no-config", "--color=never"}
	// Case sensitivity is Replace's rule, spelled out, so the writer can
	// never act on a different set: the toggles first, then the query's
	// own uppercase literals (smart case).
	if opt.Match.CaseSensitive || CaseSensitiveFor(query, opt.Match.Regex) {
		args = append(args, "--case-sensitive")
	} else {
		args = append(args, "--ignore-case")
	}
	if !opt.Match.Regex {
		args = append(args, "--fixed-strings")
	}
	if opt.Match.WholeWord {
		args = append(args, "--word-regexp")
	}
	for _, g := range ParseGlobs(opt.Include) {
		args = append(args, "-g", g)
	}
	for _, g := range ParseGlobs(opt.Exclude) {
		args = append(args, "-g", "!"+g)
	}
	args = append(args, "--", query, ".")
	return args
}

// readRGMatches consumes ripgrep's JSON stream up to the hit limit.
func readRGMatches(out io.Reader, limit int, cancel context.CancelFunc) (hits []Hit, capped bool, scanErr error) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		h, ok := parseMatch(sc.Bytes())
		if !ok {
			continue
		}
		hits = append(hits, h)
		if len(hits) >= limit {
			capped = true
			cancel() // stop the scan; the wait below is expected to fail
			break
		}
	}
	return hits, capped, sc.Err()
}

// rgResultError folds the context, wait and scan errors into one result.
func rgResultError(ctx context.Context, waitErr, scanErr error, stderr string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if waitErr != nil {
		// rg exits 1 when nothing matched; that is an answer, not a fail.
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = waitErr.Error()
		}
		return fmt.Errorf("ripgrep: %s", firstLine(msg))
	}
	return scanErr
}

// rgMessage is one line of rg's --json stream; only matches are read.
type rgMessage struct {
	Type string `json:"type"`
	Data struct {
		Path struct {
			Text string `json:"text"`
		} `json:"path"`
		Lines struct {
			Text string `json:"text"`
		} `json:"lines"`
		LineNumber *int `json:"line_number"`
		Submatches []struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"submatches"`
	} `json:"data"`
}

// parseMatch decodes one --json message into a hit, false for the
// begin/end/summary records and context lines.
func parseMatch(line []byte) (Hit, bool) {
	var msg rgMessage
	if err := json.Unmarshal(line, &msg); err != nil || msg.Type != "match" {
		return Hit{}, false
	}
	if msg.Data.LineNumber == nil || len(msg.Data.Submatches) == 0 {
		return Hit{}, false
	}
	path := filepath.ToSlash(msg.Data.Path.Text)
	path = strings.TrimPrefix(path, "./")
	text := strings.TrimSuffix(msg.Data.Lines.Text, "\n")
	text = strings.TrimSuffix(text, "\r")
	spans := make([]Span, 0, len(msg.Data.Submatches))
	for _, s := range msg.Data.Submatches {
		// A zero-width match is not a visible span; Replace skips it too,
		// so the two stay in step.
		if s.End <= s.Start || s.End > len(text) {
			continue
		}
		spans = append(spans, Span{Start: s.Start, End: s.End})
	}
	if len(spans) == 0 {
		return Hit{}, false
	}
	return Hit{
		Path: path, Line: *msg.Data.LineNumber - 1, Col: spans[0].Start,
		Text: text, Submatches: spans,
	}, true
}

// sortHits orders the scan by path, line and column.
func sortHits(hits []Hit) {
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Path != hits[j].Path {
			return hits[i].Path < hits[j].Path
		}
		if hits[i].Line != hits[j].Line {
			return hits[i].Line < hits[j].Line
		}
		return hits[i].Col < hits[j].Col
	})
}

// firstLine keeps a process error to one line for the UI.
func firstLine(s string) string {
	if before, _, ok := strings.Cut(s, "\n"); ok {
		return before
	}
	return s
}
