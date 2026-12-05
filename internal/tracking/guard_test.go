package tracking

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// processFields are the fields of tree.Process, a tree.Node's Process, that
// say which process a record stands for. Only this package writes them
// (agent-tracking.md, "Changing it"): every other package goes through WriteProcess,
// ClearProcess, Learn, Adopt, Unadopt and the other writers here, so the rule
// can't drift back out.
var processFields = map[string]bool{
	"TmuxPID": true, "AgentPID": true, "AgentStart": true, "PaneStart": true, "ProcServer": true,
	"ProcAt": true, "ProcUnknown": true, "ClaudeStart": true, "ReplacedPID": true, "ReplacedStart": true,
	"ClaudePID": true, "TmuxPane": true, "TmuxSession": true,
}

const treePkg = "github.com/michaelnkr808/arbor/internal/tree"

// listedPackage is what go list says of one package.
type listedPackage struct {
	ImportPath, Dir, Export string
	GoFiles                 []string
	Standard                bool
}

// TestNoPackageOutsideTrackingWritesTheProcessFields type-checks every
// package of the module and fails for any assignment to a process field (a
// field of a tree.Process, or a tree.Node's Process whole), any tree.Process
// literal, any tree.Node literal that sets Process or has no field names, and
// any whole tree.Node written at once (*n = *other). Two packages are left
// out: this one, which owns the fields, and internal/tree, which defines the
// node and reads and writes it whole from the session file (storage.go):
// that is the saved format, not a decision about which process a record is.
// Test files are not checked: they build the records they test.
func TestNoPackageOutsideTrackingWritesTheProcessFields(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the whole module")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// Every file of the module is checked: this system's build with the
	// scenario hooks (-tags arbor_scenario) and another system's (the files
	// for other systems, such as argv_other.go).
	builds := []struct{ goos, tags string }{{"", "arbor_scenario"}, {"linux", "arbor_scenario"}}
	if runtime.GOOS == "linux" {
		builds[1].goos = "darwin"
	}
	var bad []string
	checked := 0
	for _, b := range builds {
		bad, checked = guardBuild(t, root, b.goos, b.tags, bad, checked)
	}
	if checked < 20 {
		t.Fatalf("only %d packages were checked; the walk is broken", checked)
	}
	sort.Strings(bad)
	for _, b := range uniq(bad) {
		t.Error(b)
	}
}

// guardBuild checks one build (GOOS, tags) of the module, adding what it
// finds to bad.
func guardBuild(t *testing.T, root, goos, tags string, bad []string, checked int) ([]string, int) {
	t.Helper()
	cmd := exec.Command("go", "list", "-export", "-deps", "-tags", tags, "-json=ImportPath,Dir,Export,GoFiles,Standard", "./...")
	cmd.Dir = root
	cmd.Env = os.Environ()
	if goos != "" {
		cmd.Env = append(cmd.Env, "GOOS="+goos, "CGO_ENABLED=0")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list (GOOS=%s): %v\n%s", goos, err, stderr.String())
	}
	var pkgs []listedPackage
	exports := map[string]string{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
		pkgs = append(pkgs, p)
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) { return os.Open(exports[path]) })
	for _, p := range pkgs {
		if p.Standard || !strings.HasPrefix(p.ImportPath, "github.com/michaelnkr808/arbor/") ||
			p.ImportPath == treePkg || p.ImportPath == "github.com/michaelnkr808/arbor/internal/tracking" {
			continue
		}
		var files []*ast.File
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
		}
		info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
		if _, err := (&types.Config{Importer: imp, GoVersion: ""}).Check(p.ImportPath, fset, files, info); err != nil {
			t.Fatalf("type-checking %s: %v", p.ImportPath, err)
		}
		checked++
		report := func(at token.Pos, field string) {
			pos := fset.Position(at)
			rel, _ := filepath.Rel(root, pos.Filename)
			bad = append(bad, rel+":"+strconv.Itoa(pos.Line)+" writes tree.Node."+field)
		}
		nodeField := func(e ast.Expr) (string, bool) {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return "", false
			}
			s := info.Selections[sel]
			if s == nil || s.Kind() != types.FieldVal {
				return "", false
			}
			switch {
			case sel.Sel.Name == "Process" && isNode(s.Recv()): // the whole process at once
				return "Process", true
			case processFields[sel.Sel.Name] && isTreeType(s.Recv(), "Process"):
				return "Process." + sel.Sel.Name, true
			}
			return "", false
		}
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range x.Lhs {
						if name, ok := nodeField(lhs); ok {
							report(lhs.Pos(), name)
						}
						// A whole node written at once (*n = *other) writes
						// every process field.
						if tv, ok := info.Types[lhs]; ok && x.Tok == token.ASSIGN && isNodeValue(tv.Type) {
							report(lhs.Pos(), "(the whole node)")
						}
					}
				case *ast.IncDecStmt:
					if name, ok := nodeField(x.X); ok {
						report(x.Pos(), name)
					}
				case *ast.UnaryExpr:
					if x.Op == token.AND { // &n.TmuxPID handed to something that may write it
						if name, ok := nodeField(x.X); ok {
							report(x.Pos(), name)
						}
					}
				case *ast.CompositeLit:
					tv, ok := info.Types[x]
					if ok && isTreeType(tv.Type, "Process") && len(x.Elts) > 0 {
						report(x.Pos(), "Process (a literal)")
					}
					if ok && isNode(tv.Type) {
						for _, el := range x.Elts {
							kv, ok := el.(*ast.KeyValueExpr)
							if !ok {
								report(el.Pos(), "(an unkeyed literal)")
								break
							}
							if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Process" {
								report(id.Pos(), id.Name)
							}
						}
					}
				}
				return true
			})
		}
	}
	return bad, checked
}

func uniq(s []string) []string {
	var out []string
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// isNodeValue reports whether t is tree.Node itself (not a pointer): a
// value of it written whole.
func isNodeValue(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == treePkg && n.Obj().Name() == "Node"
}

// isNode reports whether t is tree.Node or a pointer to it.
func isNode(t types.Type) bool { return isTreeType(t, "Node") }

// isTreeType reports whether t is the named type of internal/tree, or a
// pointer to it.
func isTreeType(t types.Type, name string) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == treePkg && n.Obj().Name() == name
}
