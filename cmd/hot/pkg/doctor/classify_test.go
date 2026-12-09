// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import "testing"

func TestClassifyPath(t *testing.T) {
	cases := []struct {
		path   string
		kind   string
		origin string
	}{
		{"assets/demo.mp4", KindMedia, OriginNormal},
		{"assets/logo.png", KindMedia, OriginNormal},
		{"vendor/lib.so", KindBinary, OriginVendored},
		{"node_modules/react/index.js", KindCode, OriginVendored},
		{"third_party/icon.png", KindMedia, OriginVendored},
		{"dist/app.tar.gz", KindArchive, OriginGenerated},
		{"target/classes/App.class", KindBinary, OriginGenerated},
		{"app.min.js", KindCode, OriginGenerated},
		{"docs/readme.md", KindDocs, OriginNormal},
		{"config/app.yaml", KindConfig, OriginNormal},
		{"data/dump.parquet", KindData, OriginNormal},
		{"cmd/main.go", KindCode, OriginNormal},
		{"LICENSE", KindUnknown, OriginNormal},
		{"build/generated.pb.go", KindCode, OriginGenerated},
		{"models/llm.onnx", KindModel, OriginNormal},
		{"vm/disk.qcow2", KindDisk, OriginNormal},
		{"logs/app.log", KindLog, OriginNormal},
		{"Dockerfile", KindConfig, OriginNormal},
		{"package-lock.json", KindData, OriginNormal},
		{".venv/lib/python3/site-packages/pkg.py", KindCode, OriginVendored},
		{"cmake-build-debug/obj/foo.o", KindBinary, OriginGenerated},
		{"bazel-out/x", KindUnknown, OriginGenerated},
		{"__pycache__/mod.pyc", KindBinary, OriginGenerated},
	}
	for _, c := range cases {
		kind, origin := ClassifyPath(c.path)
		if kind != c.kind || origin != c.origin {
			t.Fatalf("ClassifyPath(%q) = (%q,%q), want (%q,%q)", c.path, kind, origin, c.kind, c.origin)
		}
	}
}

func TestTopPerKind(t *testing.T) {
	files := []File{
		{Path: "a.mp4", Size: 300, Kind: KindMedia},
		{Path: "b.mp4", Size: 200, Kind: KindMedia},
		{Path: "main.go", Size: 100, Kind: KindCode},
	}
	got := topPerKind(files, 1)
	if len(got) != 2 {
		t.Fatalf("topPerKind = %v, want one per kind", got)
	}
	if got[0].Path != "a.mp4" || got[1].Path != "main.go" {
		t.Fatalf("topPerKind kept the wrong files: %v", got)
	}
	if all := topPerKind(files, 0); len(all) != len(files) {
		t.Fatalf("top=0 should keep all, got %d", len(all))
	}
}
