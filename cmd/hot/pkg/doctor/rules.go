// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/pathmatch"
	"github.com/pelletier/go-toml/v2"
)

const ruleFileName = ".hot-doctor.toml"
const maxRuleFileBytes = 1 << 20

type ruleFile struct {
	Rules []ruleSpec `toml:"rule"`
}

type ruleSpec struct {
	Glob   string `toml:"glob"`
	Kind   string `toml:"kind"`
	Origin string `toml:"origin"`
}

type compiledRule struct {
	pattern *pathmatch.Pattern
	kind    string
	origin  string
}

// Classifier applies repo-local classification rules on top of the built-in
// extension/path heuristics. First matching rule wins.
type Classifier struct {
	rules []compiledRule
}

// Classify returns the file's kind and origin, applying custom rules after the
// defaults so a rule can override one or both fields.
func (c *Classifier) Classify(p string) (kind, origin string) {
	kind, origin = ClassifyPath(p)
	if c == nil {
		return kind, origin
	}
	for _, rule := range c.rules {
		if !rule.pattern.Match(p) {
			continue
		}
		if rule.kind != "" {
			kind = rule.kind
		}
		if rule.origin != "" {
			origin = rule.origin
		}
		break
	}
	return kind, origin
}

// Len returns the number of compiled rules.
func (c *Classifier) Len() int {
	if c == nil {
		return 0
	}
	return len(c.rules)
}

// LoadClassifier looks for .hot-doctor.toml in the worktree, then the git dir,
// then HEAD. A missing file is not an error; a malformed one is.
func LoadClassifier(ctx context.Context, repoPath string) (*Classifier, string, error) {
	worktree := ""
	if !git.IsBareRepository(ctx, repoPath) {
		// Commands pass the git dir (.git); for a standard worktree the parent
		// is the root. Linked worktrees fall back to hot-doctor.toml/HEAD.
		worktree = filepath.Dir(repoPath)
	}
	if worktree != "" {
		path := filepath.Join(worktree, ruleFileName)
		if data, ok, err := readRuleFile(path); err != nil {
			return nil, path, err
		} else if ok {
			return parseRules(data, path)
		}
	}
	local := filepath.Join(repoPath, "hot-doctor.toml")
	if data, ok, err := readRuleFile(local); err != nil {
		return nil, local, err
	} else if ok {
		return parseRules(data, local)
	}
	if data, ok := readHeadRuleFile(ctx, repoPath); ok {
		return parseRules(data, "HEAD:"+ruleFileName)
	}
	return nil, "", nil
}

func readRuleFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, true, err
	}
	if len(data) > maxRuleFileBytes {
		return nil, true, fmt.Errorf("%s is too large (max %d bytes)", path, maxRuleFileBytes)
	}
	return data, true, nil
}

func readHeadRuleFile(ctx context.Context, repoPath string) ([]byte, bool) {
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath, Stderr: io.Discard},
		"-c", "core.quotePath=false", "show", "HEAD:"+ruleFileName)
	if err != nil {
		return nil, false
	}
	data, readErr := io.ReadAll(io.LimitReader(r, maxRuleFileBytes+1))
	_ = r.Close()
	if readErr != nil || len(data) > maxRuleFileBytes {
		return nil, false
	}
	return data, true
}

func parseRules(data []byte, source string) (*Classifier, string, error) {
	var f ruleFile
	if err := toml.Unmarshal(data, &f); err != nil {
		return nil, source, fmt.Errorf("parse %s: %w", source, err)
	}
	c := &Classifier{}
	for _, spec := range f.Rules {
		glob := strings.TrimSpace(spec.Glob)
		if glob == "" {
			continue
		}
		if strings.HasSuffix(glob, "/") {
			glob += "**"
		}
		kind := normalizeKind(spec.Kind)
		origin := normalizeOrigin(spec.Origin)
		if kind == "" && origin == "" {
			continue
		}
		c.rules = append(c.rules, compiledRule{
			pattern: pathmatch.New(glob, pathmatch.SystemCase),
			kind:    kind,
			origin:  origin,
		})
	}
	return c, source, nil
}

var validKinds = map[string]bool{
	KindMedia: true, KindArchive: true, KindData: true, KindConfig: true,
	KindDocs: true, KindCode: true, KindBinary: true, KindModel: true,
	KindDisk: true, KindLog: true, KindUnknown: true,
}

var validOrigins = map[string]bool{
	OriginVendored: true, OriginGenerated: true, OriginNormal: true,
}

func normalizeKind(s string) string {
	k := strings.ToLower(strings.TrimSpace(s))
	if validKinds[k] {
		return k
	}
	return ""
}

func normalizeOrigin(s string) string {
	o := strings.ToLower(strings.TrimSpace(s))
	if validOrigins[o] {
		return o
	}
	return ""
}
