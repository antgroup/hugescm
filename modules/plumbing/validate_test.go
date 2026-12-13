package plumbing_test

import (
	"testing"

	"github.com/antgroup/hugescm/modules/plumbing"
)

func TestValidateReferenceComponents(t *testing.T) {
	cases := []struct {
		name  string
		value string
		valid bool
	}{
		{"intermediate_lock", "topic.lock/child", false},
		{"nested_intermediate_lock", "topic/nested.lock/child", false},
		{"unicode_intermediate_lock", "功能.lock/child", false},
		{"multiple_intermediate_locks", "topic.lock/inner.lock/child", false},
		{"final_lock", "topic/child.lock", false},
		{"lock_text_inside_component", "topic.locked/child", true},
		{"lock_text_before_suffix", "topic.lock-file/child", true},
		{"ordinary_hierarchical", "topic/child", true},
		{"unicode_hierarchical", "功能/版本", true},
		{"leading_dot_component", "topic/.child/grandchild", false},
		{"empty_component", "topic//child", false},
		{"trailing_dot", "topic/child.", false},
	}
	validators := []struct {
		name     string
		prefix   string
		validate func([]byte) bool
	}{
		{"reference", "refs/heads/", plumbing.ValidateReferenceName},
		{"branch", "", plumbing.ValidateBranchName},
		{"tag", "", plumbing.ValidateTagName},
	}
	for _, validator := range validators {
		t.Run(validator.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					name := validator.prefix + tc.value
					if got := validator.validate([]byte(name)); got != tc.valid {
						t.Errorf("%s(%q) = %v, want %v", validator.name, name, got, tc.valid)
					}
				})
			}
		})
	}
}
