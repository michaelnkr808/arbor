package agentsview

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the sign-in notice for remote MCP servers.
//
// The idea in plain words: a remote server such as GitHub's wants the
// person to sign in once, and each program keeps its own token for it:
// Arbor holds none. So when an agent was started with a remote server that
// may need a sign-in, the status bar says so once for that server and
// program ("github may need a sign-in in Codex: press S"), and S opens the
// program's own login for it with the server's definition from Arbor's
// list. The person does the rest in the browser. The notice can be turned
// off for a server (the MCP tab), and what was said is saved.

const signInFresh = 2 * time.Minute

// mcpNow is the clock of the sign-in notice, swappable for tests.
var mcpNow = time.Now

// SignInPlan is the sign-in the last notice offered.
type SignInPlan struct {
	// Word is workspace.MCPClaude and so on; Program is what the person
	// sees (Claude Code, Codex, OpenCode, Muse Code).
	Word, Program string
	Print         string
	Names         []string
}

type mcpSignInState struct {
	plan *SignInPlan
	said string
	at   time.Time
	told map[string]bool
	// saves counts the writes of what was said that still run: the file is
	// written off the screen's thread, and read by the poll.
	saves    sync.WaitGroup
	saveSaid atomic.Pointer[string]
}

var signInOrder = []string{workspace.MCPCodex, workspace.MCPOpenCode, workspace.MCPMuse, workspace.MCPClaude}

type signInCandidate struct {
	label string
	print string
	names map[string]bool
}

func (m *State) signInCandidates() map[string]*signInCandidate {
	out := map[string]*signInCandidate{}
	for _, r := range m.RestartRows() {
		k := programs.ByRuntime(r.Runtime)
		if r.ListID == "" || r.Worker || r.NodeRow || !(k.IsClaudeCode() || mcpHandedKind(k)) {
			continue
		}
		key := mcpAgentKey(k, r.ListID, r.TmuxName)
		if key == "" {
			continue
		}
		rec := m.mcpRecordOf(key)
		info, ok := m.mcpOld.look.Lists[rec.Print]
		if !ok {
			continue
		}
		word := mcpProgramWord(k)
		for _, s := range info.Servers {
			if !s.SignIn || info.Skipped[word][s.Name] != "" {
				continue
			}
			c := out[word]
			if c == nil {
				c = &signInCandidate{label: k.Name, print: rec.Print, names: map[string]bool{}}
				out[word] = c
			}
			c.names[s.Name] = true
		}
	}
	return out
}

// tellMCPSignIn puts the sign-in notice in the status bar once for each
// server and program, when an agent runs with a remote server that may need
// one. It waits while the status bar holds another notice.
func (m *State) tellMCPSignIn() {
	ws := m.host.Workspace()
	if ws == nil || !mcpHanded() || m.mcpOld.look.Unknown || len(m.mcpOld.look.Lists) == 0 {
		return
	}
	st := &m.mcpOld.signIn
	n := m.host.Notice()
	m.CheckSignInOffer(n)
	if st.plan != nil && n == st.said && mcpNow().Sub(st.at) > signInFresh {
		m.endSignInOffer(true)
	}
	if st.plan != nil || (n != "" && n != st.said) {
		return
	}
	if said := st.saveSaid.Swap(nil); said != nil {
		m.host.SetNotice(*said)
		return
	}
	cands := m.signInCandidates()
	if len(cands) == 0 {
		return
	}
	saved := m.mcpOld.look.SignIn
	for _, word := range signInOrder {
		c := cands[word]
		if c == nil {
			continue
		}
		var names []string
		for n := range c.names {
			if !saved.NoticeOff(n) && !saved.WasTold(word, n) && !st.told[mcpview.SignInKey(word, n)] {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			continue
		}
		slices.Sort(names)
		st.plan = &SignInPlan{Word: word, Program: c.label, Print: c.print, Names: names}
		st.at = mcpNow()
		st.said = signInNotice(c.label, names)
		m.host.SetNotice(st.said)
		return
	}
}

func (m *State) endSignInOffer(told bool) {
	st := &m.mcpOld.signIn
	p := st.plan
	st.plan = nil
	ws := m.host.Workspace()
	if p == nil || !told || ws == nil {
		return
	}
	if st.told == nil {
		st.told = map[string]bool{}
	}
	for _, n := range p.Names {
		st.told[mcpview.SignInKey(p.Word, n)] = true
	}
	home, word, names := ws.Home(), p.Word, slices.Clone(p.Names)
	st.saves.Add(1)
	go func() {
		defer st.saves.Done()
		err := mcpview.MarkSignInTold(home, word, names...)
		said := mcpview.TakeSignInSetAside(home)
		if err != nil {
			said = "The sign-in notice could not be saved: " + common.CleanLine(err.Error(), 160)
		}
		if said != "" {
			st.saveSaid.Store(&said)
		}
	}()
}

func (m *State) SettleSignIn(limit time.Duration) {
	saved := make(chan struct{})
	go func() {
		m.mcpOld.signIn.saves.Wait()
		close(saved)
	}()
	select {
	case <-saved:
	case <-time.After(limit):
	}
}

func signInNotice(program string, names []string) string {
	shown := make([]string, len(names))
	for i, n := range names {
		shown[i] = common.CleanLine(n, 30)
	}
	list := strings.Join(shown, ", ")
	if len(shown) > 1 {
		list = strings.Join(shown[:len(shown)-1], ", ") + " and " + shown[len(shown)-1]
	}
	return list + " may need a sign-in in " + program + ": press S"
}

// CheckSignInOffer ends the offer when the status bar no longer shows its
// notice: notice is what the bar shows now (the screen passes it as a key
// arrives, before the key clears it, and each poll passes it too).
func (m *State) CheckSignInOffer(notice string) {
	st := &m.mcpOld.signIn
	if st.plan != nil && notice != st.said {
		m.endSignInOffer(notice == "")
	}
}

// MCPSignInPending is the sign-in the last notice offered, while S still
// means it: while its notice is on the status bar (replaced or cleared, it
// is over: CheckSignInOffer), for two minutes at most, and until S is pressed.
// Only one offer is on show at a time: the next waits until it has ended.
func (m *State) MCPSignInPending() (SignInPlan, bool) {
	st := &m.mcpOld.signIn
	if st.plan == nil || mcpNow().Sub(st.at) > signInFresh {
		return SignInPlan{}, false
	}
	return *st.plan, true
}

// TakeMCPSignIn is MCPSignInPending that also ends the offer.
func (m *State) TakeMCPSignIn() (SignInPlan, bool) {
	p, ok := m.MCPSignInPending()
	m.endSignInOffer(true)
	return p, ok
}

// SignInStep is one login to run on the person's terminal.
type SignInStep struct {
	Name string
	Argv []string
	// Env are the variables to add to the program's own environment.
	Env []string
	// Cleanup is a file of Arbor's to remove when the step is over.
	Cleanup string
}

// SignInRun is what S does for a plan: say something, or run each step in
// turn on the person's terminal.
type SignInRun struct {
	Say   string
	Steps []SignInStep
}

func signInList(names []string) string { return strings.Join(names, ", ") }

// MCPSignInRun works out what S does for a plan: for Codex, OpenCode and
// Muse Code the program's own login with Arbor's definition of the server
// (codex -c mcp_servers.X=... mcp login X; opencode mcp auth X with
// OPENCODE_CONFIG pointing at a file holding the server; muse -c
// mcpServers.X=... mcp login X). Claude Code, Grok and Antigravity sign in
// inside their own pane with /mcp.
func (m *State) MCPSignInRun(p SignInPlan) SignInRun {
	switch p.Word {
	case workspace.MCPClaude, workspace.MCPGrok, workspace.MCPAntigravity:
		return SignInRun{Say: "Sign in inside " + p.Program + ": type /mcp in its pane and pick " + signInList(p.Names)}
	}
	ws := m.host.Workspace()
	if ws == nil || m.desk == nil {
		return SignInRun{Say: "Arbor can't start the sign-in: it has no desk or home here"}
	}
	servers, ok := readMCPServers(ws, p.Print)
	if !ok {
		return SignInRun{Say: "Arbor can't read the list of servers that " + p.Program + " was handed"}
	}
	k := programs.ByProgram(p.Word)
	if !k.Known() {
		return SignInRun{Say: "Arbor knows no sign-in for " + p.Program}
	}
	bin, err := m.desk.FindProgram(k.Program)
	if err != nil {
		return SignInRun{Say: p.Program + " was not found: " + common.CleanLine(err.Error(), 100)}
	}
	var run SignInRun
	for _, name := range p.Names {
		idx := slices.IndexFunc(servers, func(s workspace.MCPServer) bool { return s.Name == name })
		if idx < 0 {
			continue
		}
		h, err := workspace.MCPHandoffFor(p.Word, servers[idx:idx+1], m.desk.ReportExe, m.desk.ReportHome, p.Print)
		if err != nil {
			return SignInRun{Say: "Arbor can't build the sign-in for " + common.CleanLine(name, 30) + ": " + common.CleanLine(err.Error(), 100)}
		}
		if len(h.Handed) == 0 {
			why := "it was not handed to " + p.Program
			if len(h.Skipped) > 0 {
				why = h.Skipped[0].Reason
			}
			return SignInRun{Say: common.CleanLine(name, 30) + " can't be signed in from here: " + common.CleanLine(why, 140)}
		}
		step, err := signInStep(p.Word, bin, name, h, ws.Home())
		if err != nil {
			return SignInRun{Say: "Arbor can't build the sign-in for " + common.CleanLine(name, 30) + ": " + common.CleanLine(err.Error(), 100)}
		}
		run.Steps = append(run.Steps, step)
	}
	if len(run.Steps) == 0 {
		run.Say = "Nothing to sign in to: the servers are no longer in the list"
	}
	return run
}

// Script is the steps as one script for sh -c: each login runs in turn, its
// helper file goes when it ends, and one that fails waits for Enter so the
// person can read why. Every helper file also goes when the script is ended
// from outside (the pane closed by hand, a hangup, an interrupt).
func (r SignInRun) Script() string {
	var b strings.Builder
	var helpers []string
	for _, s := range r.Steps {
		if s.Cleanup != "" {
			helpers = append(helpers, shellQuote(s.Cleanup))
		}
	}
	if len(helpers) > 0 {
		b.WriteString("trap " + shellQuote("rm -f "+strings.Join(helpers, " ")) + " EXIT; trap 'exit 1' HUP INT TERM; ")
	}
	for _, s := range r.Steps {
		b.WriteString("printf '%s\\n' " + shellQuote("Signing in to "+s.Name) + "; ")
		b.WriteString("{ ")
		if len(s.Env) > 0 {
			b.WriteString("env")
			for _, e := range s.Env {
				b.WriteString(" " + shellQuote(e))
			}
			b.WriteString(" ")
		}
		for i, a := range s.Argv {
			if i > 0 {
				b.WriteString(" ")
			}
			b.WriteString(shellQuote(a))
		}
		b.WriteString("; } || { printf '%s\\n' 'The sign-in ended with an error. Press Enter to close.'; read -r _; }; ")
		if s.Cleanup != "" {
			b.WriteString("rm -f " + shellQuote(s.Cleanup) + "; ")
		}
	}
	return b.String()
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// OpenSignIn opens the run's logins in a pane beside Arbor (the program's own
// login, which ends when the person is done in the browser). It returns what
// to tell the person.
func (m *State) OpenSignIn(ctx context.Context, run SignInRun) string {
	if m.desk == nil || m.ownPane() == "" {
		return "Arbor can't open the sign-in here: it is not running in tmux"
	}
	if _, err := m.desk.OpenLoginPane(ctx, m.ownPane(), run.Script()); err != nil {
		return "Arbor could not open the sign-in: " + common.CleanLine(err.Error(), 100)
	}
	return "Sign in in the pane beside Arbor; it closes when the login ends"
}

func signInStep(word, bin, name string, h workspace.MCPHandoff, home string) (SignInStep, error) {
	step := SignInStep{Name: name}
	switch word {
	case workspace.MCPCodex, workspace.MCPMuse:
		step.Argv = append(append([]string{bin}, h.Args...), "mcp", "login", name)
	case workspace.MCPOpenCode:
		doc, err := json.Marshal(map[string]json.RawMessage{"mcp": h.OpenCode})
		if err != nil {
			return step, err
		}
		dir := filepath.Join(home, "mcp-signin")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return step, err
		}
		f, err := os.CreateTemp(dir, "opencode-*.json")
		if err != nil {
			return step, err
		}
		if _, err := f.Write(doc); err != nil {
			f.Close()
			os.Remove(f.Name())
			return step, err
		}
		if err := f.Close(); err != nil {
			os.Remove(f.Name())
			return step, err
		}
		step.Cleanup = f.Name()
		step.Env = []string{"OPENCODE_CONFIG=" + f.Name()}
		step.Argv = []string{bin, "mcp", "auth", "--standalone", name}
	default:
		return step, fmt.Errorf("no sign-in is known for %s", word)
	}
	return step, nil
}
