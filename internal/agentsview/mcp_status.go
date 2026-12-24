package agentsview

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcprun"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file says, for the right pane, what one agent was handed of Arbor's
// MCP servers and what became of them.
//
// The idea in plain words: every start records on the agent's pane which
// list of servers it was handed (a fingerprint). The file of that list is
// still in Arbor's folder, and the launcher every program starts a stdio
// server through writes down whether it started, was not found, was
// refused or exited. Each poll reads those records once (readStatus); the
// pane draws its lines from what the poll read, and reads nothing itself.

const (
	maxMCPLists    = 40
	maxMCPListFile = 1 << 20
)

var mcpPrintName = regexp.MustCompile(`^[0-9a-f]{16}$`)

// mcpListed is one server of a handed list, without its definition (which
// may hold secrets).
type mcpListed struct {
	Name   string
	Remote bool
	// SignIn says a remote server may need the person to sign in: it has
	// an oauth setting, or no Authorization header and no headers command.
	SignIn bool
}

// mcpListInfo is what a poll read of one handed list. Skipped says, for
// each program Arbor hands servers to in its own form, why a server was not
// handed to it.
type mcpListInfo struct {
	Servers []mcpListed
	Skipped map[string]map[string]string
}

func mayNeedSignIn(d workspace.MCPDef) bool {
	if !d.Remote() {
		return false
	}
	if d.OAuth != nil {
		return true
	}
	if d.HeadersHelper != "" {
		return false
	}
	for k := range d.Headers {
		if strings.EqualFold(k, "Authorization") {
			return false
		}
	}
	return true
}

func readMCPServers(ws *workspace.Workspace, print string) ([]workspace.MCPServer, bool) {
	if !mcpPrintName.MatchString(print) {
		return nil, false
	}
	f, err := os.Open(filepath.Join(ws.MCPDir(), print+".json"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMCPListFile+1))
	if err != nil || len(data) > maxMCPListFile {
		return nil, false
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil, false
	}
	names := make([]string, 0, len(doc.MCPServers))
	for n := range doc.MCPServers {
		names = append(names, n)
	}
	sort.Strings(names)
	var servers []workspace.MCPServer
	for _, n := range names {
		def, err := workspace.ParseMCPDef(doc.MCPServers[n])
		if err != nil {
			continue
		}
		servers = append(servers, workspace.MCPServer{Name: n, Def: def})
	}
	return servers, true
}

func readMCPList(ws *workspace.Workspace, print string) (mcpListInfo, bool) {
	servers, ok := readMCPServers(ws, print)
	if !ok {
		return mcpListInfo{}, false
	}
	info := mcpListInfo{Skipped: map[string]map[string]string{}}
	for _, s := range servers {
		info.Servers = append(info.Servers, mcpListed{Name: s.Name, Remote: s.Def.Remote(), SignIn: mayNeedSignIn(s.Def)})
	}
	exe := filepath.Join(ws.Home(), "arbor")
	for _, program := range []string{workspace.MCPCodex, workspace.MCPOpenCode, workspace.MCPMuse} {
		h, err := workspace.MCPHandoffFor(program, servers, exe, ws.Home(), print)
		if err != nil {
			continue
		}
		for _, s := range h.Skipped {
			if info.Skipped[program] == nil {
				info.Skipped[program] = map[string]string{}
			}
			info.Skipped[program][s.Name] = s.Reason
		}
	}
	return info, true
}

// readStatus reads, once for a poll, the lists the recorded fingerprints
// name, the launcher's records, and whether Arbor's own tools are handed.
func (l *mcpLook) readStatus(ws *workspace.Workspace, tm tmuxResult) {
	prints := map[string]bool{}
	for _, rec := range tm.MCP {
		prints[rec.Print] = true
	}
	for _, p := range tm.PaneMCP {
		prints[p.Rec.Print] = true
	}
	delete(prints, tmuxdesk.MCPNone)
	l.Lists = map[string]mcpListInfo{}
	list := make([]string, 0, len(prints))
	for p := range prints {
		list = append(list, p)
	}
	sort.Strings(list)
	if len(list) > maxMCPLists {
		list = list[:maxMCPLists]
	}
	for _, p := range list {
		if info, ok := readMCPList(ws, p); ok {
			l.Lists[p] = info
		}
	}
	l.Runs = map[[2]string]mcprun.Record{}
	if len(l.Lists) > 0 {
		for _, r := range mcprun.ReadStatus(ws.Home()) {
			l.Runs[[2]string{r.Fingerprint, r.Name}] = r
		}
	}
	l.SignIn = mcpview.LoadSignIn(ws.Home())
}

// mcpProgramWord is the word workspace.MCPHandoffFor knows the program by.
func mcpProgramWord(k programs.Kind) string {
	switch {
	case k.IsClaudeCode():
		return workspace.MCPClaude
	case k.IsCodex():
		return workspace.MCPCodex
	case k.IsOpenCode():
		return workspace.MCPOpenCode
	case k.IsMuse():
		return workspace.MCPMuse
	}
	return ""
}

// MCPKeepsOwnLine is what the right pane says of a program that keeps its
// own MCP list.
var MCPKeepsOwnLine = "Keeps its own MCP list. " + programs.Without(programs.MCPServers) + " " + programs.Without(programs.ArborTools) + " The MCP tab shows, for each of Arbor's servers, the one line to run once to add it there."

// MCPLinesOf are the right pane's lines about the MCP servers of the agent
// on this row: the servers it was handed, each with what became of it, a
// mark when its list is old, and whether Arbor's own tools are connected. nil
// for a row with nothing to say (no record of its start).
func (m *State) MCPLinesOf(r Row) []string {
	if r.Remote != nil || r.Worker || r.Head || r.Header {
		return nil
	}
	k := programs.ByRuntime(r.Runtime)
	if k.Known() && !k.Has(programs.MCPServers) {
		return []string{MCPKeepsOwnLine}
	}
	program := mcpProgramWord(k)
	if program == "" {
		return nil
	}
	key := mcpRowKey(r)
	if key == "" {
		return nil
	}
	rec := m.mcpRecordOf(key)
	if rec.Print == "" {
		return nil
	}
	look := m.mcpOld.look
	began := mcpAgentBegan(r)
	var lines []string
	head := "MCP servers handed"
	servers := look.Lists[rec.Print].Servers
	if rec.Print == tmuxdesk.MCPNone || len(servers) == 0 {
		head = "MCP servers: none handed"
	}
	if m.mcpOutdated(key) {
		head += " (old list: restart to get the current one)"
	}
	lines = append(lines, head)
	skipped := look.Lists[rec.Print].Skipped[program]
	for _, s := range servers {
		lines = append(lines, "  "+common.CleanLine(s.Name, 40)+": "+m.mcpServerStatus(program, rec.Print, s, skipped[s.Name], began))
	}
	switch {
	case m.mcpToolsConnected(rec.Print, r.TmuxName, began):
		lines = append(lines, "arbor tools: connected")
	case look.Tools[key] == "1":
		lines = append(lines, "arbor tools: handed, not connected yet")
	}
	return lines
}

// mcpRecordSlack is how much earlier than an agent's start time a record may
// be written and still count as the agent's own (start times are whole
// seconds).
const mcpRecordSlack = 2 * time.Second

// mcpAgentBegan is when the agent's session or process began, the zero time
// when that is not known.
func mcpAgentBegan(r Row) time.Time {
	if r.Session != nil && !r.Session.Started.IsZero() {
		return r.Session.Started
	}
	if r.Session == nil && r.TmuxName != "" {
		return r.Since
	}
	return time.Time{}
}

// mcpRunOf is the launcher's record under key, when it was written by this
// agent's own run: a record older than the agent's start belongs to an agent
// that used the same list before.
func (m *State) mcpRunOf(key [2]string, began time.Time) (mcprun.Record, bool) {
	r, ok := m.mcpOld.look.Runs[key]
	if !ok {
		return r, false
	}
	if !began.IsZero() && r.At.Before(began.Add(-mcpRecordSlack)) {
		return r, false
	}
	return r, true
}

func (m *State) mcpToolsConnected(print, tmuxName string, began time.Time) bool {
	if _, ok := m.mcpRunOf([2]string{print, "arbor"}, began); ok {
		return true
	}
	if tmuxName == "" {
		return false
	}
	_, ok := m.mcpRunOf([2]string{mcprun.ServeKey, tmuxName}, began)
	return ok
}

func (m *State) mcpServerStatus(program, print string, s mcpListed, skipped string, began time.Time) string {
	switch {
	case skipped != "":
		return "not handed: " + common.CleanLine(skipped, 160)
	case s.Remote && s.SignIn:
		return "handed (remote, no status; may need a sign-in)"
	case s.Remote:
		return "handed (remote, no status)"
	case program == workspace.MCPClaude:
		return "handed (Claude Code starts it itself, no status)"
	}
	r, ok := m.mcpRunOf([2]string{print, s.Name}, began)
	if !ok {
		return "handed, not started yet"
	}
	switch r.State {
	case mcprun.StateStart:
		return "started"
	case mcprun.StateNotFound:
		return "not found" + mcpWhy(r.Detail)
	case mcprun.StateRefused:
		return "refused" + mcpWhy(r.Detail)
	case mcprun.StateFailed:
		return "could not start" + mcpWhy(strings.TrimPrefix(r.Detail, "could not start: "))
	case mcprun.StateExit:
		return fmt.Sprintf("exited %d", r.Code)
	}
	return "handed, not started yet"
}

func mcpWhy(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + common.CleanLine(detail, 120)
}
