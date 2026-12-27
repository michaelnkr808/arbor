package programs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var textReaders = []string{"Contains", "HasPrefix", "HasSuffix", "Cut", "CutPrefix", "CutSuffix", "TrimPrefix", "TrimSuffix", "Index", "LastIndex"}

var messageReadsPerFile = map[string]int{
	"internal/agentops/agentfold.go":       2,
	"internal/agentops/endedrow.go":        1,
	"internal/agentops/restore.go":         2,
	"internal/agentops/ship.go":            1,
	"internal/agentsview/agents_picker.go": 1,
	"internal/agentsview/answer.go":        2,
	"internal/agentsview/mcp.go":           3,
	"internal/agentsview/mcp_old.go":       1,
	"internal/agentsview/parked.go":        1,
	"internal/agentsview/start_first.go":   1,
	"internal/app/close.go":                1,
	"internal/app/close_project.go":        1,
	"internal/app/close_turns.go":          1,
	"internal/app/keyburst.go":             4,
	"internal/app/keys_where.go":           3,
	"internal/app/model.go":                1,
	"internal/app/onescreen_panel.go":      2,
	"internal/app/onescreen_switch.go":     1,
	"internal/app/palette.go":              1,
	"internal/app/pipeline.go":             2,
	"internal/app/remote_act.go":           2,
	"internal/app/restore_wait.go":         1,
	"internal/app/resume_text.go":          3,
	"internal/app/update_offer.go":         1,
}

func isAMessage(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return isAMessage(e.X)
	case *ast.SelectorExpr:
		return e.Sel.Name == "notice"
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		return ok && len(e.Args) == 0 && (sel.Sel.Name == "Notice" || sel.Sel.Name == "Error")
	}
	return false
}

func holdsAMessage(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if _, inner := n.(*ast.FuncLit); inner {
			return false
		}
		x, ok := n.(ast.Expr)
		found = found || ok && isAMessage(x)
		return true
	})
	return found
}

func isEmptyText(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && (lit.Value == `""` || lit.Value == "``")
}

func readsAMessage(e, against ast.Expr) bool {
	return isAMessage(e) && !isEmptyText(against) || holdsAMessage(e) && isText(against)
}

func isText(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		word, err := strconv.Unquote(e.Value)
		return err == nil && e.Kind == token.STRING && word != ""
	case *ast.BinaryExpr:
		return isText(e.X) || isText(e.Y)
	}
	return false
}

func messageReadsIn(fset *token.FileSet, file *ast.File) []string {
	var at []string
	ast.Inspect(file, func(n ast.Node) bool {
		found := false
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if ok && slices.Contains(textReaders, sel.Sel.Name) {
				pkg, named := sel.X.(*ast.Ident)
				found = named && pkg.Name == "strings" && slices.ContainsFunc(n.Args, holdsAMessage)
			}
		case *ast.BinaryExpr:
			found = (n.Op == token.EQL || n.Op == token.NEQ) && (readsAMessage(n.X, n.Y) || readsAMessage(n.Y, n.X))
		case *ast.SwitchStmt:
			if n.Tag == nil || !holdsAMessage(n.Tag) {
				break
			}
			found = isAMessage(n.Tag)
			for _, s := range n.Body.List {
				if c, ok := s.(*ast.CaseClause); ok && slices.ContainsFunc(c.List, isText) {
					found = true
				}
			}
		}
		if found {
			at = append(at, fset.Position(n.Pos()).String())
		}
		return true
	})
	return at
}

func TestNoCodeReadsAMessageBackToLearnWhatHappened(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]string{}
	for _, dir := range []string{"internal/app", "internal/agentops", "internal/agentsview"} {
		files, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(dir), "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", dir, len(files), err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			if at := messageReadsIn(fset, file); len(at) > 0 {
				found[dir+"/"+filepath.Base(path)] = at
			}
		}
	}
	for file, at := range found {
		if most := messageReadsPerFile[file]; len(at) > most {
			t.Errorf("%s looks inside a message in %d places, %d are allowed. Hand over what happened as a value, or ask an error with errors.Is. This test can't see a message passed on in a variable such as why, so look for those by hand:\n%s",
				file, len(at), most, strings.Join(at, "\n"))
		}
	}
	for file, most := range messageReadsPerFile {
		if len(found[file]) < most {
			t.Errorf("%s looks inside a message in %d places and %d are allowed: lower its number, or take it off at 0", file, len(found[file]), most)
		}
	}
}

func TestAMessageReadIsSeenInEveryForm(t *testing.T) {
	src := `package x
func f(m *M, h H, err error) bool {
	if strings.Contains(m.notice, "a") || strings.HasPrefix(h.Notice(), "b") || m.notice == "c" || "d" != err.Error() {
		return true
	}
	why, ok := strings.CutPrefix(common.CleanLine(err.Error(), 80), "e")
	switch m.notice {
	case "f", "":
	}
	if m.notice == was || errGone.Error() != (err.Error()) || m.notice[:3] == "Not" {
		return true
	}
	switch h.Notice() {
	case saved:
	}
	return ok && why == "g" && m.notice != "" && strings.Contains(why, "h") && strings.Join(parts, m.notice) == why
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := messageReadsIn(fset, file); len(got) != 10 {
		t.Errorf("found %d reads: %q", len(got), got)
	}
}
