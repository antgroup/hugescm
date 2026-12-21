package procosta

import "testing"

func TestIndexProcs(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 1000, name: "pwsh"},
		{pid: 201, parent: 100, start: 3000, name: "cmd"},
		{pid: 200, parent: 100, start: 2000, name: "powershell"},
		{pid: 202, parent: 100, start: 4000, name: "CONHOST.EXE"},
		{pid: 203, parent: 100, start: 500, name: "stale"},
		{pid: 204, parent: 999, start: 9000, name: "other"},
	}
	byPID, newest := indexProcs(procs)
	if got := byPID[201].name; got != "cmd" {
		t.Fatalf("byPID[201].name = %q, want cmd", got)
	}
	if got := newest[100]; got != 201 {
		t.Fatalf("newest[100] = %d, want 201 (newest, conhost skipped, stale excluded)", got)
	}
	if got := newest[999]; got != 204 {
		t.Fatalf("newest[999] = %d, want 204 (parent outside the snapshot)", got)
	}
	if got := newest[1]; got != 100 {
		t.Fatalf("newest[1] = %d, want 100", got)
	}
	if got := newest[555]; got != 0 {
		t.Fatalf("newest[555] = %d, want 0", got)
	}
}

func TestIndexProcsEmpty(t *testing.T) {
	byPID, newest := indexProcs(nil)
	if len(byPID) != 0 || len(newest) != 0 {
		t.Fatalf("len(byPID) = %d, len(newest) = %d, want 0/0", len(byPID), len(newest))
	}
}

func TestShouldDescendAndNeedArgs(t *testing.T) {
	cases := []struct {
		name    string
		descend bool
		need    bool
	}{
		{"cmd", true, true},
		{"CMD.EXE", true, true},
		{`C:\Windows\System32\cmd.exe`, true, true},
		{"powershell", true, true},
		{"pwsh.exe", true, true},
		{"bash", true, true},
		{"wsl", true, true},
		{"node", true, true},
		{"node.exe", true, true},
		{"bun", true, true},
		{"deno", true, true},
		{"python", true, true},
		{"python3", true, true},
		{"ruby", true, true},
		{"perl", true, true},
		{"php", true, true},
		{"claude", false, false},
		{"vim", false, false},
		{"docker", false, false},
		{"notepad.exe", false, false},
		{"", false, true},
	}
	for _, tc := range cases {
		if got := shouldDescend(tc.name); got != tc.descend {
			t.Errorf("shouldDescend(%q) = %v, want %v", tc.name, got, tc.descend)
		}
		if got := needArgs(tc.name); got != tc.need {
			t.Errorf("needArgs(%q) = %v, want %v", tc.name, got, tc.need)
		}
	}
}

func TestProcBaseName(t *testing.T) {
	cases := map[string]string{
		"cmd.exe":            "cmd",
		`C:\Windows\cmd.exe`: "cmd",
		"/usr/bin/python3":   "python3",
		"Node.EXE":           "Node",
		"bash":               "bash",
		"":                   "",
	}
	for in, want := range cases {
		if got := procBaseName(in); got != want {
			t.Errorf("procBaseName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestForegroundPIDDirectAgent(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "claude"},
	}
	byPID, newest := indexProcs(procs)
	argsFor := func(uint32) []string {
		t.Fatal("concrete program must not read args")
		return nil
	}
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 200 {
		t.Fatalf("foregroundPID = %d, want direct agent 200", got)
	}
}

func TestForegroundPIDGrandchildAgent(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "cmd"},
		{pid: 201, parent: 200, start: 30, name: "claude"},
	}
	byPID, newest := indexProcs(procs)
	argsFor := func(pid uint32) []string {
		if pid != 200 {
			t.Fatalf("args read for unexpected pid %d", pid)
		}
		return nil
	}
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 201 {
		t.Fatalf("foregroundPID = %d, want agent grandchild 201", got)
	}
}

func TestForegroundPIDLauncherAgentFromArgs(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "node"},
	}
	byPID, newest := indexProcs(procs)
	calls := 0
	argsFor := func(pid uint32) []string {
		calls++
		return []string{"node", `C:\x\node_modules\claude\cli.js`}
	}
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 200 {
		t.Fatalf("foregroundPID = %d, want launcher 200 identified as agent", got)
	}
	if calls != 1 {
		t.Fatalf("argsFor calls = %d, want 1", calls)
	}
}

func TestForegroundPIDConcreteProgramDoesNotDescend(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "vim"},
		{pid: 201, parent: 200, start: 30, name: "claude"},
	}
	byPID, newest := indexProcs(procs)
	argsFor := func(uint32) []string {
		t.Fatal("concrete program must not read args")
		return nil
	}
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 200 {
		t.Fatalf("foregroundPID = %d, want concrete program 200, not its child", got)
	}
}

func TestForegroundPIDDepthCap(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "cmd"},
		{pid: 201, parent: 200, start: 30, name: "powershell"},
		{pid: 202, parent: 201, start: 40, name: "pwsh"},
		{pid: 203, parent: 202, start: 50, name: "bash"},
		{pid: 204, parent: 203, start: 60, name: "claude"},
	}
	byPID, newest := indexProcs(procs)
	argsFor := func(uint32) []string { return nil }
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 200 {
		t.Fatalf("foregroundPID = %d, want direct child 200 when the agent is 5 levels down", got)
	}
	procs[4].name = "claude"
	byPID, newest = indexProcs(procs)
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 203 {
		t.Fatalf("foregroundPID = %d, want deepest allowed agent 203", got)
	}
}

func TestForegroundPIDNoAgentReturnsDirectChild(t *testing.T) {
	procs := []procEntry{
		{pid: 100, parent: 1, start: 10, name: "pwsh"},
		{pid: 200, parent: 100, start: 20, name: "cmd"},
		{pid: 201, parent: 200, start: 30, name: "node"},
	}
	byPID, newest := indexProcs(procs)
	argsFor := func(uint32) []string { return nil }
	if got := foregroundPID(byPID, newest, 100, argsFor); got != 200 {
		t.Fatalf("foregroundPID = %d, want direct child 200", got)
	}
	if got := foregroundPID(map[uint32]procEntry{}, map[uint32]uint32{}, 100, argsFor); got != 0 {
		t.Fatalf("foregroundPID = %d, want 0 with no children", got)
	}
}
