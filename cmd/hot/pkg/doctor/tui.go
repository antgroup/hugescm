// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/displaywidth"
	"github.com/antgroup/hugescm/modules/strengthen"
)

type tuiMode int

const (
	modeFiles tuiMode = iota
	modeRefs
	modePlan
	modeDetail
)

type planMsg struct {
	paths []string
	plan  *replay.Plan
	err   error
}

type detailMsg struct {
	path   string
	detail *fileDetail
	err    error
}

type tuiModel struct {
	ctx    context.Context
	report *Report

	width  int
	height int

	scopeAll bool
	focus    int // 0 kinds, 1 files
	kind     int // -1 means all kinds
	cursor   int
	offset   int

	refCursor int
	refOffset int

	filter    string
	filtering bool

	selected map[string]bool

	mode       tuiMode
	plan       *replay.Plan
	planPaths  []string
	planErr    string
	planLoadng bool

	detail        *fileDetail
	detailPath    string
	detailErr     string
	detailLoading bool

	exportPath string
	exportErr  string
}

var (
	tuiTitle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#7DD3FC")).Bold(true)
	tuiAccent = lipgloss.NewStyle().Foreground(lipgloss.Color("#F472B6")).Bold(true)
	tuiDim    = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	tuiWarn   = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	tuiOK     = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	tuiCyan   = lipgloss.NewStyle().Foreground(lipgloss.Color("#22D3EE")).Bold(true)
	tuiSelect = lipgloss.NewStyle().Background(lipgloss.Color("236")).Bold(true)
	tuiSep    = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
)

func tuiKindStyle(kind string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(kindColor(kind))
}

func tuiOriginStyle(origin string) lipgloss.Style {
	switch origin {
	case OriginVendored:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24"))
	case OriginGenerated:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#60A5FA"))
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	}
}

func tuiRefClassStyle(class string) lipgloss.Style {
	switch class {
	case "heads":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#7DD3FC"))
	case "tags":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399"))
	case "review":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#F472B6"))
	case "notes":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24"))
	case "replace":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171"))
	case "original":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#FB923C"))
	case "transient":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#C084FC"))
	case "stash":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA"))
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8"))
	}
}

// TUIResult is what the TUI leaves behind for the command layer.
type TUIResult struct {
	ExportPath string
}

// RunTUI starts the read-only interactive view for one repository.
func RunTUI(ctx context.Context, report *Report) (*TUIResult, error) {
	m := newTUIModel(ctx, report)
	p := tea.NewProgram(m)
	final, err := p.Run()
	if err != nil {
		return nil, err
	}
	res := &TUIResult{}
	if fm, ok := final.(*tuiModel); ok {
		res.ExportPath = fm.exportPath
	}
	return res, nil
}

func newTUIModel(ctx context.Context, report *Report) *tuiModel {
	return &tuiModel{
		ctx:      ctx,
		report:   report,
		width:    100,
		height:   30,
		scopeAll: true,
		kind:     -1,
		selected: map[string]bool{},
	}
}

func (m *tuiModel) Init() tea.Cmd { return nil }

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case planMsg:
		m.planLoadng = false
		m.planPaths = msg.paths
		m.plan = msg.plan
		if msg.err != nil {
			m.planErr = msg.err.Error()
		} else {
			m.planErr = ""
		}
		m.mode = modePlan
		return m, nil
	case detailMsg:
		m.detailLoading = false
		m.detailPath = msg.path
		m.detail = msg.detail
		if msg.err != nil {
			m.detailErr = msg.err.Error()
		} else {
			m.detailErr = ""
		}
		m.mode = modeDetail
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tea.KeyReleaseMsg:
		return m, nil
	}
	return m, nil
}

func (m *tuiModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.filtering {
		switch key {
		case "esc", "enter":
			m.filtering = false
			return m, nil
		case "backspace":
			if m.filter != "" {
				runes := []rune(m.filter)
				m.filter = string(runes[:len(runes)-1])
				m.clamp()
			}
			return m, nil
		}
		if text := msg.Key().Text; text != "" {
			m.filter += text
			m.clamp()
		}
		return m, nil
	}
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "/":
		m.filtering = true
		return m, nil
	case "tab":
		m.scopeAll = !m.scopeAll
		if !m.scopeAll && m.report.Head == nil {
			m.scopeAll = true
		}
		m.kind = -1
		m.cursor, m.offset = 0, 0
		return m, nil
	case "r":
		if m.mode == modeRefs {
			m.mode = modeFiles
		} else {
			m.mode = modeRefs
			m.focus = 1
		}
		return m, nil
	case " ", "space":
		m.toggleSelect()
		return m, nil
	case "a":
		m.selectAllVisible()
		return m, nil
	case "c":
		m.selected = map[string]bool{}
		m.exportPath, m.exportErr = "", ""
		return m, nil
	case "d":
		if m.mode == modeDetail {
			m.mode = modeFiles
			return m, nil
		}
		if f := m.selectedFile(); f != nil {
			m.mode = modeDetail
			m.detailLoading = true
			m.detail = nil
			m.detailErr = ""
			m.detailPath = f.Path
			return m, m.loadDetail(*f)
		}
		return m, nil
	case "e":
		m.export()
		return m, nil
	case "p", "enter":
		if m.mode == modePlan {
			m.mode = modeFiles
			return m, nil
		}
		paths := m.targetPaths()
		if len(paths) > 0 {
			m.mode = modePlan
			m.planLoadng = true
			m.plan = nil
			m.planErr = ""
			m.planPaths = paths
			return m, m.loadPlan(paths)
		}
		return m, nil
	case "esc":
		if m.mode != modeFiles {
			m.mode = modeFiles
		}
		return m, nil
	case "left", "h":
		m.focus = 0
		return m, nil
	case "right", "l":
		m.focus = 1
		return m, nil
	case "up", "k":
		m.move(-1)
		return m, nil
	case "down", "j":
		m.move(1)
		return m, nil
	}
	return m, nil
}

func (m *tuiModel) loadPlan(paths []string) tea.Cmd {
	repo := m.report.RepoPath
	ctx := m.ctx
	targetPaths := append([]string(nil), paths...)
	return func() tea.Msg {
		target := replay.NewTarget(replay.NewEqualer(targetPaths))
		plan, err := replay.Preflight(ctx, repo, target)
		return planMsg{paths: targetPaths, plan: plan, err: err}
	}
}

func (m *tuiModel) loadDetail(f File) tea.Cmd {
	repo := m.report.RepoPath
	ctx := m.ctx
	return func() tea.Msg {
		detail, err := fileDetailOf(ctx, repo, f)
		return detailMsg{path: f.Path, detail: detail, err: err}
	}
}

func (m *tuiModel) toggleSelect() {
	f := m.selectedFile()
	if f == nil {
		return
	}
	if m.selected[f.Path] {
		delete(m.selected, f.Path)
	} else {
		m.selected[f.Path] = true
	}
}

func (m *tuiModel) selectAllVisible() {
	files := m.files()
	all := len(files) > 0
	for _, f := range files {
		if !m.selected[f.Path] {
			all = false
			break
		}
	}
	for _, f := range files {
		if all {
			delete(m.selected, f.Path)
		} else {
			m.selected[f.Path] = true
		}
	}
}

func (m *tuiModel) targetPaths() []string {
	if len(m.selected) > 0 {
		paths := make([]string, 0, len(m.selected))
		for p := range m.selected {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		return paths
	}
	if f := m.selectedFile(); f != nil {
		return []string{f.Path}
	}
	return nil
}

func (m *tuiModel) targetLabel() string {
	paths := m.targetPaths()
	switch len(paths) {
	case 0:
		return ""
	case 1:
		return paths[0]
	default:
		return fmt.Sprintf("%d files", len(paths))
	}
}

func (m *tuiModel) export() {
	paths := m.targetPaths()
	if len(paths) == 0 {
		m.exportErr = tr.W("no files selected")
		return
	}
	plan := m.plan
	if !samePaths(m.planPaths, paths) {
		// A plan for another selection is not part of this export.
		plan = nil
	}
	command := commandFor(paths, plan)
	path, err := writeExport(m.report.RepoPath, paths, command, plan)
	if err != nil {
		m.exportErr = err.Error()
		m.exportPath = ""
		return
	}
	m.exportPath = path
	m.exportErr = ""
}

func samePaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (m *tuiModel) move(delta int) {
	if m.mode == modeDetail {
		return
	}
	switch {
	case m.focus == 0 && m.mode == modeFiles:
		kinds := len(m.scope().Kinds)
		m.kind += delta
		if m.kind < -1 {
			m.kind = -1
		}
		if m.kind >= kinds {
			m.kind = kinds - 1
		}
		m.cursor, m.offset = 0, 0
	case m.mode == modeRefs:
		m.refCursor += delta
		refs := len(m.report.Refs.Refs)
		if m.refCursor < 0 {
			m.refCursor = 0
		}
		if m.refCursor >= refs {
			m.refCursor = refs - 1
		}
		m.clamp()
	default:
		m.cursor += delta
		m.clamp()
	}
}

func (m *tuiModel) scope() *Scope {
	if m.scopeAll || m.report.Head == nil {
		return &m.report.AllRefs
	}
	return m.report.Head
}

func (m *tuiModel) files() []File {
	s := m.scope()
	src := s.AllFiles
	if len(src) == 0 {
		src = s.Files
	}
	var out []File
	kind := m.selectedKind()
	filter := strings.ToLower(m.filter)
	for _, f := range src {
		if kind != "" && f.Kind != kind {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(f.Path), filter) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func (m *tuiModel) selectedKind() string {
	if m.kind < 0 {
		return ""
	}
	kinds := m.scope().Kinds
	if m.kind >= len(kinds) {
		return ""
	}
	return kinds[m.kind].Name
}

func (m *tuiModel) selectedFile() *File {
	files := m.files()
	if len(files) == 0 {
		return nil
	}
	if m.cursor >= len(files) {
		m.cursor = len(files) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	f := files[m.cursor]
	return &f
}

func (m *tuiModel) clamp() {
	files := m.files()
	if len(files) == 0 {
		m.cursor, m.offset = 0, 0
		return
	}
	if m.cursor >= len(files) {
		m.cursor = len(files) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	rows := m.bodyRows()
	if rows <= 0 {
		m.offset = 0
		return
	}
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
}

func (m *tuiModel) bodyRows() int {
	// three header lines and two footer lines
	rows := m.height - 5
	if rows < 1 {
		return 1
	}
	return rows
}

func (m *tuiModel) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m *tuiModel) render() string {
	if m.width < 50 || m.height < 12 {
		return "terminal too small for hot doctor"
	}
	lines := []string{m.renderHeader(), m.renderBody(), m.renderFooter()}
	return strings.Join(lines, "\n")
}

func (m *tuiModel) renderHeader() string {
	kind := tr.W("bare")
	if !m.report.Bare {
		kind = tr.W("worktree")
	}
	line1 := fmt.Sprintf("  %s (%s) · %s · %s %d",
		m.report.RepoPath, kind, m.report.ObjectFormat,
		tr.W("Refs"), m.report.Refs.Total)
	line2 := fmt.Sprintf("%s %s · %s %d/%s · %s %d/%s",
		tr.W("Storage"), strengthen.FormatSize(m.report.Storage.ObjectBytes),
		tr.W("packs"), m.report.Storage.PackCount, strengthen.FormatSizeU(m.report.Storage.PackBytes),
		tr.W("loose"), m.report.Storage.LooseCount, strengthen.FormatSizeU(m.report.Storage.LooseBytes))
	g := m.report.Governance
	line3 := fmt.Sprintf("%s %s:%s · %s %d · %s %d · .keep %d · %s %s",
		tr.W("Governance"), tr.W("reflog"), yesNo(g.HasReflog),
		tr.W("non-governable remotes"), len(g.SkippedRemotes),
		tr.W("non-history references"), len(g.NonHistoryRefs),
		len(g.KeepPacks), tr.W("alternates"), yesNo(g.Alternates))
	logo := tuiAccent.Render("HOT DOCTOR")
	h1 := logo
	if m.width > 10 {
		h1 += fit(line1, m.width-10)
	}
	h2 := tuiDim.Render(fit(line2, m.width))
	h3 := fit(line3, m.width)
	if g.DetachedHead || len(g.ReplaceRefs) > 0 || g.Shallow {
		h3 = tuiWarn.Render(h3)
	}
	return strings.Join([]string{h1, h2, h3}, "\n")
}

func (m *tuiModel) renderBody() string {
	leftW := 30
	if m.width < 70 {
		leftW = m.width / 3
	}
	if leftW < 20 {
		leftW = 20
	}
	rightW := m.width - leftW - 3
	if rightW < 10 {
		rightW = 10
	}
	left := m.renderKinds(leftW, m.bodyRows())
	right := m.renderRight(rightW, m.bodyRows())
	return joinColumns(left, right, leftW, m.bodyRows())
}

func (m *tuiModel) renderKinds(width, rows int) []string {
	s := m.scope()
	out := []string{m.paneTitle("分类", m.focus == 0, width)}
	out = append(out, m.kindRow(kindLine("ALL", s.Count, s.Total, s.Total), "", m.kind == -1, width))
	for i, c := range s.Kinds {
		line := kindLine(tr.W(c.Name), c.Count, c.Total, s.Total)
		out = append(out, m.kindRow(line, c.Name, m.kind == i, width))
	}
	if len(out) < rows {
		out = append(out, tuiDim.Render(fit("─", width)))
		out = append(out, tuiTitle.Render(fit(tr.W("origin"), width)))
		for _, c := range s.Origins {
			line := fit(kindLine(tr.W(c.Name), c.Count, c.Total, s.Total), width)
			out = append(out, tuiOriginStyle(c.Name).Render(line))
		}
	}
	return padLines(out, rows)
}

func kindLine(name string, count int, total, scopeTotal int64) string {
	filled := 0
	if scopeTotal > 0 {
		filled = int(total * 5 / scopeTotal)
	}
	if filled > 5 {
		filled = 5
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", 5-filled)
	return fit(name, 9) + " " + bar + " " + fitRight(strengthen.FormatSize(total), 9) + " " + fitRight(fmt.Sprintf("%d", count), 4)
}

func (m *tuiModel) kindRow(line, kind string, selected bool, width int) string {
	line = fit(line, width)
	if selected {
		return tuiSelect.Render(line)
	}
	return tuiKindStyle(kind).Render(line)
}

func (m *tuiModel) renderRight(width, rows int) []string {
	switch m.mode {
	case modeRefs:
		return m.renderRefs(width, rows)
	case modePlan:
		return m.renderPlan(width, rows)
	case modeDetail:
		return m.renderDetail(width, rows)
	default:
		return m.renderFiles(width, rows)
	}
}

func (m *tuiModel) renderFiles(width, rows int) []string {
	title := tr.W("files")
	if kind := m.selectedKind(); kind != "" {
		title = fmt.Sprintf("%s · %s", title, tr.W(kind))
	}
	if m.filter != "" {
		title = fmt.Sprintf("%s · /%s", title, m.filter)
	}
	if len(m.selected) > 0 {
		title = fmt.Sprintf("%s · %s %d", title, tr.W("selected"), len(m.selected))
	}
	out := []string{m.paneTitle(title, m.focus == 1, width)}
	selW, sizeW, originW := 2, 9, 9
	pathW := width - selW - 1 - sizeW - 2 - originW - 1 - 5 - 1
	if pathW < 8 {
		pathW = 8
	}
	header := fit("", selW) + " " + fitRight(tr.W("size"), sizeW) + "  " +
		fit(tr.W("Path"), pathW) + " " + fit(tr.W("origin"), originW) + " " + fitRight(tr.W("count"), 5)
	out = append(out, tuiDim.Render(fit(header, width)))
	files := m.files()
	if len(files) == 0 {
		out = append(out, tuiDim.Render(fit(tr.W("no files"), width)))
		return padLines(out, rows)
	}
	end := m.offset + rows - 2
	if end > len(files) {
		end = len(files)
	}
	for i := m.offset; i < end; i++ {
		f := files[i]
		marker := "  "
		if m.selected[f.Path] {
			marker = "✓ "
		}
		sizePlain := fitRight(strengthen.FormatSize(f.Size), sizeW)
		originPlain := fit(tr.W(f.Origin), originW)
		plain := fit(marker, selW) + " " + sizePlain + "  " +
			fit(f.Path, pathW) + " " + originPlain + " " +
			fitRight(fmt.Sprintf("%d", f.Count), 5)
		if i == m.cursor {
			out = append(out, tuiSelect.Render(fit(plain, width)))
			continue
		}
		out = append(out,
			fit(marker, selW)+" "+
				tuiCyan.Render(sizePlain)+"  "+
				fit(f.Path, pathW)+" "+
				tuiOriginStyle(f.Origin).Render(originPlain)+" "+
				fitRight(fmt.Sprintf("%d", f.Count), 5))
	}
	return padLines(out, rows)
}

func (m *tuiModel) renderDetail(width, rows int) []string {
	out := []string{m.paneTitle(fmt.Sprintf("%s · %s", tr.W("detail"), m.detailPath), false, width)}
	if m.detailLoading {
		out = append(out, tuiDim.Render(fit(tr.W("reading history"), width)))
		return padLines(out, rows)
	}
	if m.detailErr != "" {
		out = append(out, tuiWarn.Render(fit(m.detailErr, width)))
		return padLines(out, rows)
	}
	d := m.detail
	if d == nil {
		return padLines(out, rows)
	}
	out = append(out, fit(fmt.Sprintf("%s %s (%s) · %s %d · HEAD %s",
		tr.W("size"), strengthen.FormatSize(d.Size), tr.W("cumulative"),
		tr.W("revisions"), d.Revisions, yesNo(d.InHead)), width))
	out = append(out, fit(fmt.Sprintf("%s/%s: %s/%s", tr.W("kind"), tr.W("origin"), tr.W(d.Kind), tr.W(d.Origin)), width))
	if d.First.OID != "" {
		out = append(out, fit(fmt.Sprintf("%s: %s %s %s  %s",
			tr.W("first"), d.First.Date, shortOID(d.First.OID), d.First.Author, d.First.Subject), width))
		out = append(out, fit(fmt.Sprintf("%s: %s %s %s  %s",
			tr.W("last"), d.Last.Date, shortOID(d.Last.OID), d.Last.Author, d.Last.Subject), width))
	}
	if len(d.Sources) > 0 {
		line := fmt.Sprintf("%s: %s", tr.W("source refs"), strings.Join(d.Sources, ", "))
		if d.SourcesTruncated {
			line += " …"
		}
		out = append(out, fit(line, width))
	}
	out = append(out, tuiTitle.Render(fit(tr.W("command"), width)))
	out = append(out, fit("  "+commandFor(m.targetPaths(), m.currentPlan()), width))
	return padLines(out, rows)
}

// currentPlan returns the loaded plan only when it matches the current target
// selection, so the detail view never shows a stale command.
func (m *tuiModel) currentPlan() *replay.Plan {
	if m.plan != nil && samePaths(m.planPaths, m.targetPaths()) {
		return m.plan
	}
	return nil
}

func (m *tuiModel) renderRefs(width, rows int) []string {
	out := []string{m.paneTitle(tr.W("refs view"), false, width)}
	header := fit(tr.W("kind"), 9) + " " + fit(tr.W("name"), width-21) + " oid"
	out = append(out, tuiDim.Render(fit(header, width)))
	refs := m.report.Refs.Refs
	if len(refs) == 0 {
		out = append(out, tuiDim.Render(fit(tr.W("no references"), width)))
		return padLines(out, rows)
	}
	visible := rows - 2
	if visible < 1 {
		visible = 1
	}
	if m.refCursor < m.refOffset {
		m.refOffset = m.refCursor
	}
	if m.refCursor >= m.refOffset+visible {
		m.refOffset = m.refCursor - visible + 1
	}
	end := m.refOffset + visible
	if end > len(refs) {
		end = len(refs)
	}
	for i := m.refOffset; i < end; i++ {
		r := refs[i]
		classPlain := fit(tr.W(r.Class), 9)
		plain := classPlain + " " + fit(r.Name, width-21) + " " + shortOID(r.OID)
		if i == m.refCursor {
			out = append(out, tuiSelect.Render(fit(plain, width)))
			continue
		}
		out = append(out,
			tuiRefClassStyle(r.Class).Render(classPlain)+" "+
				fit(r.Name, width-21)+" "+shortOID(r.OID))
	}
	return padLines(out, rows)
}

func (m *tuiModel) renderPlan(width, rows int) []string {
	out := []string{m.paneTitle(fmt.Sprintf("%s · %s", tr.W("plan"), m.targetLabel()), false, width)}
	if m.planLoadng {
		out = append(out, tuiDim.Render(fit(tr.W("computing plan"), width)))
		return padLines(out, rows)
	}
	if m.planErr != "" {
		out = append(out, tuiWarn.Render(fit(m.planErr, width)))
		return padLines(out, rows)
	}
	if m.plan == nil {
		return padLines(out, rows)
	}
	p := m.plan
	if !samePaths(m.planPaths, m.targetPaths()) {
		out = append(out, tuiWarn.Render(fit(tr.W("selection changed; press p to refresh"), width)))
	}
	out = append(out, fit(fmt.Sprintf("%s %s", tr.W("will rewrite"), formatCounts(p.Rewrite)), width))
	if len(p.Blockers) > 0 {
		out = append(out, tuiWarn.Render(fit(tr.W("blocked"), width)))
		for _, b := range p.Blockers {
			out = append(out, fit("  "+b.String(), width))
		}
	}
	if len(p.ReplaceRefs) > 0 {
		out = append(out, tuiWarn.Render(fit(fmt.Sprintf("refs/replace: %d", len(p.ReplaceRefs)), width)))
	}
	if len(p.KeepPacks) > 0 {
		out = append(out, tuiWarn.Render(fit(fmt.Sprintf(".keep: %s", strings.Join(keepPackNames(p.KeepPacks), ", ")), width)))
	}
	if p.HasReflog {
		out = append(out, tuiWarn.Render(fit(tr.W("reflog present"), width)))
	}
	if p.Alternates {
		out = append(out, tuiWarn.Render(fit(tr.W("alternates present"), width)))
	}
	if p.Shallow {
		out = append(out, tuiWarn.Render(fit(tr.W("shallow repository"), width)))
	}
	if len(p.Blockers) == 0 && len(p.ReplaceRefs) == 0 {
		out = append(out, tuiOK.Render(fit(tr.W("no blockers; local plan can complete"), width)))
	}
	out = append(out, tuiTitle.Render(fit(tr.W("command"), width)))
	if len(p.ReplaceRefs) > 0 {
		out = append(out, tuiWarn.Render(fit(tr.W("remove refs/replace first"), width)))
	} else {
		out = append(out, fit("  "+commandFor(m.targetPaths(), p), width))
	}
	return padLines(out, rows)
}

func (m *tuiModel) paneTitle(title string, focused bool, width int) string {
	line := fit(title, width)
	if focused {
		return tuiTitle.Render(line)
	}
	return line
}

func (m *tuiModel) renderFooter() string {
	scope := tr.W("all refs")
	if !m.scopeAll {
		scope = "HEAD"
	}
	hints := fmt.Sprintf("↑↓ %s · ←→ %s · tab %s:%s · space %s · a %s · c %s · / %s · d %s · r %s · p %s · e %s · q %s",
		tr.W("move"), tr.W("pane"), tr.W("scope"), scope,
		tr.W("select"), tr.W("all"), tr.W("clear"), tr.W("filter"),
		tr.W("detail"), tr.W("refs"), tr.W("plan"), tr.W("export"), tr.W("quit"))
	status := ""
	switch {
	case m.filtering:
		status = fmt.Sprintf("/%s_  (enter/esc %s)", m.filter, tr.W("close"))
		return tuiTitle.Render(fit(status, m.width)) + "\n" + tuiDim.Render(fit(hints, m.width))
	case m.exportErr != "":
		status = tr.W("export error") + ": " + m.exportErr
		status = tuiWarn.Render(fit(status, m.width))
	case m.exportPath != "":
		status = tr.W("exported") + ": " + m.exportPath
		status = tuiOK.Render(fit(status, m.width))
	case len(m.selected) > 0:
		status = tuiDim.Render(fit(fmt.Sprintf("%s %d", tr.W("selected"), len(m.selected)), m.width))
	default:
		status = fit("", m.width)
	}
	return status + "\n" + tuiDim.Render(fit(hints, m.width))
}

func joinColumns(left, right []string, leftW, rows int) string {
	lines := make([]string, 0, rows)
	for i := 0; i < rows; i++ {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		lines = append(lines, padTo(l, leftW)+tuiSep.Render(" │ ")+r)
	}
	return strings.Join(lines, "\n")
}

func padLines(lines []string, rows int) []string {
	if len(lines) >= rows {
		return lines[:rows]
	}
	for len(lines) < rows {
		lines = append(lines, "")
	}
	return lines
}

func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = displaywidth.TruncateString(s, width, "…")
	if pad := width - displaywidth.String(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func fitRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = displaywidth.TruncateString(s, width, "…")
	if pad := width - displaywidth.String(s); pad > 0 {
		s = strings.Repeat(" ", pad) + s
	}
	return s
}

func padTo(s string, width int) string {
	pad := width - displaywidth.String(s)
	if pad <= 0 {
		return s
	}
	return s + strings.Repeat(" ", pad)
}

func shortOID(oid string) string {
	if len(oid) > 9 {
		return oid[:9]
	}
	return oid
}

func keepPackNames(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}
