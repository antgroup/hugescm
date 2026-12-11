package pathmatch

import "testing"

func TestEmbeddedDoubleStarRemainder(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		path    string
		want    bool
		opts    []Option
	}{
		{"missing following segment", "foo**bar/baz", "foo/one/bar", false, nil},
		{"following segment after multiple paths", "foo**bar/baz", "foo/one/bar/baz", true, nil},
		{"following segment after no intervening characters", "foo**bar/baz", "foobar/baz", true, nil},
		{"literal prefix before embedded star", "root/foo**bar/baz", "root/foo/one/bar/baz", true, nil},
		{"embedded suffix cannot replace following segment", "foo**bar/baz", "foo/one/bar/qux/bar", false, nil},
		{"embedded star with a required suffix", "foo**/baz", "foo/qux", false, nil},
		{"retry a later matching boundary", "foo**bar/baz", "foo/bar/one/bar/baz", true, nil},
		{"second embedded star in the same pattern", "a**b/c**d", "a/x/b/c/y/d", true, nil},
		{"second embedded star still needs its remainder", "a**b/c**d", "a/x/b/c", false, nil},
		{"unicode segments around an embedded star", "文档**备份/说明", "文档/甲/备份/说明", true, nil},
		{"terminal embedded star across paths", "foo**bar", "foo/one/bar", true, nil},
		{"terminal embedded star within a path", "foo**bar", "foobar", true, nil},
		{"single star within a path", "foo*bar/baz", "foobar/baz", true, nil},
		{"single star cannot cross paths", "foo*bar/baz", "foo/one/bar/baz", false, nil},
		{"standalone double star with a suffix", "foo/**/bar/baz", "foo/one/bar/baz", true, nil},
		{"standalone double star requires its suffix", "foo/**/bar/baz", "foo/one/bar", false, nil},
		{"following standalone star consumes no paths", "foo**bar/**/baz", "foo/one/bar/baz", true, nil},
		{"following standalone star consumes several paths", "foo**bar/**/baz", "foo/one/bar/x/y/baz", true, nil},
		{"following segment has a wildcard", "foo**bar/*.txt", "foo/one/bar/note.txt", true, nil},
		{"case folding with a following segment", "FOO**BAR/BAZ", "foo/one/bar/baz", true, []Option{CaseFold}},
		{"case folding still requires following segment", "FOO**BAR/BAZ", "foo/one/bar", false, []Option{CaseFold}},
		{"following segment with trailing path slash", "foo**bar/baz", "foo/one/bar/baz/", true, nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := New(test.pattern, test.opts...).Match(test.path); got != test.want {
				t.Errorf("New(%q).Match(%q) = %v, want %v", test.pattern, test.path, got, test.want)
			}
		})
	}
}
