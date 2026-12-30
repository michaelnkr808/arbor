package tmuxdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A small stand-in for tmux that remembers panes, windows and sessions, so
// the live view's tests can check where panes really end up.
//
// How it works: when the environment variable ARBOR_FAKE_TMUX_STATE names a
// file, this test program behaves as "tmux" instead of running tests (init
// below). Desk.TmuxBin is pointed at the test program itself. Each call loads
// the model from the file, does one command and saves it. Only the commands
// and formats the live view uses are understood. Every call is also appended
// to "<state file>.log", one line each.

const fakeStateEnv = "ARBOR_FAKE_TMUX_STATE"

func init() {
	if path := os.Getenv(fakeStateEnv); path != "" {
		os.Exit(fakeTmuxMain(path, os.Args[1:]))
	}
}

type fakePane struct {
	ID    string
	PID   int
	Cmd   string // pane_current_command
	TTY   string // pane_tty ("" unless a test sets it)
	Start string // pane_start_command
	Win   string
	Opts  map[string]string
	// Screens is what capture-pane prints, one per call; the last one stays.
	Screens []string
}

type fakeWin struct {
	ID      string
	Index   int
	Session string
	Name    string
	Layout  string
	Opts    map[string]string // window options (set-option -w)
}

type fakeModel struct {
	Panes    []fakePane // the order inside a window is the order in this list
	Wins     []fakeWin
	Sessions []string
	NextPane int
	NextWin  int
	// Refuse, when not empty, makes that tmux command fail (to test errors).
	Refuse string
	// FailAfter, when not empty, makes that tmux command do its work and then
	// report failure (a call that timed out after tmux had acted on it).
	FailAfter string
	// RespawnAfterRead, when it names a pane, changes that pane's process id
	// right after the next display-message that reads its start command (the
	// pane is respawned between Arbor's check and its kill).
	RespawnAfterRead string
	// UntagAfterRead, when it names a pane, takes that pane's stand-in tag off
	// right after the next display-message that reads the tag (the pane stops
	// being the tagged stand-in between Arbor's check and its keys).
	UntagAfterRead string
	// SessIDs gives each session its "$N" id, made when first asked for.
	SessIDs  map[string]int
	NextSess int
	// Active is the pane that select-pane last chose ("" when none was).
	Active string
	// PaneW is the width resize-pane gave a pane (default: a third of 200).
	PaneW map[string]int
	// WinW, when not 0, is the window width the fake reports (a resized terminal).
	WinW int
	// MaxW, when not 0, is the widest a resized pane can get (tmux holds it
	// there, say because of a neighbour's minimum).
	MaxW int
	// GlobalRemain is the owner's remain-on-exit on: a pane whose program ends
	// stays behind as a dead pane (Opts["dead"]) unless it has the option off.
	GlobalRemain bool
	// RefuseOpt, when not empty, makes set-option fail for that option name.
	RefuseOpt string
}

// sessID is the id of a session ($0, $1, ...); a session that ends loses it.
func (m *fakeModel) sessID(name string) string {
	if m.SessIDs == nil {
		m.SessIDs = map[string]int{}
	}
	n, ok := m.SessIDs[name]
	if !ok {
		n = m.NextSess
		m.NextSess++
		m.SessIDs[name] = n
	}
	return fmt.Sprintf("$%d", n)
}

// sessionName resolves "=name", "name" or "$N" to a session name ("" if none).
func (m *fakeModel) sessionName(spec string) string {
	spec = strings.TrimPrefix(spec, "=")
	if strings.HasPrefix(spec, "$") {
		for _, s := range m.Sessions {
			if m.sessID(s) == spec {
				return s
			}
		}
		return ""
	}
	if m.hasSession(spec) {
		return spec
	}
	return ""
}

func (m *fakeModel) win(id string) *fakeWin {
	for i := range m.Wins {
		if m.Wins[i].ID == id {
			return &m.Wins[i]
		}
	}
	return nil
}

func (m *fakeModel) paneIdx(id string) int {
	for i := range m.Panes {
		if m.Panes[i].ID == id {
			return i
		}
	}
	return -1
}

func (m *fakeModel) panesOf(win string) []int {
	var out []int
	for i, p := range m.Panes {
		if p.Win == win {
			out = append(out, i)
		}
	}
	return out
}

func (m *fakeModel) hasSession(name string) bool {
	for _, s := range m.Sessions {
		if s == name {
			return true
		}
	}
	return false
}

// relayout gives a window a layout that names its pane count, as tmux's would
// change when panes come and go.
func (m *fakeModel) relayout(win string) {
	if w := m.win(win); w != nil {
		w.Layout = fmt.Sprintf("auto-%dpanes", len(m.panesOf(win)))
	}
	// A pane that is alone in its window has the whole window.
	if ps := m.panesOf(win); len(ps) == 1 {
		delete(m.PaneW, m.Panes[ps[0]].ID)
	}
}

// windowWidth is the window's width in columns.
func (m *fakeModel) windowWidth() int {
	if m.WinW > 0 {
		return m.WinW
	}
	return 200
}

// dropIfEmpty removes a window with no panes, and a session with no windows.
func (m *fakeModel) dropIfEmpty(win string) {
	if len(m.panesOf(win)) > 0 {
		return
	}
	for i, w := range m.Wins {
		if w.ID != win {
			continue
		}
		m.Wins = append(m.Wins[:i], m.Wins[i+1:]...)
		for _, s := range m.Sessions {
			if s != w.Session {
				continue
			}
			left := false
			for _, o := range m.Wins {
				if o.Session == s {
					left = true
				}
			}
			if !left {
				var keep []string
				for _, x := range m.Sessions {
					if x != s {
						keep = append(keep, x)
					}
				}
				m.Sessions = keep
				delete(m.SessIDs, s)
			}
		}
		return
	}
}

// expand fills in #{name} in a format for one pane.
func (m *fakeModel) expand(format string, p fakePane) string {
	w := m.win(p.Win)
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] == '#' && i+1 < len(format) && format[i+1] == '{' {
			end := matchingBrace(format[i:])
			if end < 0 {
				b.WriteString(format[i:])
				break
			}
			b.WriteString(m.value(strings.TrimPrefix(format[i:i+end], "#{"), p, w))
			i += end
			continue
		}
		b.WriteByte(format[i])
	}
	return b.String()
}

func matchingBrace(s string) int {
	depth := 0
	for j := 0; j < len(s); j++ {
		switch s[j] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func topComma(s string) int {
	depth := 0
	for j := 0; j < len(s); j++ {
		switch s[j] {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func (m *fakeModel) value(name string, p fakePane, w *fakeWin) string {
	if cond, rest, ok := strings.Cut(strings.TrimPrefix(name, "?"), ","); ok && strings.HasPrefix(name, "?") {
		// #{?name,yes,no}: yes when the value is set and not "0".
		yes, no := rest, ""
		if c := topComma(rest); c >= 0 {
			yes, no = rest[:c], rest[c+1:]
		}
		if v := m.value(cond, p, w); v != "" && v != "0" {
			return m.expand(yes, p)
		}
		return m.expand(no, p)
	}
	if strings.HasPrefix(name, "@") {
		return p.Opts[name]
	}
	switch name {
	case "pane_id":
		return p.ID
	case "pane_pid":
		return strconv.Itoa(p.PID)
	case "pane_current_command":
		return p.Cmd
	case "pane_in_mode":
		return "0"
	case "pane_tty":
		return p.TTY
	case "pane_start_command":
		return p.Start
	case "pane_current_path":
		return "/work"
	case "pane_index":
		for n, i := range m.panesOf(p.Win) {
			if m.Panes[i].ID == p.ID {
				return strconv.Itoa(n)
			}
		}
	case "session_name":
		return w.Session
	case "session_id":
		return m.sessID(w.Session)
	case "session_created":
		return "1700000000"
	case "window_id":
		return w.ID
	case "window_index":
		return strconv.Itoa(w.Index)
	case "window_name":
		return w.Name
	case "window_layout":
		return w.Layout
	case "window_panes":
		return strconv.Itoa(len(m.panesOf(p.Win)))
	case "window_width":
		return strconv.Itoa(m.windowWidth())
	case "pane_width":
		return strconv.Itoa(m.paneWidth(p.ID))
	case "pane_height":
		// 50 rows; the top border line (pane-border-status top) takes one.
		if w.Opts["pane-border-status"] == "top" {
			return "49"
		}
		return "50"
	case "pane_top":
		return "0"
	case "pane_left":
		// Panes sit side by side in the order of the list, a column apart.
		left := 0
		for _, i := range m.panesOf(p.Win) {
			if m.Panes[i].ID == p.ID {
				break
			}
			left += m.paneWidth(m.Panes[i].ID) + 1
		}
		return strconv.Itoa(left)
	}
	return ""
}

// paneWidth is the width of a pane: the one resize-pane or split-window gave it;
// else the whole window for a pane that is alone in it, else a third of the 200
// column window.
func (m *fakeModel) paneWidth(id string) int {
	if w, ok := m.PaneW[id]; ok {
		return w
	}
	if i := m.paneIdx(id); i >= 0 && len(m.panesOf(m.Panes[i].Win)) == 1 {
		return m.windowWidth()
	}
	return 66
}

// target finds a pane by "%N" or, for "@N", the window's first pane.
func (m *fakeModel) target(t string) (int, bool) {
	if strings.HasPrefix(t, "%") {
		i := m.paneIdx(t)
		return i, i >= 0
	}
	if strings.HasPrefix(t, "@") {
		if ps := m.panesOf(t); len(ps) > 0 {
			return ps[0], true
		}
	}
	return -1, false
}

// optionValue returns the value following flag in args ("" when absent).
func optionValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func fakeTmuxMain(path string, args []string) int {
	// Arbor puts -u (UTF-8 output) in front of every call; it is not part of
	// the command the model runs or the log records.
	if len(args) > 0 && args[0] == "-u" {
		args = args[1:]
	}
	// One call may hold several commands separated by a lone ";" argument,
	// as tmux takes them. Each is logged as a line of its own, run in order
	// on the same model, and the call stops at the first one that fails.
	var cmds [][]string
	cur := []string{}
	for _, a := range args {
		if a == ";" {
			cmds = append(cmds, cur)
			cur = []string{}
			continue
		}
		cur = append(cur, a)
	}
	cmds = append(cmds, cur)
	if f, err := os.OpenFile(path+".batches", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, strings.Join(args, " ")) // one line per tmux call
		f.Close()
	}
	if f, err := os.OpenFile(path+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		for _, c := range cmds {
			fmt.Fprintln(f, strings.Join(c, " "))
		}
		f.Close()
	}
	var m fakeModel
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake tmux: no state:", err)
		return 1
	}
	var out strings.Builder
	for _, c := range cmds {
		o, code := fakeOneCommand(path, &m, c)
		out.WriteString(o)
		if code != 0 {
			fmt.Print(out.String()) // like tmux: what the commands before printed is printed
			return code
		}
	}
	fmt.Print(out.String())
	return 0
}

// fakeOneCommand runs one tmux command on the model, saves the model, and
// returns what the command prints and its exit status.
func fakeOneCommand(path string, m *fakeModel, args []string) (string, int) {
	if len(args) == 0 {
		return "", 0
	}
	if args[0] == "if-shell" && len(args) >= 3 {
		// if-shell -F -t pane cond command: runs the command when the format is
		// true. Of if-shell -t pane check 'if-shell -F ...' refused, only the
		// inner one is run. Only the format forms Arbor uses are understood.
		cond, then := args[len(args)-2], args[len(args)-1]
		if args[1] == "-t" {
			guarded := strings.Split(cond, "'")
			cond, then = guarded[1], guarded[3]
		}
		if !m.condition(optionValue(args[1:], "-t"), cond) {
			return "", 0
		}
		args = strings.Fields(then)
		if f, err := os.OpenFile(path+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, strings.Join(args, " "))
			f.Close()
		}
	}
	if m.Refuse == args[0] {
		fmt.Fprintln(os.Stderr, "fake tmux: "+args[0]+" refused")
		return "", 1
	}
	out, errText := m.run(args)
	if errText != "" {
		fmt.Fprintln(os.Stderr, errText)
		return "", 1
	}
	if data, err := json.Marshal(m); err == nil {
		os.WriteFile(path, data, 0o644)
	}
	if m.FailAfter == args[0] {
		fmt.Fprintln(os.Stderr, "fake tmux: "+args[0]+" timed out after doing its work")
		return "", 1
	}
	return out, 0
}

// condition evaluates the "#{==:#{format},value}" test of if-shell -F for the
// target pane (false when the pane does not exist).
func (m *fakeModel) condition(target, cond string) bool {
	i, ok := m.target(target)
	if !ok {
		return false
	}
	v := m.evalCond(cond, m.Panes[i])
	return v != "" && v != "0"
}

func (m *fakeModel) evalCond(s string, p fakePane) string {
	for _, op := range []string{"==", "||", "&&"} {
		prefix := "#{" + op + ":"
		if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, "}") {
			continue
		}
		body := s[len(prefix) : len(s)-1]
		depth, c := 0, -1
		for j := 0; j < len(body); j++ {
			switch body[j] {
			case '{':
				depth++
			case '}':
				depth--
			case ',':
				if depth == 0 && c < 0 {
					c = j
				}
			}
		}
		if c < 0 {
			return "0"
		}
		a, b := m.evalCond(body[:c], p), m.evalCond(body[c+1:], p)
		truth := func(x string) bool { return x != "" && x != "0" }
		r := false
		switch op {
		case "==":
			r = a == b
		case "||":
			r = truth(a) || truth(b)
		case "&&":
			r = truth(a) && truth(b)
		}
		if r {
			return "1"
		}
		return "0"
	}
	return m.expand(s, p)
}

// run does one command; errText is not empty when it fails.
func (m *fakeModel) run(args []string) (out, errText string) {
	cmd, rest := args[0], args[1:]
	format := optionValue(rest, "-F")
	switch cmd {
	case "list-panes":
		var b strings.Builder
		for _, p := range m.Panes {
			if !hasFlag(rest, "-a") {
				i, ok := m.target(optionValue(rest, "-t"))
				if !ok || m.Panes[i].Win != p.Win {
					continue
				}
			}
			b.WriteString(m.expand(format, p) + "\n")
		}
		return b.String(), ""
	case "display-message":
		t := optionValue(rest, "-t")
		i, ok := m.target(t)
		if !ok {
			// Like the real tmux: display-message does not fail for a target
			// that is gone, it answers for some other pane (live run).
			if len(m.Panes) == 0 {
				return "", "no server running"
			}
			i = 0
		}
		answer := m.expand(rest[len(rest)-1], m.Panes[i]) + "\n"
		if m.RespawnAfterRead == m.Panes[i].ID && strings.Contains(rest[len(rest)-1], "pane_start_command") {
			m.Panes[i].PID += 1000
			m.RespawnAfterRead = ""
		}
		if m.UntagAfterRead == m.Panes[i].ID && strings.Contains(rest[len(rest)-1], holderOption) {
			delete(m.Panes[i].Opts, holderOption)
			m.UntagAfterRead = ""
		}
		return answer, ""
	case "has-session":
		if m.sessionName(optionValue(rest, "-t")) == "" {
			return "", "can't find session"
		}
	case "new-session":
		name := optionValue(rest, "-s")
		if m.hasSession(name) {
			return "", "duplicate session: " + name
		}
		m.Sessions = append(m.Sessions, name)
		win := fmt.Sprintf("@%d", m.NextWin)
		m.NextWin++
		pane := fmt.Sprintf("%%%d", m.NextPane)
		m.NextPane++
		m.Wins = append(m.Wins, fakeWin{ID: win, Index: 0, Session: name, Name: optionValue(rest, "-n"), Layout: "auto-1panes"})
		p := fakePane{ID: pane, PID: 9000 + m.NextPane, Cmd: "sh", Start: rest[len(rest)-1], Win: win}
		m.Panes = append(m.Panes, p)
		return m.expand(format, p) + "\n", ""
	case "show-options":
		// Only the form the border code uses: -w -t <window> <name>.
		w := m.win(optionValue(rest, "-t"))
		if w == nil {
			return "", "can't find window"
		}
		name := rest[len(rest)-1]
		if v, ok := w.Opts[name]; ok {
			return name + " " + v + "\n", ""
		}
		return "", ""
	case "set-option":
		if m.RefuseOpt != "" && len(rest) >= 2 && rest[len(rest)-2] == m.RefuseOpt {
			return "", "fake tmux: set-option " + m.RefuseOpt + " refused"
		}
		if hasFlag(rest, "-w") {
			w := m.win(optionValue(rest, "-t"))
			if w == nil {
				return "", "can't find window"
			}
			if hasFlag(rest, "-u") {
				delete(w.Opts, rest[len(rest)-1])
			} else {
				if w.Opts == nil {
					w.Opts = map[string]string{}
				}
				w.Opts[rest[len(rest)-2]] = rest[len(rest)-1]
			}
			return "", ""
		}
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		if m.Panes[i].Opts == nil {
			m.Panes[i].Opts = map[string]string{}
		}
		if hasFlag(rest, "-u") {
			delete(m.Panes[i].Opts, rest[len(rest)-1])
		} else {
			m.Panes[i].Opts[rest[len(rest)-2]] = rest[len(rest)-1]
		}
	case "select-layout":
		w := m.win(optionValue(rest, "-t"))
		if w == nil {
			return "", "can't find window"
		}
		w.Layout = rest[len(rest)-1]
	case "split-window":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		id := fmt.Sprintf("%%%d", m.NextPane)
		m.NextPane++
		// The program is what follows the "-F format" pair: one word (the
		// stand-in) or an argument list after "--" (the attach split).
		start := rest[len(rest)-1]
		for n, a := range rest {
			if a == "-F" && n+2 < len(rest) {
				start = strings.Join(rest[n+2:], " ")
			}
		}
		p := fakePane{ID: id, PID: 9000 + m.NextPane, Cmd: "sh", Start: start, Win: m.Panes[i].Win}
		// -l <columns> gives the new pane that many; the pane that was split
		// keeps the rest of the window less the divider column.
		if cols, err := strconv.Atoi(optionValue(rest, "-l")); err == nil {
			if m.PaneW == nil {
				m.PaneW = map[string]int{}
			}
			m.PaneW[m.Panes[i].ID] = m.paneWidth(m.Panes[i].ID) - cols - 1
			m.PaneW[id] = cols
		}
		m.Panes = append(m.Panes[:i+1], append([]fakePane{p}, m.Panes[i+1:]...)...)
		m.relayout(p.Win)
		return m.expand(format, p) + "\n", ""
	case "resize-pane":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		w, err := strconv.Atoi(optionValue(rest, "-x"))
		if err != nil {
			return "", "bad width"
		}
		if m.PaneW == nil {
			m.PaneW = map[string]int{}
		}
		if m.MaxW > 0 {
			w = min(w, m.MaxW)
		}
		m.PaneW[m.Panes[i].ID] = w
	case "select-pane":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		m.Active = m.Panes[i].ID
	case "kill-pane":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		from := m.Panes[i].Win
		// With other panes left, the neighbour takes the freed columns (and the
		// divider): the one before it, else the one after.
		if ps := m.panesOf(from); len(ps) > 2 {
			n := 0
			for k, pi := range ps {
				if pi == i {
					n = k
				}
			}
			nb := ps[max(n-1, 0)]
			if n == 0 {
				nb = ps[1]
			}
			if m.PaneW == nil {
				m.PaneW = map[string]int{}
			}
			m.PaneW[m.Panes[nb].ID] = m.paneWidth(m.Panes[nb].ID) + m.paneWidth(m.Panes[i].ID) + 1
		}
		m.Panes = append(m.Panes[:i], m.Panes[i+1:]...)
		m.dropIfEmpty(from)
		m.relayout(from)
	case "swap-pane":
		a, ok1 := m.target(optionValue(rest, "-s"))
		b, ok2 := m.target(optionValue(rest, "-t"))
		if !ok1 || !ok2 {
			return "", "can't find pane"
		}
		// The panes trade places, and so their sizes.
		wa, wb := m.paneWidth(m.Panes[a].ID), m.paneWidth(m.Panes[b].ID)
		if m.PaneW == nil {
			m.PaneW = map[string]int{}
		}
		m.PaneW[m.Panes[a].ID], m.PaneW[m.Panes[b].ID] = wb, wa
		m.Panes[a], m.Panes[b] = m.Panes[b], m.Panes[a]
		m.Panes[a].Win, m.Panes[b].Win = m.Panes[b].Win, m.Panes[a].Win
	case "join-pane":
		s, ok1 := m.target(optionValue(rest, "-s"))
		t, ok2 := m.target(optionValue(rest, "-t"))
		if !ok1 || !ok2 {
			return "", "can't find pane"
		}
		moving := m.Panes[s]
		from := moving.Win
		m.Panes = append(m.Panes[:s], m.Panes[s+1:]...)
		t = m.paneIdx(optionValue(rest, "-t"))
		moving.Win = m.Panes[t].Win
		at := t + 1
		if hasFlag(rest, "-b") {
			at = t
		}
		m.Panes = append(m.Panes[:at], append([]fakePane{moving}, m.Panes[at:]...)...)
		m.relayout(moving.Win)
		m.dropIfEmpty(from)
		m.relayout(from)
	case "break-pane":
		s, ok := m.target(optionValue(rest, "-s"))
		if !ok {
			return "", "can't find pane"
		}
		specSession, idxText, _ := strings.Cut(optionValue(rest, "-t"), ":")
		session := m.sessionName(specSession)
		if session == "" {
			return "", "can't find session: " + specSession
		}
		index := 0
		for _, w := range m.Wins {
			if w.Session == session && w.Index >= index {
				index = w.Index + 1
			}
		}
		if idxText != "" && !hasFlag(rest, "-a") {
			n, _ := strconv.Atoi(idxText)
			for _, w := range m.Wins {
				if w.Session == session && w.Index == n {
					return "", fmt.Sprintf("index %d in use", n)
				}
			}
			index = n
		}
		moving := m.Panes[s]
		from := moving.Win
		m.Panes = append(m.Panes[:s], m.Panes[s+1:]...)
		id := fmt.Sprintf("@%d", m.NextWin)
		m.NextWin++
		name := optionValue(rest, "-n")
		m.Wins = append(m.Wins, fakeWin{ID: id, Index: index, Session: session, Name: name, Layout: "auto-1panes"})
		moving.Win = id
		m.Panes = append(m.Panes, moving)
		m.dropIfEmpty(from)
		m.relayout(from)
	case "capture-pane":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		p := &m.Panes[i]
		if len(p.Screens) == 0 {
			return "", ""
		}
		screen := p.Screens[0]
		if len(p.Screens) > 1 {
			p.Screens = p.Screens[1:]
		}
		return screen, ""
	case "send-keys":
		i, ok := m.target(optionValue(rest, "-t"))
		if !ok {
			return "", "can't find pane"
		}
		tokens := rest[2:]
		if len(tokens) == 2 && tokens[0] == holderDone && tokens[1] == "Enter" && strings.Contains(m.Panes[i].Start, holderDone) {
			if m.GlobalRemain && m.Panes[i].Opts["remain-on-exit"] != "off" {
				if m.Panes[i].Opts == nil {
					m.Panes[i].Opts = map[string]string{}
				}
				m.Panes[i].Opts["dead"] = "1" // the program ended, the pane stays
				return "", ""
			}
			from := m.Panes[i].Win
			m.Panes = append(m.Panes[:i], m.Panes[i+1:]...)
			m.dropIfEmpty(from)
			m.relayout(from)
		}
	default:
		return "", "fake tmux: unknown command " + cmd
	}
	return "", ""
}

// ---- helpers for the tests ----

// fakeServer is a test's own fake tmux.
type fakeServer struct {
	t     *testing.T
	path  string
	model fakeModel
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()
	s := &fakeServer{t: t, path: t.TempDir() + "/state.json"}
	s.model.NextPane, s.model.NextWin = 1, 1
	t.Setenv(fakeStateEnv, s.path)
	return s
}

// addSession makes a session with one window holding one pane running cmd,
// and returns the pane id.
func (s *fakeServer) addSession(name, cmd string, pid int) string {
	s.model.Sessions = append(s.model.Sessions, name)
	return s.addWindow(name, name, 0, cmd, pid)
}

// addWindow adds a window with one pane to an existing session.
func (s *fakeServer) addWindow(session, winName string, index int, cmd string, pid int) string {
	win := fmt.Sprintf("@%d", s.model.NextWin)
	s.model.NextWin++
	pane := fmt.Sprintf("%%%d", s.model.NextPane)
	s.model.NextPane++
	s.model.Wins = append(s.model.Wins, fakeWin{ID: win, Index: index, Session: session, Name: winName, Layout: "auto-1panes"})
	s.model.Panes = append(s.model.Panes, fakePane{ID: pane, PID: pid, Cmd: cmd, Start: cmd, Win: win})
	return pane
}

// addPaneTo splits an existing pane's window and returns the new pane id.
func (s *fakeServer) addPaneTo(pane, cmd string, pid int) string {
	i := s.model.paneIdx(pane)
	id := fmt.Sprintf("%%%d", s.model.NextPane)
	s.model.NextPane++
	p := fakePane{ID: id, PID: pid, Cmd: cmd, Start: cmd, Win: s.model.Panes[i].Win}
	s.model.Panes = append(s.model.Panes[:i+1], append([]fakePane{p}, s.model.Panes[i+1:]...)...)
	s.model.relayout(p.Win)
	return id
}

func (s *fakeServer) save() {
	s.t.Helper()
	data, err := json.Marshal(s.model)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(s.path, data, 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// reload reads the model back after the code under test ran.
func (s *fakeServer) reload() {
	s.t.Helper()
	data, err := os.ReadFile(s.path)
	if err != nil {
		s.t.Fatal(err)
	}
	s.model = fakeModel{}
	if err := json.Unmarshal(data, &s.model); err != nil {
		s.t.Fatal(err)
	}
}

// refuse makes one tmux command fail from now on ("" stops that).
func (s *fakeServer) refuse(cmd string) {
	s.reload()
	s.model.Refuse = cmd
	s.save()
}

// failAfter makes one tmux command do its work and then report failure, like
// a call that timed out after tmux had acted ("" stops that).
func (s *fakeServer) failAfter(cmd string) {
	s.reload()
	s.model.FailAfter = cmd
	s.save()
}

// layout is every pane with its place, one line each: the "list-panes -a"
// comparison of the live check.
func (s *fakeServer) layout() string {
	s.reload()
	var b strings.Builder
	for _, p := range s.model.Panes {
		fmt.Fprintln(&b, s.model.expand("#{session_name}:#{window_index}.#{pane_index} #{pane_id} #{window_id} #{window_layout} #{window_name} [#{@arbor-origin}]", p))
	}
	return b.String()
}

// calls returns the commands the fake tmux received.
func (s *fakeServer) calls() []string {
	data, _ := os.ReadFile(s.path + ".log")
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// ranAny reports whether a command beginning with prefix was run.
func (s *fakeServer) ranAny(prefix string) bool {
	for _, c := range s.calls() {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

// deskFor returns a Desk wired to this fake. arborPane is the pane Arbor runs
// in; procs is the process table (pid to parent pid).
func (s *fakeServer) deskFor(arborPane string, procs map[int]int) *Desk {
	s.save()
	d := New()
	d.TmuxBin = fakeTmuxBinary(s.t)
	d.Timeout = 10 * time.Second
	d.Getenv = func(name string) string {
		switch name {
		case "TMUX":
			if arborPane != "" {
				return "/tmp/tmux-1/test,1,0"
			}
		case "TMUX_PANE":
			return arborPane
		}
		return ""
	}
	d.ReadProcessTable = func(context.Context) (map[int]int, error) { return procs, nil }
	return d
}
