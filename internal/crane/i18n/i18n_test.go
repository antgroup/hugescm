package i18n

import "testing"

func TestCatalogLoads(t *testing.T) {
	if got := SetTag("zh-CN"); got != "zh-CN" {
		t.Fatalf("SetTag = %q", got)
	}
	defer SetTag("en")
	if Size() < 200 {
		t.Fatalf("catalog carries only %d entries", Size())
	}
	if !Has("Settings") {
		t.Error("Settings missing")
	}
	if got := T("Settings"); got != "设置" {
		t.Errorf("T(Settings) = %q", got)
	}
}

func TestFallbackAndResolve(t *testing.T) {
	SetTag("en")
	if got := T("Settings"); got != "Settings" {
		t.Errorf("English T changed its key: %q", got)
	}
	if got := T("a key no catalog carries"); got != "a key no catalog carries" {
		t.Errorf("fallback = %q", got)
	}
	cases := map[string]string{
		"auto": "en", "system": "en", "en": "en", "zh": "zh-CN",
		"zh-CN": "zh-CN", "zh-Hans": "zh-CN", "klingon": "en",
	}
	for word, want := range cases {
		// "auto" resolves through this process's locale; the test pins it
		// to C in TestMain of the crane package only, so accept both real
		// locales for the two auto words.
		got := Resolve(word)
		if word == "auto" || word == "system" || word == "klingon" {
			if got != "en" && got != "zh-CN" {
				t.Errorf("Resolve(%q) = %q", word, got)
			}
			continue
		}
		if got != want {
			t.Errorf("Resolve(%q) = %q, want %q", word, got, want)
		}
	}
}

func TestSprintfReorders(t *testing.T) {
	SetTag("zh-CN")
	defer SetTag("en")
	got := Sprintf("Replace %d %s in %d %s with %q? The worktree files are rewritten; the edits can be discarded from Changes.",
		3, "匹配", 2, "文件", "x")
	want := "用 \"x\" 替换 3 个匹配，涉及 2 个文件？工作树文件将被重写；这些编辑可从“更改”中丢弃。"
	if got != want {
		t.Errorf("Sprintf = %q", got)
	}
}
