package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type cardRig struct {
	*foundShell
	k       programs.Kind
	bin     string
	card    string
	answers bool
}

func eachCardRig(t *testing.T, run func(t *testing.T, r *cardRig)) {
	t.Helper()
	read := func(parts ...string) string {
		data, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	grok := read("grok", "approval-command-captured-100x30.txt")
	for _, c := range []struct {
		id, card string
		answers  bool
	}{
		{programs.IDClaudeCode, claudeBashPrompt, true},
		{programs.IDCodex, codexCommandPrompt, true},
		{programs.IDGrok, grok, true},
		{programs.IDOpenCode, grok, false},
		{programs.IDAntigravity, grok, false},
		{programs.IDMuse, grok, false},
	} {
		t.Run(c.id, func(t *testing.T) {
			k := programs.ByID(c.id)
			bin := filepath.Join(t.TempDir(), k.Process())
			if out, err := exec.Command("go", "build", "-o", bin, "./testdata/fakegrok").CombinedOutput(); err != nil {
				t.Fatalf("building the stand-in: %v %s", err, out)
			}
			card := filepath.Join(t.TempDir(), "card.txt")
			if err := os.WriteFile(card, []byte(c.card), 0o600); err != nil {
				t.Fatal(err)
			}
			run(t, &cardRig{foundShell: newFoundShell(t), k: k, bin: bin, card: card, answers: c.answers})
		})
	}
}

func (r *cardRig) begin(launcher string, not int) (FoundAgent, func() string) {
	r.t.Helper()
	dir := r.t.TempDir()
	log, script := filepath.Join(dir, "keys.log"), filepath.Join(dir, "run.sh")
	line := fmt.Sprintf("exec %s '%s' '%s' '%s' 1h", launcher, r.bin, r.card, log)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+line+"\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.typed(script)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		found, why, _ := r.d.FindAgent(context.Background(), "keen", r.pane, r.k)
		_, err := os.Stat(log)
		if err == nil && found.PID > 1 && found.PID != not {
			time.Sleep(300 * time.Millisecond)
			return found, func() string {
				data, _ := os.ReadFile(log)
				return string(data)
			}
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the stand-in did not start: found %+v, %q; screen:\n%s", found, why, r.run("capture-pane", "-p", "-t", r.pane))
		}
	}
}

func (r *cardRig) target(agent FoundAgent) Target {
	t := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
	if r.k.IsClaudeCode() {
		t.PID = agent.PID
	}
	return t
}

func (r *cardRig) prompts() map[string]Prompt {
	r.t.Helper()
	screen, err := r.d.CapturePaneByID(context.Background(), r.pane, answerLines)
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]Prompt{}
	if r.answers {
		out["its own card"] = ParsePromptFor(r.k.Program, screen)
	} else {
		out["Grok Build's card"] = ParsePromptFor(programs.ByID(programs.IDGrok).Program, screen)
		out["Claude Code's question"] = ParsePrompt(claudeBashPrompt)
		out["Codex's question"] = ParsePrompt(codexCommandPrompt)
		if p := ParsePromptFor(r.k.Program, screen); p.Answerable() {
			r.t.Errorf("a card is read on its screen: %+v", p)
		}
	}
	for name, p := range out {
		if !p.Answerable() {
			r.t.Fatalf("%s is not read: %+v; screen:\n%s", name, p, screen)
		}
		p.PaneID = r.pane
		out[name] = p
	}
	return out
}

func (r *cardRig) refuses(when string, target Target, prompts map[string]Prompt, want error) {
	r.t.Helper()
	if !r.answers {
		want = ErrNotAgent
	}
	for name, p := range prompts {
		if label, err := r.d.AnswerChoice(context.Background(), target, p, p.Options[0].Number); !errors.Is(err, want) || errors.Is(err, ErrSendTried) || label != "" {
			r.t.Errorf("%s, %s: label %q, %v, want %v", when, name, label, err, want)
		}
	}
}

func (r *cardRig) takesOne(target Target, prompts map[string]Prompt, keys func() string) {
	r.t.Helper()
	if !r.answers {
		r.refuses("running", target, prompts, ErrNotAgent)
		return
	}
	p := prompts["its own card"]
	if _, err := r.d.AnswerChoice(context.Background(), target, p, p.Options[0].Number); err != nil {
		r.t.Fatalf("running: %v", err)
	}
	want := fmt.Sprintf("\"%d\"\n", p.Options[0].Number)
	for deadline := time.Now().Add(5 * time.Second); keys() == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
	}
	time.Sleep(200 * time.Millisecond)
	if got := keys(); got != want {
		r.t.Fatalf("running: keys %q, want %q", got, want)
	}
}

func TestNoDigitGoesToAnAgentThatIsStoppedBeforeTheAnswer(t *testing.T) {
	launcher := buildLauncher(t, "holdfront")
	eachCardRig(t, func(t *testing.T, r *cardRig) {
		agent, keys := r.begin("'"+launcher+"'", 0)
		target, prompts := r.target(agent), r.prompts()
		(&frontRig{foundShell: r.foundShell, k: r.k}).stopInFront(agent.PID)
		r.refuses("stopped", target, prompts, ErrStoppedInFront)
		if err := syscall.Kill(agent.PID, syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		if got := keys(); got != "" {
			t.Fatalf("once continued, it took %q", got)
		}
		r.takesOne(target, prompts, keys)
		r.shellStays()
	})
}

func TestNoDigitGoesToAnotherProgramInFrontBeforeTheAnswer(t *testing.T) {
	eachCardRig(t, func(t *testing.T, r *cardRig) {
		first, firstKeys := r.begin("", 0)
		target, prompts := r.target(first), r.prompts()
		r.stopGroup(first.PID)
		r.refuses("the shell in front", target, prompts, ErrNotAgent)
		second, secondKeys := r.begin("", first.PID)
		want := ErrOtherInFront
		if r.k.IsClaudeCode() {
			want = ErrNotAgent
		}
		r.refuses("the same program again in front", target, prompts, want)
		time.Sleep(300 * time.Millisecond)
		if a, b := firstKeys(), secondKeys(); a != "" || b != "" {
			t.Fatalf("the one on record took %q, the one in front %q", a, b)
		}
		r.takesOne(r.target(second), prompts, secondKeys)
		r.shellStays()
	})
}

func (r *cardRig) stopGroup(pid int) {
	r.t.Helper()
	group, err := syscall.Getpgid(pid)
	if err != nil || group == r.pid {
		r.t.Fatalf("group %d of %d: %v", group, pid, err)
	}
	r.t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
	if err := syscall.Kill(-group, syscall.SIGSTOP); err != nil {
		r.t.Fatal(err)
	}
	r.find(r.k, "no "+r.k.Name+" process runs in its pane now")
}

func TestTheGuardRefusesADigitWhenTheFrontChangesAfterALook(t *testing.T) {
	eachCardRig(t, func(t *testing.T, r *cardRig) {
		agent, keys := r.begin("", 0)
		if !r.answers {
			r.takesOne(r.target(agent), r.prompts(), keys)
			if got := keys(); got != "" {
				t.Errorf("it took %q", got)
			}
			return
		}
		group, err := syscall.Getpgid(agent.PID)
		if err != nil || group == r.pid {
			t.Fatalf("group %d of %d: %v", group, agent.PID, err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
		target, prompts := r.target(agent), r.prompts()
		looks := 1
		if r.k.IsGrok() {
			looks = 2
		}
		dir := t.TempDir()
		tmux := "'" + r.d.TmuxBin + "' -L " + r.socket
		script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*"send-keys -t "*" -l -- "*)
	echo press >> '%[1]s/presses'
	if [ "$(wc -l < '%[1]s/presses')" -lt %[2]d ]; then
		%[3]s set-option -p -t '%[4]s' %[5]s changed
	fi
	exec '%[6]s' "$@" ;;
*capture-pane*%[5]s*)
	'%[6]s' "$@" || exit
	echo look >> '%[1]s/looks'
	if [ "$(wc -l < '%[1]s/looks')" -eq %[2]d ]; then
		kill -STOP -%[7]d
		n=0
		while [ "$(%[3]s display-message -p -t '%[4]s' '#{pane_current_command}')" = '%[8]s' ] && [ $n -lt 200 ]; do
			n=$((n + 1))
			sleep 0.05
		done
	fi
	exit ;;
esac
exec '%[6]s' "$@"
`, dir, looks, tmux, r.pane, pasteCheck, r.d.TmuxBin, group, r.k.Process())
		wrapper := filepath.Join(dir, "tmux")
		if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		real := r.d.TmuxBin
		r.d.TmuxBin, r.d.Timeout = wrapper, 20*time.Second
		r.refuses("stopped after a look", target, prompts, ErrNotAgent)
		r.d.TmuxBin = real
		presses, _ := os.ReadFile(filepath.Join(dir, "presses"))
		if got := strings.Count(string(presses), "press"); got != looks {
			t.Errorf("tried %d times, want %d", got, looks)
		}
		if screen := r.run("capture-pane", "-p", "-t", r.pane); strings.HasSuffix(strings.TrimRight(screen, " \n"), "1") {
			t.Errorf("the digit is on the shell's line:\n%s", screen)
		}
		if err := syscall.Kill(-group, syscall.SIGCONT); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
		if got := keys(); got != "" {
			t.Errorf("it took %q", got)
		}
		r.shellStays()
	})
}
