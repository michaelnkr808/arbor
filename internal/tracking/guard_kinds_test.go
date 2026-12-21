package tracking

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// kindsGuardSkip are the files and folders the kinds guard does not read:
// internal/programs owns the row key shape and the runtime words,
// internal/tree reads a saved record's word at load (an empty word is
// Claude Code's), and inboxview's flags name inbox items, not rows.
var kindsGuardSkip = map[string]string{
	"internal/programs":           "owns the row keys and the words",
	"internal/tree":               "the loader's rule for a saved word",
	"internal/inboxview/flags.go": "an inbox item id (\"codex:\"+check id), not a row key",
}

// TestKindsGoThroughTheTable reads every non-test Go file of the module and
// fails for: a "claude:" or "codex:" string (a row key made or read by hand,
// not by the programs row key rule); a record's runtime word compared by
// hand (n.AgentRuntime == ..., which is how a third program was handled as
// Claude); and a function that builds a record's tracking facts
// (tracking.FactsOf) without asking BindsByProcess whether the rule binds
// that record by its process.
func TestKindsGoThroughTheTable(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	files := 0
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if _, skip := kindsGuardSkip[rel]; skip {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			files++
			bad = append(bad, kindsViolations(fset, rel, f)...)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Fatalf("only %d files were read; the walk is broken", files)
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	for left := range kindsProgramLeft {
		if !kindsProgramSeen[left] {
			t.Errorf("%s compares no program word by hand any more: take it off kindsProgramLeft", left)
		}
	}
}

// kindsViolations is what the guard finds in one file.
func kindsViolations(fset *token.FileSet, name string, f *ast.File) []string {
	var bad []string
	at := func(n ast.Node, what string) {
		bad = append(bad, name+":"+strconv.Itoa(fset.Position(n.Pos()).Line)+": "+what)
	}
	inTracking := f.Name.Name == "tracking"
	programLeft := func(n ast.Node, what string) {
		left := name + " " + enclosing(f, n)
		kindsProgramSeen[left] = true
		if kindsProgramLeft[left] == "" {
			at(n, what+" in "+enclosing(f, n)+": ask programs.ByProgram")
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind == token.STRING && (x.Value == `"claude:"` || x.Value == `"codex:"`) {
				at(x, "a row key by hand ("+x.Value+"): use programs.ClaudeKey, CodexKey, KeyID or OfKey")
			}
		case *ast.BinaryExpr:
			if x.Op == token.LOR {
				// "helper OR a broad check": the helper's answer widened by hand.
				for _, pair := range [][2]ast.Expr{{x.X, x.Y}, {x.Y, x.X}} {
					if bindsCall(pair[0]) && !trackingCall(pair[1]) {
						at(x, "tracking's answer widened by hand (BindsByProcess or ListsByProcess || another check)")
					}
				}
				return true
			}
			if x.Op != token.EQL && x.Op != token.NEQ {
				return true
			}
			for _, side := range []ast.Expr{x.X, x.Y} {
				if runtimeWord(side) {
					at(x, "a runtime word compared by hand in "+enclosing(f, x)+": ask programs.ByRuntime, tracking.BindsByProcess or ListsByProcess")
					break
				}
				if programWord(side) {
					programLeft(x, "a program word compared by hand")
					break
				}
			}
		case *ast.SwitchStmt:
			if x.Tag != nil && runtimeWord(x.Tag) {
				at(x, "a switch on a runtime word in "+enclosing(f, x)+": ask programs.ByRuntime")
				return true
			}
			if x.Tag != nil && programWord(x.Tag) || switchNamesAProgram(x) {
				programLeft(x, "a switch on a program word")
			}
		case *ast.FuncDecl:
			if inTracking || x.Body == nil {
				return true
			}
			facts, binds := false, false
			ast.Inspect(x.Body, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == "tracking" {
						facts = facts || sel.Sel.Name == "FactsOf"
						binds = binds || sel.Sel.Name == "BindsByProcess"
					}
				}
				return true
			})
			if facts && !binds {
				at(x, x.Name.Name+" builds tracking facts without tracking.BindsByProcess")
			}
		}
		return true
	})
	return bad
}

const (
	kindsStartPath = "the start path: each program's own flags"
	kindsTyping    = "a typing target's word, set only by answerTargetOf; every key goes through tmuxdesk checkTarget"
	kindsArgv      = "reads a process's command line"
)

var kindsProgramLeft = map[string]string{
	"internal/agentsview/agents_branch.go startAgentInWorktree": kindsStartPath,
	"internal/agentsview/agents_codex.go takeCodexPrompt":       kindsStartPath,
	"internal/agentsview/agents_desk.go tmuxRefusalFor":         kindsStartPath,
	"internal/agentsview/agents_lead.go composed":               kindsStartPath,
	"internal/agentsview/agents_lead.go giveRoleBack":           kindsStartPath,
	"internal/agentsview/agents_picker.go agentOptions":         kindsStartPath,
	"internal/agentsview/agents_picker.go AgentOptions":         kindsStartPath,
	"internal/agentsview/agents_picker.go HandleAgentStarted":   kindsStartPath,
	"internal/agentsview/agents_picker.go withRole":             kindsStartPath,
	"internal/agentsview/agents_resume.go resumeAgent":          kindsStartPath,
	"internal/app/agentstart.go finishCodexOptions":             kindsStartPath,
	"internal/app/agentstart.go resolveAgentAt":                 kindsStartPath,
	"internal/tmuxdesk/start.go checkSessionID":                 kindsStartPath,
	"internal/tmuxdesk/start.go checkProgramFields":             kindsStartPath,
	"internal/tmuxdesk/codexpanes.go IsCodexCommand":            "reads which program a pane runs",
	"internal/tmuxdesk/codexpanes.go IsOpenCodeCommand":         "reads which program a pane runs",
	"internal/setupscan/sessions.go claudeCommand":              kindsArgv,
	"internal/agentsview/answer.go answerTargetOf":              "a started agent on its first question is Claude's",
	"internal/agentsview/answer_all.go allCandidates":           kindsTyping,
	"internal/agentsview/diff_notes.go noteBoxLines":            kindsTyping,
	"internal/agentsview/diff_notes_msg.go composeNotes":        kindsTyping,
	"internal/agentsview/diff_notes_msg.go notesSize":           kindsTyping,
	"internal/agentsview/held.go heldChanged":                   kindsTyping,
	"internal/agentsview/held.go sendHeld":                      kindsTyping,
	"internal/agentsview/agents_team.go teamMembers":            "names a team's members; nothing is typed",
}

var kindsProgramSeen = map[string]bool{}

func programWord(e ast.Expr) bool {
	switch v := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "Program" || v.Sel.Name == "ProgramClaude" || v.Sel.Name == "ProgramCodex" || v.Sel.Name == "ProgramOpenCode"
	case *ast.Ident:
		return v.Name == "ProgramClaude" || v.Name == "ProgramCodex" || v.Name == "ProgramOpenCode"
	}
	return false
}

func switchNamesAProgram(s *ast.SwitchStmt) bool {
	for _, st := range s.Body.List {
		for _, e := range st.(*ast.CaseClause).List {
			lit, ok := ast.Unparen(e).(*ast.BasicLit)
			if programWord(e) || runtimeWord(e) || ok && (lit.Value == `"claude"` || lit.Value == `"codex"` || lit.Value == `"opencode"`) {
				return true
			}
		}
	}
	return false
}

// runtimeWord reports whether e is a runtime word: a field named
// AgentRuntime or Runtime, or tree's RuntimeClaude or RuntimeCodex.
func runtimeWord(e ast.Expr) bool {
	switch v := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "AgentRuntime" || v.Sel.Name == "Runtime" || v.Sel.Name == "RuntimeClaude" || v.Sel.Name == "RuntimeCodex"
	case *ast.Ident:
		return v.Name == "RuntimeClaude" || v.Name == "RuntimeCodex" || v.Name == "runtimeClaude" || v.Name == "runtimeCodex"
	}
	return false
}

// bindsCall reports whether e is a plain call of tracking.BindsByProcess or
// ListsByProcess (not negated).
func bindsCall(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && isIdent(sel.X, "tracking") && (sel.Sel.Name == "BindsByProcess" || sel.Sel.Name == "ListsByProcess")
}

// trackingCall reports whether e is a call of any tracking function.
func trackingCall(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := c.Fun.(*ast.SelectorExpr)
	return ok && isIdent(sel.X, "tracking")
}

func isIdent(e ast.Expr, name string) bool { id, ok := e.(*ast.Ident); return ok && id.Name == name }

// enclosing is the name of the function declaration n is in ("" at top level).
func enclosing(f *ast.File, n ast.Node) string {
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Pos() <= n.Pos() && n.End() <= fd.End() {
			return fd.Name.Name
		}
	}
	return ""
}

// The guard catches a second, hand-written condition: an Index built from
// every record not Codex (the old broad check, which let a third program in
// as Claude), the helper's answer widened by hand, a listing's word compared
// by hand, a key made by hand, and facts built with no check at all.
func TestKindsGuardCatchesAHandWrittenCondition(t *testing.T) {
	src := `package app

func trackFacts(nodes []*tree.Node) (out []tracking.RecordFacts) {
	for _, n := range nodes {
		if n.Type == tree.NodeAgent && n.AgentRuntime != tree.RuntimeCodex {
			out = append(out, tracking.FactsOf("p", n, false))
		}
	}
	return out
}

func key(id string) string { return "claude:" + id }

func moreFacts(n *tree.Node) tracking.RecordFacts { return tracking.FactsOf("p", n, false) }

func widened(n *tree.Node) (out []tracking.RecordFacts) {
	if tracking.BindsByProcess(n) || n.Type == tree.NodeAgent {
		out = append(out, tracking.FactsOf("p", n, false))
	}
	return out
}

func listing(e AgentEntry) bool { return e.Worker || e.Runtime == tree.RuntimeCodex }

func talk(t answerTarget) bool { return t.Program == "opencode" }

func pick(r Row, p string) {
	switch r.Runtime {
	case "opencode":
	}
	switch p {
	case tmuxdesk.ProgramCodex:
	}
}

func good(n *tree.Node, e AgentEntry) (out []tracking.RecordFacts) {
	if tracking.BindsByProcess(n) || tracking.FollowsNothing(n) {
		out = append(out, tracking.FactsOf("p", n, false))
	}
	_ = !tracking.BindsByProcess(n) || n.Outside
	_ = e.Worker || !tracking.ListsByProcess(e.Runtime)
	return out
}
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(kindsViolations(fset, "x.go", f), "\n")
	for _, want := range []string{
		"x.go:5: a runtime word compared by hand in trackFacts", "x.go:3: trackFacts builds tracking facts",
		"x.go:12: a row key by hand", "x.go:14: moreFacts builds tracking facts",
		"x.go:17: tracking's answer widened by hand", "x.go:23: a runtime word compared by hand in listing",
		"x.go:25: a program word compared by hand in talk", "x.go:28: a switch on a runtime word in pick",
		"x.go:31: a switch on a program word in pick",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the guard missed %q; it found:\n%s", want, got)
		}
	}
	for _, line := range []string{"x.go:37:", "x.go:40:", "x.go:41:"} {
		if strings.Contains(got, line) {
			t.Errorf("the guard refused a converted caller (%s):\n%s", line, got)
		}
	}
}
