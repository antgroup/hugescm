// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
)

func testReport() *Report {
	media := File{Path: "assets/demo.mp4", Size: 300, Count: 3, Kind: KindMedia, Origin: OriginNormal, InHead: true}
	archive := File{Path: "dist/app.tar", Size: 200, Count: 1, Kind: KindArchive, Origin: OriginGenerated, InHead: true}
	docs := File{Path: "docs/readme.md", Size: 100, Count: 2, Kind: KindDocs, Origin: OriginNormal, InHead: false}
	all := []File{media, archive, docs}
	return &Report{
		RepoPath:     "/tmp/repo.git",
		Bare:         true,
		ObjectFormat: "sha1",
		RefBackend:   "files",
		Refs: RefSummary{
			Total:  1,
			Counts: map[string]int{"heads": 1},
			Refs:   []Ref{{Name: "refs/heads/main", OID: "abcdef0123456789", Class: "heads"}},
		},
		AllRefs: Scope{
			Total:    600,
			Count:    len(all),
			Kinds:    []Category{{Name: KindMedia, Count: 1, Total: 300}, {Name: KindArchive, Count: 1, Total: 200}, {Name: KindDocs, Count: 1, Total: 100}},
			Origins:  []Category{{Name: OriginNormal, Count: 2, Total: 400}, {Name: OriginGenerated, Count: 1, Total: 200}},
			Files:    all,
			AllFiles: all,
		},
		Head: &Scope{
			Total:    500,
			Count:    2,
			Kinds:    []Category{{Name: KindMedia, Count: 1, Total: 300}, {Name: KindArchive, Count: 1, Total: 200}},
			Origins:  []Category{{Name: OriginNormal, Count: 1, Total: 300}, {Name: OriginGenerated, Count: 1, Total: 200}},
			Files:    []File{media, archive},
			AllFiles: []File{media, archive},
		},
	}
}

func newTestModel(t *testing.T) *tuiModel {
	t.Helper()
	m := newTUIModel(context.Background(), testReport())
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return next.(*tuiModel)
}

func press(m *tuiModel, code rune, text string) *tuiModel {
	next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
	return next.(*tuiModel)
}

func TestTUIFilter(t *testing.T) {
	m := newTestModel(t)
	if got := len(m.files()); got != 3 {
		t.Fatalf("initial files = %d, want 3", got)
	}
	m = press(m, '/', "/")
	if !m.filtering {
		t.Fatal("slash should start filtering")
	}
	for _, r := range "demo" {
		m = press(m, r, string(r))
	}
	if got := len(m.files()); got != 1 {
		t.Fatalf("filtered files = %d, want 1", got)
	}
	if f := m.selectedFile(); f == nil || f.Path != "assets/demo.mp4" {
		t.Fatalf("selected file = %+v", f)
	}
	m = press(m, tea.KeyEnter, "")
	if m.filtering {
		t.Fatal("enter should end filtering")
	}
	if !strings.Contains(m.View().Content, "assets/demo.mp4") {
		t.Fatalf("view missing filtered file:\n%s", m.View().Content)
	}
}

func TestTUIScopeAndNavigation(t *testing.T) {
	m := newTestModel(t)
	m = press(m, tea.KeyTab, "")
	if m.scopeAll {
		t.Fatal("tab should switch to HEAD")
	}
	if got := len(m.files()); got != 2 {
		t.Fatalf("HEAD files = %d, want 2", got)
	}
	m = press(m, tea.KeyTab, "")
	if !m.scopeAll {
		t.Fatal("tab should switch back to all refs")
	}
	m = press(m, tea.KeyDown, "")
	if m.kind != 0 || m.selectedKind() != KindMedia {
		t.Fatalf("down should select media, kind=%d name=%s", m.kind, m.selectedKind())
	}
	if got := len(m.files()); got != 1 {
		t.Fatalf("media files = %d, want 1", got)
	}
	m = press(m, tea.KeyUp, "")
	if m.kind != -1 || len(m.files()) != 3 {
		t.Fatalf("up should return to all kinds, kind=%d files=%d", m.kind, len(m.files()))
	}
}

func TestTUIPlanView(t *testing.T) {
	m := newTestModel(t)
	m = press(m, 'p', "p")
	if m.mode != modePlan || !m.planLoadng {
		t.Fatalf("p should open a loading plan, mode=%v loading=%v", m.mode, m.planLoadng)
	}
	next, _ := m.Update(planMsg{
		paths: []string{"assets/demo.mp4"},
		plan: &replay.Plan{
			Rewrite: map[replay.RefClass]int{replay.RefClassHeads: 1},
		},
	})
	m = next.(*tuiModel)
	if m.planLoadng || m.plan == nil {
		t.Fatalf("plan message should land: %+v", m)
	}
	view := m.View().Content
	if !strings.Contains(view, "hot remove 'assets/demo.mp4' --prune") {
		t.Fatalf("plan view missing command:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "命令") && strings.Contains(line, "hot remove") {
			t.Fatalf("command title and command share a line:\n%s", view)
		}
	}
	m = press(m, tea.KeyEscape, "")
	if m.mode != modeFiles {
		t.Fatal("esc should close the plan")
	}
}

func TestTUIViewRenders(t *testing.T) {
	m := newTestModel(t)
	view := m.View().Content
	for _, want := range []string{"HOT DOCTOR", "/tmp/repo.git", "assets/demo.mp4", "media"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestTUISelectionAndPlanCommand(t *testing.T) {
	m := newTestModel(t)
	m = press(m, ' ', " ")
	m = press(m, tea.KeyRight, "")
	m = press(m, tea.KeyDown, "")
	m = press(m, ' ', " ")
	paths := m.targetPaths()
	if len(paths) != 2 || paths[0] != "assets/demo.mp4" || paths[1] != "dist/app.tar" {
		t.Fatalf("target paths = %v", paths)
	}
	m = press(m, 'p', "p")
	next, _ := m.Update(planMsg{
		paths: paths,
		plan:  &replay.Plan{Rewrite: map[replay.RefClass]int{replay.RefClassHeads: 2}},
	})
	m = next.(*tuiModel)
	view := m.View().Content
	if !strings.Contains(view, "hot remove 'assets/demo.mp4' 'dist/app.tar' --prune") {
		t.Fatalf("multi-select command missing:\n%s", view)
	}
	m = press(m, 'a', "a")
	if len(m.selected) != 3 {
		t.Fatalf("select all = %d, want 3", len(m.selected))
	}
	m = press(m, 'c', "c")
	if len(m.selected) != 0 {
		t.Fatalf("clear left %d selected", len(m.selected))
	}
}

func TestTUIDetailView(t *testing.T) {
	m := newTestModel(t)
	m = press(m, 'd', "d")
	if m.mode != modeDetail || !m.detailLoading {
		t.Fatalf("d should open loading detail, mode=%v loading=%v", m.mode, m.detailLoading)
	}
	next, _ := m.Update(detailMsg{
		path: "assets/demo.mp4",
		detail: &fileDetail{
			Path:      "assets/demo.mp4",
			Size:      300,
			Revisions: 3,
			InHead:    true,
			Kind:      KindMedia,
			Origin:    OriginNormal,
			First:     commitInfo{OID: "111111111111", Date: "2024-01-01", Author: "Alice", Subject: "add demo"},
			Last:      commitInfo{OID: "222222222222", Date: "2024-02-01", Author: "Bob", Subject: "update demo"},
			Sources:   []string{"refs/heads/main"},
		},
	})
	m = next.(*tuiModel)
	view := m.View().Content
	for _, want := range []string{"assets/demo.mp4", "2024-01-01", "2024-02-01", "refs/heads/main", "hot remove"} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}
	m = press(m, 'd', "d")
	if m.mode != modeFiles {
		t.Fatal("d should close the detail view")
	}
}

func TestTUIExport(t *testing.T) {
	m := newTestModel(t)
	m = press(m, ' ', " ")
	m.export()
	if m.exportErr != "" || m.exportPath == "" {
		t.Fatalf("export failed: path=%q err=%q", m.exportPath, m.exportErr)
	}
	defer os.Remove(m.exportPath) // nolint
	data, err := os.ReadFile(m.exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	var doc Export
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode export: %v", err)
	}
	if len(doc.Selected) != 1 || doc.Selected[0] != "assets/demo.mp4" {
		t.Fatalf("export selected = %v", doc.Selected)
	}
	if !strings.Contains(doc.Command, "hot remove") {
		t.Fatalf("export command = %q", doc.Command)
	}
}
