package tmuxdesk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file hands every Claude agent Arbor's MCP servers (docs/reference/mcp.md).
//
// The idea in plain words: every Claude command line Arbor builds goes
// through claudeFlags, whatever the start is (a new agent, a resume, a
// restart, a restore, a branch, a move-in). So the --mcp-config flag is
// added there and nowhere else, and no way of starting an agent can miss it
// (mcp_guard_test.go holds that line). What file to name is the app's
// business (MCPConfigFor): it knows the projects and Arbor's home.

// MCPConfigFor, when set, is the file of MCP servers for a Claude agent
// started for projectID ("" when the start did not say) in dir: a path in
// MCPConfigDir, or "" to pass none. main sets it once at start; tests and the
// read-only commands leave it nil, and then no flag is added.
var MCPConfigFor func(projectID, dir string) string

// MCPConfigDir is the folder of Arbor's own MCP files, so a restart can tell
// Arbor's --mcp-config from one the owner gave (IsArborMCPConfig). main sets
// it with MCPConfigFor.
var MCPConfigDir string

// mcpFlags are the words that hand the agent Arbor's servers: --mcp-config
// and the file, as two words (the form the tester proved on Claude Code). The
// flag takes several files, so it is put where a flag always follows it or
// the line ends (claudeFlags).
func mcpFlags(o StartOptions) []string {
	if MCPConfigFor == nil {
		return nil
	}
	var flags []string
	path := MCPConfigFor(o.ProjectID, o.Dir)
	if path != "" && !strings.HasPrefix(path, "-") && !strings.ContainsAny(path, "\n\r\x00") {
		flags = append(flags, "--mcp-config", tmuxSafe(path))
	}
	tools := ""
	if o.mcp != nil {
		tools = o.mcp.claudeTools
	}
	if tools == "" || strings.HasPrefix(tools, "-") || strings.ContainsAny(tools, "\n\r\x00") {
		return flags
	}
	if len(flags) > 0 {
		if _, servers, err := readGivenMCP(path); err == nil && slices.ContainsFunc(servers, func(s workspace.MCPServer) bool { return s.Name == arborToolsName }) {
			noteMCP(arborToolsClash("Claude Code"))
			return flags
		}
	}
	return append(flags, "--mcp-config", tmuxSafe(tools))
}

// IsArborMCPConfig reports whether path is one of the files Arbor hands out
// (in MCPConfigDir), as opposed to an --mcp-config of the owner's own.
func IsArborMCPConfig(path string) bool {
	if MCPConfigDir == "" || path == "" {
		return false
	}
	dir := filepath.Dir(filepath.Clean(path))
	own := filepath.Clean(MCPConfigDir)
	if dir == own {
		return true
	}
	if real, err := filepath.EvalSymlinks(own); err == nil && dir == real {
		return true
	}
	return false
}

// WithoutArborMCP is args with Arbor's own --mcp-config taken out: the flag
// and its one file, written the way mcpFlags writes it, and the
// --mcp-config=FILE spelling. An --mcp-config of the owner's own stays, and
// so does Arbor's file when it is one of several files after one flag (Arbor
// never writes it so).
func WithoutArborMCP(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if v, ok := strings.CutPrefix(a, "--mcp-config="); ok && IsArborMCPConfig(v) {
			continue
		}
		if a == "--mcp-config" && i+1 < len(args) && IsArborMCPConfig(args[i+1]) &&
			(i+2 == len(args) || strings.HasPrefix(args[i+2], "-")) {
			i++
			continue
		}
		out = append(out, a)
	}
	return out
}

// MCPOption is the tmux pane option that records which list of Arbor's MCP
// servers the Claude agent in the pane was started with: a short fingerprint
// (the hash in the handed-out file's name, never the servers themselves,
// which hold secrets), or MCPNone, and the project the start was made for.
// Set at every start and restart, so a later Arbor can tell an agent that runs
// with an old list (docs/reference/mcp.md). An agent started before Arbor kept
// it has none: unknown, never called out of date.
//
// It belongs to the pane Arbor started, not to its session: a pane option,
// whose value also names the pane it was written for (set-option -F expands
// #{pane_id} as it is set). tmux falls back to the window's, the session's or
// the global option of the same name for a pane that has none of its own, so
// a second pane in the session (a claude run there by hand) would otherwise
// read the agent's record; with the pane id inside, any value read for
// another pane is ignored, and pane ids are never reused within a server. A
// pane option also travels with the pane when Arbor shows it beside itself.
// A server option of this name (set -s) would hide every pane's record in a
// format; with the pane id inside, that makes nobody out of date, never the
// wrong agent.
const MCPOption = "@arbor-mcp"

// MCPNone is the fingerprint of a Claude start that was handed none of
// Arbor's servers.
const MCPNone = "none"

// mcpPrintPattern is a fingerprint: the 16 hex digits of a handed-out file's
// name (workspace mcpContent).
var mcpPrintPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// MCPPrintOfPath is the fingerprint in the name of one of Arbor's handed-out
// files ("" for a path that is not one).
func MCPPrintOfPath(path string) string {
	p := strings.TrimSuffix(filepath.Base(path), ".json")
	if !strings.HasSuffix(path, ".json") || !mcpPrintPattern.MatchString(p) {
		return ""
	}
	return p
}

// startMCPPrint is what a start hands the agent of Arbor's servers: for
// Claude Code the fingerprint of Arbor's file after --mcp-config, for a
// program Arbor hands its servers in its own form the fingerprint of the list
// it was handed (prepareMCP), MCPNone when there is none, or "" when it is
// not known (no hook: tests and the read-only commands; a program Arbor hands
// no servers to).
func startMCPPrint(o StartOptions, args []string) string {
	if MCPConfigFor == nil {
		return ""
	}
	if !startKind(o.Program).IsClaudeCode() {
		if o.mcp == nil {
			return ""
		}
		return o.mcp.print
	}
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--mcp-config" && IsArborMCPConfig(args[i+1]) {
			if p := MCPPrintOfPath(args[i+1]); p != "" {
				return p
			}
		}
	}
	return MCPNone
}

// MCPRecord is what a start recorded about the MCP list it handed the
// agent: the fingerprint, and the project id the start was made for ("" when
// it did not say: then the agent's folder chose the project, as for the
// start itself).
type MCPRecord struct {
	Print   string
	Project string
}

// EncodeMCPOption is the option value for the pane paneID: "%12:print:project".
// mcpOptionArgs writes it with #{pane_id} for the pane, which tmux fills in.
func EncodeMCPOption(paneID string, r MCPRecord) string {
	return paneID + ":" + r.Print + ":" + r.Project
}

// DecodeMCPOption reads the option value as tmux reports it for the pane
// paneID; the zero record (unknown) for a value that is not ours, was written
// for another pane (a value tmux found on the window, the session or the
// server), or holds no usable fingerprint.
func DecodeMCPOption(v, paneID string) MCPRecord {
	parts := strings.Split(v, ":")
	if len(parts) != 3 || !paneIDPattern.MatchString(paneID) || parts[0] != paneID ||
		(parts[1] != MCPNone && !mcpPrintPattern.MatchString(parts[1])) {
		return MCPRecord{}
	}
	if parts[2] != "" && !UsableProjectID(parts[2]) {
		return MCPRecord{}
	}
	return MCPRecord{Print: parts[1], Project: parts[2]}
}

// mcpOptionArgs is the tmux command that records on the pane target (a pane
// id, or "=name:" for the one pane of a session just made) what the start's
// command line (args) handed the agent of Arbor's servers. When that is not
// known (a Codex agent, no hook) it clears an old record instead: a pane that
// is used again (respawn) must not keep the last agent's. ProjectID was
// checked (checkStartOptions), so nothing in the value is a tmux format but
// #{pane_id}.
func mcpOptionArgs(target string, o StartOptions, args []string) []string {
	print := startMCPPrint(o, args)
	project := o.ProjectID
	if !UsableProjectID(project) {
		project = ""
	}
	if print == "" {
		return []string{"set-option", "-p", "-u", "-t", target, MCPOption}
	}
	return []string{"set-option", "-p", "-F", "-t", target, MCPOption, "#{pane_id}:" + print + ":" + project}
}

// MCPToolsOption is the pane option that records whether the start handed
// the agent Arbor's own tools (the arbor server): "%pane:1" when it did,
// "%pane:0" when it did not. An agent started before Arbor kept it has none.
// Written with the MCPOption, read with it by the pane list.
const MCPToolsOption = "@arbor-mcp-tools"

// startMCPTools reports whether the start's command line hands the agent
// Arbor's own tools.
func startMCPTools(o StartOptions, args []string) bool {
	if o.mcp == nil {
		return false
	}
	if startKind(o.Program).IsClaudeCode() {
		return o.mcp.claudeTools != "" && slices.Contains(args, tmuxSafe(o.mcp.claudeTools))
	}
	return o.mcp.tools
}

// DecodeMCPToolsOption reads the option value as tmux reports it for the pane
// paneID: "1" or "0", "" when it is not known (no value, or one written for
// another pane).
func DecodeMCPToolsOption(v, paneID string) string {
	id, flag, found := strings.Cut(v, ":")
	if !found || !paneIDPattern.MatchString(paneID) || id != paneID || (flag != "0" && flag != "1") {
		return ""
	}
	return flag
}

// mcpToolsArgs is the tmux command that records on the pane target whether
// the start's command line handed the agent Arbor's own tools; with no
// fingerprint recorded either it clears an old record instead.
func mcpToolsArgs(target string, o StartOptions, args []string) []string {
	if startMCPPrint(o, args) == "" {
		return []string{"set-option", "-p", "-u", "-t", target, MCPToolsOption}
	}
	flag := "0"
	if startMCPTools(o, args) {
		flag = "1"
	}
	return []string{"set-option", "-p", "-F", "-t", target, MCPToolsOption, "#{pane_id}:" + flag}
}

// setMCPOption records it on a pane that was just made (Start,
// StartRecorded). Best effort, like the project tag: the agent is never
// failed for it. A new pane has no record to clear, so an unknown one writes
// nothing.
func (d *Desk) setMCPOption(ctx context.Context, target string, o StartOptions, args []string) {
	if startMCPPrint(o, args) == "" {
		return
	}
	_, _ = d.tmux(ctx, d.Timeout, mcpOptionArgs(target, o, args)...)
	_, _ = d.tmux(ctx, d.Timeout, mcpToolsArgs(target, o, args)...)
}

type mcpGiven struct {
	print       string
	args        []string
	openCode    json.RawMessage
	claudeTools string
	tools       bool
	helpers     *helpersGiven
}

const arborToolsName = "arbor"

var arborToolsEnv = []string{"TMUX", "TMUX_PANE", MailDirEnv, MailAgentEnv}

func arborToolsClash(label string) string {
	return "Arbor's own tools were not handed to " + label + ": your list of MCP servers has one called " + arborToolsName
}

const maxMCPGiven = 1 << 20

var mcpNotes struct {
	sync.Mutex
	list []string
}

func noteMCP(text string) {
	mcpNotes.Lock()
	defer mcpNotes.Unlock()
	if !slices.Contains(mcpNotes.list, text) && len(mcpNotes.list) < 20 {
		mcpNotes.list = append(mcpNotes.list, text)
	}
}

func TakeMCPNotes() []string {
	mcpNotes.Lock()
	defer mcpNotes.Unlock()
	out := mcpNotes.list
	mcpNotes.list = nil
	return out
}

func mcpProgramOf(k programs.Kind) string {
	switch {
	case k.IsCodex():
		return workspace.MCPCodex
	case k.IsOpenCode():
		return workspace.MCPOpenCode
	case k.IsMuse():
		return workspace.MCPMuse
	}
	return ""
}

func (d *Desk) prepareMCP(o *StartOptions) {
	o.mcp = nil
	k := startKind(o.Program)
	if MCPConfigFor == nil {
		return
	}
	if k.IsClaudeCode() {
		if d.arborToolsOn() && !managedMCPDeployed() {
			path, err := d.claudeToolsFile()
			if err != nil {
				noteMCP("Arbor's own tools were not handed to Claude Code: " + err.Error())
				return
			}
			o.mcp = &mcpGiven{claudeTools: path}
		}
		return
	}
	program := mcpProgramOf(k)
	if program == "" {
		return
	}
	given := &mcpGiven{print: MCPNone}
	o.mcp = given
	var servers []workspace.MCPServer
	if path := MCPConfigFor(o.ProjectID, o.Dir); path != "" {
		print, list, err := readGivenMCP(path)
		if err != nil {
			noteMCP(k.Name + " was handed none of Arbor's MCP servers: " + err.Error())
			given.print = ""
		} else {
			given.print, servers = print, list
		}
	}
	listHasTools := slices.ContainsFunc(servers, func(s workspace.MCPServer) bool { return s.Name == arborToolsName })
	var own map[string]string
	var why string
	if len(servers) > 0 || d.arborToolsOn() && !listHasTools {
		own, why = d.ownMCPServers(program, o)
	}
	servers, skipped := ownServersWin(program, k.Name, servers, own, why)
	if program == workspace.MCPMuse && len(servers) > 0 {
		var more []workspace.MCPSkip
		servers, more = d.museUsable(servers, o)
		skipped = append(skipped, more...)
	}
	if len(servers) > 0 {
		h, err := workspace.MCPHandoffFor(program, servers, d.ReportExe, d.ReportHome, given.print)
		if err != nil {
			noteMCP(k.Name + " was handed none of Arbor's MCP servers: " + err.Error())
		} else {
			given.args = append(given.args, h.Args...)
			if program == workspace.MCPOpenCode && len(h.Handed) > 0 {
				given.openCode = h.OpenCode
			}
			skipped = append(skipped, h.Skipped...)
		}
	}
	for _, s := range skipped {
		noteMCP(k.Name + " was not handed the MCP server " + s.Name + ": " + s.Reason)
	}
	switch {
	case !d.arborToolsOn():
	case listHasTools:
		noteMCP(arborToolsClash(k.Name))
	case why != "":
		noteMCP("Arbor's own tools were not handed to " + k.Name + ": " + why)
	case own[arborToolsName] != "":
		noteMCP("Arbor's own tools were not handed to " + k.Name + ": " + ownServerClash(program, k.Name, arborToolsName, own[arborToolsName]))
	default:
		if err := d.addArborTools(program, given, o); err != "" {
			noteMCP("Arbor's own tools were not handed to " + k.Name + ": " + err)
		} else {
			given.tools = true
		}
	}
	for i, a := range given.args {
		given.args[i] = tmuxSafe(a)
	}
}

func (d *Desk) arborToolsOn() bool {
	if !filepath.IsAbs(d.ReportExe) || !filepath.IsAbs(d.ReportHome) {
		return false
	}
	s, err := keys.LoadSettings(filepath.Join(d.ReportHome, "settings.json"))
	return err != nil || s.ArborTools()
}

func (d *Desk) arborToolsArgs() []string {
	return []string{"--config-dir", d.ReportHome, "mcp", "serve"}
}

func managedMCPDeployed() bool {
	for _, p := range workspace.ManagedMCPPaths {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func (d *Desk) claudeToolsFile() (string, error) {
	if MCPConfigDir == "" || !filepath.IsAbs(MCPConfigDir) {
		return "", errors.New("Arbor's folder of MCP files is not known")
	}
	data, err := json.Marshal(map[string]any{"mcpServers": map[string]any{arborToolsName: map[string]any{"command": d.ReportExe, "args": d.arborToolsArgs()}}})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(MCPConfigDir, "arbor-tools-"+hex.EncodeToString(sum[:8])+".json")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm() == 0o600 {
			now := time.Now()
			_ = os.Chtimes(path, now, now)
			return path, nil
		}
	}
	if err := os.MkdirAll(MCPConfigDir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(MCPConfigDir, ".arbor-tools-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

func (d *Desk) addArborTools(program string, given *mcpGiven, o *StartOptions) string {
	command := append([]string{d.ReportExe}, d.arborToolsArgs()...)
	switch program {
	case workspace.MCPCodex:
		words := make([]string, len(command))
		for i, w := range command {
			q, err := json.Marshal(w)
			if err != nil {
				return err.Error()
			}
			words[i] = string(q)
		}
		vars := make([]string, len(arborToolsEnv))
		for i, v := range arborToolsEnv {
			vars[i] = strconv.Quote(v)
		}
		given.args = append(given.args, "-c", "mcp_servers."+arborToolsName+"={command = "+words[0]+",args = ["+strings.Join(words[1:], ", ")+"],env_vars = ["+strings.Join(vars, ", ")+"]}")
	case workspace.MCPOpenCode:
		servers := map[string]json.RawMessage{}
		if len(given.openCode) > 0 {
			if err := json.Unmarshal(given.openCode, &servers); err != nil {
				return err.Error()
			}
		}
		env := map[string]string{"TMUX": "{env:TMUX}", "TMUX_PANE": "{env:TMUX_PANE}"}
		tools, err := json.Marshal(map[string]any{"type": "local", "command": command, "enabled": true, "environment": env})
		if err != nil {
			return err.Error()
		}
		servers[arborToolsName] = tools
		if given.openCode, err = json.Marshal(servers); err != nil {
			return err.Error()
		}
	case workspace.MCPMuse:
		tools, err := json.Marshal(map[string]any{"command": command[0], "args": command[1:], "env": map[string]string{"TMUX": "${TMUX}", "TMUX_PANE": "${TMUX_PANE}"}})
		if err != nil {
			return err.Error()
		}
		given.args = append(given.args, "-c", "mcpServers."+arborToolsName+"="+string(tools))
	}
	return ""
}

func readGivenMCP(path string) (string, []workspace.MCPServer, error) {
	print := MCPPrintOfPath(path)
	if print == "" || !IsArborMCPConfig(path) {
		return "", nil, fmt.Errorf("%s is not one of Arbor's files of MCP servers", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", nil, fmt.Errorf("Arbor's file of MCP servers can't be read: %w", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return "", nil, errors.New("Arbor's file of MCP servers is not a private plain file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxMCPGiven+1))
	if err != nil || len(data) > maxMCPGiven {
		return "", nil, errors.New("Arbor's file of MCP servers can't be read")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:8]) != print {
		return "", nil, errors.New("Arbor's file of MCP servers does not hold what its name says")
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", nil, fmt.Errorf("Arbor's file of MCP servers is damaged: %w", err)
	}
	names := make([]string, 0, len(doc.MCPServers))
	for name := range doc.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	servers := make([]workspace.MCPServer, 0, len(names))
	for _, name := range names {
		def, err := workspace.ParseMCPDef(doc.MCPServers[name])
		if err != nil {
			return "", nil, fmt.Errorf("the server %s in Arbor's file of MCP servers can't be read: %w", name, err)
		}
		servers = append(servers, workspace.MCPServer{Name: name, Def: def})
	}
	return print, servers, nil
}

func (d *Desk) museUsable(servers []workspace.MCPServer, o *StartOptions) ([]workspace.MCPServer, []workspace.MCPSkip) {
	var keep []workspace.MCPServer
	var skipped []workspace.MCPSkip
	for _, s := range servers {
		if missing := d.museUnsetHeader(s, o); missing != "" {
			skipped = append(skipped, workspace.MCPSkip{Name: s.Name, Reason: "Muse Code refuses to start when a header names a variable it does not have, and " + missing + " is not set in tmux's environment for it"})
			continue
		}
		keep = append(keep, s)
	}
	return keep, skipped
}

func ownServersWin(program, label string, servers []workspace.MCPServer, own map[string]string, why string) ([]workspace.MCPServer, []workspace.MCPSkip) {
	var keep []workspace.MCPServer
	var skipped []workspace.MCPSkip
	for _, s := range servers {
		switch {
		case why != "":
			skipped = append(skipped, workspace.MCPSkip{Name: s.Name, Reason: why})
		case own[s.Name] != "":
			skipped = append(skipped, workspace.MCPSkip{Name: s.Name, Reason: ownServerClash(program, label, s.Name, own[s.Name])})
		default:
			keep = append(keep, s)
		}
	}
	return keep, skipped
}

func ownServerClash(program, label, name, file string) string {
	if program == workspace.MCPMuse {
		return "your own " + label + " list has a server called " + name + " (" + file + "), and " + label + " refuses to start when it is given one twice"
	}
	return "your own " + label + " settings have a server called " + name + " (" + file + "), and yours is kept"
}

func (d *Desk) ownMCPServers(program string, o *StartOptions) (map[string]string, string) {
	var files []ownMCPFile
	switch program {
	case workspace.MCPMuse:
		if cfg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(cfg) {
			files = append(files, ownMCPFile{path: filepath.Join(cfg, "muse", "settings.json"), names: museServerNames})
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			files = append(files, ownMCPFile{path: filepath.Join(home, ".config", "muse", "settings.json"), names: museServerNames})
		}
		for _, p := range upToRepo(o.Dir, ".mcp.json") {
			files = append(files, ownMCPFile{path: p, names: museServerNames})
		}
	case workspace.MCPCodex:
		user := codexConfigPath(o.ExtraEnv["CODEX_HOME"], os.Getenv)
		if user != "" {
			files = append(files, ownMCPFile{path: user, names: codexServerNames}, ownMCPFile{path: filepath.Join(filepath.Dir(user), "managed_config.toml"), names: codexServerNames})
		}
		files = append(files, ownMCPFile{path: "/etc/codex/managed_config.toml", names: codexServerNames})
		for _, p := range upToRepo(o.Dir, filepath.Join(".codex", "config.toml")) {
			files = append(files, ownMCPFile{path: p, names: codexServerNames})
		}
	case workspace.MCPOpenCode:
		cfg := os.Getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(cfg) {
			cfg = ""
			if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
				cfg = filepath.Join(home, ".config")
			}
		}
		if cfg != "" {
			for _, n := range []string{"config.json", "opencode.json", "opencode.jsonc"} {
				files = append(files, ownMCPFile{path: filepath.Join(cfg, "opencode", n), names: openCodeServerNames})
			}
		}
		for _, p := range upToRepo(o.Dir, "opencode.json", "opencode.jsonc", filepath.Join(".opencode", "opencode.json"), filepath.Join(".opencode", "opencode.jsonc")) {
			files = append(files, ownMCPFile{path: p, names: openCodeServerNames})
		}
		l := startKind(o.Program).Launch()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if l.ModelConfigEnv != "" {
			if p, err := d.serverEnvValue(ctx, l.ModelConfigEnv); err == nil && filepath.IsAbs(p) {
				files = append(files, ownMCPFile{path: p, names: openCodeServerNames})
			}
		}
		if l.ConfigContentEnv != "" {
			if inline, err := d.serverEnvValue(ctx, l.ConfigContentEnv); err == nil && strings.TrimSpace(inline) != "" {
				files = append(files, ownMCPFile{path: l.ConfigContentEnv + " in tmux's environment", inline: []byte(inline), names: openCodeServerNames})
			}
		}
	}
	own := map[string]string{}
	seen := map[string]bool{}
	for _, f := range files {
		if seen[f.path] {
			continue
		}
		seen[f.path] = true
		names, err := f.read()
		if err != nil {
			return nil, "Arbor can't read " + f.path + " to check that " + startKind(o.Program).Name + " has no server of the same name: " + err.Error()
		}
		for _, n := range names {
			if own[n] == "" {
				own[n] = f.path
			}
		}
	}
	return own, ""
}

type ownMCPFile struct {
	path   string
	inline []byte
	names  func([]byte) ([]string, error)
}

func (f ownMCPFile) read() ([]string, error) {
	if f.inline != nil {
		return f.names(f.inline)
	}
	file, err := os.OpenFile(f.path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if fi, err := file.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("it is not a plain file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxMCPGiven+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMCPGiven {
		return nil, errors.New("it is too large")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	return f.names(data)
}

func upToRepo(dir string, names ...string) []string {
	var out []string
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		for _, n := range names {
			out = append(out, filepath.Join(d, n))
		}
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil || filepath.Dir(d) == d {
			return out
		}
	}
}

func museServerNames(data []byte) ([]string, error) {
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return sortedKeys(doc.MCPServers), nil
}

func codexServerNames(data []byte) ([]string, error) {
	var doc struct {
		MCPServers map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(data), &doc); err != nil {
		return nil, err
	}
	return sortedKeys(doc.MCPServers), nil
}

func openCodeServerNames(data []byte) ([]string, error) {
	var doc struct {
		MCP map[string]json.RawMessage `json:"mcp"`
	}
	if err := json.Unmarshal(plainJSONC(data), &doc); err != nil {
		return nil, err
	}
	names := sortedKeys(doc.MCP)
	var nested map[string]map[string]json.RawMessage
	if raw, ok := doc.MCP["servers"]; ok && json.Unmarshal(raw, &nested) == nil && !openCodeServerFields(nested) {
		names = slices.DeleteFunc(names, func(n string) bool { return n == "servers" })
		names = append(names, sortedKeys(nested)...)
		sort.Strings(names)
	}
	return names, nil
}

func openCodeServerFields(m map[string]map[string]json.RawMessage) bool {
	for _, k := range []string{"type", "command", "url", "enabled", "environment", "headers"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func plainJSONC(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString, escaped := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		if inString {
			out = append(out, c)
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i+1 < len(data) && data[i+1] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			end := bytes.Index(data[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 3
			out = append(out, ' ')
		case c == '}' || c == ']':
			j := len(out) - 1
			for j >= 0 && strings.IndexByte(" \t\r\n", out[j]) >= 0 {
				j--
			}
			if j >= 0 && out[j] == ',' {
				out = append(out[:j], out[j+1:]...)
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}

var mcpHeaderVar = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func (d *Desk) museUnsetHeader(s workspace.MCPServer, o *StartOptions) string {
	if !s.Def.Remote() || len(s.Def.Headers) == 0 {
		return ""
	}
	l := startKind(o.Program).Launch()
	var vars []string
	for _, v := range s.Def.Headers {
		for _, m := range mcpHeaderVar.FindAllStringSubmatch(v, -1) {
			vars = append(vars, m[1])
		}
	}
	sort.Strings(vars)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, v := range slices.Compact(vars) {
		if !l.KeepsKeys && (slices.Contains(keyVariables, v) || slices.Contains(l.StripEnv, v)) {
			return v
		}
		if _, ok := o.ExtraEnv[v]; ok {
			continue
		}
		if val, err := d.serverEnvValue(ctx, v); err != nil || val == "" {
			return v
		}
	}
	return ""
}

func codexMCPWords(k programs.Kind, o StartOptions) []string {
	if !k.IsCodex() {
		return nil
	}
	return slices.Concat(o.mcpArgs(), o.helperArgs())
}

func (o StartOptions) mcpArgs() []string {
	if o.mcp == nil {
		return nil
	}
	return o.mcp.args
}

func (o StartOptions) mcpOpenCode() json.RawMessage {
	if o.mcp == nil {
		return nil
	}
	return o.mcp.openCode
}
