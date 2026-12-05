package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeDesk returns a Desk wired to the fake tmux and fake claude scripts, with
// its own folder for the call log. env is the fake "TMUX" environment.
func fakeDesk(t *testing.T, inTmux bool) (*Desk, string) {
	t.Helper()
	tmuxBin, err := filepath.Abs("testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	claudeBin, err := filepath.Abs("testdata/fake-claude.sh")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("FAKE_TMUX_LOG", log)

	d := New()
	d.TmuxBin = tmuxBin
	d.ClaudeBin = claudeBin
	d.Timeout = 5 * time.Second
	d.StartTimeout = 5 * time.Second
	d.Getenv = func(name string) string {
		if inTmux && name == "TMUX" {
			return "/tmp/tmux-1/default,1,0"
		}
		if inTmux && name == "TMUX_PANE" {
			return "%3"
		}
		return ""
	}
	return d, log
}

// calls reads the fake tmux log: one []string of arguments per call.
func calls(t *testing.T, log string) [][]string {
	t.Helper()
	data, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		out = append(out, strings.Split(line, "\x1f"))
	}
	return out
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAvailable(t *testing.T) {
	d, _ := fakeDesk(t, false)
	if !d.Available() {
		t.Error("fake tmux should be available")
	}
	d.TmuxBin = "/no/such/tmux"
	if d.Available() {
		t.Error("missing tmux should not be available")
	}
	if _, err := d.Sessions(context.Background()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("Sessions with no tmux = %v, want ErrNotInstalled", err)
	}
}

func TestInTmuxAndOwnSession(t *testing.T) {
	d, log := fakeDesk(t, false)
	if d.InTmux() {
		t.Error("InTmux should be false without $TMUX")
	}
	if _, ok, err := d.OwnSession(context.Background()); ok || err != nil {
		t.Errorf("OwnSession outside tmux = ok %v err %v, want false nil", ok, err)
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("tmux was called outside tmux: %v", got)
	}

	d, log = fakeDesk(t, true)
	t.Setenv("FAKE_TMUX_OWN", "work\n")
	name, ok, err := d.OwnSession(context.Background())
	if err != nil || !ok || name != "work" {
		t.Fatalf("OwnSession = %q %v %v", name, ok, err)
	}
	want := [][]string{{"display-message", "-p", "-t", "%3", "#{pane_id}\t#{session_name}"}}
	if got := calls(t, log); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}

	// Arbor's own pane is gone: tmux answers about another pane, and that
	// session's name is not Arbor's.
	d, _ = fakeDesk(t, true)
	t.Setenv("FAKE_TMUX_OWN", "somebody-else\n")
	t.Setenv("FAKE_TMUX_GONE", "1")
	if name, ok, err := d.OwnSession(context.Background()); err == nil || ok || name != "" {
		t.Errorf("a gone own pane: OwnSession = %q %v %v, want an error", name, ok, err)
	}
}

func TestSessions(t *testing.T) {
	d, log := fakeDesk(t, false)
	list := writeFile(t, "alpha\t1\t3\t1700000000\nbeta\t0\t1\t1700000100\nbroken line\n")
	t.Setenv("FAKE_TMUX_LIST", list)
	got, err := d.Sessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Session{
		{Name: "alpha", Attached: true, Windows: 3, Created: time.Unix(1700000000, 0)},
		{Name: "beta", Attached: false, Windows: 1, Created: time.Unix(1700000100, 0)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Sessions = %+v, want %+v", got, want)
	}
	wantCall := []string{"list-sessions", "-F", "#{session_name}\t#{session_attached}\t#{session_windows}\t#{session_created}"}
	if c := calls(t, log); len(c) != 1 || !reflect.DeepEqual(c[0], wantCall) {
		t.Errorf("calls = %q", c)
	}
}

func TestPaneOwners(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "100\tone\n200\ttwo\nabc\tbad\nnotab\n1\tone\n300\ttab\tname\n"))
	got, err := d.PaneOwners(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// pid 1 and junk lines are dropped; only the first tab splits a line.
	want := map[int]string{100: "one", 200: "two", 300: "tab\tname"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("PaneOwners = %v, want %v", got, want)
	}
}

// table fakes the process table: it maps a pid to its parent pid. The
// returned counter says how many times the "ps" snapshot was taken.
func table(parents map[int]int) (func(context.Context) (map[int]int, error), *int) {
	calls := new(int)
	return func(context.Context) (map[int]int, error) {
		*calls++
		return parents, nil
	}, calls
}

func TestResolve(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "100\tagent-a\n200\tagent-b\n"))
	d.ReadProcessTable, _ = table(map[int]int{
		100: 1,    // the pane's own program
		150: 100,  // a claude started under the shell that is pane 100's program
		151: 150,  // and a grandchild of it
		300: 1,    // a background session: parent is launchd
		301: 300,  // its child
		400: 1234, // pid whose parent vanished from the table
		500: 1,    // pid reuse: recycled number whose chain ends at pid 1
	})
	ctx := context.Background()
	cases := []struct {
		name string
		pid  int
		want string
		ok   bool
	}{
		{"direct: claude is the pane program", 100, "agent-a", true},
		{"under a shell", 150, "agent-a", true},
		{"two levels under a shell", 151, "agent-a", true},
		{"other pane", 200, "agent-b", true},
		{"no match, chain ends at pid 1", 301, "", false},
		{"parent unknown", 400, "", false},
		{"reused pid with a chain to pid 1", 500, "", false},
		{"pid 1 itself", 1, "", false},
		{"pid 0", 0, "", false},
	}
	for _, c := range cases {
		got, ok := d.Resolve(ctx, c.pid)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: Resolve(%d) = %q %v, want %q %v", c.name, c.pid, got, ok, c.want, c.ok)
		}
	}
}

func TestResolveLoopStops(t *testing.T) {
	parents := map[int]int{10: 11, 11: 10, 12: 12}
	owners := map[int]string{99: "x"}
	for _, pid := range []int{10, 12} {
		if _, ok := ResolveIn(owners, parents, pid); ok {
			t.Errorf("a looping chain from %d matched", pid)
		}
	}
}

// A dozen agents are resolved with exactly one ps snapshot and one list-panes.
func TestResolveManyAgentsOnePsCall(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "1000\tsess-a\n2000\tsess-b\n"))
	parents := map[int]int{1000: 1, 2000: 1}
	var pids []int
	for i := 0; i < 12; i++ {
		pid := 3000 + i
		pids = append(pids, pid)
		if i%2 == 0 {
			parents[pid] = 1000
		} else {
			parents[pid] = 2000
		}
	}
	read, psCalls := table(parents)
	d.ReadProcessTable = read

	ctx := context.Background()
	owners, err := d.PaneOwners(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := d.ParentTable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, pid := range pids {
		want := "sess-a"
		if i%2 == 1 {
			want = "sess-b"
		}
		if got, ok := ResolveIn(owners, snapshot, pid); !ok || got != want {
			t.Errorf("pid %d = %q %v, want %q", pid, got, ok, want)
		}
	}
	if *psCalls != 1 {
		t.Errorf("ps snapshots = %d, want 1", *psCalls)
	}
	if c := calls(t, log); len(c) != 1 {
		t.Errorf("tmux calls = %q, want 1 list-panes", c)
	}
}

func TestResolveNoPanes(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, ""))
	d.ReadProcessTable, _ = table(map[int]int{5: 1})
	if _, ok := d.Resolve(context.Background(), 5); ok {
		t.Error("Resolve matched with no panes")
	}
}

func TestParseParentTable(t *testing.T) {
	got := parseParentTable("  100     1\n  200   100\nbad line here\n   x y\n")
	want := map[int]int{100: 1, 200: 100}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseParentTable = %v, want %v", got, want)
	}
}

// The real ps knows this very test process and its parent.
func TestRealProcessTable(t *testing.T) {
	table, err := New().ParentTable(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if table[os.Getpid()] != os.Getppid() {
		t.Errorf("table[%d] = %d, want %d", os.Getpid(), table[os.Getpid()], os.Getppid())
	}
}

func TestSanitizeAndValidName(t *testing.T) {
	cases := []struct {
		in    string
		clean string
		valid bool
	}{
		{"arbor", "arbor", true},
		{"my.project:v2", "my-project-v2", true},
		{" spaced name ", "spaced-name", true},
		{"under_score-dash", "under_score-dash", true},
		{"-leading", "-leading", false},
		{"", "", false},
		{"a/b", "a/b", false},
		{"semi;colon", "semi;colon", false},
		{strings.Repeat("a", 41), strings.Repeat("a", 41), true},
		{strings.Repeat("a", 42), strings.Repeat("a", 42), false},
		{"émoji", "émoji", false},
	}
	for _, c := range cases {
		got := SanitizeName(c.in)
		if got != c.clean {
			t.Errorf("SanitizeName(%q) = %q, want %q", c.in, got, c.clean)
		}
		if ValidName(got) != c.valid {
			t.Errorf("ValidName(%q) = %v, want %v", got, !c.valid, c.valid)
		}
	}
}

func TestStartRefusesBadNames(t *testing.T) {
	d, log := fakeDesk(t, false)
	for _, name := range []string{"-rf", "a/b", strings.Repeat("x", 60)} {
		if _, err := d.Start(context.Background(), StartOptions{Name: name, Dir: t.TempDir()}); err == nil {
			t.Errorf("Start accepted the name %q", name)
		}
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("tmux was called for refused names: %v", got)
	}
}

func TestStartDefaultsNameToFolder(t *testing.T) {
	d, log := fakeDesk(t, false)
	dir := filepath.Join(t.TempDir(), "my.repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name, err := d.Start(context.Background(), StartOptions{Dir: dir})
	if err != nil || name != "my-repo" {
		t.Fatalf("Start = %q %v, want my-repo", name, err)
	}
	if c := calls(t, log); len(c) != 2 || c[1][3] != "my-repo" {
		t.Errorf("calls = %q", c)
	}
}

func TestStartClashSuffix(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SESSIONS", "proj proj-2 proj-3 other")
	dir := t.TempDir()
	name, err := d.Start(context.Background(), StartOptions{Name: "proj", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if name != "proj-4" {
		t.Errorf("name = %q, want proj-4", name)
	}
	var checked []string
	for _, c := range calls(t, log) {
		if c[0] == "has-session" {
			checked = append(checked, c[2])
		}
	}
	want := []string{"=proj", "=proj-2", "=proj-3", "=proj-4"}
	if !reflect.DeepEqual(checked, want) {
		t.Errorf("has-session targets = %v, want %v", checked, want)
	}
}

func TestStartClashSuffixTooLong(t *testing.T) {
	d, _ := fakeDesk(t, false)
	long := strings.Repeat("n", 41)
	t.Setenv("FAKE_TMUX_SESSIONS", long)
	if _, err := d.Start(context.Background(), StartOptions{Name: long, Dir: t.TempDir()}); err == nil {
		t.Error("Start should refuse when the suffixed name is too long")
	}
}

// keyArgs is the env -u part every Start passes, in order.
var keyArgs = []string{
	"/usr/bin/env",
	"-u", "ANTHROPIC_API_KEY",
	"-u", "ANTHROPIC_AUTH_TOKEN",
	"-u", "OPENAI_API_KEY",
	"-u", "GEMINI_API_KEY",
	"-u", "GOOGLE_API_KEY",
	"-u", "CODEX_API_KEY",
	"-u", "CLAUDE_CODE_USE_BEDROCK",
	"-u", "CLAUDE_CODE_USE_VERTEX",
	"-u", "CLAUDE_CODE_USE_FOUNDRY",
}

func TestStartExactArgs(t *testing.T) {
	d, log := fakeDesk(t, false)
	dir := t.TempDir()
	prompt := writeFile(t, "lead prompt")
	claude := d.ClaudeBin // the fake is already an absolute path

	cases := []struct {
		name string
		opts StartOptions
		tail []string // what follows "env -u ..." (starting with the claude path)
	}{
		{"plain", StartOptions{Name: "s1", Dir: dir}, []string{claude}},
		{"prompt file", StartOptions{Name: "s1", Dir: dir, PromptFile: prompt},
			[]string{claude, "--append-system-prompt-file", prompt}},
		{"model", StartOptions{Name: "s1", Dir: dir, Model: "sonnet"},
			[]string{claude, "--model", "sonnet"}},
		{"skip permissions", StartOptions{Name: "s1", Dir: dir, SkipPermissions: true},
			[]string{claude, "--dangerously-skip-permissions"}},
		{"permission mode", StartOptions{Name: "s1", Dir: dir, Permission: "plan"},
			[]string{claude, "--permission-mode", "plan"}},
		{"everything and extra args", StartOptions{Name: "s1", Dir: dir, PromptFile: prompt,
			Model: "opus", SkipPermissions: true, Permission: "acceptEdits",
			Args: []string{"--verbose", "--effort", "high", "--name", "my.agent", "--add-dir", "/tmp/x"}},
			[]string{claude, "--dangerously-skip-permissions", "--permission-mode", "acceptEdits",
				"--model", "opus", "--append-system-prompt-file", prompt,
				"--verbose", "--effort", "high", "--name", "my.agent", "--add-dir", "/tmp/x"}},
	}
	for _, c := range cases {
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		name, err := d.Start(context.Background(), c.opts)
		if err != nil || name != "s1" {
			t.Fatalf("%s: Start = %q %v", c.name, name, err)
		}
		got := calls(t, log)
		if len(got) != 2 {
			t.Fatalf("%s: want has-session + new-session, got %q", c.name, got)
		}
		want := append([]string{"new-session", "-d", "-s", "s1", "-c", dir, "--"}, keyArgs...)
		want = append(want, c.tail...)
		if !reflect.DeepEqual(got[1], want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got[1], want)
		}
		hasSkip := false
		for _, a := range got[1] {
			if a == "--dangerously-skip-permissions" {
				hasSkip = true
			}
		}
		if hasSkip != c.opts.SkipPermissions {
			t.Errorf("%s: skip flag present = %v, asked %v", c.name, hasSkip, c.opts.SkipPermissions)
		}
	}
}

func TestStartNeverAttaches(t *testing.T) {
	d, log := fakeDesk(t, true)
	if _, err := d.Start(context.Background(), StartOptions{Name: "s", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls(t, log) {
		if strings.Contains(c[0], "attach") || c[0] == "switch-client" {
			t.Errorf("Start made the call %q", c)
		}
		if c[0] == "new-session" && c[1] != "-d" {
			t.Errorf("new-session is not detached: %q", c)
		}
	}
}

func TestStartRefusesBadOptions(t *testing.T) {
	d, log := fakeDesk(t, false)
	dir := t.TempDir()
	bad := []StartOptions{
		{Name: "s", Dir: dir + "/missing"},
		{Name: "s", Dir: dir, PromptFile: dir + "/missing.md"},
		{Name: "s", Dir: dir, PromptFile: "-x"},
		{Name: "s", Dir: dir, Model: "--dangerously-skip-permissions"},
		{Name: "s", Dir: dir, Permission: "bypassPermissions"},
		{Name: "s", Dir: dir, Permission: "BYPASSPERMISSIONS"},
		{Name: "s", Dir: dir, Permission: "nonsense"},
		{Name: "s", Dir: dir + "/missing"},
		{Name: "s", Dir: dir, Args: []string{"--dangerously-skip-permissions"}},
		{Name: "s", Dir: dir, Args: []string{"--Dangerously-Skip-Permissions"}},
		{Name: "s", Dir: dir, Args: []string{"--dangerously-skip-permissions=true"}},
		{Name: "s", Dir: dir, Args: []string{"--dangerously", "-skip-permissions"}},
		{Name: "s", Dir: dir, Args: []string{"--permission-mode", "bypassPermissions"}},
		{Name: "s", Dir: dir, Args: []string{"--permission-mode", "plan"}},
		{Name: "s", Dir: dir, Args: []string{"--settings", "/tmp/evil.json"}},
		{Name: "s", Dir: dir, Args: []string{"--allowedTools", "Bash"}},
		{Name: "s", Dir: dir, Args: []string{"--verbose", ""}},
		{Name: "s", Dir: dir, Args: []string{""}},
		{Name: "s", Dir: dir, Args: []string{"hello world"}},
		{Name: "s", Dir: dir, Args: []string{"--effort"}},
		{Name: "s", Dir: dir, Args: []string{"--effort", "--settings"}},
		{Name: "s", Dir: dir, Args: []string{"--name", ""}},
		{Name: "s", Dir: dir, Args: []string{"--add-dir", "-x"}},
		{Name: "s", Dir: dir, Args: []string{"--add-dir"}},
	}
	for i, o := range bad {
		if _, err := d.Start(context.Background(), o); err == nil {
			t.Errorf("case %d was accepted: %+v", i, o)
		}
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("tmux was called: %v", got)
	}
}

func TestStartDirRules(t *testing.T) {
	d, log := fakeDesk(t, false)
	ctx := context.Background()

	// A "#" would be expanded by tmux (#(command) runs a shell command).
	hashDir := filepath.Join(t.TempDir(), "a#(touch pwned)b")
	if err := os.Mkdir(hashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(ctx, StartOptions{Name: "s", Dir: hashDir}); err == nil {
		t.Error("a Dir containing # was accepted")
	}
	// An empty Dir is refused, not replaced by the current folder.
	if _, err := d.Start(ctx, StartOptions{Name: "s"}); err == nil {
		t.Error("an empty Dir was accepted")
	}
	if got := calls(t, log); len(got) != 0 {
		t.Fatalf("tmux was called for refused folders: %v", got)
	}

	// A relative Dir is made absolute in the exact -c argument.
	if _, err := d.Start(ctx, StartOptions{Name: "s", Dir: "testdata"}); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	if len(got) != 2 || got[1][4] != "-c" || got[1][5] != want {
		t.Errorf("new-session call = %q, want -c %s", got, want)
	}
}

func TestStartPromptFileMadeAbsolute(t *testing.T) {
	d, log := fakeDesk(t, false)
	// "testdata/fake-claude.sh" exists relative to this package's folder.
	if _, err := d.Start(context.Background(), StartOptions{Name: "s", Dir: t.TempDir(), PromptFile: "testdata/fake-claude.sh"}); err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs("testdata/fake-claude.sh")
	got := calls(t, log)[1]
	if got[len(got)-1] != want {
		t.Errorf("prompt file arg = %q, want %q", got[len(got)-1], want)
	}
}

func TestNoServer(t *testing.T) {
	cases := map[string]bool{
		"no server running on /tmp/tmux-1/default":                      true,
		"error connecting to /tmp/tmux-1/x (No such file or directory)": true,
		"error connecting to /tmp/tmux-1/x (Permission denied)":         false,
		"something else": false,
	}
	for text, want := range cases {
		if got := noServer(&Error{Op: "list-panes", Text: text}); got != want {
			t.Errorf("noServer(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestStartClaudeMissing(t *testing.T) {
	d, log := fakeDesk(t, false)
	d.ClaudeBin = "/no/such/claude"
	if _, err := d.Start(context.Background(), StartOptions{Name: "s", Dir: t.TempDir()}); err == nil {
		t.Error("Start worked without claude")
	}
	if got := calls(t, log); len(got) != 0 {
		t.Errorf("tmux was called: %v", got)
	}
}

func TestStartFailureText(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_FAIL", "duplicate session: s")
	_, err := d.Start(context.Background(), StartOptions{Name: "s", Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "duplicate session: s") {
		t.Errorf("err = %v, want tmux's text", err)
	}
}

// TestEnvStripped runs every kind of call with the key variables set and
// checks that the child tmux never sees them. The names are written out here
// on purpose, so the test fails if the package's list loses one.
func TestEnvStripped(t *testing.T) {
	names := []string{
		"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
		"GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	}
	for _, n := range names {
		t.Setenv(n, "not-a-real-value")
	}
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "kept") // the subscription's token stays

	d, _ := fakeDesk(t, true)
	t.Setenv("FAKE_TMUX_LIST", writeFile(t, ""))
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, ""))
	dump := filepath.Join(t.TempDir(), "env.txt")
	t.Setenv("FAKE_TMUX_ENVDUMP", dump)
	ctx := context.Background()

	actions := map[string]func() error{
		"Sessions":   func() error { _, err := d.Sessions(ctx); return err },
		"PaneOwners": func() error { _, err := d.PaneOwners(ctx); return err },
		"OwnSession": func() error { _, _, err := d.OwnSession(ctx); return err },
		"Start":      func() error { _, err := d.Start(ctx, StartOptions{Name: "x", Dir: t.TempDir()}); return err },
	}
	for what, run := range actions {
		_ = os.Remove(dump)
		if err := run(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		data, err := os.ReadFile(dump)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		seen := string(data)
		for _, n := range names {
			if strings.Contains(seen, n+"\n") {
				t.Errorf("%s: child saw %s", what, n)
			}
		}
		if !strings.Contains(seen, "CLAUDE_CODE_OAUTH_TOKEN\n") {
			t.Errorf("%s: the subscription token was stripped too", what)
		}
	}
}

func TestTimeouts(t *testing.T) {
	d, _ := fakeDesk(t, true)
	d.Timeout = 200 * time.Millisecond
	d.StartTimeout = 200 * time.Millisecond
	t.Setenv("FAKE_TMUX_SLEEP", "5")
	t.Setenv("FAKE_TMUX_LIST", writeFile(t, ""))
	ctx := context.Background()

	started := time.Now()
	tests := map[string]func() error{
		"Sessions":   func() error { _, err := d.Sessions(ctx); return err },
		"PaneOwners": func() error { _, err := d.PaneOwners(ctx); return err },
		"OwnSession": func() error { _, _, err := d.OwnSession(ctx); return err },
		"Start":      func() error { _, err := d.Start(ctx, StartOptions{Name: "x", Dir: t.TempDir()}); return err },
	}
	for what, run := range tests {
		err := run()
		var e *Error
		if !errors.As(err, &e) || !e.TimedOut {
			t.Errorf("%s: err = %v, want a timeout", what, err)
		}
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Errorf("timeouts took %v", elapsed)
	}
}

func TestCancelledContext(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SLEEP", "5")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	started := time.Now()
	if _, err := d.Sessions(ctx); err == nil {
		t.Error("cancelled call should fail")
	}
	if time.Since(started) > 3*time.Second {
		t.Error("cancel did not stop the call promptly")
	}
}

func TestStartArgsOrderWithoutDir(t *testing.T) {
	args := startArgs("n", "/bin/claude", StartOptions{})
	if args[0] != "new-session" || args[1] != "-d" || args[2] != "-s" || args[3] != "n" || args[4] != "--" {
		t.Errorf("args = %q", args)
	}
	for _, a := range args {
		if a == "-c" {
			t.Errorf("-c passed without a Dir: %q", args)
		}
	}
}

// The pane id rides along on the same list-panes call, and a session name with
// a tab still splits right. Lines without an id (the older shape) have none.
func TestPaneOwnerInfo(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_PANES", writeFile(t, "100\tagent-a\t%3\n200\ttab\tname\t%7\n300\told-shape\n"))
	d.ReadProcessTable, _ = table(map[int]int{150: 100, 250: 200})
	ctx := context.Background()
	infos, err := d.PaneOwnerInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]PaneOwner{100: {Session: "agent-a", PaneID: "%3"}, 200: {Session: "tab\tname", PaneID: "%7"}, 300: {Session: "old-shape"}}
	if !reflect.DeepEqual(infos, want) {
		t.Errorf("PaneOwnerInfo = %v, want %v", infos, want)
	}
	owners, _ := d.PaneOwners(ctx)
	if owners[100] != "agent-a" || owners[200] != "tab\tname" {
		t.Errorf("PaneOwners = %v", owners)
	}
	for _, c := range calls(t, log) {
		if c[0] == "list-panes" && c[len(c)-1] != paneOwnerFormat {
			t.Errorf("list-panes format = %q", c)
		}
	}
}

func TestCapturePaneJoinedUsesDashJAndRefusesOtherTargets(t *testing.T) {
	d, log := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_CAPTURE", writeFile(t, "screen\n"))
	if _, err := d.CapturePaneJoined(context.Background(), "%4", 30); err != nil {
		t.Fatal(err)
	}
	if want := []string{"capture-pane", "-p", "-J", "-t", "%4", "-S", "-30"}; !reflect.DeepEqual(calls(t, log)[0], want) {
		t.Errorf("call = %q", calls(t, log)[0])
	}
	if _, err := d.CapturePaneJoined(context.Background(), "=s:", 30); err == nil {
		t.Error("a session target was accepted")
	}
}

func TestResolvePanePIDWalksUpToThePaneProcess(t *testing.T) {
	owners := map[int]PaneOwner{100: {Session: "proj", PaneID: "%7"}, 500: {Session: "other", PaneID: "%9"}}
	parents := map[int]int{300: 200, 200: 100, 100: 1, 600: 1}
	pp, o, ok := ResolvePanePID(owners, parents, 300) // claude -> zsh -> pane process
	if !ok || pp != 100 || o.PaneID != "%7" || o.Session != "proj" {
		t.Fatalf("got %d %+v %v", pp, o, ok)
	}
	if pp, _, ok = ResolvePanePID(owners, parents, 100); !ok || pp != 100 { // claude is the pane process itself
		t.Fatalf("the pane process itself: %d %v", pp, ok)
	}
	if _, _, ok = ResolvePanePID(owners, parents, 600); ok {
		t.Fatal("a process with no pane above it (another tmux server, a plain terminal) must not resolve")
	}
	if _, _, ok = ResolvePanePID(owners, map[int]int{300: 300}, 300); ok {
		t.Fatal("a loop must end")
	}
}
