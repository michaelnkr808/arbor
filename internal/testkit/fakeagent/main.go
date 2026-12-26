// Command fakeagent is a stand-in for the interactive claude program, for the
// scenario suite (internal/scenario). Built under the name "claude" and put
// first on PATH, it lets Arbor start, list, show, answer, reply to, close,
// pause and restore agents in a real tmux without the real Claude Code.
//
// The idea in plain words: it draws the few screens Arbor reads (the input
// box, a permission question, the folder-trust question, "esc to interrupt"
// while it works) in the shapes the captures in internal/tmuxdesk/testdata
// show, and it keeps the files Arbor reads beside the real ones: the
// "claude agents --json" list, the session card under sessions/ and the
// transcript under projects/ of the Claude folder, and it reads settings.json
// there. The Claude folder is $CLAUDE_CONFIG_DIR when that is an absolute
// path, else $HOME/.claude. Everything else lives under $HOME, which the
// suite points at a temporary folder.
//
// What it does with typed messages:
//   - a message with the word "permission" in it asks a permission question
//     (1 and 2 allow, 3 says no, Esc cancels);
//   - a message with the word "choose" in it asks Claude Code's plain choice
//     question, the plugin question of
//     internal/tmuxdesk/testdata/claude-plugin-choice.txt (a digit chooses
//     and goes on, as the real one does: 1 "Not now", 2 "Turn it on",
//     3 "Chat about this"; Esc cancels), with the session's named rule
//     under it as in a session started with --name;
//   - "/close" works for a moment and writes a closing summary;
//   - a message with WORK-FOR-N in it (N a number) works N seconds; what is
//     typed meanwhile goes into the input box (Enter does not send it then);
//   - a message with WORK-UNTIL-WORD in it works, as WORK-FOR-N does, until
//     the file $HOME/.fakeclaude/release/WORD exists;
//   - "/exit" ends the program;
//   - anything else works for a moment and answers "ok: <message>".
//
// A paste (a bracketed one) keeps its line breaks, and the input box shows it
// the way Claude Code 2.1.337 does: up to 3 lines (and up to 800 characters)
// as typed, the lines after the first under the "❯" line; from 4 lines, or
// more than 800 characters, "[Pasted text #N +K lines]" in its place (K is the
// number of line breaks; no "+K lines" for one line). The transcript gets a
// short paste's text as it is, and a long one (the stand-in's) wrapped as
// Claude Code wraps it: "\n\n<pasted_content id=\"ID\">\n" + text +
// "\n</pasted_content id=\"ID\">\n". When $HOME/.fakeclaude/paste-delay holds a
// number of milliseconds, the box is drawn with a paste only that long after
// it came (a slow redraw, as of a big paste on a busy machine). The box never
// scrolls (a narrow pane's box is tested on captures in internal/tmuxdesk).
// A paste with the word WORK-ON-PASTE in it makes the screen
// change before Enter: "esc to interrupt" shows above the box while the text
// stays in it (Enter would still send it), so a sender that looks again before
// Enter sees a working agent.
//
// --session-id ID starts the new conversation under that id, as Claude Code
// does; an id that already has a transcript is refused. With
// $HOME/.fakeclaude/no-session-id it acts as a Claude Code too old to know
// the flag: --help leaves it out, and a start given it stops at once.
//
// The left arrow at an empty box moves the conversation to a background
// session, as Claude Code 2.1.357 does: a process of its own in a new
// conversation, listed as kind "background" with a short id, while the program
// in the pane leaves the list, says parkedJobId in its card and shows the list
// of agents ("claude agents" in the title). Enter opens the conversation
// there, Esc brings it back, "claude stop ID" ends the background session
// (never when $HOME/.fakeclaude/stop-refuses exists), and --resume of a
// conversation that runs there is refused. With
// $HOME/.fakeclaude/parked-listed the program in the pane stays listed too.
//
// The folder-trust question is asked when $HOME/.fakeclaude/ask-trust exists
// and the folder is not yet in $HOME/.fakeclaude/trusted. When that file says
// 2.1.335 it draws the question as that version does (no numbers, "No, exit"
// first and under the cursor).
//
// Every call is appended to $HOME/.fakeclaude/calls.log, one line each. An
// interactive start also appends its CLAUDE_CODE_* variables to
// $HOME/.fakeclaude/env.log ("<pid> NAME=value", one line each), as Claude Code
// would see them: the process environment, then the env block of
// settings.json in the Claude folder over it, then the env block of --settings over
// that.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// printHelp prints the part of claude's help Arbor reads: whether it knows
// --session-id (left out with $HOME/.fakeclaude/no-session-id, as a Claude
// Code too old for it would).
func printHelp(state string) {
	fmt.Println("Usage: claude [options] [command] [prompt]")
	fmt.Println("")
	fmt.Println("Options:")
	fmt.Println("  -r, --resume [value]            Resume a conversation by session ID")
	if _, err := os.Stat(filepath.Join(state, "no-session-id")); err != nil {
		fmt.Println("  --session-id <uuid>             Use a specific session ID for the conversation (must be a valid UUID)")
	}
	fmt.Println("  --fork-session                  When resuming, create a new session ID instead of reusing the original")
}

func main() {
	home, _ := os.UserHomeDir()
	state := filepath.Join(home, ".fakeclaude")
	_ = os.MkdirAll(filepath.Join(state, "live"), 0o755)
	logCall(state, os.Args[1:])
	os.Args = mcpConfig(state, os.Args) // mcp.go
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "agents":
			listAgents(state)
			return
		case daemonCommand:
			os.Exit(daemon(state))
		case backgroundCommand:
			os.Exit(backgroundSession(home, state, os.Args[2]))
		case "--version", "-v":
			fmt.Println("2.1.999 (Claude Code)")
			return
		case "--warm-up":
			return
		case "--help", "-h":
			printHelp(state)
			return
		case "stop":
			os.Exit(stopJob(state, os.Args[2]))
		case "rm", "logs", "--bg", "mcp", "plugin", "config", "update", "doctor":
			fmt.Fprintln(os.Stderr, "fake claude: "+os.Args[1]+" is not supported")
			os.Exit(2)
		}
	}
	logEnv(home, state, os.Args[1:])
	a := newAgent(home, state, os.Args[1:])
	os.Exit(a.run())
}

func logCall(state string, args []string) {
	f, err := os.OpenFile(filepath.Join(state, "calls.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	wd, _ := os.Getwd()
	fmt.Fprintf(f, "%d %s :: %s\n", os.Getpid(), wd, strings.Join(args, " "))
}

// logEnv writes the CLAUDE_CODE_* variables the way Claude Code applies
// them (see the package comment) to env.log.
func logEnv(home, state string, args []string) {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "CLAUDE_CODE_") {
			env[k] = v
		}
	}
	overlay := func(data []byte) {
		var s struct {
			Env map[string]any `json:"env"`
		}
		if json.Unmarshal(data, &s) != nil {
			return
		}
		for k, v := range s.Env {
			if strings.HasPrefix(k, "CLAUDE_CODE_") {
				env[k] = fmt.Sprint(v)
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(claudeDir(home), "settings.json")); err == nil {
		overlay(data)
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--settings" {
			overlay([]byte(args[i+1]))
		}
	}
	names := make([]string, 0, len(env))
	for k := range env {
		names = append(names, k)
	}
	slices.Sort(names)
	f, err := os.OpenFile(filepath.Join(state, "env.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	for _, k := range names {
		fmt.Fprintf(f, "%d %s=%s\n", os.Getpid(), k, env[k])
	}
}

// entry is one line of the "claude agents --json" list.
type entry struct {
	PID        int    `json:"pid"`
	ID         string `json:"id"`
	SessionID  string `json:"sessionId"`
	Name       string `json:"name,omitempty"`
	Cwd        string `json:"cwd"`
	Kind       string `json:"kind"`
	StartedAt  int64  `json:"startedAt"`
	Status     string `json:"status"`
	State      string `json:"state"`
	WaitingFor any    `json:"waitingFor"`
}

func alive(pid int) bool {
	return pid > 1 && syscall.Kill(pid, 0) == nil
}

// hidden reports whether $HOME/.fakeclaude/hide-list names this agent (one
// name a line), by its --name or its worktree folder (a resume may pass no
// --name): a new one waits, neither listed nor drawn, and the list leaves
// it out, until the test takes it off.
func hidden(state, name string) bool {
	data, err := os.ReadFile(filepath.Join(state, "hide-list"))
	if err != nil || name == "" {
		return false
	}
	return slices.Contains(strings.Split(strings.TrimSpace(string(data)), "\n"), name)
}

func listAgents(state string) {
	files, _ := filepath.Glob(filepath.Join(state, "live", "*.json"))
	out := append([]entry{}, listedJobs(state)...)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var e entry
		if json.Unmarshal(data, &e) != nil {
			continue
		}
		if parkedOff(state, e.PID) {
			continue
		}
		if hidden(state, e.Name) || hidden(state, filepath.Base(e.Cwd)) {
			// A test holds this agent off the list (hide-list), as a list
			// that has not caught up with its new process yet.
			continue
		}
		if _, slow := os.Stat(filepath.Join(state, "slow-list")); slow == nil && time.Since(time.UnixMilli(e.StartedAt)) < 3*time.Second {
			// A list slow to show a new process (slow-list) lists it a few
			// seconds after it started, as Claude Code's does.
			continue
		}
		if !alive(e.PID) {
			// A lagging list (lagging-list) still shows an ended process for a
			// few seconds after it exited.
			info, err := os.Stat(f)
			if _, lag := os.Stat(filepath.Join(state, "lagging-list")); lag != nil || err != nil || time.Since(info.ModTime()) > 4*time.Second {
				continue
			}
		}
		out = append(out, e)
	}
	b, _ := json.Marshal(out)
	fmt.Println(string(b))
}

type mode int

const (
	modeTrust mode = iota
	modeIdle
	modeBusy
	modePermission
	modeChoice
	modeAgents
)

type agent struct {
	home, state string
	cwd         string
	name        string
	sessionID   string
	shortID     string
	started     time.Time
	mode        mode
	trustCursor int    // 0 yes, 1 no (for the --add-dir question and trustNew: 0 the first line, "No, exit", 1 the "Yes" line)
	trustNew    bool   // the folder question as Claude Code 2.1.335 draws it: no numbers, "No, exit" first and under the cursor
	addDir      string // the folder --add-dir asks about while modeTrust is the add-dir question
	input       string
	history     []string // drawn lines
	pending     string   // the message the busy turn answers
	pasting     bool
	shown       string    // what the input box shows of input: a long paste is its stand-in
	pasted      string    // the paste being read
	pastes      int       // the stand-ins shown so far ("#N")
	flash       bool      // "esc to interrupt" shows while idle (WORK-ON-PASTE)
	carry       string    // the start of a paste mark or a character that the last read cut in two
	sent        string    // what Enter writes to the transcript: input, a long paste wrapped
	heldShown   string    // the box as drawn before the last paste, until holdUntil
	holdUntil   time.Time // the last paste is drawn from then on (paste-delay)
	parked      string
	before      string
	wasParked   string
	asked       bool
}

func newID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func uuid() string {
	h := newID(16)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

func newAgent(home, state string, args []string) *agent {
	cwd, _ := os.Getwd()
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	a := &agent{home: home, state: state, cwd: cwd, started: time.Now(), shortID: newID(4)}
	var first string
	resume, fork, addDir, given := "", false, "", ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--name", "-n":
			if i+1 < len(args) {
				a.name = args[i+1]
				i++
			}
		case "--resume", "-r":
			if i+1 < len(args) {
				resume = args[i+1]
				i++
			}
		case "--fork-session":
			fork = true
		case "--add-dir":
			if i+1 < len(args) {
				addDir = args[i+1]
				i++
			}
		case "--session-id":
			if i+1 < len(args) {
				given = args[i+1]
				i++
			}
		case "--permission-mode", "--model", "--append-system-prompt-file", "--settings", "--effort", "--worktree", "-w":
			i++
		default:
			if !strings.HasPrefix(arg, "-") {
				first = arg
			}
		}
	}
	a.sessionID = uuid()
	if given != "" {
		// --session-id: the new conversation takes the id given, as Claude
		// Code's does. An older Claude Code without the flag
		// ($HOME/.fakeclaude/no-session-id) stops at once on it; one whose
		// id already has a conversation refuses it.
		if _, err := os.Stat(filepath.Join(state, "no-session-id")); err == nil {
			fmt.Fprintln(os.Stderr, "error: unknown option '--session-id'")
			os.Exit(1)
		}
		if _, err := os.Stat(a.transcript(given)); err == nil {
			fmt.Fprintln(os.Stderr, "Error: Session ID "+given+" is already in use.")
			os.Exit(1)
		}
		a.sessionID = given
	}
	if j, running := runningJob(state, resume); running && !fork {
		fmt.Fprintln(os.Stderr, "Error: session "+resume+" is running in the background ("+j.ID+")")
		os.Exit(1)
	}
	if resume != "" {
		a.loadHistory(resume)
		if !fork {
			a.sessionID = resume
		}
		a.history = append(a.history, "", "  (resumed "+resume+")")
	}
	a.mode = modeIdle
	if _, err := os.Stat(filepath.Join(state, "ask-trust")); err == nil && !a.trusted() {
		a.mode = modeTrust
		if b, _ := os.ReadFile(filepath.Join(state, "ask-trust")); strings.TrimSpace(string(b)) == "2.1.335" {
			a.trustNew, a.trustCursor = true, 0
		}
	}
	// The question for a folder added with --add-dir, asked when
	// $HOME/.fakeclaude/ask-adddir exists and the folder was not answered yes before.
	if _, err := os.Stat(filepath.Join(state, "ask-adddir")); err == nil && addDir != "" && a.mode == modeIdle && !a.addTrusted(addDir) {
		a.mode, a.addDir, a.trustCursor = modeTrust, addDir, 0
	}
	if first != "" {
		a.pending = first
	}
	return a
}

func (a *agent) addTrusted(dir string) bool {
	data, _ := os.ReadFile(filepath.Join(a.state, "addtrusted"))
	return slices.Contains(strings.Split(string(data), "\n"), dir)
}

func (a *agent) trusted() bool {
	data, _ := os.ReadFile(filepath.Join(a.state, "trusted"))
	for _, l := range strings.Split(string(data), "\n") {
		if l == a.cwd {
			return true
		}
	}
	return false
}

func slug(path string) string {
	var b strings.Builder
	for _, c := range path {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteRune(c)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func claudeDir(home string) string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(home, ".claude")
}

func (a *agent) transcript(id string) string {
	return filepath.Join(claudeDir(a.home), "projects", slug(a.cwd), id+".jsonl")
}

func (a *agent) loadHistory(id string) {
	data, err := os.ReadFile(a.transcript(id))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		var s string
		if json.Unmarshal(e.Message.Content, &s) != nil {
			var parts []struct {
				Text string `json:"text"`
			}
			_ = json.Unmarshal(e.Message.Content, &parts)
			for _, p := range parts {
				s += p.Text
			}
		}
		switch e.Type {
		case "user":
			a.history = append(a.history, "", "❯ "+s)
		case "assistant":
			a.history = append(a.history, "", "⏺ "+strings.ReplaceAll(s, "\n", " · "))
		}
	}
}

func (a *agent) write(kind, text string) {
	path := a.transcript(a.sessionID)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	var line map[string]any
	if kind == "user" {
		line = map[string]any{"type": "user", "sessionId": a.sessionID, "cwd": a.cwd, "message": map[string]any{"role": "user", "content": text}}
	} else {
		idBytes := make([]byte, 12)
		_, _ = rand.Read(idBytes)
		line = map[string]any{"type": "assistant", "sessionId": a.sessionID, "cwd": a.cwd, "message": map[string]any{"id": "msg_" + hex.EncodeToString(idBytes), "role": "assistant", "content": []map[string]string{{"type": "text", "text": text}}}}
	}
	if kind == "assistant" && strings.HasSuffix(text, "?") {
		line["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
		line["message"].(map[string]any)["usage"] = map[string]int{"input_tokens": 1200, "output_tokens": 20}
	}
	b, _ := json.Marshal(line)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (a *agent) livePath() string {
	return filepath.Join(a.state, "live", strconv.Itoa(os.Getpid())+".json")
}

func (a *agent) cardPath() string {
	return filepath.Join(claudeDir(a.home), "sessions", strconv.Itoa(os.Getpid())+".json")
}

// publish writes the list entry and the session card for the current mode.
func (a *agent) publish() {
	if a.mode == modeTrust {
		return // the real program lists itself only once the folder is trusted
	}
	e := entry{PID: os.Getpid(), ID: a.shortID, SessionID: a.sessionID, Name: a.name, Cwd: a.cwd, Kind: "interactive", StartedAt: a.started.UnixMilli()}
	if _, err := os.Stat(filepath.Join(a.state, "no-ids")); err == nil {
		e.ID = "" // as Claude Code 2.1.336 lists sessions: no short id (Arbor lists them as term-<conversation>)
	}
	switch a.mode {
	case modeBusy:
		e.State, e.Status = "working", "busy"
	case modePermission:
		e.State, e.Status, e.WaitingFor = "blocked", "waiting", "permission prompt"
	case modeChoice:
		e.State, e.Status, e.WaitingFor = "blocked", "waiting", "dialog open"
	default:
		e.State, e.Status = "idle", "idle"
	}
	if a.parked != "" {
		e.SessionID = a.before
	}
	b, _ := json.Marshal(e)
	writeAtomic(a.livePath(), b)
	card := map[string]any{"pid": os.Getpid(), "sessionId": a.sessionID, "cwd": a.cwd, "procStart": procStart(), "tmux": tmuxPlace(),
		"status": e.Status, "kind": "interactive", "startedAt": a.started.UnixMilli()}
	if a.name != "" {
		card["name"], card["nameSource"] = a.name, "user"
	}
	if a.parked != "" {
		a.tellJob(e)
		card["sessionId"], card["status"], card["parkedJobId"] = a.before, "idle", a.parked
	} else if a.wasParked != "" {
		card["parkedJobId"] = a.wasParked
	}
	cb, _ := json.Marshal(card)
	_ = os.MkdirAll(filepath.Dir(a.cardPath()), 0o755)
	writeAtomic(a.cardPath(), cb)
}

func writeAtomic(path string, data []byte) {
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// tmuxPlace is where the program runs, as Claude Code writes it in its card:
// "session:@window.%pane", read once at the start.
func tmuxPlace() string {
	if placeCache != "" || os.Getenv("TMUX_PANE") == "" {
		return placeCache
	}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", os.Getenv("TMUX_PANE"), "#{session_name}:#{window_id}.#{pane_id}").Output()
	if err == nil {
		placeCache = strings.TrimSpace(string(out))
	}
	return placeCache
}

var placeCache, startCache string

func procStart() string {
	if startCache != "" {
		return startCache
	}
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(os.Getpid()))
	cmd.Env = []string{"TZ=UTC", "LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, _ := cmd.Output()
	startCache = strings.Join(strings.Fields(string(out)), " ")
	return startCache
}

func stty(args ...string) {
	cmd := exec.Command("stty", args...)
	cmd.Stdin = os.Stdin
	_ = cmd.Run()
}

func size() (rows, cols int) {
	cmd := exec.Command("stty", "size")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	if err == nil {
		f := strings.Fields(string(out))
		if len(f) == 2 {
			rows, _ = strconv.Atoi(f[0])
			cols, _ = strconv.Atoi(f[1])
		}
	}
	if rows < 10 {
		rows = 24
	}
	if cols < 20 {
		cols = 80
	}
	return rows, cols
}

func (a *agent) cleanup() {
	if _, err := os.Stat(filepath.Join(a.state, "lagging-list")); err == nil {
		// The list lags an exit by a poll or so, as Claude Code's does: the
		// entry stays a few seconds (listAgents), from now.
		now := time.Now()
		_ = os.Chtimes(a.livePath(), now, now)
	} else {
		_ = os.Remove(a.livePath())
	}
	_ = os.Remove(a.cardPath())
	stty("sane")
	fmt.Print("\x1b[?2004l\x1b[2J\x1b[H")
}

func (a *agent) run() int {
	stty("raw", "-echo")
	fmt.Print("\x1b[?2004h") // bracketed paste, as Claude Code asks for it
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	keys := make(chan []byte, 16)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				keys <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(keys)
				return
			}
		}
	}()
	// Held by the test (hide-list): neither listed nor drawn yet, as a
	// program still starting, until the test takes it off (at most a minute).
	for end := time.Now().Add(time.Minute); time.Now().Before(end) && (hidden(a.state, a.name) || hidden(a.state, filepath.Base(a.cwd))); {
		select {
		case s := <-sig:
			if s != syscall.SIGWINCH {
				a.cleanup()
				return 0
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if a.pending != "" && a.mode == modeIdle {
		a.submit(a.pending)
	}
	a.publish()
	a.draw()
	var done <-chan time.Time
	if a.mode == modeBusy {
		done = a.busyDone()
	}
	var redraw <-chan time.Time // a paste drawn late (paste-delay)
	for {
		select {
		case <-redraw:
			redraw = nil
			a.draw()
			continue
		case s := <-sig:
			if s == syscall.SIGWINCH {
				a.draw()
				continue
			}
			a.cleanup()
			return 0
		case b, ok := <-keys:
			if !ok {
				a.cleanup()
				return 0
			}
			if quit := a.handle(b); quit {
				a.cleanup()
				return 0
			}
			if a.mode == modeBusy && done == nil {
				done = a.busyDone()
			}
			if wait := time.Until(a.holdUntil); wait > 0 {
				redraw = time.After(wait)
			}
			a.publish()
			a.draw()
		case <-done:
			done = nil
			a.finish()
			a.publish()
			a.draw()
		}
	}
}

func (a *agent) busyDone() <-chan time.Time {
	word, ok := releaseWord(a.pending)
	if !ok {
		return time.After(a.busyFor())
	}
	release := filepath.Join(a.state, "release", word)
	ch := make(chan time.Time, 1)
	go func() {
		for {
			if _, err := os.Stat(release); err == nil {
				ch <- time.Now()
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	return ch
}

func releaseWord(message string) (string, bool) {
	_, rest, ok := strings.Cut(message, "WORK-UNTIL-")
	if !ok {
		return "", false
	}
	end := strings.IndexFunc(rest, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_'
	})
	if end < 0 {
		end = len(rest)
	}
	return rest[:end], end > 0
}

func (a *agent) busyFor() time.Duration {
	if a.pending == "/close" {
		return 4 * time.Second
	}
	if _, rest, ok := strings.Cut(a.pending, "WORK-FOR-"); ok { // WORK-FOR-8: works 8 seconds
		end := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
		if end < 0 {
			end = len(rest)
		}
		if n, err := strconv.Atoi(rest[:end]); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 1500 * time.Millisecond
}

// handle reads one chunk of keys. It reports whether the program should end.
func (a *agent) handle(b []byte) bool {
	s := a.carry + string(b)
	a.carry = ""
	for len(s) > 0 {
		switch {
		case len(s) >= 2 && len(s) < 6 && (strings.HasPrefix("\x1b[200~", s) || strings.HasPrefix("\x1b[201~", s)),
			s[0] >= 0x80 && !utf8.FullRuneInString(s):
			a.carry, s = s, "" // the rest comes with the next read
		case strings.HasPrefix(s, "\x1b[200~"):
			a.pasting, a.pasted, s = true, "", s[6:]
		case strings.HasPrefix(s, "\x1b[201~"):
			a.pasting, s = false, s[6:]
			a.endPaste()
		case strings.HasPrefix(s, "\x1b[A"), strings.HasPrefix(s, "\x1bOA"):
			a.key("up")
			s = s[3:]
		case strings.HasPrefix(s, "\x1b[B"), strings.HasPrefix(s, "\x1bOB"):
			a.key("down")
			s = s[3:]
		case strings.HasPrefix(s, "\x1b[D"), strings.HasPrefix(s, "\x1bOD"):
			if a.mode == modeIdle && a.input == "" && a.parked == "" {
				a.park()
			}
			s = s[3:]
		case strings.HasPrefix(s, "\x1b[") && len(s) >= 3:
			// some other sequence: skip to its final byte
			i := 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			s = s[min(i+1, len(s)):]
		case s[0] == 0x1b:
			a.key("esc")
			s = s[1:]
		case s[0] == '\r' || s[0] == '\n':
			if a.pasting {
				if !strings.HasPrefix(s, "\r\n") { // a CRLF is one break
					a.pasted += "\n"
				}
			} else if a.key("enter") {
				return true
			}
			s = s[1:]
		case s[0] == 0x03 || s[0] == 0x04:
			return true
		case s[0] == 0x7f || s[0] == 0x08:
			if r := []rune(a.input); len(r) > 0 {
				a.input = string(r[:len(r)-1])
			}
			if r := []rune(a.shown); len(r) > 0 {
				a.shown = string(r[:len(r)-1])
			}
			if r := []rune(a.sent); len(r) > 0 {
				a.sent = string(r[:len(r)-1])
			}
			s = s[1:]
		case s[0] == 0x15: // Ctrl-U
			a.input, a.shown, a.sent, a.flash = "", "", "", false
			s = s[1:]
		case s[0] < 0x20:
			s = s[1:]
		default:
			r := []rune(s)
			if a.pasting {
				a.pasted += string(r[0])
			} else {
				a.typed(r[0])
			}
			s = string(r[1:])
		}
	}
	return false
}

// endPaste puts a finished paste into the input box: as typed, or as Claude
// Code's stand-in for a long one.
func (a *agent) endPaste() {
	text := a.pasted
	a.pasted = ""
	if a.mode != modeIdle {
		for _, r := range text {
			a.typed(r)
		}
		return
	}
	if b, err := os.ReadFile(filepath.Join(a.state, "paste-delay")); err == nil {
		if ms, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && ms > 0 {
			a.heldShown, a.holdUntil = a.shown, time.Now().Add(time.Duration(ms)*time.Millisecond)
		}
	}
	a.input += text
	breaks := strings.Count(text, "\n")
	if breaks >= 3 || len([]rune(text)) > 800 {
		a.pastes++
		stand := "[Pasted text #" + strconv.Itoa(a.pastes)
		if breaks > 0 {
			stand += " +" + strconv.Itoa(breaks) + " lines"
		}
		a.shown += stand + "]"
		id := newID(2)
		a.sent += "\n\n<pasted_content id=\"" + id + "\">\n" + text + "\n</pasted_content id=\"" + id + "\">\n"
	} else {
		a.shown += text
		a.sent += text
	}
	if strings.Contains(text, "WORK-ON-PASTE") {
		a.flash = true
	}
}

// choiceAnswers is what the agent says after each digit of the choice
// question.
var choiceAnswers = map[rune]string{
	'1': "Chose: Not now.",
	'2': "Chose: Turn it on.",
	'3': "Chose: Chat about this.",
}

func (a *agent) typed(r rune) {
	switch a.mode {
	case modePermission:
		switch r {
		case '1', '2':
			a.history = append(a.history, "", "⏺ Allowed. Done: wrote the file.")
			a.write("assistant", "Allowed. Done: wrote the file.")
			a.mode = modeIdle
		case '3':
			a.history = append(a.history, "", "⏺ Not allowed, so I did nothing.")
			a.write("assistant", "Not allowed, so I did nothing.")
			a.mode = modeIdle
		}
	case modeChoice:
		if words, ok := choiceAnswers[r]; ok {
			a.history = append(a.history, "", "⏺ "+words)
			a.write("assistant", words)
			a.mode = modeIdle
		}
	case modeAgents:
		a.shown += string(r)
	case modeIdle, modeBusy: // typing while it works goes into the box too, as in Claude Code
		a.input += string(r)
		a.shown += string(r)
		a.sent += string(r)
	case modeTrust:
	}
}

// key handles a named key and reports whether the program should end.
func (a *agent) key(k string) bool {
	switch a.mode {
	case modeTrust:
		switch k {
		case "up":
			a.trustCursor = 0
		case "down":
			a.trustCursor = 1
		case "esc":
			return false
		case "enter":
			if a.addDir != "" {
				if a.trustCursor == 0 {
					return true // "No, exit"
				}
				if f, err := os.OpenFile(filepath.Join(a.state, "addtrusted"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
					fmt.Fprintln(f, a.addDir)
					f.Close()
				}
				a.addDir, a.mode = "", modeIdle
				if a.pending != "" {
					a.submit(a.pending)
				}
				return false
			}
			if (a.trustCursor == 1) != a.trustNew {
				return true
			}
			f, err := os.OpenFile(filepath.Join(a.state, "trusted"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err == nil {
				fmt.Fprintln(f, a.cwd)
				f.Close()
			}
			a.mode = modeIdle
			if a.pending != "" {
				a.submit(a.pending)
			}
		}
	case modePermission, modeChoice:
		if k == "esc" {
			a.history = append(a.history, "", "⏺ Cancelled.")
			a.mode = modeIdle
		}
	case modeAgents:
		switch {
		case k == "enter" && a.shown != "":
			appendLine(filepath.Join(a.state, "dispatched.log"), map[string]any{"text": a.shown})
			a.shown = ""
		case k == "enter":
			a.attach()
		case k == "esc":
			a.bringBack()
		}
	case modeIdle:
		if k == "enter" {
			text, record := strings.TrimSpace(a.input), a.sent
			a.input, a.shown, a.sent, a.flash, a.holdUntil = "", "", "", false, time.Time{}
			if text == "/exit" || text == "/quit" {
				return true
			}
			if !strings.Contains(record, "<pasted_content id=") {
				record = text
			}
			if text != "" && !a.goOn(text) {
				a.submitAs(text, record)
			}
		}
	case modeBusy:
	}
	return false
}

func (a *agent) submit(text string) { a.submitAs(text, text) }

// submitAs sends text, written to the transcript as record (a long paste in
// its pasted_content tags).
func (a *agent) submitAs(text, record string) {
	a.history = append(a.history, "")
	for i, line := range strings.Split(text, "\n") {
		if i == 0 {
			a.history = append(a.history, "❯ "+line)
		} else {
			a.history = append(a.history, "  "+line)
		}
	}
	a.write("user", record)
	a.pending = text
	a.mode = modeBusy
}

func (a *agent) goOn(text string) bool {
	word, to, _ := strings.Cut(text, " ")
	via := map[string]string{"/clear": "clear", "/compact": "compact"}[word]
	switch {
	case a.parked != "" || via == "" && (word != "/resume" || to == ""):
		return false
	case via != "":
		old := a.sessionID
		a.sessionID, a.history = uuid(), nil
		appendLine(a.transcript(a.sessionID), map[string]any{"type": "derived-from", "sessionId": a.sessionID, "sessions": []map[string]string{{"id": old, "via": via}}})
	default:
		a.sessionID, a.history = to, nil
		a.loadHistory(to)
	}
	return true
}

// finish ends the busy turn.
func (a *agent) finish() {
	text := a.pending
	a.pending = ""
	a.asked = strings.HasSuffix(text, "?")
	switch {
	case text == "/close":
		summary := "Memory: saved.\nGit: nothing to commit.\nTimeline: written."
		a.history = append(a.history, "", "⏺ "+strings.ReplaceAll(summary, "\n", " · "))
		a.write("assistant", summary)
		a.mode = modeIdle
	case strings.Contains(strings.ToLower(text), "permission"):
		a.mode = modePermission
	case strings.Contains(strings.ToLower(text), "choose"):
		a.mode = modeChoice
	default:
		a.history = append(a.history, "", "⏺ ok: "+strings.ReplaceAll(text, "\n", " · "))
		a.write("assistant", "ok: "+text)
		a.mode = modeIdle
	}
}

func rule(cols int, label string) string {
	if label == "" {
		return strings.Repeat("─", cols)
	}
	n := cols - len([]rune(label)) - 3
	if n < 8 {
		n = 8
	}
	return strings.Repeat("─", n) + " " + label + " ─"
}

// boxLines draws the input box's text: "❯ " before the first line, two
// spaces before the others, each line wrapped at the width.
func boxLines(text string, cols int) []string {
	width := max(1, cols-2)
	var out []string
	for i, line := range strings.Split(text, "\n") {
		lead := "  "
		if i == 0 {
			lead = "❯ "
		}
		r := []rune(line)
		for len(r) > width {
			out = append(out, lead+string(r[:width]))
			r, lead = r[width:], "  "
		}
		out = append(out, lead+string(r))
	}
	return out
}

func (a *agent) draw() {
	rows, cols := size()
	var bottom []string
	switch a.mode {
	case modeAgents:
		bottom = a.agentsScreen(cols)
	case modeTrust:
		if a.addDir != "" {
			no, yes := " ❯ No, exit", "   Yes, add it"
			if a.trustCursor == 1 {
				no, yes = "   No, exit", " ❯ Yes, add it"
			}
			bottom = []string{rule(cols, ""), " Adding a new directory:", " " + a.addDir, "",
				" This session hasn't worked here before. Is this a directory you created or one you trust?",
				" Claude Code'll be able to read, edit, and execute files here.", "", " Security guide", "", no, yes, "", " Enter to confirm · Esc to cancel"}
			break
		}
		bottom = []string{
			rule(cols, ""),
			" Accessing workspace:",
			"",
			" " + a.cwd,
			"",
			" Quick safety check: Is this a project you created or one you trust? (Like your own code, a",
			" well-known open source project, or work from your team).",
			"",
		}
		if a.trustNew {
			no, yes := " ❯ No, exit", "   Yes, I trust this folder and its repository"
			if a.trustCursor == 1 {
				no, yes = "   No, exit", " ❯ Yes, I trust this folder and its repository"
			}
			bottom = append(bottom, "", " Claude Code'll be able to read, edit, and execute files here.", "", " Security guide", "", " This folder is part of the repository at:", " │ "+a.cwd, " Saying yes trusts that whole repository, including anything added there later, and its settings can", " run commands.", "", no, yes, "", " Enter to confirm · Esc to cancel")
			break
		}
		yes, no := "   1. Yes, I trust this folder", "   2. No, exit"
		if a.trustCursor == 0 {
			yes = " ❯ 1. Yes, I trust this folder"
		} else {
			no = " ❯ 2. No, exit"
		}
		bottom = append(bottom, yes, no, "", " Enter to confirm · Esc to cancel")
	case modePermission:
		bottom = []string{
			rule(cols, ""),
			" Create file",
			" hello.txt",
			" Do you want to make this edit to hello.txt?",
			" ❯ 1. Yes",
			"   2. Yes, allow all edits during this session (shift+tab)",
			"   3. No",
			"",
			" Esc to cancel · Tab to amend",
		}
	case modeChoice:
		bottom = []string{
			rule(cols, ""),
			" ☐ Plugins",
			"│ Turn on the plugin notes@example-plugins?",
			"│ It was installed while this session was open. This reloads your plugins, as /reload-plugins does.",
			"❯ 1. Not now",
			"  2. Turn it on",
			rule(16, ""),
			"  3. Chat about this",
			"Enter to select · ↑/↓ to navigate · Esc to cancel",
			rule(cols, a.name), // a named session's rule under the dialog, as Claude Code draws it
		}
	case modeBusy, modeIdle:
		if a.mode == modeBusy || a.flash {
			bottom = append(bottom, "✻ Working… (esc to interrupt)", "")
		}
		bottom = append(bottom, rule(cols, a.name))
		shown := a.shown
		if time.Now().Before(a.holdUntil) {
			shown = a.heldShown // the last paste is not drawn yet
		}
		bottom = append(bottom, boxLines(shown, cols)...)
		bottom = append(bottom, rule(cols, ""), "  ⏸ manual mode on · ? for shortcuts")
	}
	top := []string{
		" ▐▛███▛█   Claude Code v2.1.999 (fake)",
		"▝▜██████▀  Fake model · Claude Test",
		" ▝▝   ▝▝   " + a.cwd,
	}
	room := rows - len(top) - len(bottom)
	hist := a.history
	if room < 0 {
		room = 0
	}
	if len(hist) > room {
		hist = hist[len(hist)-room:]
	}
	var b strings.Builder
	// Drawn in place (erase to the end of each line, then below), never with
	// a full clear: tmux keeps a cleared screen in its history, so a second
	// frame would show the dialog of the first above it.
	b.WriteString("\x1b[H")
	lines := append(append(append([]string{}, top...), hist...), make([]string, room-len(hist))...)
	lines = append(lines, bottom...)
	for i, l := range lines {
		if r := []rune(l); len(r) > cols {
			l = string(r[:cols])
		}
		b.WriteString(l)
		b.WriteString("\x1b[K")
		if i < len(lines)-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\x1b[J")
	os.Stdout.WriteString(b.String())
}
