package programs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var nameMethods = []string{"IsClaudeCode", "IsCodex", "IsOpenCode", "IsGrok", "IsAntigravity", "IsMuse", "IsClaudeKey", "IsCodexKey", "Limited", "Basic"}

var nameConstants = regexp.MustCompile(`^(ID|Program|Backend|Runtime|runtime|MCP)?(ClaudeCode|Claude|Codex|OpenCode|Grok|Antigravity|Muse)$`)

var nameWords = []string{"claude", "claudecode", "codex", "opencode", "grok", "agy", "antigravity", "muse"}

var nameCheckReasons = map[string]string{
	"cmd/arbor":             "sends a turn report and act to the code that types into that program",
	"internal/agentops":     "starts, stops, copies and matches each program's own sessions",
	"internal/agentsview":   "reads each program's screens and files, and picks the start each one takes",
	"internal/app":          "runs each program's own close, autopilot and usage readers",
	"internal/autopilot":    "reads each program's own usage stop",
	"internal/common":       "turns a saved program word into its name",
	"internal/convsearch":   "reads Claude Code's and Codex's transcript formats",
	"internal/inboxview":    "reads a lead's Claude Code session",
	"internal/keys":         "checks the Settings provider word",
	"internal/modellist":    "checks OpenCode's provider/model names",
	"internal/musecli":      "recognises Muse Code's own process",
	"internal/outsidecheck": "runs the Codex or custom outside checker",
	"internal/review":       "runs a review on the provider it was asked for",
	"internal/settingsview": "shows each provider's own sign-in and settings",
	"internal/setupscan":    "recognises Claude Code's own processes",
	"internal/tmuxdesk":     "builds each program's command line and types into its input box",
	"internal/tracking":     "follows a Claude Code start before its session is listed",
	"internal/workspace":    "writes each program's own MCP form and checks identity files",
}

var nameChecksPerFile = map[string]int{
	"cmd/arbor/agentprograms.go":                   1,
	"cmd/arbor/act.go":                             2,
	"cmd/arbor/worker.go":                          1,
	"internal/agentops/agentfold.go":               8,
	"internal/agentops/agents.go":                  5,
	"internal/agentops/codexruns.go":               4,
	"internal/agentops/conversation.go":            13,
	"internal/agentops/cutstart.go":                1,
	"internal/agentops/endedrow.go":                1,
	"internal/agentops/livemodel.go":               2,
	"internal/agentops/provider_pick.go":           1,
	"internal/agentops/refresh_check.go":           1,
	"internal/agentsview/agents_background.go":     6,
	"internal/agentsview/agents_branch.go":         3,
	"internal/agentsview/agents_codex.go":          10,
	"internal/agentsview/agents_codexconv.go":      1,
	"internal/agentsview/agents_desk.go":           11,
	"internal/agentsview/agents_launch_mode.go":    2,
	"internal/agentsview/agents_lead.go":           6,
	"internal/agentsview/agents_menu.go":           1,
	"internal/agentsview/agents_noclaude.go":       1,
	"internal/agentsview/agents_opencodefail.go":   1,
	"internal/agentsview/agents_opencodescreen.go": 1,
	"internal/agentsview/agents_picker.go":         29,
	"internal/agentsview/agents_picker_memory.go":  4,
	"internal/agentsview/agents_picker_program.go": 12,
	"internal/agentsview/agents_program_tokens.go": 2,
	"internal/agentsview/agents_restore.go":        5,
	"internal/agentsview/agents_resume.go":         7,
	"internal/agentsview/agents_specialists.go":    2,
	"internal/agentsview/agents_start_again.go":    1,
	"internal/agentsview/agents_team.go":           6,
	"internal/agentsview/agents_tree.go":           3,
	"internal/agentsview/agents_trust.go":          3,
	"internal/agentsview/agents_workers.go":        7,
	"internal/agentsview/answer.go":                11,
	"internal/agentsview/answer_all.go":            1,
	"internal/agentsview/diff_notes_msg.go":        2,
	"internal/agentsview/headless.go":              3,
	"internal/agentsview/headless_list.go":         2,
	"internal/agentsview/held.go":                  20,
	"internal/agentsview/live.go":                  2,
	"internal/agentsview/mail.go":                  2,
	"internal/agentsview/maildrop.go":              2,
	"internal/agentsview/mcp_old.go":               7,
	"internal/agentsview/mcp_signin.go":            4,
	"internal/agentsview/mcp_status.go":            5,
	"internal/agentsview/notify.go":                2,
	"internal/agentsview/reply_project.go":         1,
	"internal/agentsview/side.go":                  4,
	"internal/agentsview/starting.go":              2,
	"internal/app/agentstart.go":                   18,
	"internal/app/autopilot.go":                    14,
	"internal/app/close.go":                        2,
	"internal/app/close_message.go":                14,
	"internal/app/close_project.go":                1,
	"internal/app/host_home.go":                    1,
	"internal/app/host_tree.go":                    1,
	"internal/app/inbox.go":                        1,
	"internal/app/inbox_requests.go":               1,
	"internal/app/noclaude_guard.go":               3,
	"internal/app/onescreen.go":                    5,
	"internal/app/onescreen_detail.go":             4,
	"internal/app/onescreen_keys.go":               2,
	"internal/app/onescreen_overlay.go":            3,
	"internal/app/outsidecheck.go":                 1,
	"internal/app/outsidehost.go":                  1,
	"internal/app/owncmds.go":                      1,
	"internal/app/usage_pins.go":                   3,
	"internal/autopilot/autopilot.go":              2,
	"internal/autopilot/runner.go":                 3,
	"internal/common/provider.go":                  1,
	"internal/common/settings.go":                  7,
	"internal/convsearch/scan.go":                  2,
	"internal/inboxview/leads.go":                  1,
	"internal/keys/settings.go":                    1,
	"internal/modellist/modellist.go":              1,
	"internal/musecli/sessions.go":                 1,
	"internal/outsidecheck/outsidecheck.go":        2,
	"internal/review/auto.go":                      1,
	"internal/review/codexmodels.go":               3,
	"internal/review/model.go":                     8,
	"internal/review/review.go":                    6,
	"internal/settingsview/backends.go":            5,
	"internal/settingsview/roles.go":               4,
	"internal/settingsview/state.go":               5,
	"internal/setupscan/carry.go":                  1,
	"internal/setupscan/requirements.go":           1,
	"internal/setupscan/sessions.go":               1,
	"internal/tmuxdesk/answer.go":                  46,
	"internal/tmuxdesk/claudeprog.go":              1,
	"internal/tmuxdesk/codex_gitwrite.go":          2,
	"internal/tmuxdesk/codex_mail.go":              2,
	"internal/tmuxdesk/codexpanes.go":              5,
	"internal/tmuxdesk/mcp.go":                     16,
	"internal/tmuxdesk/quit.go":                    11,
	"internal/tmuxdesk/restore.go":                 1,
	"internal/tmuxdesk/start.go":                   12,
	"internal/tracking/kinds.go":                   1,
	"internal/workspace/held.go":                   5,
	"internal/workspace/mcpprog.go":                22,
	"internal/workspace/requests.go":               3,
	"internal/workspace/roles.go":                  7,
	"internal/workspace/workers.go":                1,
}

func namesAProgram(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return nameConstants.MatchString(e.Name)
	case *ast.SelectorExpr:
		return nameConstants.MatchString(e.Sel.Name)
	case *ast.BasicLit:
		word, err := strconv.Unquote(e.Value)
		return err == nil && e.Kind == token.STRING && slices.Contains(nameWords, word)
	}
	return false
}

func nameChecksIn(fset *token.FileSet, file *ast.File) []string {
	var at []string
	ast.Inspect(file, func(n ast.Node) bool {
		found := false
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			found = ok && slices.Contains(nameMethods, sel.Sel.Name)
		case *ast.BinaryExpr:
			found = (n.Op == token.EQL || n.Op == token.NEQ) && (namesAProgram(n.X) || namesAProgram(n.Y))
		case *ast.CaseClause:
			found = slices.ContainsFunc(n.List, namesAProgram)
		}
		if found {
			at = append(at, fset.Position(n.Pos()).String())
		}
		return true
	})
	return at
}

func TestCodeOutsideTheTableAsksItInsteadOfAProgramsName(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]string{}
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/programs/") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			if at := nameChecksIn(fset, file); len(at) > 0 {
				found[rel] = at
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	used := map[string]bool{}
	for file, at := range found {
		dir := file[:strings.LastIndex(file, "/")]
		used[dir] = true
		if most := nameChecksPerFile[file]; len(at) > most {
			t.Errorf("%s decides by a program's name in %d places, %d are allowed. Ask the programs table (Kind.Has, Kind.Allows) instead:\n%s", file, len(at), most, strings.Join(at, "\n"))
		}
		if nameCheckReasons[dir] == "" {
			t.Errorf("%s decides by a program's name and its package gives no reason", file)
		}
	}
	for file := range nameChecksPerFile {
		if found[file] == nil {
			t.Errorf("%s is on the list with no check left: take it off", file)
		}
	}
	for dir := range nameCheckReasons {
		if !used[dir] {
			t.Errorf("%s has a reason with no check left: take it off", dir)
		}
	}
}

func TestANameCheckIsSeenInEveryForm(t *testing.T) {
	src := `package x
func f(k K, p string) bool {
	if k.IsGrok() || p == tmuxdesk.ProgramCodex || p != "muse" || k.Limited() {
		return true
	}
	switch p {
	case programs.IDOpenCode:
	}
	return k.Has(programs.Recap) || p == ""
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := nameChecksIn(fset, file); len(got) != 5 {
		t.Errorf("found %d checks: %q", len(got), got)
	}
}
