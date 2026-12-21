package setupscan

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The tests build a throwaway world in a temp folder: a home with Claude
// Code's folder, an Arbor home, git repositories. Programs, processes and
// tmux are fakes; nothing real is asked.

var now = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

const startA = "Sat Dec 5 08:00:00 2026"

type world struct {
	t      *testing.T
	home   string
	claude string
	arbor  string
	procs  []Proc
	argv   map[int][]string
	cwd    map[int]string
	server string                     // Arbor's tmux server id, "" for none running
	panes  map[int]tmuxdesk.PaneOwner // its panes, by the pid of their first process
	have   map[string]bool            // programs on PATH
	broken map[string]bool            // programs that fail to run
	close  func(userHome, dir string) bool
	ran    []string // programs Run ran
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, home: filepath.Join(root, "home"), arbor: filepath.Join(root, "arborhome"),
		argv: map[int][]string{}, cwd: map[int]string{}, panes: map[int]tmuxdesk.PaneOwner{},
		have: map[string]bool{"tmux": true, "claude": true, "git": true, "gh": true}, broken: map[string]bool{},
		close: func(string, string) bool { return true }}
	w.claude = filepath.Join(w.home, ".claude")
	w.mkdir(w.claude)
	return w
}

func (w *world) mkdir(path string) string {
	w.t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		w.t.Fatal(err)
	}
	return path
}

func (w *world) write(path, text string) {
	w.t.Helper()
	w.mkdir(filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// repo makes a git repository (a .git folder is all the scan looks for).
func (w *world) repo(rel string) string {
	dir := w.mkdir(filepath.Join(w.home, rel))
	w.mkdir(filepath.Join(dir, ".git"))
	return dir
}

// transcript writes a transcript made in cwd, changed at mod. Its first lines
// carry no cwd, as Claude Code's do.
func (w *world) transcript(slug, id, cwd string, mod time.Time) {
	w.t.Helper()
	path := filepath.Join(w.claude, "projects", slug, id+".jsonl")
	text := "{\"type\":\"permission-mode\",\"permissionMode\":\"default\"}\n{\"type\":\"custom-title\"}\n"
	if cwd != "" {
		text += "{\"type\":\"user\",\"cwd\":\"" + cwd + "\",\"sessionId\":\"" + id + "\"}\n"
	}
	w.write(path, text)
	if err := os.Chtimes(path, mod, mod); err != nil {
		w.t.Fatal(err)
	}
}

// saved writes a transcript of conversation id where Claude Code keeps the
// conversations of cwd, changed at mod.
func (w *world) saved(id, cwd string, mod time.Time) {
	w.transcript(filepath.Base(conversationDir(w.claude, cwd)), id, cwd, mod)
}

// card writes a Claude Code session card.
func (w *world) card(pid int, id, cwd, start, tmux string) {
	w.write(filepath.Join(w.claude, "sessions", itoa(pid)+".json"),
		`{"pid":`+itoa(pid)+`,"sessionId":"`+id+`","cwd":"`+cwd+`","procStart":"`+start+`","kind":"interactive","tmux":"`+tmux+`"}`)
}

func itoa(n int) string { return strconv.Itoa(n) }

// project lists a folder as an Arbor project, as AddProject would.
func (w *world) project(dir string) workspace.Project {
	w.t.Helper()
	p, err := workspace.Open(w.arbor).AddProject(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) sys() System {
	return System{
		UserHome: w.home, ClaudeDir: w.claude, ArborHome: w.arbor,
		Now: func() time.Time { return now },
		LookPath: func(name string) (string, error) {
			if w.have[name] {
				return "/usr/local/bin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
		Run: func(bin string, args ...string) (string, error) {
			name := filepath.Base(bin)
			w.ran = append(w.ran, name)
			if w.broken[name] {
				return "boom: not logged in\n", errors.New("exit status 1")
			}
			return name + " 1.0\n", nil
		},
		Tmux:  fakeTmux{w},
		Procs: func() ([]Proc, error) { return w.procs, nil },
		Argv: func(pid int) ([]string, error) {
			if a, ok := w.argv[pid]; ok {
				return a, nil
			}
			return nil, errors.New("gone")
		},
		Cwd: func(pid int) (string, error) {
			if d, ok := w.cwd[pid]; ok {
				return d, nil
			}
			return "", errors.New("gone")
		},
	}
}

// fakeTmux answers as Arbor's read-only tmux reader would.
type fakeTmux struct{ w *world }

func (f fakeTmux) ServerStartNotes(context.Context) (string, bool, []string, error) {
	return f.w.server, f.w.server != "", nil, nil
}

func (f fakeTmux) PaneOwnerInfo(context.Context) (map[int]tmuxdesk.PaneOwner, error) {
	return f.w.panes, nil
}

func folderOf(r Report, path string) (Folder, bool) {
	for _, f := range r.Folders {
		if f.Path == path {
			return f, true
		}
	}
	return Folder{}, false
}

func sessionOf(r Report, pid int) (Session, bool) {
	for _, s := range r.Sessions {
		if s.PID == pid {
			return s, true
		}
	}
	return Session{}, false
}

func TestRecentFoldersFromTranscripts(t *testing.T) {
	w := newWorld(t)
	shop := w.repo("code/shop")
	blog := w.repo("code/blog")
	old := w.repo("code/old")
	w.write(filepath.Join(old, ".arbor", "session.json"), "{}")
	notes := w.mkdir(filepath.Join(w.home, "notes"))
	stale := w.repo("code/stale")
	linked := w.repo("code/lib")
	other := w.mkdir(filepath.Join(w.home, "wt", "lib-fix"))
	w.write(filepath.Join(other, ".git"), "gitdir: "+filepath.Join(linked, ".git", "worktrees", "lib-fix")+"\n")
	w.project(blog)

	yesterday := now.Add(-24 * time.Hour)
	w.transcript("shop", "a1", shop, now.Add(-time.Hour))
	w.transcript("shop", "a2", shop, now.Add(-3*24*time.Hour))
	// A worktree's slug says nothing of its repository; its cwd does.
	w.transcript("shop-wt", "a3", filepath.Join(shop, ".claude", "worktrees", "feat-x"), yesterday)
	w.transcript("wt-lib", "a4", other, yesterday)
	w.transcript("blog", "b1", blog, yesterday)
	w.transcript("notes", "n1", notes, yesterday)
	w.transcript("old", "o1", old, yesterday)
	w.transcript("stale", "s1", stale, now.Add(-20*24*time.Hour))
	w.transcript("gone", "g1", filepath.Join(w.home, "code", "deleted"), yesterday)
	w.transcript("home", "h1", w.home, yesterday)
	w.transcript("blank", "x1", "", yesterday)

	r := Scan(w.sys())

	f, ok := folderOf(r, shop)
	if !ok || !f.Git || !f.Tick || f.Conversations != 3 || f.Worktrees != 1 {
		t.Errorf("shop = %+v (found %v), want ticked git with 3 conversations, 1 in a worktree", f, ok)
	}
	if !f.LastUsed.Equal(now.Add(-time.Hour)) {
		t.Errorf("shop last used %v, want the newest transcript", f.LastUsed)
	}
	if f, ok := folderOf(r, linked); !ok || f.Worktrees != 1 {
		t.Errorf("a linked git worktree should count for its repository: %+v (found %v)", f, ok)
	}
	if f, ok := folderOf(r, notes); !ok || f.Git || f.Tick || f.Why != "not a git repository" {
		t.Errorf("notes = %+v (found %v), want listed, unticked, not git", f, ok)
	}
	if f, ok := folderOf(r, old); !ok || !f.ImportsOldSession {
		t.Errorf("old = %+v (found %v), want its old .arbor/session.json noted", f, ok)
	}
	for _, gone := range []string{blog, stale, w.home, filepath.Join(w.home, "code", "deleted")} {
		if _, ok := folderOf(r, gone); ok {
			t.Errorf("%s should not be listed", gone)
		}
	}
	if r.AlreadyProjects != 1 {
		t.Errorf("AlreadyProjects = %d, want 1 (blog)", r.AlreadyProjects)
	}
	if r.LeftOut != 1 || r.Gone != 1 {
		t.Errorf("LeftOut = %d, Gone = %d; want 1 (home) and 1 (deleted)", r.LeftOut, r.Gone)
	}
	if r.Unread != 1 || r.Transcripts != 10 {
		t.Errorf("Transcripts %d, Unread %d; want 10 recent, 1 with no folder", r.Transcripts, r.Unread)
	}
	if len(r.Folders) == 0 || !r.Folders[0].Tick || r.Folders[len(r.Folders)-1].Tick {
		t.Errorf("ticked folders should come first: %+v", r.Folders)
	}
}

func TestTempFoldersAreUnticked(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("scratch/repo")
	w.transcript("s", "t1", repo, now)
	sys := w.sys()
	sys.TempDirs = []string{filepath.Join(w.home, "scratch")}
	f, ok := folderOf(Scan(sys), repo)
	if !ok || f.Tick || f.Why != "a temporary folder" {
		t.Errorf("a repository in a temporary folder = %+v (found %v), want listed unticked", f, ok)
	}
}

func TestTranscriptReadsOnlyItsHead(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/deep")
	path := filepath.Join(w.claude, "projects", "deep", "d1.jsonl")
	w.write(path, strings.Repeat("{\"type\":\"queue-operation\"}\n", transcriptHeadLines+5)+"{\"cwd\":\""+repo+"\"}\n")
	r := Scan(w.sys())
	if _, ok := folderOf(r, repo); ok || r.Unread != 1 {
		t.Errorf("a cwd past the head should not be read: folders %+v, unread %d", r.Folders, r.Unread)
	}
}

func TestClaudeConfigDir(t *testing.T) {
	if got := ClaudeDirFor("/u", func(string) string { return "" }); got != "/u/.claude" {
		t.Errorf("default = %q", got)
	}
	if got := ClaudeDirFor("/u", func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return "~/alt-claude/"
		}
		return ""
	}); got != "/u/alt-claude" {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want /u/alt-claude", got)
	}

	// The scan reads the folder it is given, not ~/.claude.
	w := newWorld(t)
	inAlt := w.repo("code/alt")
	inDefault := w.repo("code/default")
	w.transcript("default", "d1", inDefault, now)
	w.claude = filepath.Join(w.home, "alt-claude")
	w.transcript("alt", "a1", inAlt, now)
	w.card(4242, "conv-alt", inAlt, startA, "")
	w.procs = []Proc{{PID: 4242, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	r := Scan(w.sys())
	if _, ok := folderOf(r, inAlt); !ok {
		t.Errorf("the transcript in CLAUDE_CONFIG_DIR was not read: %+v", r.Folders)
	}
	if _, ok := folderOf(r, inDefault); ok {
		t.Errorf("~/.claude was read although CLAUDE_CONFIG_DIR names another folder")
	}
	if s, ok := sessionOf(r, 4242); !ok || s.Found != ByCard || s.SessionID != "conv-alt" {
		t.Errorf("the card in CLAUDE_CONFIG_DIR was not read: %+v (found %v)", s, ok)
	}
}

func TestSessionsFromCardsAndProcesses(t *testing.T) {
	w := newWorld(t)
	shop := w.repo("code/shop")
	blog := w.repo("code/blog")
	w.mkdir(filepath.Join(shop, ".claude", "worktrees", "x"))
	w.procs = []Proc{
		{PID: 50, PPID: 1, TTY: "??", Start: startA, Command: "tmux new -s work"},
		{PID: 51, PPID: 50, TTY: "ttys002", Start: startA, Command: "-zsh"},
		// A card, in a terminal tab, launched with flags.
		{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --model opus --permission-mode plan"},
		{PID: 90, PPID: 1, TTY: "ttys001", Start: startA, Command: "-zsh"},
		// A card left by a process that ended: pid 101 is someone else now.
		{PID: 101, PPID: 1, TTY: "ttys003", Start: "Sat Dec 5 09:00:00 2026", Command: "vim"},
		// No card, in another tmux server, resuming a conversation.
		{PID: 200, PPID: 51, TTY: "ttys002", Start: startA, Command: "claude --resume 0a4b2298-7890 --dangerously-skip-permissions"},
		// No card and no conversation id.
		{PID: 210, PPID: 90, TTY: "ttys004", Start: startA, Command: "claude"},
		// A helper under a session, a -p run, a subcommand and a process
		// with no terminal: none of them is a session.
		{PID: 300, PPID: 100, TTY: "ttys001", Start: startA, Command: "claude --some-helper"},
		{PID: 310, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude -p summarize"},
		{PID: 320, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude agents --json"},
		{PID: 330, PPID: 1, TTY: "??", Start: startA, Command: "claude"},
		{PID: 340, PPID: 1, TTY: "??", Start: startA, Command: "/Applications/Claude.app/Contents/MacOS/Claude"},
	}
	w.card(100, "conv-100", shop, startA, "")
	w.card(101, "conv-101", shop, startA, "")
	w.argv[100] = []string{"claude", "--model", "opus", "--permission-mode", "plan"}
	w.argv[200] = []string{"claude", "--resume", "0a4b2298-7890", "--dangerously-skip-permissions"}
	w.argv[210] = []string{"claude"}
	w.cwd[200] = filepath.Join(shop, ".claude", "worktrees", "x")
	w.cwd[210] = blog
	w.saved("conv-100", shop, now)
	w.saved("0a4b2298-7890", w.cwd[200], now)

	r := Scan(w.sys())
	if len(r.Sessions) != 3 {
		t.Fatalf("sessions = %+v, want 100, 200 and 210 only", r.Sessions)
	}
	s, _ := sessionOf(r, 100)
	if s.Found != ByCard || s.Where != TerminalTab || s.Action != MoveWhenQuit || s.SessionID != "conv-100" || s.Folder != shop {
		t.Errorf("card session = %+v", s)
	}
	if s.Launch.Model != "opus" || s.Launch.Permission != "plan" || s.Launch.Why != "" || !s.Launch.Read {
		t.Errorf("launch = %+v, want model opus, permission plan", s.Launch)
	}
	s, _ = sessionOf(r, 200)
	if s.Found != ByProcess || s.Where != OtherTmux || s.Action != MoveWhenQuit || s.SessionID != "0a4b2298-7890" {
		t.Errorf("card-less session in another tmux = %+v", s)
	}
	if s.Folder != shop || s.Launch.Permission != "bypassPermissions" {
		t.Errorf("a worktree session belongs to its repository and keeps skip: folder %q launch %+v", s.Folder, s.Launch)
	}
	s, _ = sessionOf(r, 210)
	if s.Action != CannotMove || s.Why == "" || s.Where != TerminalTab {
		t.Errorf("a session with no known conversation = %+v, want CannotMove", s)
	}
	f, ok := folderOf(r, shop)
	if !ok || f.Running != 2 {
		t.Errorf("shop = %+v (found %v), want 2 running sessions", f, ok)
	}
}

func TestSessionOnArborServerIsAdopted(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
	}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	r := Scan(w.sys())
	s, ok := sessionOf(r, 400)
	if !ok || s.Where != ArborServer || s.Action != AdoptInPlace || s.Pane.ID != "%5" || s.Pane.Server != "1764900000:10" {
		t.Errorf("session on Arbor's server = %+v (found %v), want adopted in place in pane %%5", s, ok)
	}
}

func TestSessionsAlreadyArbors(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	p := w.project(repo)
	w.procs = []Proc{
		{PID: 500, PPID: 1, TTY: "ttys010", Start: startA, Command: "claude"},
		{PID: 600, PPID: 1, TTY: "ttys011", Start: startA, Command: "claude --model haiku"},
	}
	w.card(500, "conv-500", repo, startA, "")
	w.card(600, "conv-600", repo, startA, "")
	// Saved the way Arbor saves an agent it keeps: a link under the root.
	root := &tree.Node{ID: "root", Type: tree.NodeRoot, ChildrenIDs: []string{"a", "b"}}
	adopted := &tree.Node{ID: "a", ParentID: "root", Type: tree.NodeAgent, Outside: true, ResumeID: "conv-500", ClaudeID: "claude:a", Kept: true}
	adopted.Process.ClaudePID, adopted.Process.ClaudeStart = 500, startA
	started := &tree.Node{ID: "b", ParentID: "root", Type: tree.NodeAgent, ResumeID: "conv-600", ClaudeID: "claude:b", Kept: true}
	started.Process.AgentPID, started.Process.AgentStart = 600, startA
	state := &tree.TreeState{RootID: "root", Nodes: map[string]*tree.Node{"root": root, "a": adopted, "b": started}}
	if err := tree.Save(workspace.Open(w.arbor).SessionPath(p.ID), state); err != nil {
		t.Fatal(err)
	}
	r := Scan(w.sys())
	for _, pid := range []int{500, 600} {
		s, ok := sessionOf(r, pid)
		if !ok || s.Where != ArborsOwn || s.Action != NothingToDo || s.Project.ID != p.ID {
			t.Errorf("pid %d = %+v (found %v), want already Arbor's in %s", pid, s, ok, p.ID)
		}
	}
	if _, ok := folderOf(r, repo); ok {
		t.Errorf("a project's folder should not be offered again")
	}
}

func TestRequirements(t *testing.T) {
	w := newWorld(t)
	w.have["tmux"], w.have["gh"] = false, false
	w.broken["claude"] = true
	w.close = func(string, string) bool { return false }
	w.claude = filepath.Join(w.home, "alt-claude")
	reqs := map[string]Requirement{}
	for _, q := range Scan(w.sys()).Requirements {
		reqs[q.Name] = q
	}
	if q := reqs["tmux"]; q.Status != Missing || q.Optional || q.Fix == "" {
		t.Errorf("tmux = %+v, want missing with a fix", q)
	}
	if q := reqs["claude"]; q.Status != Broken || !strings.Contains(q.Detail, "not logged in") {
		t.Errorf("claude = %+v, want broken with what it said", q)
	}
	if q := reqs["git"]; q.Status != Ready || q.Detail != "git 1.0" {
		t.Errorf("git = %+v, want ready with its version", q)
	}
	if q := reqs["gh"]; q.Status != Missing || !q.Optional {
		t.Errorf("gh = %+v, want missing and optional", q)
	}

	// gh is only looked up, never run: even gh --version writes a file.
	w.have["gh"] = true
	w.ran = nil
	for _, q := range Scan(w.sys()).Requirements {
		if q.Name == "gh" && (q.Status != Ready || !strings.Contains(q.Detail, "found at")) {
			t.Errorf("gh on PATH = %+v, want ready", q)
		}
	}
	for _, name := range w.ran {
		if name == "gh" {
			t.Errorf("setup ran gh")
		}
	}
}

// TestScanWritesNothing: the scan only reads. No file in the home, Claude
// Code's folder or the Arbor home changes, and a missing Arbor home is not
// made.
func TestScanWritesNothing(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/shop")
	w.write(filepath.Join(repo, ".arbor", "session.json"), "{}")
	w.transcript("shop", "a1", repo, now)
	w.card(100, "conv-100", repo, startA, "")
	w.procs = []Proc{{PID: 100, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	before := snapshot(t, filepath.Dir(w.home))
	Scan(w.sys())
	after := snapshot(t, filepath.Dir(w.home))
	if len(before) != len(after) {
		t.Fatalf("files changed: %d before, %d after", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	if _, err := os.Stat(w.arbor); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the Arbor home was created")
	}
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out[path] = info.ModTime().String() + "|" + itoa(int(info.Size())) + "|" + info.Mode().String()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestParseProcs(t *testing.T) {
	out := "  501   100     1 ttys001  Sat Dec  5 08:00:00 2026     claude --model opus\n" +
		"    0   200     1 ??       Sat Dec  5 08:00:00 2026     /sbin/launchd\n" +
		"  501   300   100 ttys001  Sat Dec  5 08:00:00 2026     node /x/claude-code/cli.js\n"
	procs := parseProcs(out, 501)
	if len(procs) != 2 {
		t.Fatalf("procs = %+v, want this user's two", procs)
	}
	if p := procs[0]; p.PID != 100 || p.PPID != 1 || p.TTY != "ttys001" || p.Start != startA || p.Command != "claude --model opus" {
		t.Errorf("first = %+v", p)
	}
	if !claudeCommand(procs[1].Command) {
		t.Errorf("node running claude-code should count as claude")
	}
}

func TestWritePlain(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/shop")
	w.transcript("shop", "a1", repo, now.Add(-49*time.Hour))
	w.card(100, "0a4b2298-7890-4313", repo, startA, "")
	w.saved("0a4b2298-7890-4313", repo, now.Add(-49*time.Hour))
	w.procs = []Proc{{PID: 100, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	w.argv[100] = []string{"claude", "--model", "opus"}
	r := Scan(w.sys())
	var b strings.Builder
	Write(&b, r, w.home, now, WriteOptions{DryRun: true})
	text := b.String()
	for _, want := range []string{"What Arbor needs", "~/code/shop, running in a terminal tab", "[x] ~/code/shop", "2 days ago",
		"moves in when you quit it", "same conversation (0a4b2298)", "carries over: model opus, starts in your own Claude default mode", "Dry run: nothing was changed."} {
		if !strings.Contains(text, want) {
			t.Errorf("checklist lacks %q:\n%s", want, text)
		}
	}
	// No jargon for a first-time user unless --verbose asks for it.
	for _, jargon := range []string{"pid", "process 100", "session card", "session file", "adopt", "Personal"} {
		if strings.Contains(text, jargon) {
			t.Errorf("the default checklist says %q:\n%s", jargon, text)
		}
	}
	b.Reset()
	Write(&b, r, w.home, now, WriteOptions{DryRun: true, Verbose: true})
	if !strings.Contains(b.String(), "process 100, found by its Claude Code session file") {
		t.Errorf("--verbose should show the process and how it was found:\n%s", b.String())
	}
	if strings.ContainsRune(text, '\x1b') {
		t.Errorf("the checklist has terminal escape codes")
	}
	b.Reset()
	Write(&b, r, w.home, now, WriteOptions{})
	if !strings.Contains(b.String(), "Nothing was changed: setup only changes something after you say yes") {
		t.Errorf("without --dry-run or a terminal it should say nothing was changed:\n%s", b.String())
	}
}

func TestChecklistNamesTheClaudeFolderWhenElsewhere(t *testing.T) {
	home := t.TempDir()
	alt := filepath.Join(home, "alt-claude")
	var b strings.Builder
	Write(&b, Report{ClaudeDir: alt}, home, now, WriteOptions{DryRun: true})
	want := "Claude Code's files are read from ~/alt-claude (CLAUDE_CONFIG_DIR)."
	if !strings.Contains(b.String(), want) {
		t.Errorf("checklist lacks %q:\n%s", want, b.String())
	}
	if got := ClaudeFolderLine(Report{ClaudeDir: alt}, home); got != want {
		t.Errorf("ClaudeFolderLine = %q, want %q", got, want)
	}
	for _, dir := range []string{"", filepath.Join(home, ".claude")} {
		b.Reset()
		Write(&b, Report{ClaudeDir: dir}, home, now, WriteOptions{DryRun: true})
		if strings.Contains(b.String(), "CLAUDE_CONFIG_DIR") {
			t.Errorf("ClaudeDir %q: the checklist names a folder it should not:\n%s", dir, b.String())
		}
	}
}

// TestCLocaleTmux: in a C or POSIX locale a tmux client without -u turns the
// tabs of a -F format into "_". The scan reads Arbor's server through
// Arbor's own read-only reader (ArborTmux), which passes -u, so a session on
// that server is still taken over where it runs, never "moved when you quit
// it". The stand-in tmux answers like a real one in a C locale.
func TestCLocaleTmux(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	bin := filepath.Join(filepath.Dir(w.home), "tmux")
	w.write(bin, `#!/bin/sh
sep="_"
if [ "$1" = "-u" ]; then sep="$(printf '\t')"; shift; fi
case "$1" in
list-sessions) printf '1764900000:10%s$1%s\n' "$sep" "$sep" ;;
list-panes) printf '399%swork%s%%5%s/x%s%s\n' "$sep" "$sep" "$sep" "$sep" "$sep" ;;
*) echo "refused: $1" >&2; exit 1 ;;
esac
`)
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
	}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	t.Setenv("LANG", "C")
	t.Setenv("LC_ALL", "C")
	sys := w.sys()
	sys.Tmux = ArborTmux(bin)
	s, ok := sessionOf(Scan(sys), 400)
	if !ok || s.Where != ArborServer || s.Action != AdoptInPlace || s.Pane.ID != "%5" {
		t.Errorf("a session on Arbor's server in a C locale = %+v (found %v), want taken over where it runs", s, ok)
	}
}

func TestSubfolderMapsToItsRepository(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/shop")
	sub := w.mkdir(filepath.Join(repo, "web", "src"))
	w.transcript("shop", "a1", repo, now)
	w.transcript("shop-web", "a2", sub, now)
	r := Scan(w.sys())
	if _, ok := folderOf(r, sub); ok {
		t.Errorf("a subfolder of a repository became its own row: %+v", r.Folders)
	}
	if f, ok := folderOf(r, repo); !ok || f.Conversations != 2 || !f.Git || !f.Tick {
		t.Errorf("the repository = %+v (found %v), want both conversations", f, ok)
	}
}

// TestHomeRepositoryIsNotGit: a dotfiles repository at the home folder does
// not make every folder below home a git repository, and home itself is
// never offered.
func TestHomeRepositoryIsNotGit(t *testing.T) {
	w := newWorld(t)
	w.mkdir(filepath.Join(w.home, ".git"))
	notes := w.mkdir(filepath.Join(w.home, "notes"))
	repo := w.repo("code/shop")
	w.transcript("notes", "n1", notes, now)
	w.transcript("shop", "s1", repo, now)
	w.transcript("home", "h1", w.home, now)
	r := Scan(w.sys())
	if f, ok := folderOf(r, notes); !ok || f.Git || f.Tick {
		t.Errorf("a folder under a home-folder repository = %+v (found %v), want listed, not git, unticked", f, ok)
	}
	if f, ok := folderOf(r, repo); !ok || !f.Git || !f.Tick {
		t.Errorf("a real repository under home = %+v (found %v), want ticked", f, ok)
	}
	if _, ok := folderOf(r, w.home); ok {
		t.Errorf("the home folder was offered as a project")
	}
}

// TestNestedFoldersFold: a listed folder inside another listed one (neither
// a git repository) is counted with the outer one: no project inside
// another.
func TestNestedFoldersFold(t *testing.T) {
	w := newWorld(t)
	outer := w.mkdir(filepath.Join(w.home, "notes"))
	inner := w.mkdir(filepath.Join(outer, "2026"))
	w.transcript("notes", "n1", outer, now.Add(-time.Hour))
	w.transcript("notes-2026", "n2", inner, now)
	// A conversation once run in "/" or in a non-git folder above a
	// repository takes nothing in.
	repo := w.repo("notes/site")
	w.transcript("site", "s1", repo, now)
	w.transcript("root", "r1", "/", now)
	r := Scan(w.sys())
	if _, ok := folderOf(r, inner); ok {
		t.Errorf("a folder inside another listed folder became its own row")
	}
	if f, ok := folderOf(r, repo); !ok || !f.Tick {
		t.Errorf("a repository inside a listed folder should stay its own project: %+v (found %v)", f, ok)
	}
	if f, ok := folderOf(r, outer); !ok || f.Conversations != 2 || !f.LastUsed.Equal(now) {
		t.Errorf("outer = %+v (found %v), want both conversations, last used now", f, ok)
	}
}

// TestMalformedTranscripts: damaged files are counted as unread, never stop
// the scan, and a broken line does not hide a good one after it.
func TestMalformedTranscripts(t *testing.T) {
	w := newWorld(t)
	good := w.repo("code/good")
	after := w.repo("code/after")
	dir := filepath.Join(w.claude, "projects", "bad")
	w.write(filepath.Join(dir, "nonewline.jsonl"), strings.Repeat("x", transcriptHeadBytes+10))
	w.write(filepath.Join(dir, "binary.jsonl"), string([]byte{0, 1, 2, 0xff, 0xfe, '"', 'c', 'w', 'd', '"', 0, '\n', 0x80}))
	w.write(filepath.Join(dir, "brokenjson.jsonl"), "{\"cwd\": \"/nowhere\n")
	w.write(filepath.Join(dir, "empty.jsonl"), "")
	w.write(filepath.Join(dir, "relative.jsonl"), "{\"cwd\":\"code/good\"}\n")
	w.write(filepath.Join(dir, "thenvalid.jsonl"), "{\"cwd\": broken\n{\"cwd\":\""+after+"\"}\n")
	w.write(filepath.Join(dir, "oneline.jsonl"), "{\"cwd\":\""+good+"\"}")
	if err := os.Symlink(filepath.Join(dir, "oneline.jsonl"), filepath.Join(dir, "link.jsonl")); err != nil {
		t.Fatal(err)
	}
	r := Scan(w.sys())
	if _, ok := folderOf(r, good); !ok {
		t.Errorf("a one-line transcript with no newline was not read")
	}
	if _, ok := folderOf(r, after); !ok {
		t.Errorf("a good line after a broken one was not read")
	}
	if r.Transcripts != 7 || r.Unread != 5 {
		t.Errorf("Transcripts %d, Unread %d; want 7 read (the link is skipped), 5 unread", r.Transcripts, r.Unread)
	}
}

func TestShellPath(t *testing.T) {
	cases := map[string]string{
		"/u/.claude/skills":   "~/.claude/skills",
		"/opt/claude/skills":  "/opt/claude/skills",
		"/u/My Claude/skills": "'/u/My Claude/skills'",
		"/u/it's/skills":      `'/u/it'\''s/skills'`,
	}
	for in, want := range cases {
		if got := shellPath(in, "/u"); got != want {
			t.Errorf("shellPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestCarryOverWords: a move says what it carries over (the model, the
// permission mode, the name the user gave it) in plain words, marks what is
// unknown, and never prints the raw flags, a prompt file or settings.
func TestCarryOverWords(t *testing.T) {
	c := carryOf([]string{"claude", "--model", "haiku", "--permission-mode", "acceptEdits",
		"--append-system-prompt-file", "/secret/prompt.md", "--name", "worker", "--effort", "high", "--settings", "{\"env\":{\"TOKEN\":\"x\"}}"})
	words := carryWords(c)
	if words != "carries over: model haiku, accepts edits without asking, its name \"worker\"; not carried over: the flags --append-system-prompt-file, --effort, --settings" {
		t.Errorf("words = %q", words)
	}
	for _, leak := range []string{"/secret", "TOKEN", "high", "env"} { // flag names are shown, never their values
		if strings.Contains(words, leak) {
			t.Errorf("the carry-over line shows %q: %q", leak, words)
		}
	}
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{nil, "carries over: nothing, since its command line could not be read (model unknown, permission mode unknown); it starts with your own Claude defaults"},
		{[]string{"claude"}, "carries over: Claude's default model, starts in your own Claude default mode"},
		{[]string{"/usr/bin/node", "/opt/claude/cli.js", "--dangerously-skip-permissions", "--model=opus"}, "carries over: model opus, permission mode not carried over: it skips every permission check now; moved in, it starts in your own Claude default mode"},
		{[]string{"claude", "--model", "bad model;rm", "--permission-mode", "yolo"}, "carries over: model unknown (not carried over: Claude's default), permission mode unknown (not carried over: it starts in your own Claude default mode)"},
		{[]string{"claude", "--resume", "abc", "--permission-mode", "plan", "-c", "--model"}, "carries over: model unknown (not carried over: Claude's default), plan mode (proposes changes, makes none)"},
	} {
		if got := carryWords(carryOf(tc.argv)); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.argv, got, tc.want)
		}
	}
}

// TestManagedSessionsCollapse: sessions Arbor already manages are one
// count line; only the ones setup would act on are listed. Folders come
// before sessions.
func TestManagedSessionsCollapse(t *testing.T) {
	r := Report{Sessions: []Session{
		{PID: 1, Cwd: "/u/a", Action: NothingToDo, Where: ArborsOwn},
		{PID: 2, Cwd: "/u/b", Action: NothingToDo, Where: ArborsOwn},
		{PID: 3, Cwd: "/u/c", SessionID: "abcdef123", Action: MoveWhenQuit, Where: TerminalTab, Launch: Launch{Read: true}},
	}, Folders: []Folder{{Path: "/u/c", Git: true, Tick: true}}}
	var b strings.Builder
	Write(&b, r, "/u", now, WriteOptions{})
	text := b.String()
	if strings.Contains(text, "~/a") || strings.Contains(text, "~/b") || !strings.Contains(text, "2 more sessions are already managed by Arbor.") {
		t.Errorf("managed sessions should be one count line:\n%s", text)
	}
	if strings.Index(text, "Folders you worked in") > strings.Index(text, "Claude sessions running now") {
		t.Errorf("folders should come before sessions:\n%s", text)
	}
	b.Reset()
	Write(&b, r, "/u", now, WriteOptions{Verbose: true})
	if !strings.Contains(b.String(), "~/a, Arbor already manages this one") {
		t.Errorf("--verbose lists every session:\n%s", b.String())
	}
	r.Sessions = r.Sessions[:2]
	b.Reset()
	Write(&b, r, "/u", now, WriteOptions{})
	if !strings.Contains(b.String(), "Claude sessions running now: 2, all managed by Arbor already") {
		t.Errorf("all managed:\n%s", b.String())
	}
}

// TestSubfolderProjectsPattern: when the user already keeps subfolders of a
// repository as Arbor projects, new work elsewhere in that repository is
// proposed beside them (at the repository's top-level subfolder it sits
// in), not as the whole repository. Sessions follow the same rule.
func TestSubfolderProjectsPattern(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("research")
	w.project(w.mkdir(filepath.Join(repo, "lab-a")))
	deep := w.mkdir(filepath.Join(repo, "lab-b", "src", "x"))
	inA := w.mkdir(filepath.Join(repo, "lab-a", "notes"))
	w.transcript("lab-b", "b1", deep, now)
	w.transcript("lab-a", "a1", inA, now)
	w.transcript("root", "r1", repo, now)
	w.procs = []Proc{{PID: 700, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	w.card(700, "conv-700", deep, startA, "")
	w.saved("conv-700", deep, now)

	r := Scan(w.sys())
	labB := filepath.Join(repo, "lab-b")
	f, ok := folderOf(r, labB)
	if !ok || f.LikeOthersIn != repo || !f.Git || !f.Tick || f.Running != 1 {
		t.Errorf("lab-b = %+v (found %v), want a ticked project beside lab-a, with the running session", f, ok)
	}
	if _, ok := folderOf(r, deep); ok {
		t.Errorf("the deep folder became its own row")
	}
	if f, ok := folderOf(r, repo); !ok || f.LikeOthersIn != "" || f.Conversations != 1 {
		t.Errorf("work at the repository's own top stays the repository: %+v (found %v)", f, ok)
	}
	if r.AlreadyProjects != 1 {
		t.Errorf("work inside lab-a should count as already Arbor's: AlreadyProjects = %d", r.AlreadyProjects)
	}
	s, _ := sessionOf(r, 700)
	if s.Folder != labB || s.LikeOthersIn != repo {
		t.Errorf("session folder = %q (like %q), want lab-b beside the others", s.Folder, s.LikeOthersIn)
	}
	var b strings.Builder
	Write(&b, r, w.home, now, WriteOptions{})
	text := b.String()
	for _, want := range []string{"[x] ~/research/lab-b", "git, like your other projects in ~/research",
		"in a new project for ~/research/lab-b (like your other projects in ~/research)"} {
		if !strings.Contains(text, want) {
			t.Errorf("checklist lacks %q:\n%s", want, text)
		}
	}
}

// TestNoSubfolderProjectsKeepsRepoRoot: with no subfolder projects in the
// repository, work in a subfolder is proposed as the whole repository.
func TestNoSubfolderProjectsKeepsRepoRoot(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("research")
	deep := w.mkdir(filepath.Join(repo, "lab-b", "src"))
	w.project(w.repo("elsewhere")) // a project outside this repository changes nothing
	w.transcript("lab-b", "b1", deep, now)
	w.procs = []Proc{{PID: 700, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	w.card(700, "conv-700", deep, startA, "")
	r := Scan(w.sys())
	if f, ok := folderOf(r, repo); !ok || f.LikeOthersIn != "" || f.Conversations != 1 || f.Running != 1 {
		t.Errorf("repo = %+v (found %v), want the whole repository", f, ok)
	}
	if _, ok := folderOf(r, filepath.Join(repo, "lab-b")); ok {
		t.Errorf("a subfolder was proposed although the repository has no subfolder projects")
	}
	if s, _ := sessionOf(r, 700); s.Folder != repo || s.LikeOthersIn != "" {
		t.Errorf("session folder = %q (like %q), want the repository", s.Folder, s.LikeOthersIn)
	}
}
