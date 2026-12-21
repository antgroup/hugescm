package procosta

import (
	"errors"
	"io/fs"
	"testing"
)

func TestPrepareFillsDefaults(t *testing.T) {
	c, err := Command{Path: "testdata/.keep"}.prepare()
	if err != nil {
		t.Fatal(err)
	}
	if c.Size != DefaultSize {
		t.Errorf("default Size = %v, want %v", c.Size, DefaultSize)
	}
	if len(c.Args) == 0 || c.Args[0] != "testdata/.keep" {
		t.Errorf("default Args = %v, want [testdata/.keep]", c.Args)
	}
	if len(c.Env) == 0 {
		t.Errorf("nil Env should inherit the current environment")
	}
	if c.Path[:1] != "/" {
		t.Errorf("Path should be made absolute, got %q", c.Path)
	}
}

func TestPrepareErrors(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cmd   Command
		stage StartStage
		want  error
	}{
		{"empty path", Command{}, StageConfig, nil},
		{"zero size", Command{Path: "sh", Size: Size{Rows: 24}}, StageConfig, nil},
		{"huge size", Command{Path: "sh", Size: Size{Cols: maxDim + 1, Rows: 24}}, StageConfig, nil},
		{"nul in env", Command{Path: "sh", Env: []string{"a\x00b"}}, StageConfig, nil},
		{"missing executable", Command{Path: "/no/such/program"}, StageExecutable, fs.ErrNotExist},
		{"dir as executable", Command{Path: "testdata"}, StageExecutable, fs.ErrPermission},
		{"dir missing", Command{Path: "testdata/other", Dir: "/no/such/dir"}, StageDirectory, fs.ErrNotExist},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.cmd.prepare(); err == nil {
				t.Fatalf("expected an error")
			} else {
				var se *StartError
				if !errors.As(err, &se) {
					t.Fatalf("%v is not a StartError", err)
				}
				if se.Stage != tt.stage {
					t.Errorf("Stage = %s, want %s", se.Stage, tt.stage)
				}
				if tt.want != nil && !errors.Is(err, tt.want) {
					t.Errorf("errors.Is(%v, %v) = false", err, tt.want)
				}
			}
		})
	}
}

func TestSizeValidate(t *testing.T) {
	for _, tt := range []struct {
		s       Size
		invalid bool
	}{
		{Size{Cols: 80, Rows: 24}, false},
		{Size{Cols: 80, Rows: 24, XPixel: 800, YPixel: 600}, false},
		{Size{Cols: maxDim, Rows: maxDim}, false},
		{Size{}, true},
		{Size{Cols: 0, Rows: 24}, true},
		{Size{Cols: 80, Rows: 0}, true},
		{Size{Cols: maxDim + 1, Rows: 24}, true},
		{Size{Cols: 80, Rows: maxDim + 1}, true},
	} {
		if err := tt.s.validate(); (err == nil) == tt.invalid {
			t.Errorf("Size%+v.validate() = %v", tt.s, err)
		}
	}
}

func TestExitStatusString(t *testing.T) {
	if s := (ExitStatus{Code: 0}).String(); s != "exit status 0" {
		t.Errorf("ExitStatus{Code: 0}.String() = %q", s)
	}
	if s := (ExitStatus{Code: -1, Signal: 15}).String(); s != "signal: terminated" {
		t.Errorf("ExitStatus{Code: -1, Signal: 15}.String() = %q", s)
	}
}
