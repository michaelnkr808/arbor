package modellist

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func init() {
	_ = os.Unsetenv("TMUX")
	_ = os.Unsetenv("TMUX_PANE")
}

func privateTmux(t *testing.T) (run func(args ...string) string, socketPath string) {
	t.Helper()
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	label := fmt.Sprintf("arbor-mltest-%d", rand.Intn(1_000_000))
	home := t.TempDir()
	run = func(args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, tmuxPath, append([]string{"-L", label}, args...)...)
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %q: %v %s", args, err, out)
		}
		return string(out)
	}
	run("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "120")
	t.Cleanup(func() {
		c := exec.Command(tmuxPath, "-L", label, "kill-session", "-t", "=base")
		c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home}
		_ = c.Run()
	})
	return run, strings.TrimSpace(run("display-message", "-p", "#{socket_path}"))
}

func unsetForTest(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	if err := os.Unsetenv(name); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodesModelListGetsTheKeysOfTheTmuxServerAgentsStartOn(t *testing.T) {
	tmux, socket := privateTmux(t)
	tmux("set-environment", "-g", "OPENAI_API_KEY", "server-value-not-a-key")
	tmux("set-environment", "-g", "ZZ_SERVER_ONLY_API_KEY", "server-only-not-a-key")
	tmux("set-environment", "-g", "SERVER_PLAIN_SETTING", "plain")
	tmux("set-environment", "-g", "ZZ_MULTI_TOKEN", "x\nDECOY_API_KEY=\"y\nq$HOME`z\\w")
	tmux("set-environment", "-g", "ARBOR_SERVER_API_KEY", "arbor-not-a-key")
	tmux("set-environment", "-g", "CLAUDE_CODE_SERVER_TOKEN", "session-not-a-key")
	tmux("set-environment", "-g", "-r", "GEMINI_API_KEY")
	for _, name := range []string{"OPENAI_API_KEY", "ZZ_SERVER_ONLY_API_KEY", "SERVER_PLAIN_SETTING", "ZZ_MULTI_TOKEN", "DECOY_API_KEY", "ARBOR_SERVER_API_KEY", "CLAUDE_CODE_SERVER_TOKEN"} {
		unsetForTest(t, name)
	}
	t.Setenv("GEMINI_API_KEY", "arbor-not-a-key")
	t.Setenv("ZZ_ARBOR_ONLY_API_KEY", "arbor-not-a-key")
	t.Setenv("TMUX", socket+",1,0")

	dir := t.TempDir()
	seen := filepath.Join(dir, "seen")
	stand := filepath.Join(dir, "opencode")
	script := "#!/bin/sh\n" +
		"for n in OPENAI_API_KEY ZZ_SERVER_ONLY_API_KEY SERVER_PLAIN_SETTING ZZ_MULTI_TOKEN DECOY_API_KEY ARBOR_SERVER_API_KEY CLAUDE_CODE_SERVER_TOKEN GEMINI_API_KEY ZZ_ARBOR_ONLY_API_KEY; do\n" +
		"  eval \"[ -n \\\"\\${$n+x}\\\" ]\" && echo \"$n\" >> '" + seen + "'\n" +
		"done\n" +
		"[ \"$OPENAI_API_KEY\" = server-value-not-a-key ] && echo openai-from-server >> '" + seen + "'\n" +
		"[ \"$ZZ_MULTI_TOKEN\" = \"$(printf 'x\\nDECOY_API_KEY=\"y\\nq$HOME`z\\\\w')\" ] && echo multi-line-whole >> '" + seen + "'\n" +
		"echo opencode/big-pickle\n"
	if err := os.WriteFile(stand, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := FreshAt(context.Background(), programs.ByID(programs.IDOpenCode), stand)
	if err != nil || !slices.Equal(res.Names, []string{"opencode/big-pickle"}) {
		t.Fatalf("list = %v, %v", res.Names, err)
	}
	data, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(data))
	want := []string{"OPENAI_API_KEY", "ZZ_SERVER_ONLY_API_KEY", "ZZ_MULTI_TOKEN", "openai-from-server", "multi-line-whole"}
	if !slices.Equal(got, want) {
		t.Errorf("the model list saw %v, want %v", got, want)
	}
}

func TestArborReadsOnlyTheNamesOfTheServersKeys(t *testing.T) {
	tmux, socket := privateTmux(t)
	tmux("set-environment", "-g", "OPENAI_API_KEY", "server-value-not-a-key")
	tmux("set-environment", "-g", "ZZ_MULTI_TOKEN", "first\nDECOY_API_KEY=\"y\nZZ_LOOKS_API_KEY=\"x\"")
	t.Setenv("TMUX", socket+",1,0")
	srv, names, ok := serverKeyNames(context.Background())
	if !ok || srv.socket != socket || !filepath.IsAbs(srv.tmux) {
		t.Errorf("server %+v, want socket %s", srv, socket)
	}
	slices.Sort(names)
	if want := []string{"OPENAI_API_KEY", "ZZ_MULTI_TOKEN"}; !slices.Equal(names, want) {
		t.Errorf("names %v, want %v", names, want)
	}
	for _, n := range names {
		if strings.Contains(n, "value") || strings.Contains(n, "first") {
			t.Errorf("a value reached Arbor: %q", n)
		}
	}
}

func TestAnAnswerInAnotherFormKeepsArborsOwnKeys(t *testing.T) {
	bin := t.TempDir()
	fake := "#!/bin/sh\necho \"export OPENAI_API_KEY='x'\"\n"
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMUX", filepath.Join(bin, "socket")+",1,0")
	if _, names, ok := serverKeyNames(context.Background()); ok || names != nil {
		t.Errorf("an answer naming no variable read as %v, %v", names, ok)
	}
}

func TestTheModelListImportsNothingOutsideTmuxOrForAProgramThatDropsKeys(t *testing.T) {
	unsetForTest(t, "TMUX")
	if _, names, ok := serverKeyNames(context.Background()); ok || names != nil {
		t.Errorf("outside tmux: names %v, %v", names, ok)
	}
	l := newLister()
	asked := 0
	l.serverKeys = func(context.Context) (tmuxServer, []string, bool) {
		asked++
		return tmuxServer{tmux: "/bin/tmux", socket: "/s"}, []string{"OPENAI_API_KEY"}, true
	}
	var gotPath string
	l.runCatalog = func(_ context.Context, path string, _, _ []string) (string, error) {
		gotPath = path
		return "", ErrNoModels
	}
	l.runCmd = l.runCatalog
	l.lookPath = func(string) (string, error) { return "/bin/codex", nil }
	cat, _ := programs.ByID(programs.IDCodex).ModelCatalog()
	_, _ = l.lookup(context.Background(), programs.ByID(programs.IDCodex), cat)
	if asked != 0 || gotPath != "/bin/codex" {
		t.Errorf("Codex's read asked the server %d times and ran %q", asked, gotPath)
	}
}
