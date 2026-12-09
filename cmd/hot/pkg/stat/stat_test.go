package stat

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCheckEmail(t *testing.T) {
	ss := []string{
		// valid
		"test@example.com",
		"john.doe@sub.domain.co.uk",
		"user+tag@gmail.com",
		"user_123@my-website.io",
		"a@b.co",
		"no-reply@this-domain-does-not-exist.com",

		// invalid
		"plainaddress",
		"@missing-local-part.com",
		"user@.com",                 // start dot
		"user@domain-.com",          // domain end '-'
		"user@domain.c",             // TLD short
		"user@domain..com",          // dot/dot
		" leading.space@domain.com", // leading space
	}
	for _, s := range ss {
		if emailRegex.MatchString(s) {
			fmt.Fprintf(os.Stderr, "valid: %s\n", s)
			continue
		}
		fmt.Fprintf(os.Stderr, "invalid: %s\n", s)
	}
}

func TestSafePassword(t *testing.T) {
	ss := []string{
		"1", "hellow222", "jkac",
	}
	for _, s := range ss {
		fmt.Fprintf(os.Stderr, "%s\n", safePassword(s))
	}
}

func TestListConfig(t *testing.T) {
	vals, err := listConfig(t.Context(), "/tmp/jack")
	if err != nil {
		return
	}
	for k, v := range vals {
		fmt.Fprintf(os.Stderr, "%s = %s\n", k, v)
	}
	snap := &repoSnapshot{}
	collectRemote(vals, snap)
	for _, it := range snap.Remote {
		fmt.Fprintf(os.Stderr, "remote: %s = %s\n", it.Label, it.Value)
	}
}

func TestTruncateName(t *testing.T) {
	sss := []string{
		"cmd/hot/pkg/size/render.go",
		"Understand that enabling this registry setting will only affect applications that have been",
		"",
		"ProjectContractChargingPeriodProjectAccountReferenceVMFactoryBuilderStrategyDevOptsClassV2.md",
		"HasThisTypePatternTriedToSneakInSomeGenericOrParameterizedTypePatternMatchingStuffAnywhereVisitor",
		"doc/org.aspectj/aspectjweaver/1.8.10/org/aspectj/weaver/patterns/HasThisTypePatternTriedToSneakInSomeGenericOrParameterizedTypePatternMatchingStuffAnywhereVisitor.html",
		"doc/org.aspectj/aspectjweaver/1.8.10/org/aspectj/weaver/patterns/HasThisTypePatternTriedToSneakInSomeGenericOrParameterizedTypePatternMatching/StuffAnywhereVisitor.html",
	}
	for _, s := range sss {
		fmt.Fprintf(os.Stderr, "%s\n", truncatePath(s, 80))
	}
}

func TestGovernanceHealthScore(t *testing.T) {
	base, _, _ := healthScore(&repoSnapshot{})
	nonHistory := make([]string, 101)
	for i := range nonHistory {
		nonHistory[i] = fmt.Sprintf("refs/pull/%d/head", i+1)
	}
	snap := &repoSnapshot{Governance: &GovernanceSummary{
		Total:          1000,
		ReplaceRefs:    []string{"refs/replace/x"},
		KeepPacks:      []string{"pack-x.keep"},
		NonHistoryRefs: nonHistory,
	}}
	score, grade, _ := healthScore(snap)
	if score != base-25 {
		t.Fatalf("score = %d, want %d", score, base-25)
	}
	if grade != "GOOD" {
		t.Fatalf("grade = %s, want GOOD", grade)
	}
	tags := healthTags(snap)
	for _, want := range []string{"refs/replace", ".keep", "non-history refs"} {
		found := false
		for _, tag := range tags {
			if strings.Contains(tag, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("tags = %v, missing %q", tags, want)
		}
	}
}

// A handful of refs/pull/* refs is normal for a mirror and must not cost
// points or show up as a warning tag.
func TestGovernanceHealthScoreSmallMirror(t *testing.T) {
	base, _, _ := healthScore(&repoSnapshot{})
	snap := &repoSnapshot{Governance: &GovernanceSummary{
		Total:          500,
		NonHistoryRefs: []string{"refs/pull/1/head"},
	}}
	score, _, _ := healthScore(snap)
	if score != base {
		t.Fatalf("score = %d, want %d for a small mirror", score, base)
	}
	for _, tag := range healthTags(snap) {
		if strings.Contains(tag, "non-history refs") {
			t.Fatalf("tags = %v, small mirror should not warn", healthTags(snap))
		}
	}
}

func TestGovernanceItems(t *testing.T) {
	g := &GovernanceSummary{
		Refs:           map[string]int{"heads": 2, "tags": 1},
		Total:          5,
		SkippedRemotes: []string{"refs/remotes/origin/main"},
		NonHistoryRefs: []string{"refs/pull/1/head"},
		ReplaceRefs:    []string{"refs/replace/x"},
		DetachedHead:   true,
		HasReflog:      true,
		KeepPacks:      []string{"pack-x.keep"},
		Alternates:     true,
		Shallow:        true,
	}
	items := governanceItems(g)
	if len(items) != 9 {
		t.Fatalf("items = %d, want 9: %+v", len(items), items)
	}
	if items[0].Label != "rewritable refs" || items[0].State != stateOK {
		t.Fatalf("first item = %+v", items[0])
	}
	if items[0].Value != "3  heads 2 · tags 1" {
		t.Fatalf("rewritable value = %q", items[0].Value)
	}
	if got := governanceItem(items, "refs/replace"); got == nil || got.State != stateError {
		t.Fatalf("replace item = %+v", got)
	}
	if got := governanceItem(items, "refs/remotes"); got == nil || got.State != stateWarn {
		t.Fatalf("remotes item = %+v", got)
	}
	if got := governanceItems(nil); got != nil {
		t.Fatalf("nil governance = %+v, want nil", got)
	}
}

func governanceItem(items []checkItem, label string) *checkItem {
	for i := range items {
		if items[i].Label == label {
			return &items[i]
		}
	}
	return nil
}
