package crane

// i18n_ui_test.go is the Chinese catalog's shutter: the workbench, the
// cheat sheet and the settings window render translated copy, and the
// PNG probes record the frames.

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/i18n"
)

func TestChineseLocaleFrames(t *testing.T) {
	dir := t.TempDir()
	withConfigFile(t, dir)
	resetAppState()
	t.Cleanup(resetAppState)
	if err := app.loadConfig(); err != nil {
		t.Fatal(err)
	}
	app.setSettingLanguage("zh-CN")
	if got := i18n.Language(); got != "zh-CN" {
		t.Fatalf("language = %q", got)
	}
	repo := dumpGitRepo(t)
	if err := app.openTab(repo); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, 1100, 720)
	tr.SetDark(true)
	pump(tr, 6)
	// The workbench's own copy: the list head, the empty diff seat and
	// the status card.
	for _, want := range []string{"更改", "未选择文件", "上次提交"} {
		if !tr.HasText(want) {
			t.Errorf("workbench lacks %q: %v", want, tr.Texts())
		}
	}
	writePNG(t, "workbench-zh", tr)

	// The cheat sheet lists the translated groups and actions.
	tr.Key(ui.Cmd, ui.KeySlash)
	pump(tr, 3)
	if !app.helpOpen {
		t.Fatal("cheat sheet did not open")
	}
	for _, want := range []string{"键盘快捷键", "全局", "命令中心", "新建终端标签"} {
		if !tr.HasText(want) {
			t.Errorf("cheat sheet lacks %q: %v", want, tr.Texts())
		}
	}
	writePNG(t, "shortcuts-zh", tr)
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)

	// The Command Center's float copy.
	tr.Key(ui.Cmd, ui.KeyP)
	pump(tr, 3)
	for _, want := range []string{"搜索文件", "文件"} {
		if !tr.HasText(want) {
			t.Errorf("command center lacks %q: %v", want, tr.Texts())
		}
	}
	writePNG(t, "commandcenter-zh", tr)
	tr.Key(0, ui.KeyEscape)
	pump(tr, 2)

	// The settings keyboard pane and its edited dialog.
	app.settingsPane = 2
	str := ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	str.SetDark(true)
	pump(str, 5)
	for _, want := range []string{"全局", "命令中心", "绑定说明"} {
		if !str.HasText(want) {
			t.Errorf("keyboard pane lacks %q: %v", want, str.Texts())
		}
	}
	writePNG(t, "settings-keyboard-zh", str)

	app.settingsPane = 0
	str = ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	str.SetDark(true)
	pump(str, 5)
	for _, want := range []string{"界面字体", "语言", "跟随系统"} {
		if !str.HasText(want) {
			t.Errorf("appearance pane lacks %q: %v", want, str.Texts())
		}
	}
	writePNG(t, "settings-appearance-zh", str)

	app.settingsPane = 3
	str = ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	str.SetDark(true)
	pump(str, 5)
	for _, want := range []string{"启动目录", "回滚行数", "配置档"} {
		if !str.HasText(want) {
			t.Errorf("startup pane lacks %q: %v", want, str.Texts())
		}
	}
	writePNG(t, "settings-startup-zh", str)

	app.settingsPane = 4
	str = ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	str.SetDark(true)
	pump(str, 5)
	for _, want := range []string{"版本", "构建时间", "Go 运行时"} {
		if !str.HasText(want) {
			t.Errorf("about pane lacks %q: %v", want, str.Texts())
		}
	}
	writePNG(t, "settings-about-zh", str)

	// The chord editor opens from a row click.
	app.settingsPane = 2
	str = ui.NewTester(app.settingsWindowView, settingsWinW, settingsWinH)
	str.SetDark(true)
	pump(str, 5)
	clickText(t, str, "Ctrl+P")
	pump(str, 3)
	if !app.keyEditOpen || !str.HasText("编辑快捷键") {
		t.Fatalf("chord editor did not open: open=%v texts=%v", app.keyEditOpen, str.Texts())
	}
	writePNG(t, "settings-keyedit-zh", str)
}
