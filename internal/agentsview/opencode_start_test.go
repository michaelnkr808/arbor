package agentsview

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func openCodeChoice() AgentChoice {
	return AgentChoice{Kind: ChoicePlain, Model: "opencode/big-pickle", Effort: "high", PickSkip: true, Flags: "--verbose", startProgram: tmuxdesk.ProgramOpenCode, from: &agentPicker{}}
}

func TestEveryOpenCodeStartRefusesAKeyFromAPaste(t *testing.T) {
	pasted := openCodeChoice()
	pasted.from.armPasted = true
	orphan := openCodeChoice()
	orphan.from = nil
	openCodeOnPath(t, true)
	for name, c := range map[string]AgentChoice{"pasted": pasted, "no picker": orphan} {
		r := newBranchRig(t, tree.RuntimeClaude)
		folder := r.s.startAgent(c, "oc")
		worktree := r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: "oc", Base: "main"})
		if folder != nil || worktree != nil || len(r.opts) != 0 || !strings.Contains(r.h.notice, "came in a paste") {
			t.Errorf("%s: folder %v worktree %v starts %d notice %q", name, folder != nil, worktree != nil, len(r.opts), r.h.notice)
		}
	}
}

func TestAPastedAnswerToTheWhereQuestionKeepsItOpen(t *testing.T) {
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.agents.Prompt.where = &wherePlan{Choice: openCodeChoice(), Name: "oc", Base: "main"}
	r.s.SetKeyPasted(true)
	for _, key := range []string{"enter", "f"} {
		if cmd := r.s.answerWhere(key); cmd != nil || r.s.agents.Prompt.where == nil || !strings.Contains(r.h.notice, "came in a paste") {
			t.Errorf("%s: cmd %v notice %q", key, cmd != nil, r.h.notice)
		}
	}
	r.s.SetKeyPasted(false)
	if cmd := r.s.answerWhere("f"); cmd == nil {
		t.Errorf("a typed f did not start: %q", r.h.notice)
	}
}

func TestThePickersPlainChoiceStartsOpenCodeWithOnlyItsFolderNameAndModel(t *testing.T) {
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgent(openCodeChoice(), "oc"))
	if len(r.opts) != 1 {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	o := r.opts[0]
	if o.Program != tmuxdesk.ProgramOpenCode || o.Model != "opencode/big-pickle" || o.Name != "oc" || o.Dir != r.alpha.Path {
		t.Errorf("options %+v", o)
	}
	if o.PromptFile != "" || o.Args != nil || o.ExtraFlags != nil || o.SkipPermissions || o.Effort != "" || len(o.ExtraEnv) != 0 || o.Fork != nil || o.Resume != "" || !tmuxdesk.OpenCodeSessionID(o.SessionID) {
		t.Errorf("options carry more than a folder, a name and a model: %+v", o)
	}
	if st := r.s.agents.Started["oc"]; st.Program != tmuxdesk.ProgramOpenCode {
		t.Errorf("started %+v", st)
	}
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "oc" {
				t.Errorf("a Claude starting row for it: %+v", row)
			}
		}
	}
}

func TestAnOpenCodeStartInAWorktreeIsRecordedUnderItsOwnWordAndKey(t *testing.T) {
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgentInWorktree(&wherePlan{Choice: openCodeChoice(), Name: "oc", Base: "main"}))
	var n *tree.Node
	for _, x := range r.h.tree.State().Nodes {
		if x.Process.TmuxSession == "oc" {
			n = x
		}
	}
	if n == nil || len(r.opts) != 1 || r.opts[0].Program != tmuxdesk.ProgramOpenCode {
		t.Fatalf("no record: %+v, notice %q", r.opts, r.h.notice)
	}
	n.LiveKey = ""
	if n.AgentRuntime != "opencode" || !n.Kept || n.WorktreePath == "" || tracking.BindsByProcess(n) || tracking.FollowsNothing(n) || tracking.RecordKey(n) != "opencode:oc" {
		t.Errorf("record %+v key %q", n, tracking.RecordKey(n))
	}
}

func TestAProgramTheTableRefusesCannotStartFromThePickersPlainChoice(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	for program, k := range map[string]programs.Kind{"zzz": programs.ByProgram("zzz")} {
		c := openCodeChoice()
		c.startProgram = program
		if _, problem := r.s.AgentOptions(c, "x"); problem == "" || problem != k.Rule(programs.StartPicker).Reason {
			t.Errorf("%s: %q", program, problem)
		}
	}
	if opts, problem := r.s.AgentOptions(AgentChoice{Kind: ChoicePlain}, "x"); problem != "" || opts.Program != "" || !opts.NameAsSession {
		t.Errorf("the plain choice: %+v %q", opts, problem)
	}
}

func TestAnOpenCodePaneIsARunningRowFollowedByItsKey(t *testing.T) {
	s, _, alpha, _ := newState(t)
	s.agents.OpenCodePanes = []CodexPane{{Name: "oc", Path: alpha.Path, PaneID: "%3", ProjectID: alpha.ID, ProjectName: "alpha", Found: true}, {Name: "cl", Path: alpha.Path, PaneID: "%4", ProjectID: alpha.ID, ProjectName: "alpha", Found: true}}
	s.agents.TmuxNames = map[string]string{"x": "cl"}
	var row *Row
	for _, r := range s.treeRows() {
		if r.TmuxName == "cl" && r.Runtime == "opencode" {
			t.Errorf("a Claude session's name got an OpenCode row")
		}
		if r.Key == "opencode:oc" {
			r := r
			row = &r
		}
	}
	if row == nil {
		t.Fatal("no row")
	}
	if row.Runtime != "opencode" || row.State != "unknown" || row.Session != nil || row.ProjectID != alpha.ID || IsStartingRow(*row) {
		t.Errorf("row %+v", row)
	}
	if d := s.UnlistedDetail(*row); !strings.Contains(d.Hint, "An OpenCode agent: OpenCode does not ask before it edits files or runs commands") || d.Project != "alpha" {
		t.Errorf("detail %+v", d)
	}
	es := s.TreeEntriesByProject()[alpha.ID]
	if len(es) != 1 || es[0].Key != "opencode:oc" || es[0].Runtime != "opencode" || es[0].ID != "oc" || es[0].Worktree != alpha.Path || es[0].State != "" {
		t.Errorf("entries %+v", es)
	}
}

func TestOnlyThePickersProgramLineCanSetAnOpenCodeStart(t *testing.T) {
	if slices.Contains(workspace.Backends, programs.IDOpenCode) {
		t.Error("an identity can name OpenCode")
	}
	var bad []string
	for _, root := range []string{"../../internal", "../../cmd"} {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "/tmuxdesk/") || strings.Contains(path, "/programs/") {
				return nil
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			fn := ""
			at := func(n ast.Node) {
				bad = append(bad, filepath.Base(path)+" "+fn+":"+strconv.Itoa(fset.Position(n.Pos()).Line))
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if d, ok := n.(*ast.FuncDecl); ok {
					fn = d.Name.Name
				}
				switch x := n.(type) {
				case *ast.KeyValueExpr:
					if id, ok := x.Key.(*ast.Ident); ok && (id.Name == "startProgram" || id.Name == "pickedProgram" || id.Name == "Program" && opensOpenCode(x.Value)) {
						at(x)
					}
				case *ast.AssignStmt:
					for i, l := range x.Lhs {
						if sel, ok := l.(*ast.SelectorExpr); ok && (sel.Sel.Name == "startProgram" || sel.Sel.Name == "pickedProgram" || sel.Sel.Name == "Program" && i < len(x.Rhs) && opensOpenCode(x.Rhs[i])) {
							at(x)
						}
					}
				}
				return true
			})
			return nil
		})
	}
	if len(bad) != 2 || !strings.HasPrefix(bad[0], "agents_picker.go syncPicker:") || !strings.HasPrefix(bad[1], "agents_picker_program.go cycleProgram:") {
		t.Errorf("an OpenCode start is set outside the Program line (cycleProgram sets it, syncPicker copies it): %v", bad)
	}
}

func opensOpenCode(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == "ProgramOpenCode"
	case *ast.BasicLit:
		return v.Value == `"opencode"`
	}
	return false
}
