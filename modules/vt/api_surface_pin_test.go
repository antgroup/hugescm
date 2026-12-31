package vt

// api_surface_pin_test.go — exported-API golden pin over the modules/vt family; any exported decl/method/field change lands here loud, regen: SEROW_VT_API_WRITE_GOLDEN=1 go test ./modules/vt -run TestAPISurfacePin.

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// surfacePkgs are the delivery-facing modules/vt packages, walked by relative dir.
var surfacePkgs = []string{".", "parser", "crosswords", "grid", "console", "console/vtparse"}

func TestAPISurfacePin(t *testing.T) {
	var lines []string
	for _, dir := range surfacePkgs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if surf := declaredSurface(dir, name); surf != "" {
				lines = append(lines, surf)
			}
		}
	}
	slices.Sort(lines)

	golden := filepath.Join("testdata", "api_surface.txt")
	if _, ok := os.LookupEnv("SEROW_VT_API_WRITE_GOLDEN"); ok {
		f, err := os.Create(golden)
		if err != nil {
			t.Fatalf("write golden: %v", err)
		}
		defer func() { _ = f.Close() }()
		got := sortedLines(lines)
		_, _ = f.WriteString(strings.Join(got, "\n") + "\n")
		t.Logf("golden refreshed: %d lines", len(got))
		return
	}

	data, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read %s: %v (refresh: SEROW_VT_API_WRITE_GOLDEN=1)", golden, err)
	}
	// A Windows checkout may hand back CRLF; compare logical lines.
	want := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	got := sortedLines(lines)

	if len(want) != len(got) || !slices.Equal(want, got) {
		t.Fatalf("exported API surface drifted from %s: want %d lines, got %d lines; first diffs: %s",
			golden, len(want), len(got), strings.Join(firstDiffs(want, got), " | "))
	}
}

// declaredSurface scans one file's exported decls into sorted pin lines.
func declaredSurface(dir, name string) string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
	if err != nil {
		return "ERROR parsing " + filepath.Join(dir, name) + ": " + err.Error()
	}
	var lines []string
	for _, d := range f.Decls {
		switch decl := d.(type) {
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if !n.IsExported() {
							continue
						}
						if decl.Tok == token.CONST {
							// const values are part of the contract (e.g. MaxOscParams=64).
							lines = append(lines, dir+" const "+n.Name+" "+constValueText(fset, s.Type, s.Values))
							continue
						}
						lines = append(lines, dir+" "+decl.Tok.String()+" "+n.Name+" "+formatNodeString(fset, s.Type))
					}
				case *ast.TypeSpec:
					if !s.Name.IsExported() {
						continue
					}
					if s.Assign != token.NoPos {
						lines = append(lines, dir+" type "+s.Name.Name+" = "+formatNodeString(fset, s.Type))
						continue
					}
					lines = append(lines, dir+" type "+s.Name.Name)
					lines = append(lines, typeMembers(dir, fset, s.Type)...)
				}
			}
		case *ast.FuncDecl:
			if !decl.Name.IsExported() {
				continue
			}
			if decl.Recv != nil {
				if recv := recvTypeName(decl.Recv); recv != "" {
					lines = append(lines, dir+" func ("+recv+") "+decl.Name.Name+" "+formatNodeString(fset, decl.Type))
					continue
				}
			}
			lines = append(lines, dir+" func "+decl.Name.Name+" "+formatNodeString(fset, decl.Type))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// typeMembers pins the member surface of exported structs and interfaces.
func typeMembers(dir string, fset *token.FileSet, expr ast.Expr) []string {
	var lines []string
	switch t := expr.(type) {
	case *ast.StructType:
		for _, f := range t.Fields.List {
			for _, n := range f.Names {
				if n.IsExported() {
					lines = append(lines, dir+" ."+n.Name+" "+formatNodeString(fset, f.Type))
				}
			}
			if len(f.Names) == 0 {
				lines = append(lines, dir+" embedded "+formatNodeString(fset, f.Type))
			}
		}
	case *ast.InterfaceType:
		for _, m := range t.Methods.List {
			for _, n := range m.Names {
				if n.IsExported() {
					lines = append(lines, dir+" func (interface) "+n.Name+" "+formatNodeString(fset, m.Type))
				}
			}
			if len(m.Names) == 0 {
				// embedded interface: entering it wholesale is still contract drift.
				lines = append(lines, dir+" embeds "+formatNodeString(fset, m.Type))
			}
		}
	}
	return lines
}

// constValueText renders a const's declared type ("" when untyped) and value literals.
func constValueText(fset *token.FileSet, typ ast.Expr, values []ast.Expr) string {
	if len(values) == 0 {
		return formatNodeString(fset, typ)
	}
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = formatNodeString(fset, v)
	}
	out := formatNodeString(fset, typ)
	if out != "" {
		out += " = "
	} else {
		out = "= "
	}
	return out + strings.Join(parts, ", ")
}

func recvTypeName(fl *ast.FieldList) string {
	if len(fl.List) == 0 {
		return ""
	}
	expr := fl.List[0].Type
	star := ""
	if s, ok := expr.(*ast.StarExpr); ok {
		expr, star = s.X, "*"
	}
	switch e := expr.(type) {
	case *ast.Ident:
		return star + e.Name
	case *ast.IndexExpr: // generic receiver: the type parameter is decoration, the base name is identity
		if id, ok := e.X.(*ast.Ident); ok {
			return star + id.Name + "[T]"
		}
	case *ast.IndexListExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return star + id.Name + "[T]"
		}
	}
	return ""
}

var nodeBuf bytes.Buffer // formatScratch: one-shot render, single test goroutine

func formatNodeString(fset *token.FileSet, node ast.Node) string {
	if node == nil {
		return ""
	}
	nodeBuf.Reset()
	_ = format.Node(&nodeBuf, fset, node)
	return nodeBuf.String()
}

func sortedLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, strings.Split(l, "\n")...)
	}
	slices.Sort(out)
	return out
}

func firstDiffs(want, got []string) []string {
	var diffs []string
	for i := 0; i < max(len(want), len(got)) && len(diffs) < 5; i++ {
		switch {
		case i >= len(want):
			diffs = append(diffs, "+ "+got[i])
		case i >= len(got):
			diffs = append(diffs, "- "+want[i])
		case want[i] != got[i]:
			diffs = append(diffs, "- "+want[i], "+ "+got[i])
		}
	}
	return diffs
}
