package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

var refusalMakers = map[string]string{
	"codexcli":   "OnScreen Refusal",
	"musecli":    "Held",
	"tokens":     "OpenCodeShown openCodeUntitledShown GrokShown grokOnScreen grokTwins grokUntitled",
	"tracking":   "SharedFolderRefusal NamedUnknown UnreadConfigReason",
	"programs":   "SharedFolderReason OwnReportReason",
	"agentsview": "ShownSession FreshWords ElsewhereWhy LaunchOf StartAgainRefusal unreadNotIdle screenNotIdle",
	"tmuxdesk":   "MuseNotIdle GrokNotIdle OpenCodeNotIdle replyReadinessIn AntigravityReadiness OpenCodeReadiness GrokReadiness MuseReadiness",
	"agentops": "codexOnScreen museOnScreen agyElsewhere shownLook conversationOf conversationKept conversationNow heldConversation " +
		"restartConversation planRestart restartItemFor restartInFolder otherCopyWhy restartBackgroundWhy restartCrewWhy otherSkipWhy followsEnded belowShellWhy paneOn RestartRefusal RestartRefusalOnceIdle",
	"app": "closeCheck closeCheckInProject paneUsable autopilotUsable closeUpdateOne closeAtRestWhy closeUnreadText",
}

type refusalWords struct{ consts map[string]string }

func (w refusalWords) of(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(e.Value); err == nil && e.Kind == token.STRING {
			return s
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return w.of(e.X) + w.of(e.Y)
		}
	case *ast.ParenExpr:
		return w.of(e.X)
	case *ast.Ident:
		if s, ok := w.consts[e.Name]; ok {
			return s
		}
	case *ast.SelectorExpr:
		if s, ok := w.consts[e.Sel.Name]; ok {
			return s
		}
	}
	return "x"
}

func refusalReasons(t *testing.T) map[string]string {
	t.Helper()
	w := refusalWords{consts: map[string]string{}}
	files := map[string][]*ast.File{}
	fset := token.NewFileSet()
	for pkg := range refusalMakers {
		paths, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files[pkg] = append(files[pkg], f)
		}
	}
	for range 3 {
		for _, list := range files {
			for _, f := range list {
				for _, d := range f.Decls {
					g, ok := d.(*ast.GenDecl)
					if !ok || g.Tok != token.CONST {
						continue
					}
					for _, s := range g.Specs {
						v := s.(*ast.ValueSpec)
						for i, name := range v.Names {
							if i < len(v.Values) {
								if said := w.of(v.Values[i]); strings.Contains(said, " ") {
									w.consts[name.Name] = said
								}
							}
						}
					}
				}
			}
		}
	}
	out := map[string]string{}
	for pkg, names := range refusalMakers {
		want := strings.Fields(names)
		for _, f := range files[pkg] {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || !slices.Contains(strings.Fields(names), fn.Name.Name) {
					continue
				}
				want = slices.DeleteFunc(want, func(n string) bool { return n == fn.Name.Name })
				add := func(e ast.Expr) {
					said := strings.TrimPrefix(w.of(e), "Not closed: x: ")
					if fn.Name.Name == "closeUpdateOne" && !strings.HasPrefix(w.of(e), "Not closed: ") {
						return
					}
					if strings.Count(said, " ") >= 2 {
						out[said] = pkg + "." + fn.Name.Name
					}
				}
				ast.Inspect(fn, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.ReturnStmt:
						for _, e := range n.Results {
							add(e)
						}
					case *ast.CallExpr:
						if id, ok := n.Fun.(*ast.Ident); ok && (id.Name == "skip" || id.Name == "cantTell") {
							add(n.Args[1])
						}
					case *ast.AssignStmt:
						for i, l := range n.Lhs {
							name := ""
							switch l := l.(type) {
							case *ast.Ident:
								name = l.Name
							case *ast.SelectorExpr:
								name = l.Sel.Name
							}
							if i < len(n.Rhs) && (name == "why" || name == "notice") {
								add(n.Rhs[i])
							}
						}
					}
					return true
				})
			}
		}
		if len(want) > 0 {
			t.Errorf("%s has no %q any more: name the functions that make its refusals now", pkg, want)
		}
	}
	return out
}

func TestEveryRefusalSaysWhatToDoOnHome(t *testing.T) {
	reasons := refusalReasons(t)
	for _, k := range programs.All() {
		if why := k.SharedFolderReason(); why != "" {
			reasons[why] = k.Name
		}
	}
	if len(reasons) < 60 {
		t.Fatalf("only %d reasons were found", len(reasons))
	}
	for why, from := range reasons {
		l := closeLeftOf("lit", closeSkipWhy(strings.TrimPrefix(why, "x"), "lit"), closeBoxTextWhy(why))
		if named := slices.Contains(refusalsWithoutARemedy, why); (l.todo == closeOnceSettled) != named {
			t.Errorf("%s: %q: Home says to do %q, listed as one without a remedy: %v", from, why, l.todo, named)
		}
	}
	for _, why := range refusalsWithoutARemedy {
		if reasons[why] == "" {
			t.Errorf("no refusal says %q any more: take it off the list", why)
		}
	}
}

var refusalsWithoutARemedy = []string{
	":restart is under way",
	"Antigravity is not showing its input box",
	"Arbor can no longer tell which x conversation is this agent's: its worktree no longer holds that one alone since the agent started, so it resumes none",
	"Arbor can't confirm that its process is Muse Code",
	"Arbor can't confirm which process this is",
	"Arbor can't confirm which running agent this is (its tmux pane or folder doesn't match what Arbor recorded)",
	"Arbor can't find Codex's file of its conversation x in x, so it could not tell when the wrap-up is done; nothing was typed",
	"Arbor can't find a x conversation of this agent's own: x has not reported one yet, or keeps none for it in this agent's folder, so Arbor will not resume one",
	"Arbor can't find its session id yet",
	"Arbor can't find x's conversation x in this agent's folder, so it will not resume it",
	"Arbor can't read Grok Build's screen as idle at an empty box",
	"Arbor can't read OpenCode's screen as idle at an empty box",
	"Arbor can't read its workers",
	"Arbor can't stop x right now",
	"Arbor can't tell which x conversation is this agent's when the folder is shared: Arbor added no x of its own to this start because it could not be certain which x x setting of yours x would use (one in a profile, in a managed, system or project config file, a value Arbor can't pass on exactly, or the Computer Use line with a x version Arbor can't tell), so yours runs as it is",
	"Arbor can't tell which x conversation is this agent's when the folder is shared: Arbor could not read your x config for certain, so it did not add its own x",
	"Arbor can't yet tell which Antigravity conversation is this agent's when the folder is shared",
	"Arbor can't yet tell which Codex conversation is this agent's when the folder is shared",
	"Arbor can't yet tell which x conversation is this agent's when the folder is shared",
	"Arbor didn't start this agent in tmux, so it can't stop it",
	"Arbor didn't start this x agent, so it doesn't know which x session it is in",
	"Arbor doesn't know which Antigravity conversation it is in: Antigravity has named none for its worktree since it started, or an older Arbor made its recordx",
	"Arbor doesn't know which Muse Code session it is in: no session of Muse Code's names the agent's own process in its worktree since it started, or an older Arbor made its recordx",
	"Arbor doesn't know which folder it works in",
	"Arbor doesn't know which x conversation it is in yet: the agent tells Arbor once it has finished its first turn",
	"Arbor doesn't know which x conversation it is in: none was seen in its worktree since it started (x writes one after the first message), or an older Arbor made its recordx",
	"Arbor doesn't know which x session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one",
	"Arbor has no conversation id for it",
	"Arbor started it, but has no record of it in x",
	"Claude is not showing its input line",
	"Codex is not showing its input line",
	"Muse Code is not showing its input box",
	"Not closed: the autopilot's file can't be read, so Arbor can't tell whether a run owns x",
	"Not closed: x is being closed in another windowx",
	"Not closed: x",
	"OpenCode is asking a question",
	"This agent is already folded",
	"This needs a project folder",
	"a message is being written in its box",
	"a pane about it is open",
	"a x agent",
	"already brought back in another window",
	"another agent's record has session x too",
	"another copy of its conversation runs in process x, so it could not be started again",
	"being brought back in another window",
	"being paused right now",
	"can't read the close claims in x: x",
	"it couldn't read Muse Code's session locks (x)",
	"it couldn't read x's session locks (x)",
	"it has a draft in its box",
	"it never saw a session that only this agent's own process had open",
	"its last process had session x open, and its record names x",
	"its process is not running",
	"its screen shows session x, which another agent's record has too",
	"its screen shows session x, whose id Arbor can't start it again with",
	"more than one session lock of Muse Code's names its process",
	"more than one x conversation ran in its worktree, and Arbor can't tell which one is this agent'sx",
	"no saved transcript yet, so it can't be resumed",
	"no session lock of Muse Code's names its process",
	"not idle (x)",
	"not idle as far as Arbor can tell: it has not read its screen as idle yet",
	"not idle: x",
	"the running processes can't be read",
	"the session its process has open is not one of this agent's folder",
	"tmux can't be used from this window, so Arbor can't type into x",
	"tmux did not give its pane's title",
	"x can't be handed to autopilot: x",
	"x is a crew worker, which belongs to its lead",
	"x is a lead's worker",
	"x is not running in a tmux pane Arbor can type into",
	"x is not running",
	"x runs in Arbor's own tmux pane, and Arbor never types there",
	"x runs in the tmux session Arbor is in, and tmux doesn't say which pane is Arbor's, so Arbor never types there",
	"x still running",
	"x was not started by Arbor, so Arbor can't tell which process it is and never types into it on its own",
	"x, so nothing was typed",
	"x; nothing was typed",
}
