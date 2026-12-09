// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package replay

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	scopeHeads uint32 = 1 << iota
	scopeTags
	scopeReview
	scopeNotes
	scopeOriginal
	scopeTransient
	scopeStash
	scopeOther
)

// RefScope selects which reference classes a rewrite is allowed to update.
// The zero value means heads,tags.
type RefScope struct {
	mask     uint32
	allLocal bool
	raw      string
}

var (
	// RefScopeHeadsTags is the safe default: branch and tag history only.
	RefScopeHeadsTags = RefScope{mask: scopeHeads | scopeTags, raw: "heads,tags"}
	// RefScopeAllLocal preserves the old behaviour: every non-remote ref,
	// including notes, pull refs, stash and refs/original.
	RefScopeAllLocal = RefScope{allLocal: true, raw: "all-local"}
)

// ParseRefScope parses the CLI --refs value. It accepts a comma/plus/space
// separated class list, or all-local.
func ParseRefScope(s string) (RefScope, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return RefScopeHeadsTags, nil
	}
	lower := strings.ToLower(raw)
	if lower == "all-local" || lower == "all" {
		return RefScopeAllLocal, nil
	}
	scope := RefScope{raw: lower}
	for _, token := range strings.FieldsFunc(lower, func(r rune) bool {
		return r == ',' || r == '+' || unicode.IsSpace(r)
	}) {
		switch token {
		case "heads", "branches":
			scope.mask |= scopeHeads
		case "tags":
			scope.mask |= scopeTags
		case "review", "reviews", "pull", "pulls", "merge-requests", "changes":
			scope.mask |= scopeReview
		case "notes":
			scope.mask |= scopeNotes
		case "original":
			scope.mask |= scopeOriginal
		case "transient", "bisect", "rewritten", "worktree":
			scope.mask |= scopeTransient
		case "stash":
			scope.mask |= scopeStash
		case "other":
			scope.mask |= scopeOther
		case "all-local", "all":
			return RefScopeAllLocal, nil
		case "remotes", "remote", "replace":
			return RefScope{}, fmt.Errorf("ref class %q is not rewritable", token)
		default:
			return RefScope{}, fmt.Errorf("unknown ref class %q (want heads,tags,review,notes,original,transient,stash,other,all-local)", token)
		}
	}
	if scope.mask == 0 {
		return RefScope{}, fmt.Errorf("empty ref scope %q", s)
	}
	return scope, nil
}

// String returns the scope's CLI form.
func (s RefScope) String() string {
	if s.raw != "" {
		return s.raw
	}
	if s.allLocal {
		return "all-local"
	}
	return "heads,tags"
}

// Includes reports whether a reference class is updated by this scope.
// refs/replace is never rewritten; it changes object traversal semantics.
func (s RefScope) Includes(class RefClass) bool {
	if class == RefClassReplace {
		return false
	}
	if s.allLocal {
		return class != RefClassRemotes
	}
	mask := s.mask
	if mask == 0 {
		mask = scopeHeads | scopeTags
	}
	return mask&classBit(class) != 0
}

func classBit(class RefClass) uint32 {
	switch class {
	case RefClassHeads:
		return scopeHeads
	case RefClassTags:
		return scopeTags
	case RefClassReview:
		return scopeReview
	case RefClassNotes:
		return scopeNotes
	case RefClassOriginal:
		return scopeOriginal
	case RefClassTransient:
		return scopeTransient
	case RefClassStash:
		return scopeStash
	case RefClassOther:
		return scopeOther
	default:
		return 0
	}
}
