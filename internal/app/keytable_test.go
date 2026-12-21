package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
)

// The key-drift test: the "?" list and the hint line are
// built from ui.KeyTable, and this test reads the key handlers' own source to
// check the table says the same thing as the code. A key that is handled but
// missing from the table (so missing from "?"), or in the table but handled by
// nothing, fails here.

// handlerFunc names a function whose `case "x":` labels are keys.
type handlerFunc struct{ file, fn string }

// viewHandlers are, per key-table view, the functions that switch on keys.
var viewHandlers = map[string][]handlerFunc{
	ui.KeyAgents:    {{"../agentsview/agents.go", "handleAgentsKey"}, {"../agentsview/answer.go", "answerKey"}},
	ui.KeyOne:       {{"onescreen_keys.go", "oneScreenKey"}},
	ui.KeyInbox:     {{"inbox.go", "inboxKey"}},
	ui.KeyHome:      {{"home.go", "homePanelKey"}},
	ui.KeyGuide:     {{"home.go", "guidePanelKey"}},
	ui.KeyDiffNotes: {{"../agentsview/diff_notes.go", "notesKey"}},
	ui.KeyPipeline:  {{"pipeline.go", "pipelineKey"}},
}

// globalHandlers are the functions for keys that work in every view.
var globalHandlers = []handlerFunc{
	{"update_nav.go", "handleLeftPaneKey"},
}

// constStrings finds the string constants of the package a file is in, so a
// `case answerKeyName:` can be read as "A".
func constStrings(t *testing.T, fset *token.FileSet, file string) map[string]string {
	t.Helper()
	dir := filepath.Dir(file)
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range parsed.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
							if s, err := strconv.Unquote(lit.Value); err == nil {
								out[name.Name] = s
							}
						}
					}
				}
			}
		}
	}
	return out
}

// handledKeys reads the key strings a function switches on. With compares it
// also reads `x == "k"` tests (the global handlers use those for ? and :).
func handledKeys(t *testing.T, h handlerFunc, compares bool) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, h.file, nil, 0)
	if err != nil {
		t.Fatalf("%s: %v", h.file, err)
	}
	consts := constStrings(t, fset, h.file)
	keyOf := func(e ast.Expr) (string, bool) {
		switch v := e.(type) {
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				s, err := strconv.Unquote(v.Value)
				return s, err == nil
			}
		case *ast.Ident:
			s, ok := consts[v.Name]
			return s, ok
		}
		return "", false
	}
	out := map[string]bool{}
	found := false
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != h.fn {
			continue
		}
		found = true
		ast.Inspect(fn, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CaseClause:
				for _, e := range v.List {
					if k, ok := keyOf(e); ok {
						out[k] = true
					}
				}
			case *ast.BinaryExpr:
				if compares && v.Op == token.EQL {
					if k, ok := keyOf(v.Y); ok {
						out[k] = true
					}
				}
			}
			return true
		})
	}
	if !found {
		t.Fatalf("%s has no function %s: the key-drift test needs updating", h.file, h.fn)
	}
	return out
}

func tableKeys(view string) map[string]bool {
	out := map[string]bool{}
	for _, k := range ui.KeysOf(view) {
		for _, key := range k.Keys {
			out[key] = true
		}
	}
	return out
}

func TestEveryKeyInTheTableHasAHandlerAndEveryHandledKeyIsInTheTable(t *testing.T) {
	global := map[string]bool{}
	for _, h := range globalHandlers {
		for k := range handledKeys(t, h, true) {
			global[k] = true
		}
	}
	// The global handlers also hold "q"; the table's KeyAll rows must be
	// exactly what they handle, ignoring the keys that only mean something to
	// the code around them.
	for k := range tableKeys(ui.KeyAll) {
		if !global[k] {
			t.Errorf("%q is in the table for every view but no global handler takes it", k)
		}
	}
	for _, k := range []string{"?", ":", "W", "q"} {
		if !tableKeys(ui.KeyAll)[k] {
			t.Errorf("global key %q is missing from the key table (so from ?)", k)
		}
	}

	for view, funcs := range viewHandlers {
		handled := map[string]bool{}
		for _, h := range funcs {
			for k := range handledKeys(t, h, false) {
				handled[k] = true
			}
		}
		table := tableKeys(view)
		for k := range handled {
			if !table[k] && !tableKeys(ui.KeyAll)[k] {
				t.Errorf("%s: key %q is handled but not in the key table, so ? does not list it", view, k)
			}
		}
		for k := range table {
			if !handled[k] {
				t.Errorf("%s: key %q is in the key table (and ?) but its handler does not take it", view, k)
			}
		}
	}
}

func TestMovedKeysAreHandledByNoViewAndSayWhereTheyWent(t *testing.T) {
	handledBy := map[string]map[string]bool{}
	for view, funcs := range viewHandlers {
		handledBy[view] = map[string]bool{}
		for _, h := range funcs {
			for k := range handledKeys(t, h, false) {
				handledBy[view][k] = true
			}
		}
	}
	global := map[string]bool{}
	for _, h := range globalHandlers {
		for k := range handledKeys(t, h, true) {
			global[k] = true
		}
	}
	for _, c := range paletteCmds {
		for view, was := range c.was {
			for _, k := range strings.Fields(was) {
				if global[k] {
					t.Errorf(":%s says %q moved, but a global handler still takes %q", c.name, k, k)
				}
				if view != ui.KeyAll && handledBy[view][k] {
					t.Errorf(":%s says %q moved out of %s, but %s still handles it", c.name, k, view, view)
				}
			}
		}
	}
}

// The agent letters must not share a key with anything else: no other
// row of the views they work in (Agents, Tree) or of every view, and no key that still says where a moved key went.
func TestAgentLetterKeysClashWithNoOtherKey(t *testing.T) {
	label := map[string]bool{}
	for _, k := range ui.LabelKeys {
		if label[k] {
			t.Errorf("letter %q is listed twice", k)
		}
		label[k] = true
	}
	owners := 0
	for _, k := range ui.KeyTable {
		if len(k.Keys) == len(ui.LabelKeys) && label[k.Keys[0]] {
			owners++
			if k.View != ui.KeyAgents {
				t.Errorf("the letter row is in view %q, not Agents", k.View)
			}
			continue
		}
		for _, key := range k.Keys {
			if label[key] {
				t.Errorf("letter %q is also a key of the %q view (%s)", key, k.View, k.Label)
			}
		}
	}
	if owners != 1 {
		t.Errorf("the table has %d letter rows, want one for Agents", owners)
	}
	for _, c := range paletteCmds {
		for _, was := range c.was {
			for _, k := range strings.Fields(was) {
				if label[k] {
					t.Errorf(":%s says %q moved, but %q is an agent letter", c.name, k, k)
				}
			}
		}
	}
	for _, k := range []string{"A", "B", "D", "G", "N", "P", "R", "W", "Y"} { // capitals Arbor or vim mode takes
		if label[k] {
			t.Errorf("letter %q is taken by a key", k)
		}
	}
}

// Every hint and every "?" row must be built from the table: a hint fragment
// that names a key must name a key the table has for that view.
func TestHintFragmentsNameKeysThatExist(t *testing.T) {
	for _, k := range ui.KeyTable {
		for ctx, frag := range k.Hints {
			view, _, _ := strings.Cut(ctx, "/")
			first, _, _ := strings.Cut(frag, " ")
			if first == "↵" || first == "space" || first == "Esc" || first == "Shift+letter" || first == ":" || first == "PgUp/PgDn" || first == "j/k" || first == "␣" {
				continue
			}
			found := false
			for _, key := range k.Keys {
				found = found || key == first
			}
			if !found {
				t.Errorf("%s row %v: hint %q for %s does not start with one of its keys", view, k.Keys, frag, ctx)
			}
		}
	}
}
