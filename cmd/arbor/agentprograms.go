package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	claudeGoneText    = "Claude Code wasn't found on PATH, so its running agents can't be seen"
	claudeUnsureText  = "Arbor can't tell whether Claude Code is installed (it isn't on PATH and your login shell gave no answer), so its agents may be running unseen"
	couldNotListText  = "could not list the agents (is an agent program installed?)"
	panesUnknownText  = "could not ask tmux, so the running agents can't be seen (is tmux installed and working?)"
	claudeProgramWord = "claude"
)

const agentShellTimeout = 8 * time.Second

var knownFolders = func() []string {
	var out []string
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		for _, dir := range []string{".local/bin", ".npm-global/bin", ".bun/bin", ".opencode/bin", ".claude/local"} {
			out = append(out, filepath.Join(home, dir))
		}
	}
	for _, tmux := range mcpTmuxPlaces {
		out = append(out, filepath.Dir(tmux))
	}
	return out
}

type agentFinder struct {
	mu     sync.Mutex
	asked  shellAnswer
	answer *notOnPath
	guess  []string
	unread claudeUnread
}

var agentPrograms agentFinder

func (p pathRepair) addKnown(need []string) []string {
	var added []string
	for _, name := range p.missing(need) {
		for _, dir := range p.Known {
			if len(p.heldBy([]string{dir}, []string{name})) > 0 {
				_ = p.Setenv("PATH", mergePathCallerFirst(dir, p.Getenv("PATH")))
				added = append(added, dir)
				break
			}
		}
	}
	return added
}

func (p pathRepair) heldBy(folders, names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return !slices.ContainsFunc(folders, func(dir string) bool {
			_, err := p.LookPath(filepath.Join(dir, name))
			return err == nil
		})
	})
}

func (p pathRepair) drop(folders []string) {
	rest := slices.DeleteFunc(strings.Split(p.Getenv("PATH"), ":"), func(dir string) bool { return slices.Contains(folders, dir) })
	_ = p.Setenv("PATH", strings.Join(rest, ":"))
}

func (p pathRepair) askAgentShell(shell string) (path string, sure bool) {
	began := time.Now()
	if path, ok := p.ask(shell, "-ilc", loginShellTimeout); ok {
		return path, true
	}
	path, _ = p.ask(shell, "-lc", agentShellTimeout-time.Since(began))
	return path, false
}

func (f *agentFinder) guessIsOld(now time.Time) bool {
	return len(f.guess) > 0 && now.Sub(f.asked.At) >= shellAnswerLife
}

func (f *agentFinder) guessed() string {
	at, err := exec.LookPath(claudeProgramWord)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil || !slices.Contains(f.guess, filepath.Dir(at)) {
		return ""
	}
	return at
}

func (f *agentFinder) due() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.guessIsOld(time.Now())
}

func (f *agentFinder) find(p pathRepair, need []string, file string, keep bool, now time.Time) *notOnPath {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answer = f.look(p, need, file, keep, now)
	return f.answer
}

func (f *agentFinder) look(p pathRepair, need []string, file string, keep bool, now time.Time) *notOnPath {
	if f.guessIsOld(now) {
		p.drop(f.guess)
		f.guess = nil
	}
	if len(p.missing(need)) == 0 {
		return nil
	}
	if loginShellOff {
		return &notOnPath{gone: p.missing(need)}
	}
	shell, userHome := p.shell(), p.Getenv("HOME")
	if !f.asked.usable(shell, userHome, now) {
		f.asked = readShellAnswer(file)
	}
	folders := filepath.SplitList(f.asked.Path)
	moved := len(p.heldBy(folders, f.asked.Found)) < len(f.asked.Found)
	if moved || !f.asked.usable(shell, userHome, now) {
		p.drop(f.guess)
		f.guess = nil
		path, sure := p.askAgentShell(shell)
		folders, gone := filepath.SplitList(path), p.missing(need)
		silent := !sure && len(p.heldBy(folders, gone)) < len(gone)
		f.asked = shellAnswer{Shell: shell, UserHome: userHome, Path: path, Found: p.heldBy(folders, need), Silent: silent, At: now}
		if keep && !loginShells.over() {
			_ = writeShellAnswer(file, f.asked)
		}
	}
	if f.asked.Path != "" {
		_ = p.Setenv("PATH", mergePathCallerFirst(f.asked.Path, p.Getenv("PATH")))
	}
	if f.asked.Silent {
		f.guess = append(f.guess, p.addKnown(need)...)
	}
	gone := p.missing(need)
	if len(gone) == 0 {
		return nil
	}
	if f.asked.Silent {
		for _, k := range programs.All() {
			f.guess = append(f.guess, p.addKnown([]string{k.Program})...)
		}
	}
	missing := &notOnPath{gone: gone, shell: shell, silent: f.asked.Silent}
	for _, dir := range p.Known {
		if missing.at == "" && !missing.silent && slices.Contains(gone, claudeProgramWord) && len(p.heldBy([]string{dir}, []string{claudeProgramWord})) > 0 {
			missing.at = filepath.Join(dir, claudeProgramWord)
		}
	}
	return missing
}

func (f *agentFinder) mayRun() *notOnPath {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answer != nil && (f.answer.silent || f.answer.at != "") && slices.Contains(f.answer.gone, claudeProgramWord) {
		return f.answer
	}
	return nil
}

func findAgentPrograms(home string, keep bool) error {
	missing := agentPrograms.find(realPathRepair(), []string{"tmux", claudeProgramWord}, filepath.Join(home, shellAnswerFile), keep, time.Now())
	if missing == nil {
		return nil
	}
	if !slices.Contains(missing.gone, claudeProgramWord) {
		return missing
	}
	var looked []string
	for _, k := range programs.All() {
		if k.OnPath(nil) {
			rest := slices.DeleteFunc(slices.Clone(missing.gone), func(name string) bool { return name == claudeProgramWord })
			if len(rest) == 0 {
				return nil
			}
			return &notOnPath{gone: rest, shell: missing.shell, silent: missing.silent}
		}
		looked = append(looked, k.Name+" ("+k.Program+")")
	}
	return fmt.Errorf("%w. Arbor looked for %s and found none of them; one is enough", missing, strings.Join(looked, ", "))
}

func findReportPrograms(home string) error {
	if err := findAgentPrograms(home, false); err != nil {
		return err
	}
	if missing := agentPrograms.mayRun(); missing != nil {
		return missing
	}
	return nil
}

func onPath(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

func programUnseen(program string) string {
	if notClaudeCode(programs.ByProgram(program)) {
		return ""
	}
	if onPath(program) {
		return agentPrograms.lastUnread(time.Now())
	}
	missing := agentPrograms.mayRun()
	switch {
	case missing == nil:
		return claudeGoneText
	case missing.at != "":
		return "Claude Code is at " + missing.at + ", a folder that is not on your PATH, so its running agents can't be seen"
	}
	return claudeUnsureText
}

func lookForUnseen(home string) func(program string) string {
	return func(program string) string {
		if programUnseen(program) != "" {
			_ = findAgentPrograms(home, false)
		}
		if why := programUnseen(program); why != "" || notClaudeCode(programs.ByProgram(program)) {
			return why
		}
		return guessedDoubt()
	}
}

func notClaudeCode(k programs.Kind) bool { return !k.IsClaudeCode() }

func panesUnknown(h *agentsview.Headless) error {
	if !onPath(claudeProgramWord) && !h.PanesOK() {
		return errors.New(panesUnknownText)
	}
	return nil
}
