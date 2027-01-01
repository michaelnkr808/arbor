package tmuxdesk

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// CodexPane is a tmux pane that runs the Codex CLI.
type CodexPane struct {
	Session string    // the tmux session the pane belongs to
	PaneID  string    // tmux's id for the pane, such as "%12"; capture it with CapturePaneByID
	Path    string    // the folder the pane is in
	Created time.Time // when the session was created
	Program string
	Active  int64
	ByHand  bool
	History int
}

// CodexPanes lists the panes that run codex, one per session (the first codex
// pane found; a session's other panes are ignored). Codex has no list of its own that Arbor can read, so this is how a
// Codex agent is found: by the program that tmux says runs in a pane. Only the
// session names, programs and folders are read, never a screen. With no tmux
// server running it returns an empty list and no error.
func (d *Desk) CodexPanes(ctx context.Context) ([]CodexPane, error) {
	codex, _, err := d.AgentPanes(ctx)
	return codex, err
}

func (d *Desk) AgentPanes(ctx context.Context) (codex, openCode []CodexPane, err error) {
	codex, openCode, _, err = d.AllAgentPanes(ctx)
	return codex, openCode, err
}

func basicPrograms() []string {
	var out []string
	for _, k := range programs.All() {
		if k.Limited() {
			out = append(out, k.Program)
		}
	}
	return out
}

func paneRunners() map[string]func(string, string) bool {
	runs := map[string]func(string, string) bool{ProgramCodex: IsCodexCommand, ProgramOpenCode: IsOpenCodeCommand}
	for _, program := range basicPrograms() {
		runs[program] = func(current, start string) bool { return IsProgramCommand(program, current, start) }
	}
	return runs
}

func (d *Desk) AllAgentPanes(ctx context.Context) (codex, openCode, basic []CodexPane, err error) {
	// The session name comes first; a tab keeps the fields apart. The start
	// command is last, so a tab inside it cannot shift the other fields. A
	// viewer's pane (viewer.go) gets a "v" before its pane id, so the line is
	// skipped: it shows another computer, never a Codex agent of this one.
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F",
		"#{session_name}\t#{?"+ViewerOption+",v,}#{pane_id}\t#{pane_current_command}\t#{pane_current_path}\t#{session_created} #{window_activity} #{history_size}\t#{pane_start_command}")
	if err != nil {
		if noServer(err) {
			return nil, nil, nil, nil
		}
		return nil, nil, nil, err
	}
	oneShot := d.handRunOneShots(ctx, out)
	byHand := handStarted(out)
	runners := paneRunners()
	for _, program := range basicPrograms() {
		for _, p := range parsePanesWithID(out, handRunCounts(program, runners[program], oneShot)) {
			p.Program, p.ByHand = program, byHand[p.PaneID] && programs.ByProgram(program).Learns(programs.ConversationNamed)
			basic = append(basic, p)
		}
	}
	openCode = parsePanesWithID(out, handRunCounts(ProgramOpenCode, IsOpenCodeCommand, oneShot))
	for i := range openCode {
		openCode[i].ByHand = byHand[openCode[i].PaneID]
	}
	return parsePanesWithID(out, handRunCounts(ProgramCodex, IsCodexCommand, oneShot)), openCode, basic, nil
}

func handStarted(list string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(list, "\n") {
		if f := strings.SplitN(line, "\t", 6); len(f) == 6 && paneIDPattern.MatchString(f[1]) {
			out[f[1]] = !arborStart(f[5])
		}
	}
	return out
}

func arborStart(start string) bool {
	words := startWords(start)
	if len(words) == 1 && strings.ContainsAny(words[0], " \t") {
		words = startWords(words[0])
	}
	return len(words) > 1 && words[0] == envProgram
}

func handRunCounts(program string, runs func(current, start string) bool, oneShot map[string]bool) func(id, current, start string) bool {
	return func(id, current, start string) bool {
		if !runs(current, start) {
			return false
		}
		if started, _ := startProgram(start); started == program {
			return true
		}
		return !oneShot[id]
	}
}

func (d *Desk) handRunOneShots(ctx context.Context, list string) map[string]bool {
	kinds := map[string]string{}
	for _, line := range strings.Split(list, "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 || !paneIDPattern.MatchString(f[1]) {
			continue
		}
		for program, runs := range paneRunners() {
			if started, _ := startProgram(f[5]); runs(f[2], f[5]) && started != program {
				kinds[f[1]] = program
			}
		}
	}
	res := map[string]bool{}
	if len(kinds) == 0 || d.ReadForeground == nil || d.ReadArgv == nil {
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, d.Timeout)
	defer cancel()
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t#{pane_pid}")
	if err != nil {
		return res
	}
	panePID := map[string]int{}
	var pids []int
	for _, line := range strings.Split(out, "\n") {
		id, pid, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if n, err := strconv.Atoi(pid); err == nil && n > 1 && kinds[id] != "" {
			panePID[id] = n
			pids = append(pids, n)
		}
	}
	if len(pids) == 0 {
		return res
	}
	foreground, err := d.ReadForeground(ctx, pids)
	if err != nil {
		return res
	}
	for id, program := range kinds {
		tpgid := foreground[panePID[id]]
		if tpgid <= 1 {
			continue
		}
		if argv, err := d.ReadArgv(tpgid); err == nil && programs.ByProgram(program).OneShot(argv) {
			res[id] = true
		}
	}
	return res
}

func (d *Desk) psForeground(ctx context.Context, pids []int) (map[int]int, error) {
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,tpgid=", "-p", strings.Join(list, ","))
	cmd.Env = cleanEnv()
	out, _ := cmd.Output()
	res := map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		tpgid, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			res[pid] = tpgid
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return res, nil
}

func parseCodexPanes(out string) []CodexPane { return parsePanes(out, IsCodexCommand) }

// parsePanes picks the panes runs counts out of the list-panes output. A line
// it cannot read is skipped, and a session is listed once.
func parsePanes(out string, runs func(current, start string) bool) []CodexPane {
	return parsePanesWithID(out, func(_, current, start string) bool { return runs(current, start) })
}

func parsePanesWithID(out string, runs func(id, current, start string) bool) []CodexPane {
	var panes []CodexPane
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 || f[0] == "" || seen[f[0]] || !paneIDPattern.MatchString(f[1]) {
			continue
		}
		if !runs(f[1], f[2], f[5]) {
			continue
		}
		seen[f[0]] = true
		pane := CodexPane{Session: strings.Clone(f[0]), PaneID: strings.Clone(f[1]), Path: strings.Clone(f[3])}
		created, rest, _ := strings.Cut(f[4], " ")
		active, history, _ := strings.Cut(rest, " ")
		if secs, err := strconv.ParseInt(created, 10, 64); err == nil {
			pane.Created = time.Unix(secs, 0)
		}
		if secs, err := strconv.ParseInt(active, 10, 64); err == nil {
			pane.Active = secs
		}
		if n, err := strconv.Atoi(history); err == nil {
			pane.History = n
		}
		panes = append(panes, pane)
	}
	return panes
}

// IsCodexCommand reports whether a pane runs codex. current is the program
// running now (tmux's pane_current_command); start is the command the pane
// was started with. Either one naming codex counts: the first is true for a
// codex started from a shell, the second for a session Arbor started through
// "env -u KEY ... codex".
//
// A start command that runs a codex subcommand which is not an agent (exec,
// review, login and so on, as programs.Kind.OneShot reads it) does not count:
// it is a one-shot job, not a long-lived session.
func IsCodexCommand(current, start string) bool {
	program, args := startProgram(start)
	if program == ProgramCodex {
		return !programs.ByProgram(program).OneShot(append([]string{program}, args...))
	}
	return filepath.Base(strings.TrimSpace(current)) == ProgramCodex
}

func IsOpenCodeCommand(current, start string) bool {
	if program, args := startProgram(start); program == ProgramOpenCode {
		return !programs.ByProgram(program).OneShot(append([]string{program}, args...))
	}
	return filepath.Base(strings.TrimSpace(current)) == ProgramOpenCode
}

func IsProgramCommand(program, current, start string) bool {
	if started, args := startProgram(start); started == program {
		return !programs.ByProgram(program).OneShot(append([]string{program}, args...))
	}
	return filepath.Base(strings.TrimSpace(current)) == programs.ByProgram(program).Process()
}

// startProgram is the program name in a start command, skipping the "env"
// that Arbor puts in front: "env", its "-u NAME" options and NAME=value
// words. args are the words after the program. The words are read the way
// tmux quotes them (startWords).
func startProgram(start string) (program string, args []string) {
	words := startWords(start)
	if len(words) == 1 && strings.ContainsAny(words[0], " \t") {
		words = startWords(words[0])
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "":
		case filepath.Base(w) == "env":
		case w == "-u":
			i++ // the variable name that follows
		case strings.Contains(w, "="):
		default:
			return filepath.Base(w), words[i+1:]
		}
	}
	return "", nil
}

func startWords(s string) []string {
	var words []string
	var w strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				w.WriteByte(c)
			}
		case c == '\\' && i+1 < len(s):
			i, in = i+1, true
			if quote == '"' {
				i = unescape(s, i, &w)
			} else {
				w.WriteByte(s[i])
			}
		case quote == '"':
			if c == '"' {
				quote = 0
			} else {
				w.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				words = append(words, w.String())
				w.Reset()
			}
			in = false
		default:
			w.WriteByte(c)
			in = true
		}
	}
	if in {
		words = append(words, w.String())
	}
	return words
}

func unescape(s string, i int, w *strings.Builder) int {
	if s[i] >= '0' && s[i] <= '7' {
		n, j := 0, i
		for ; j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '7'; j++ {
			n = n*8 + int(s[j]-'0')
		}
		w.WriteByte(byte(n))
		return j - 1
	}
	if c, ok := map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v', 'e': 0x1b, 's': ' '}[s[i]]; ok {
		w.WriteByte(c)
	} else {
		w.WriteByte(s[i])
	}
	return i
}
