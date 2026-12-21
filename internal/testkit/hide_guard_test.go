package testkit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var hideGuardExceptions = map[string]bool{
	"internal/scenario": true,
}

var hiddenPrograms = []string{"claude", "codex", "opencode", "grok", "agy", "muse"}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test folder")
		}
		dir = parent
	}
}

func isHideCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if x, ok := fun.X.(*ast.Ident); !ok || x.Name != "testkit" || fun.Sel.Name != "HideFromPath" {
			return false
		}
	case *ast.Ident:
		if fun.Name != "HideFromPath" {
			return false
		}
	default:
		return false
	}
	var got []string
	for _, arg := range call.Args {
		lit, ok := arg.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return false
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return false
		}
		got = append(got, s)
	}
	sort.Strings(got)
	want := append([]string(nil), hiddenPrograms...)
	sort.Strings(want)
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func bodyHides(body *ast.BlockStmt, funcs map[string][]*ast.FuncDecl, depth int) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || found {
			return !found
		}
		if isHideCall(call) {
			found = true
			return false
		}
		if id, ok := call.Fun.(*ast.Ident); ok && depth > 0 {
			for _, fn := range funcs[id.Name] {
				if fn.Body != nil && bodyHides(fn.Body, funcs, depth-1) {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

type testPackage struct {
	dir        string
	mains      []*ast.FuncDecl
	funcs      map[string][]*ast.FuncDecl
	hasTests   bool
	parseError error
}

func readTestPackages(t *testing.T, root string) []*testPackage {
	t.Helper()
	byDir := map[string]*testPackage{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if onlyWhenLive(data) {
			return nil
		}
		dir := filepath.Dir(path)
		pkg := byDir[dir]
		if pkg == nil {
			pkg = &testPackage{dir: dir, funcs: map[string][]*ast.FuncDecl{}}
			byDir[dir] = pkg
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, data, 0)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			pkg.funcs[fn.Name.Name] = append(pkg.funcs[fn.Name.Name], fn)
			if fn.Name.Name == "TestMain" {
				pkg.mains = append(pkg.mains, fn)
			}
			if strings.HasPrefix(fn.Name.Name, "Test") && fn.Name.Name != "TestMain" {
				pkg.hasTests = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var pkgs []*testPackage
	for _, p := range byDir {
		pkgs = append(pkgs, p)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].dir < pkgs[j].dir })
	return pkgs
}

func onlyWhenLive(data []byte) bool {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//go:build") {
			return strings.TrimSpace(strings.TrimPrefix(line, "//go:build")) == "live"
		}
		if strings.HasPrefix(line, "package ") {
			return false
		}
	}
	return false
}

func TestEveryTestPackageHidesTheRealPrograms(t *testing.T) {
	root := moduleRoot(t)
	pkgs := readTestPackages(t, root)
	if len(pkgs) < 10 {
		t.Fatalf("found only %d packages with tests; the walk is broken", len(pkgs))
	}
	for _, pkg := range pkgs {
		rel, err := filepath.Rel(root, pkg.dir)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		if hideGuardExceptions[rel] || !pkg.hasTests {
			continue
		}
		if len(pkg.mains) == 0 {
			t.Errorf("%s has tests and no TestMain that calls testkit.HideFromPath(%q, %q, %q, %q, %q, %q)", rel, "claude", "codex", "opencode", "grok", "agy", "muse")
			continue
		}
		for _, main := range pkg.mains {
			if !bodyHides(main.Body, pkg.funcs, 2) {
				t.Errorf("%s: a TestMain does not call testkit.HideFromPath(%q, %q, %q, %q, %q, %q)", rel, "claude", "codex", "opencode", "grok", "agy", "muse")
			}
		}
	}
}

func TestTheHideGuardNamesOnlyRealPackages(t *testing.T) {
	root := moduleRoot(t)
	for rel := range hideGuardExceptions {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("the exception %s is not a folder in the repo: %v", rel, err)
		}
	}
}
