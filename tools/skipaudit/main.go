// Command skipaudit summarizes the skips of a `go test -json` run by
// class, so a green suite still shows what it did not run: environment
// probes that found nothing, opt-in tiers, premises a test found unmet,
// and known gaps whose contracts are disabled.
//
// It reads the JSON stream from the files named on the command line, or
// from stdin, and exits non-zero when a skip message belongs to no
// class: a new skip must be classified rather than accumulate silently.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

// The classes a skip can fall into. Environment and tier skips are the
// expected background; conditional skips are premises the test found
// false on this run; gap skips are contracts disabled behind a known
// bug and must be tracked down to zero.
const (
	classEnv         = "env"
	classTier        = "tier"
	classConditional = "conditional"
	classGap         = "gap"
	classUnknown     = "unclassified"
)

// classRules are read in order; the first needle a reason contains
// decides its class. The gap rule leads so a known issue never hides
// behind a word like "short"; the conditional rules come before the
// broad environment ones.
var classRules = []struct {
	class   string
	needles []string
}{
	{classGap, []string{
		"known issue",
	}},
	{classTier, []string{
		"png capture",
		"stress tier",
		"vt-verify tier",
		"-short",
		"SEROW_GOLDEN",
		"not a gate here",
		"not testable",
		"short",
	}},
	{classConditional, []string{
		"the shell could not start here",
		"the shell never spawned",
		"the shell never reported its cwd",
		"the kernel winsize never reported",
		"the canvas is not on screen",
		"the wide cell scrolled into history",
		"the pane scrolled",
		"a race pushed the pane",
		"tall placement anchors above the viewport",
		"the font jump did not move",
		"the repository watcher did not deliver",
		"the temp dir sits inside a repository",
		"the Insert pair and plain Ctrl chords",
	}},
	{classEnv, []string{
		"not installed",
		"unavailable",
		"not found",
		"no shell",
		"no /bin/sh",
		"/bin/sh",
		"POSIX",
		"surface",
		"setsid",
		"python3",
		"go tool",
		"gopls",
		"ripgrep",
		"git",
		"cgroup",
		"/dev/shm",
		"symlink",
		"windows",
		"Windows",
		"platform",
		"home dir",
		"hostname",
		"/proc",
		"Linux contract",
		"keyring",
		"credential",
		"SSH config",
		"corpus",
		"fixture",
		"blob.png",
		"glibc parity",
		"hand-written ASCII",
		"alternate theme",
		"no process reading",
		"pwsh",
		"start pty",
		"second shell",
		"sleep",
	}},
}

func classify(reason string) string {
	for _, rule := range classRules {
		for _, needle := range rule.needles {
			if strings.Contains(reason, needle) {
				return rule.class
			}
		}
	}
	return classUnknown
}

// event is one line of `go test -json`.
type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// skip is one classified skip.
type skip struct {
	Package string
	Test    string
	Reason  string
	Class   string
}

// reasonPattern finds the message t.Skip prefixes with its call site.
var reasonPattern = regexp.MustCompile(`[\w./\\-]*_test\.go:\d+: (.*)$`)

// audit reads a test2json stream and returns its classified skips.
func audit(r io.Reader) ([]skip, error) {
	dec := json.NewDecoder(r)
	reasons := map[string]string{}
	var skips []skip
	for {
		var ev event
		if err := dec.Decode(&ev); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		key := ev.Package + "\x00" + ev.Test
		switch ev.Action {
		case "output":
			if m := reasonPattern.FindStringSubmatch(strings.TrimRight(ev.Output, "\n")); m != nil {
				reasons[key] = m[1]
			}
		case "skip":
			// A package with no test files reports a package-level skip
			// with no test and no t.Skip message; it is not a skip to
			// classify.
			if ev.Test == "" {
				continue
			}
			reason := reasons[key]
			skips = append(skips, skip{
				Package: ev.Package,
				Test:    ev.Test,
				Reason:  reason,
				Class:   classify(reason),
			})
		}
	}
	return skips, nil
}

func main() {
	maxGap := flag.Int("max-gap", -1, "fail when more gap skips than this (disabled when negative)")
	flag.Usage = func() {
		_, _ = fmt.Fprintf(flag.CommandLine.Output(), "usage: skipaudit [-max-gap N] [test.json ...]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	var in io.Reader = os.Stdin
	if flag.NArg() > 0 {
		readers := make([]io.Reader, 0, flag.NArg())
		for _, name := range flag.Args() {
			f, err := os.Open(name)
			if err != nil {
				fmt.Fprintf(os.Stderr, "skipaudit: %v\n", err)
				os.Exit(2)
			}
			defer f.Close() //nolint:errcheck // read-only input closes at exit
			readers = append(readers, f)
		}
		in = io.MultiReader(readers...)
	}

	skips, err := audit(in)
	if err != nil {
		fmt.Fprintf(os.Stderr, "skipaudit: %v\n", err)
		os.Exit(2)
	}
	os.Exit(report(os.Stdout, skips, *maxGap))
}

// report prints the classes and their skips, and decides the exit code:
// an unclassified skip always fails, and so does passing max-gap.
func report(w io.Writer, skips []skip, maxGap int) int {
	sort.Slice(skips, func(i, j int) bool {
		if skips[i].Class != skips[j].Class {
			return skips[i].Class < skips[j].Class
		}
		if skips[i].Package != skips[j].Package {
			return skips[i].Package < skips[j].Package
		}
		return skips[i].Test < skips[j].Test
	})

	counts := map[string]int{}
	for _, s := range skips {
		counts[s.Class]++
	}
	_, _ = fmt.Fprintf(w, "skip audit: %d skipped\n", len(skips))
	for _, class := range []string{classEnv, classTier, classConditional, classGap, classUnknown} {
		_, _ = fmt.Fprintf(w, "  %-13s %d\n", class, counts[class])
	}
	for _, s := range skips {
		if s.Class == classGap || s.Class == classUnknown {
			_, _ = fmt.Fprintf(w, "%s skip: %s %s — %s\n", s.Class, s.Package, s.Test, s.Reason)
		}
	}

	status := 0
	if counts[classUnknown] > 0 {
		_, _ = fmt.Fprintf(w, "skipaudit: %d unclassified skip(s); add a class to classRules\n", counts[classUnknown])
		status = 1
	}
	if maxGap >= 0 && counts[classGap] > maxGap {
		_, _ = fmt.Fprintf(w, "skipaudit: %d gap skip(s), more than the %d allowed\n", counts[classGap], maxGap)
		status = 1
	}
	return status
}
