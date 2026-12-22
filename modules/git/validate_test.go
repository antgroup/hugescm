package git

import "testing"

func TestValidateReferenceName(t *testing.T) {
	tests := []struct {
		name    string
		refname string
		want    bool
	}{
		{name: "branch short name", refname: "main", want: true},
		{name: "full branch ref", refname: "refs/heads/main", want: true},
		{name: "nested branch", refname: "refs/heads/feature/improve-process-flow", want: true},
		{name: "unicode", refname: "refs/heads/开发分支", want: true},
		{name: "at under refs", refname: "refs/heads/@", want: true},
		{name: "lock text inside component", refname: "refs/heads/topic.locked/child", want: true},
		{name: "lock text before suffix", refname: "refs/heads/topic.lock-file/child", want: true},
		{name: "intermediate trailing dot", refname: "refs/heads/foo./bar", want: true},
		{name: "empty", refname: "", want: false},
		{name: "single at", refname: "@", want: false},
		{name: "leading dot component", refname: "refs/heads/.a", want: false},
		{name: "double dot", refname: "refs/heads/a..b", want: false},
		{name: "at brace", refname: "refs/heads/a@{b", want: false},
		{name: "trailing dot", refname: "refs/heads/foo.", want: false},
		{name: "trailing slash", refname: "refs/heads/a/", want: false},
		{name: "empty component", refname: "refs/heads/a//b", want: false},
		{name: "trailing lock", refname: "refs/heads/foo.lock", want: false},
		{name: "lock in middle component", refname: "refs/heads/foo.lock/bar", want: false},
		{name: "nested intermediate lock", refname: "refs/heads/topic/nested.lock/child", want: false},
		{name: "unicode intermediate lock", refname: "refs/heads/功能.lock/child", want: false},
		{name: "multiple intermediate locks", refname: "refs/heads/topic.lock/inner.lock/child", want: false},
		{name: "lock in last component with prefix", refname: "refs/heads/foo/bar.lock", want: false},
		{name: "space", refname: "refs/heads/a b", want: false},
		{name: "colon", refname: "refs/heads/a:b", want: false},
		{name: "asterisk", refname: "refs/heads/a*b", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateReferenceName([]byte(tt.refname)); got != tt.want {
				t.Fatalf("ValidateReferenceName(%q) = %v, want %v", tt.refname, got, tt.want)
			}
		})
	}
}

func TestValidateBranchAndTagNames(t *testing.T) {
	branches := []struct {
		name string
		want bool
	}{
		{"branch", true},
		{"feature/improve-process-flow", true},
		{"", false},
		{"-branch", false},
		{"foo.lock/bar", false},
		{"foo/bar.lock", false},
	}
	for _, tt := range branches {
		if got := ValidateBranchName([]byte(tt.name)); got != tt.want {
			t.Errorf("ValidateBranchName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
	tags := []struct {
		name string
		want bool
	}{
		{"v1.0.0", true},
		{"", false},
		{"-v99", false},
		{"v1.lock/tag", false},
		{"v1/tag.lock", false},
	}
	for _, tt := range tags {
		if got := ValidateTagName([]byte(tt.name)); got != tt.want {
			t.Errorf("ValidateTagName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
