package scenario

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const wrappedPrompt = "You help with the bakery"

type wrappedCodex struct {
	d          *Desk
	pane, name string
}

func (w wrappedCodex) got() string {
	data, _ := os.ReadFile(filepath.Join(w.d.Home, "codex-got"))
	return string(data)
}

func startWrappedCodex(t *testing.T, script string) wrappedCodex {
	t.Helper()
	t.Parallel()
	d := New(t, bins)
	wrapDir, realDir := filepath.Join(d.Root, "wrap"), filepath.Join(d.Root, "realbin")
	for _, dir := range []string{wrapDir, realDir, filepath.Join(d.ArborHome, "roles")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	agent := filepath.Join(realDir, "codex")
	if out, err := exec.Command("go", "build", "-o", agent, "../tmuxdesk/testdata/fakecodex").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in codex: %v %s", err, out)
	}
	wrapper := "#!/bin/sh\n[ -t 0 ] || { echo 'codex-cli 0.99.0'; exit 0; }\nagent=" + shQuote(agent) + "\n" + script + "\n"
	if err := os.WriteFile(filepath.Join(wrapDir, "codex"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	role := "---\nname: Baker\nkind: agent\nbackend: codex\n---\n" + wrappedPrompt + ".\n"
	if err := os.WriteFile(filepath.Join(d.ArborHome, "roles", "baker.md"), []byte(role), 0o600); err != nil {
		t.Fatal(err)
	}
	d.env[0] = "PATH=" + wrapDir + ":" + strings.TrimPrefix(d.env[0], "PATH=")
	pane := d.StartArbor("main")
	toList(d, pane)
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Identity: none")
	d.Keys(pane, "j")
	d.Press(pane, "Enter", "the Identity pop-up", func(s string) bool { return strings.Contains(s, "Baker") })
	onBaker := func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "Baker") && strings.Contains(l, "▎") {
				return true
			}
		}
		return false
	}
	for range 20 {
		if onBaker(d.Screen(pane)) {
			break
		}
		d.Keys(pane, "j")
		time.Sleep(100 * time.Millisecond)
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "Baker as the identity", func(s string) bool { return strings.Contains(s, "Baker ·") })
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "Enter")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return d.HasSession(name) })
	return wrappedCodex{d: d, pane: pane, name: name}
}

func (w wrappedCodex) says(text string) {
	w.d.T.Helper()
	w.d.WaitScreen(w.pane, text, func(s string) bool { return strings.Contains(bottomLine(s), text) })
}

func TestACodexBehindAWrapperGetsItsFirstMessageOnce(t *testing.T) {
	for name, c := range map[string]struct{ script, says string }{
		"a wrapper that runs it as a child":  {"\"$agent\" \"$@\"\nexit $?", "Sent the identity prompt to "},
		"a wrapper that is slow to start it": {"sleep 5\n\"$agent\" \"$@\"\nexit $?", "Sent the held message to "},
	} {
		t.Run(name, func(t *testing.T) {
			w := startWrappedCodex(t, c.script)
			w.says(c.says + w.name)
			w.d.Wait("the first message to arrive", Timeout, func() bool { return strings.Contains(w.got(), wrappedPrompt) })
			time.Sleep(3 * time.Second)
			if got := w.got(); strings.Count(got, wrappedPrompt) != 1 {
				t.Errorf("it took %q", got)
			}
		})
	}
}

func TestAFirstMessageForACodexArborCannotSeeIsKeptAndShown(t *testing.T) {
	w := startWrappedCodex(t, "cp \"$agent\" \"$HOME/agent-bin\"\n\"$HOME/agent-bin\" \"$@\"\nexit $?")
	w.says(w.name + " can't take the identity prompt yet: ")
	w.d.WaitText(w.pane, "✎ held: "+wrappedPrompt, "not sent: ")
	if got := w.got(); got != "" {
		t.Errorf("it took %q", got)
	}
}
