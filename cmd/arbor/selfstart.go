package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// Arbor starts tmux for itself.
//
// The idea in plain words: Arbor shows an agent's real terminal beside itself
// by moving tmux panes, so it has to run inside tmux. Instead of asking you to
// start tmux first, plain "arbor" does it: it starts (or rejoins) a tmux
// session called "arbor" that runs Arbor, and leaves when that ends. Inside
// tmux it never nests, and --no-tmux turns the whole thing off.
//
// Two safety rules shape the commands:
//   - The program in the new session is started as
//     "-- /usr/bin/env -u KEY... <arbor> <args>": several arguments, so tmux
//     never hands the line to a shell, and the key variables are removed in
//     the child itself (a tmux server that is already running gives new
//     sessions its own environment, which stripping the tmux client's would
//     not touch).
//   - The tmux client itself gets the environment unchanged, so if this
//     command happens to start the default tmux server, your later tmux
//     sessions get their normal environment.

const (
	// tmuxSession is the name of the tmux session Arbor starts; if another
	// session already has it (and is not Arbor), tmuxSessionAlt is used.
	tmuxSession    = "arbor"
	tmuxSessionAlt = "arbor-desk"
	// deskOption is the session option Arbor sets on the session it starts, so
	// a later start can tell "that session is Arbor" from "that session is
	// something else with the same name".
	deskOption = "@arbor-desk"
	// rootOption records what that Arbor was started for: the folder it
	// started in (which picks the project). A plain "arbor" from another folder
	// is refused instead of silently opening the other project.
	rootOption = "@arbor-desk-root"
	// envProgram is env by absolute path (the new session looks programs up
	// in the tmux server's PATH, not Arbor's).
	envProgram = "/usr/bin/env"
	// noTmuxNotice is shown when tmux is not installed.
	noTmuxNotice = "tmux isn't installed, so Arbor started without the live view (install tmux to open agents beside Arbor)"
)

// tmuxRun is what to run to put Arbor inside tmux: the tmux program and the
// tmux commands to run one after another (each is one tmux invocation). The
// exit status of the last one is Arbor's. Note is a line to print first.
type tmuxRun struct {
	Bin   string
	Steps [][]string
	Note  string
}

// selfStart is everything planTmuxStart needs. Tests fill in the fakes.
type selfStart struct {
	Args   []string // Arbor's own arguments (os.Args[1:]), passed through unchanged
	NoTmux bool     // the --no-tmux flag
	Cwd    string   // the folder Arbor starts in ("" when unknown)
	Exe    string   // the absolute path of this Arbor binary
	// Offer is what this start found about its own terminal for the
	// first-run offer ("ask" or "skip", firstrun.go), handed to the Arbor
	// it starts in tmux as OfferEnv; "" hands nothing.
	Offer    string
	Environ  []string // os.Environ()
	LookPath func(string) (string, error)
	// Tmux runs one tmux command and returns its output (has-session and
	// show-options questions). A non-nil error means tmux said no.
	Tmux func(args ...string) (string, error)
	// Socket is a tmux socket name ("-L socket"), set only by tests so they
	// talk to a private tmux server. Production leaves it empty.
	Socket string
	// Procs reads the process table (pid to parent pid) and the command line of
	// pid, for the leftover-shell check. nil means the real ps.
	Procs func(pid int) (parents map[int]int, args map[int]string, err error)
}

// planTmuxStart decides whether Arbor should start inside tmux.
//
// It returns a nil plan when Arbor should just start as usual. refuse is a
// reason to stop instead of starting (a session already runs Arbor and the
// flags given would be dropped). notice is a one-line message for the status
// bar, set only when tmux is not installed.
func (s selfStart) plan() (run *tmuxRun, notice, refuse string) {
	if s.NoTmux {
		return nil, "", ""
	}
	// Inside tmux (TMUX or TMUX_PANE set): never nest.
	if getenv(s.Environ, "TMUX") != "" || getenv(s.Environ, "TMUX_PANE") != "" {
		return nil, "", ""
	}
	tmuxBin, err := s.LookPath("tmux")
	if err != nil {
		return nil, noTmuxNotice, ""
	}
	run = &tmuxRun{Bin: tmuxBin}
	name, note := tmuxSession, ""
	for _, candidate := range []string{tmuxSession, tmuxSessionAlt} {
		name = candidate
		if !s.hasSession(candidate) {
			break
		}
		marked := s.isArborSession(candidate)
		runs, known := s.arborRunsIn(candidate)
		if marked && known && !runs {
			// A leftover: Arbor crashed or quit and only other windows
			// are left. Start Arbor again in that session, so its
			// startup puts back any agent pane it was showing.
			return s.restart(run, candidate), "", ""
		}
		// A marked session where tmux can't tell is treated as running:
		// reattaching as before is safer than starting a second Arbor. An
		// unmarked session where Arbor surely runs is adopted: an older
		// build failed to set the mark, and a second Arbor beside it would
		// fight it over panes.
		if marked || (known && runs) {
			if len(s.Args) > 0 {
				return nil, "", "Arbor is already running in tmux session " + candidate + "; quit it first, or use --no-tmux"
			}
			if why := s.otherStart(candidate); why != "" {
				return nil, "", why
			}
			run.Steps = [][]string{s.client("attach-session", "-t", "="+candidate)}
			if !marked {
				run.Steps = append([][]string{s.cmd("set-option", "-t", optionTarget(candidate), deskOption, "1")}, run.Steps...)
			}
			return run, "", ""
		}
		// An unmarked session that is provably the empty shell a restart left
		// (tmux-resurrect brings it back without Arbor's mark): Arbor takes it
		// back instead of moving aside.
		if pane, ok := s.leftover(candidate); ok {
			return s.reuse(run, candidate, pane), "", ""
		}
		if candidate == tmuxSession {
			note = "A tmux session called " + tmuxSession + " already exists and is not Arbor, so Arbor uses " + tmuxSessionAlt
			continue
		}
		return nil, "", "tmux sessions " + tmuxSession + " and " + tmuxSessionAlt + " both exist and neither is Arbor; close one, or use --no-tmux"
	}
	run.Note = note
	// The command is env and its arguments, never one string, so no shell
	// reads it; env removes the key variables inside the new session.
	create := []string{"new-session", "-d", "-s", name, "--"}
	create = append(create, s.arborCommand()...)
	run.Steps = [][]string{
		s.client(create...),
		s.cmd("set-option", "-t", optionTarget(name), deskOption, "1"),
		s.cmd("set-option", "-t", optionTarget(name), rootOption, s.startValue()),
		s.client("attach-session", "-t", "="+name),
	}
	return run, "", ""
}

// arborCommand is the program a new pane runs: env with the key variables
// removed, then this Arbor and its arguments, as separate words.
func (s selfStart) arborCommand() []string {
	cmd := []string{envProgram}
	for _, key := range keys.StrippedEnv() {
		cmd = append(cmd, "-u", key)
	}
	if s.Offer != "" {
		cmd = append(cmd, OfferEnv+"="+s.Offer)
	}
	cmd = append(cmd, s.Exe)
	return append(cmd, s.Args...)
}

// startValue is what rootOption records: the folder Arbor starts in ("" when
// it is unknown).
func (s selfStart) startValue() string {
	return s.Cwd
}

// restart starts Arbor again in a marked session where it no longer runs: a
// new window (it becomes the current one) in this folder, then attach. The
// arguments pass through: no running Arbor would drop them.
func (s selfStart) restart(run *tmuxRun, name string) *tmuxRun {
	window := []string{"new-window", "-t", "=" + name + ":"}
	if s.Cwd != "" {
		// tmux reads -c as a format, so a "#{...}" in a folder name would
		// send Arbor elsewhere; "##" is a plain "#".
		window = append(window, "-c", strings.ReplaceAll(s.Cwd, "#", "##"))
	}
	window = append(window, "--")
	window = append(window, s.arborCommand()...)
	run.Note = "Arbor was no longer running in tmux session " + name + ", so it starts again there"
	run.Steps = [][]string{
		s.cmd(window...),
		s.cmd("set-option", "-t", optionTarget(name), rootOption, s.startValue()),
		s.client("attach-session", "-t", "="+name),
	}
	return run
}

// leftover reports whether an unmarked session is provably the empty shell a
// restart left behind, with the same checks as an agent's leftover session
// (tmuxdesk.CheckLeftover): nobody attached to it, one window, one pane, an
// idle login shell with nothing running in it, started with no command, in the
// folder Arbor starts in. It returns that pane's id.
func (s selfStart) leftover(name string) (string, bool) {
	if s.Cwd == "" {
		return "", false
	}
	panes, err := s.Tmux(s.cmd("list-panes", "-s", "-t", "="+name, "-F", tmuxdesk.LeftoverFormat)...)
	if err != nil {
		return "", false
	}
	facts := tmuxdesk.LeftoverFacts{Panes: panes, Marked: s.isArborSession(name), Dir: s.Cwd}
	if pid := tmuxdesk.LeftoverPanePID(panes); pid > 1 {
		procs := s.Procs
		if procs == nil {
			procs = realProcs
		}
		if facts.Parents, facts.Args, err = procs(pid); err != nil {
			return "", false
		}
	}
	lp, why := tmuxdesk.CheckLeftover(facts)
	return lp.Pane, why == ""
}

// realProcs reads the process table and one command line with ps.
func realProcs(pid int) (map[int]int, map[int]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d := tmuxdesk.New()
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return nil, nil, err
	}
	args, err := d.ProcessArgs(ctx, []int{pid})
	return parents, args, err
}

// reuse starts Arbor in a leftover session: that one empty shell pane is
// replaced by Arbor (respawn-pane -k, in this folder), the session gets
// Arbor's marks, then attach.
func (s selfStart) reuse(run *tmuxRun, name, pane string) *tmuxRun {
	respawn := []string{"respawn-pane", "-k", "-t", pane, "-c", strings.ReplaceAll(s.Cwd, "#", "##"), "--"}
	respawn = append(respawn, s.arborCommand()...)
	run.Note = "The tmux session " + name + " held only an empty shell left by a restart, so Arbor starts there"
	run.Steps = [][]string{
		s.cmd(respawn...),
		s.cmd("set-option", "-t", optionTarget(name), deskOption, "1"),
		s.cmd("set-option", "-t", optionTarget(name), rootOption, s.startValue()),
		s.client("attach-session", "-t", "="+name),
	}
	return run
}

// arborRunsIn reports whether a live Arbor pane is in the session.
//
// It reads every pane's start command (the program tmux started it with) and
// the program currently in front in it. A pane counts when it is alive (a
// dead pane kept by remain-on-exit does not) and either of these holds:
//   - the program its start command runs (its first word, or the first word
//     after env's options and NAME=value settings) has this Arbor's file
//     name. That covers the pane Arbor created (env, then this Arbor's path)
//     and an Arbor started from another copy of the binary (a rebuild in
//     another folder);
//   - the program in front has this Arbor's file name.
//
// Only the program counts, never a word elsewhere in the start command, so a
// pane running, say, "tail -f ~/bin/arbor.log" or an editor on Arbor's
// folder is not taken for Arbor.
//
// Arbor is the pane's own process (env replaces itself with it), so the
// start command stays right while it runs. The program in front is Arbor
// most of the time, but not while Arbor has handed the terminal to the
// editor; then the start command still catches it.
// Missing a live Arbor would start a second one beside it. Process ancestry
// would need a ps call and a process table for the same answer.
//
// known is false when tmux can't be asked.
func (s selfStart) arborRunsIn(name string) (runs, known bool) {
	out, err := s.Tmux(s.cmd("list-panes", "-s", "-t", "="+name, "-F",
		"#{pane_dead}\t#{pane_current_command}\t#{pane_start_command}")...)
	if err != nil {
		return false, false
	}
	base := filepath.Base(s.Exe)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 || fields[0] != "0" {
			continue
		}
		if fields[1] == base || filepath.Base(startProgram(fields[2])) == base {
			return true, true
		}
	}
	return false, true
}

// startProgram is the program a pane's start command runs: its first word,
// or, when that is env, the first word after env's own options and
// NAME=value settings. Only the program counts, so a pane running, say,
// "vim ~/code/arbor" is not taken for Arbor.
func startProgram(start string) string {
	words := splitWords(start)
	if len(words) == 0 {
		return ""
	}
	if filepath.Base(words[0]) != "env" {
		return words[0]
	}
	for i := 1; i < len(words); i++ {
		switch w := words[i]; {
		case w == "-u", w == "-C", w == "-P":
			i++ // the next word is the option's value (a name, a folder, a path)
		case strings.HasPrefix(w, "-"), strings.Contains(w, "="):
		default:
			return w
		}
	}
	return ""
}

// splitWords splits a start command as tmux prints it: words separated by
// spaces, where quotes ("..." or '...') and a backslash keep a space inside
// one word.
func splitWords(line string) []string {
	var words []string
	var word strings.Builder
	inWord, quote, escaped := false, rune(0), false
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped, inWord = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

// otherStart is the refusal when the Arbor running in the session was
// started in another folder. It is "" when they match, or when it can't be
// told.
//
// A session started by an older Arbor has no rootOption. Then the session's
// own start folder stands in for it: tmux sets it to the folder the session
// was created in, which is where that Arbor started.
func (s selfStart) otherStart(name string) string {
	recorded := s.option(name, rootOption)
	if recorded == "" {
		out, err := s.Tmux(s.cmd("display-message", "-p", "-t", optionTarget(name), "#{session_path}")...)
		if err != nil {
			return ""
		}
		if recorded = strings.TrimSpace(out); recorded == "" {
			return ""
		}
	}
	if s.Cwd == "" || sameFolder(recorded, s.Cwd) {
		return ""
	}
	return "Arbor is open for " + s.shortPath(recorded) + ". Quit it there, or run arbor --no-tmux here."
}

// option reads one session option ("" when it is not set).
func (s selfStart) option(name, option string) string {
	out, err := s.Tmux(s.cmd("show-options", "-t", optionTarget(name), "-qv", option)...)
	if err != nil {
		return ""
	}
	return strings.TrimRight(out, "\n")
}

// sameFolder compares two folders after cleaning them and following links
// (so /tmp and /private/tmp on macOS are one folder).
func sameFolder(a, b string) bool {
	return realFolder(a) == realFolder(b)
}

func realFolder(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return filepath.Clean(dir)
}

// shortPath writes a folder under the home folder as ~/...
func (s selfStart) shortPath(dir string) string {
	home := strings.TrimSuffix(getenv(s.Environ, "HOME"), "/")
	if home == "" {
		return dir
	}
	if dir == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(dir, home+"/"); ok {
		return "~/" + rest
	}
	return dir
}

// cmd is one tmux invocation, with the private socket first when one is set.
func (s selfStart) cmd(args ...string) []string {
	if s.Socket != "" {
		return append([]string{"-L", s.Socket}, args...)
	}
	return args
}

// client is cmd for the tmux commands that start or attach a client (the
// new session and the attach), with -u in front when the environment names
// no UTF-8 locale. Without it tmux takes such a terminal for one that can't
// show UTF-8 and draws Arbor's lines and dots as ASCII ("q", "x", "_"): the
// case of a plain ssh session that sent no LANG. With a UTF-8 locale the
// command is exactly cmd's.
func (s selfStart) client(args ...string) []string {
	if !utf8Locale(s.Environ) {
		args = append([]string{"-u"}, args...)
	}
	return s.cmd(args...)
}

// utf8Locale reports whether LC_ALL, LC_CTYPE or LANG names a UTF-8 locale.
func utf8Locale(environ []string) bool {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		v := strings.ToLower(getenv(environ, name))
		if strings.Contains(v, "utf-8") || strings.Contains(v, "utf8") {
			return true
		}
	}
	return false
}

// optionTarget names a session for set-option, show-options and
// display-message. Those take a pane target, where a bare "=arbor" is not
// found (set-option fails, show-options and display-message quietly answer
// nothing); "=arbor:" is the session's current window, matched exactly.
// has-session, attach-session and list-panes -s take "=arbor" as is.
func optionTarget(name string) string { return "=" + name + ":" }

func (s selfStart) mouseOn() {
	pane := getenv(s.Environ, "TMUX_PANE")
	if pane == "" || s.Tmux == nil {
		return
	}
	out, err := s.Tmux(s.cmd("display-message", "-p", "-t", pane, "#{session_name}")...)
	name := strings.TrimSpace(out)
	if err != nil || name == "" || !s.isArborSession(name) {
		return
	}
	_, _ = s.Tmux(s.cmd("set-option", "-t", optionTarget(name), "mouse", "on")...)
}

func (s selfStart) hasSession(name string) bool {
	_, err := s.Tmux(s.cmd("has-session", "-t", "="+name)...)
	return err == nil
}

// isArborSession reports whether the session carries Arbor's mark.
func (s selfStart) isArborSession(name string) bool {
	out, err := s.Tmux(s.cmd("show-options", "-t", optionTarget(name), "-qv", deskOption)...)
	return err == nil && strings.TrimSpace(out) == "1"
}

// getenv reads one variable from a "NAME=value" list ("" when it is absent).
func getenv(environ []string, name string) string {
	for _, kv := range environ {
		if n, v, ok := strings.Cut(kv, "="); ok && n == name {
			return v
		}
	}
	return ""
}

// selfPath is the absolute path of this Arbor binary.
func selfPath() (string, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = os.Args[0]
	}
	if filepath.Base(exe) == exe { // a bare name: find it on PATH
		if found, err := exec.LookPath(exe); err == nil {
			exe = found
		}
	}
	return filepath.Abs(exe)
}

// onTerminal reports whether Arbor's input and output are both a terminal.
// tmux needs one; with a pipe or a file (a script, a test) Arbor starts as
// usual instead of failing.
func onTerminal() bool {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

// realTmux runs a real tmux command for the questions in selfStart.
func realTmux(bin string) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		out, err := exec.Command(bin, args...).Output()
		return string(out), err
	}
}

// runTmux runs the plan with the real terminal and returns the exit status of
// the last step. The tmux client gets Arbor's own environment unchanged.
func runTmux(p *tmuxRun) int {
	return runTmuxTo(p, os.Stdin, os.Stdout, os.Stderr)
}

// runTmuxTo is runTmux with the streams as parameters, so a test can watch
// what is printed.
func runTmuxTo(p *tmuxRun, in io.Reader, out, errOut io.Writer) int {
	if p.Note != "" {
		fmt.Fprintln(errOut, "arbor:", p.Note)
	}
	status := 0
	for _, step := range p.Steps {
		// The tmux client keeps the full environment, key variables included,
		// on purpose. When no tmux server runs yet, this client starts it, and
		// the server's environment is what every later pane on it inherits,
		// so stripping here would take the keys from the owner's own tmux
		// sessions too. Arbor needs none of them from here: the pane it runs
		// in starts through env with every key variable removed
		// (arborCommand).
		cmd := exec.Command(p.Bin, step...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
		err := cmd.Run()
		if err == nil {
			status = 0
			continue
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			// tmux's own error is already on errOut. When the attach failed,
			// Arbor itself is running in the session: say where it is.
			if hint := attachHint(step); hint != "" {
				fmt.Fprintln(errOut, hint)
			}
			return exitErr.ExitCode()
		}
		fmt.Fprintln(errOut, "arbor: could not start tmux:", err)
		return 1
	}
	return status
}

// attachHint is the line printed after a failed "attach-session" step: Arbor
// was started in that session, so it is still running there.
func attachHint(step []string) string {
	for len(step) > 0 && (step[0] == "-u" || step[0] == "-L" && len(step) > 1) { // tmux's own flags (client)
		if step[0] == "-L" {
			step = step[1:]
		}
		step = step[1:]
	}
	if len(step) < 3 || step[0] != "attach-session" || step[1] != "-t" {
		return ""
	}
	name := strings.TrimPrefix(step[2], "=")
	return "arbor: Arbor is running in tmux session " + name + "; attach with `tmux attach -t " + name + "`"
}
