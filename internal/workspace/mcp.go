package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// This file is mcp.json: the MCP servers Arbor hands to every Claude agent it
// starts or resumes (docs/reference/mcp.md).
//
// The idea in plain words: the owner keeps one list of MCP servers in Arbor's
// home, each one on for every project or for chosen ones. When Arbor starts a
// Claude agent it writes the servers that agent's project gets into a small
// private file of its own (mcp/<hash>.json) and names that file with
// --mcp-config. Nothing is ever written into Claude Code's own files. The file
// is named after what is in it and never changed afterwards, so a running
// agent's file never changes under it, and "is this agent's list out of date"
// is a comparison of two paths.
//
// mcp.json makes Claude run programs (a stdio server is a command), so it is
// checked like hooks.json: a file that is not the owner's, or that others can
// change, is refused whole, with the reason. Unlike hooks.json Arbor writes it
// too (arbor mcp add and remove), always under mcp.lock and atomically, mode
// 0600: its entries hold secrets. A file others can read is made private
// (0600) when Arbor reads it, and Arbor says so. A broken file never blocks a
// start: the agent starts with none of Arbor's servers.

const (
	// mcpFile is the list's name in the Arbor home.
	mcpFile = "mcp.json"
	// mcpLockFile is held while the list is changed.
	mcpLockFile = "mcp.lock"
	// mcpDirName is the folder of the files handed to Claude.
	mcpDirName = "mcp"
	// maxMCPFile is the largest mcp.json Arbor reads.
	maxMCPFile = 256 << 10
	// MCPVersion is the version of mcp.json this Arbor reads and writes.
	MCPVersion = 1
	// mcpFreshFor is how long a handed-out file is kept after it was last
	// named for a start, whatever else holds: the start that named it may
	// not have reached the process list yet.
	mcpFreshFor = 10 * time.Minute
)

// mcpName is what a server's name may look like: Claude Code's own rule,
// letters, digits, _ and -, at most 64 of them.
var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidMCPName reports whether name can be a server's name.
func ValidMCPName(name string) bool { return mcpName.MatchString(name) }

// ManagedMCPPaths are where an organization deploys Claude Code's
// managed-mcp.json. While one is there Claude Code exits at startup when it is
// given --mcp-config, so Arbor passes none. A variable so a test can point it
// elsewhere.
var ManagedMCPPaths = managedMCPPaths()

func managedMCPPaths() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"/Library/Application Support/ClaudeCode/managed-mcp.json"}
	case "linux":
		return []string{"/etc/claude-code/managed-mcp.json"}
	}
	return nil
}

// MCPEntry is one server as mcp.json keeps it: where it is on, and its
// definition exactly as Claude Code takes it in "mcpServers".
type MCPEntry struct {
	// All turns it on for every project, and for agents in no project.
	All bool `json:"all"`
	// Projects says, by project id, where it is on or off; a project named
	// here wins over All.
	Projects map[string]bool `json:"projects,omitempty"`
	// Off turns the server off wherever All and Projects put it, and keeps
	// them, so turning it on again puts it back exactly where it was. An
	// Arbor that does not know "off" leaves the entry out: the server is not
	// passed on either way.
	Off bool `json:"off,omitempty"`
	// Server is the definition. Arbor checks it strictly (mcpdef.go) and
	// hands Claude its own writing of the checked values, never this text.
	Server json.RawMessage `json:"server"`
}

// OnFor reports whether the server is on for the project (id "" is an agent
// in no project: only All counts).
func (e MCPEntry) OnFor(projectID string) bool {
	if e.Off {
		return false
	}
	if projectID != "" {
		if on, ok := e.Projects[projectID]; ok {
			return on
		}
	}
	return e.All
}

// MCPServer is one usable server of the list.
type MCPServer struct {
	Name string
	MCPEntry
	// Def is the definition as checked (mcpdef.go): what is shown and what
	// Claude is handed both come from it.
	Def MCPDef
}

// MCPConfig is mcp.json as Arbor will use it.
type MCPConfig struct {
	// Path is the file's path, whether or not it exists.
	Path string
	// Exists is true when there is a file at Path.
	Exists bool
	// Servers are the usable servers, by name.
	Servers []MCPServer
	// Problems are what Arbor refused, in plain words: the whole file
	// (damaged, someone else's, writable by others) or one entry. Refused
	// and LeftOut say which.
	Problems []string
	// Refused is why the whole file is refused, "" when it is not: then no
	// server of it is passed on, whatever it holds.
	Refused string
	// LeftOut are the entries left out (each with its name and why); the
	// others are used.
	LeftOut []string
	// Notes are things Arbor did about the file that the owner should hear
	// once (it made a file others could read private).
	Notes []string
	// Managed is the path of a deployed managed-mcp.json, "" when there is
	// none. Arbor then passes no servers at all.
	Managed string
	// Twice says which name mcp.json gives twice, "" when none: Arbor uses
	// the last copy and changes the file no more until one is removed.
	Twice string
}

// For is the servers that are on for the project, by name.
func (c MCPConfig) For(projectID string) []MCPServer {
	var out []MCPServer
	for _, s := range c.Servers {
		if s.OnFor(projectID) {
			out = append(out, s)
		}
	}
	return out
}

// MCPPath is where mcp.json is (or would be).
func (w *Workspace) MCPPath() string { return filepath.Join(w.home, mcpFile) }

// MCPDir is the folder of the files Arbor hands to Claude, as an absolute
// path when it can be made one.
func (w *Workspace) MCPDir() string {
	dir := filepath.Join(w.home, mcpDirName)
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

// LoadMCP reads mcp.json. A missing file is an empty list and no problem. A
// file others can read is made private (0600) and a note says so; nothing
// else is ever written.
func (w *Workspace) LoadMCP() MCPConfig { return w.loadMCP(true) }

// ReadMCP is LoadMCP that never writes anything, not even the mode: for a
// look that promises to only read.
func (w *Workspace) ReadMCP() MCPConfig { return w.loadMCP(false) }

func (w *Workspace) loadMCP(tighten bool) MCPConfig {
	cfg := MCPConfig{Path: w.MCPPath(), Managed: managedMCP()}
	doc, exists, problem, note := w.readMCPFile(tighten)
	cfg.Exists = exists
	cfg.Twice = doc.twice()
	if note != "" {
		cfg.Notes = append(cfg.Notes, note)
	}
	if problem != "" {
		cfg.Refused = problem
		cfg.Problems = append(cfg.Problems, problem)
		return cfg
	}
	names := make([]string, 0, len(doc.Servers))
	for name := range doc.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		e, def, why := decodeMCPEntry(name, doc.Servers[name])
		if why != "" {
			cfg.LeftOut = append(cfg.LeftOut, why)
			cfg.Problems = append(cfg.Problems, why)
			continue
		}
		cfg.Servers = append(cfg.Servers, MCPServer{Name: name, MCPEntry: e, Def: def})
	}
	return cfg
}

// managedMCP is the first deployed managed-mcp.json, "" for none.
func managedMCP() string {
	for _, p := range ManagedMCPPaths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// MCPRefused is why the whole of mcp.json is refused, "" when it is not
// (a missing file is not refused). It writes nothing.
func (w *Workspace) MCPRefused() string {
	_, _, problem, _ := w.readMCPFile(false)
	return problem
}

// MCPDoc is mcp.json as it is on disk, each entry still as its JSON, so a
// change to one entry leaves the others exactly as they were.
type MCPDoc struct {
	Version int                        `json:"version"`
	Servers map[string]json.RawMessage `json:"servers"`
	// By names what changes the file ("the MCP tab: d, then y", "arbor mcp
	// remove"), for the log line a removal writes.
	By string `json:"-"`

	touched map[string]bool            // entries Put, ChangeEntry or Remove changed
	removed map[string]bool            // entries Remove took out
	rest    map[string]json.RawMessage // the file's other top-level fields, kept as they are
	servers json.RawMessage            // "servers" as read, to find a name given twice
	read    []byte                     // the whole file as read
}

// mark notes that the entry of that name was changed on purpose.
func (d *MCPDoc) mark(name string, removed bool) {
	if d.touched == nil {
		d.touched, d.removed = map[string]bool{}, map[string]bool{}
	}
	d.touched[name] = true
	d.removed[name] = removed
}

// Put adds the entry, or replaces the one of that name.
func (d *MCPDoc) Put(name string, e MCPEntry) error {
	if !ValidMCPName(name) {
		return fmt.Errorf("%q can't be a server's name (letters, digits, _ and -, at most 64)", name)
	}
	def, err := ParseMCPDef(e.Server)
	if err != nil {
		return err
	}
	if e.Server, err = keptForm(def, e.Server); err != nil {
		return err
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if d.Servers == nil {
		d.Servers = map[string]json.RawMessage{}
	}
	d.Servers[name] = data
	d.mark(name, false)
	return nil
}

// keptForm is a definition as mcp.json keeps it: the checked values as
// Arbor writes them, then the fields it left out as they were given, so
// arbor mcp can still name them (a relative command runs in the agent's
// folder whatever a "cwd" says). What Claude is handed never has them
// (mcpContent writes the checked values only).
func keptForm(def MCPDef, given json.RawMessage) (json.RawMessage, error) {
	data, err := json.Marshal(def)
	if err != nil {
		return nil, err
	}
	fields, err := strictObject(given)
	if err != nil {
		return data, nil
	}
	var extra bytes.Buffer
	for _, k := range def.LeftOut {
		v, ok := fields[k]
		if !ok && strings.HasPrefix(k, "oauth.") {
			// A field left out inside oauth is kept at the top level under
			// its full name, so arbor mcp names it as the y/n did.
			if inner, err := strictObject(fields["oauth"]); err == nil {
				v, ok = inner[strings.TrimPrefix(k, "oauth.")]
			}
		}
		if !ok {
			continue
		}
		var compact bytes.Buffer
		if json.Compact(&compact, v) != nil {
			continue
		}
		key, _ := json.Marshal(k)
		extra.WriteByte(',')
		extra.Write(key)
		extra.WriteByte(':')
		extra.Write(compact.Bytes())
	}
	if extra.Len() == 0 {
		return data, nil
	}
	return append(append(data[:len(data)-1:len(data)-1], extra.Bytes()...), '}'), nil
}

// ChangeEntry changes where the server of that name is on (All, Projects,
// Off) through change, which sees the entry as it is in the file now (its
// Server as kept) and may refuse. The definition is kept as it is: change's
// edits to Server are ignored. It goes through Put, so the definition is
// checked again.
func (d *MCPDoc) ChangeEntry(name string, change func(e *MCPEntry) error) error {
	raw, ok := d.Servers[name]
	if !ok {
		return fmt.Errorf("there is no server called %s in Arbor's list", name)
	}
	e, ok := MCPPlacement(raw)
	if !ok {
		return fmt.Errorf("the entry of %s can't be read", name)
	}
	server := e.Server
	if err := change(&e); err != nil {
		return err
	}
	if len(e.Projects) == 0 {
		e.Projects = nil
	}
	e.Server = server
	return d.Put(name, e)
}

// Remove takes the entry out; false when there was none.
func (d *MCPDoc) Remove(name string) bool {
	if _, ok := d.Servers[name]; !ok {
		return false
	}
	delete(d.Servers, name)
	d.mark(name, true)
	return true
}

// Has reports whether the list has an entry of that name.
func (d *MCPDoc) Has(name string) bool { _, ok := d.Servers[name]; return ok }

// ChangeMCP changes mcp.json: under mcp.lock it reads the file as it is now,
// lets change edit it, and writes it back atomically with mode 0600. A file
// Arbor refuses (someone else's, writable by others, damaged, another
// version) is never overwritten: the change is refused with the reason.
func (w *Workspace) ChangeMCP(change func(doc *MCPDoc) error) error {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(filepath.Join(w.home, mcpLockFile), 2*time.Second,
		errors.New("another Arbor is changing mcp.json right now; try again"))
	if err != nil {
		return err
	}
	defer lock.Release()
	if fi, err := os.Lstat(w.MCPPath()); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		// Writing replaces the file by a rename: the link would become a
		// plain file and the file it points to would silently go stale.
		return errors.New("mcp.json is a link to another file, and Arbor won't replace a link: change the file it points to by hand, or put the file itself in its place")
	}
	doc, _, problem, _ := w.readMCPFile(true)
	if problem != "" {
		return fmt.Errorf("%s; fix it first, Arbor leaves it as it is", problem)
	}
	// Reading keeps one of two copies of a name: a write would drop the
	// other.
	if twice := doc.twice(); twice != "" {
		return errors.New(twice)
	}
	before := maps.Clone(doc.Servers)
	doc.touched, doc.removed = map[string]bool{}, map[string]bool{}
	if err := change(&doc); err != nil {
		return err
	}
	by := doc.By
	if by == "" {
		by = "Arbor"
	}
	if err := doc.onlyAsked(before); err != nil {
		_ = w.Append("Arbor", "MCP: refused a change to mcp.json ("+by+"): "+err.Error())
		return err
	}
	// The file is the one that was read: a program that does not take
	// Arbor's lock (an editor, a script) did not change it meanwhile. A
	// change made in the few milliseconds between this look and the rename
	// below is still lost: only taking the lock would prevent that.
	now, err := os.ReadFile(w.MCPPath())
	if (err == nil) != (doc.read != nil) || !bytes.Equal(now, doc.read) {
		return errors.New("mcp.json changed while Arbor was changing it (by hand, or a program that does not take Arbor's lock); nothing changed, try again")
	}
	if doc.Servers == nil {
		doc.Servers = map[string]json.RawMessage{}
	}
	var out any = struct {
		Version int                        `json:"version"`
		Servers map[string]json.RawMessage `json:"servers"`
	}{MCPVersion, doc.Servers}
	if len(doc.rest) > 0 {
		all := maps.Clone(doc.rest)
		v, _ := json.Marshal(MCPVersion)
		s, err := json.Marshal(doc.Servers)
		if err != nil {
			return err
		}
		all["version"], all["servers"] = v, s
		out = all
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomicMode(w.MCPPath(), append(data, '\n'), fileMode); err != nil {
		return err
	}
	names := make([]string, 0, len(doc.removed))
	for name, gone := range doc.removed {
		if _, was := before[name]; gone && was {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		_ = w.Append("Arbor", "MCP: removed the server "+logName(name)+" from Arbor's list ("+by+")")
	}
	return nil
}

// twice says which name the file gives twice ("servers" at the top, or a
// server's), "" when none.
func (d *MCPDoc) twice() string {
	for _, raw := range []json.RawMessage{d.read, d.servers} {
		if len(raw) == 0 {
			continue
		}
		if _, err := strictObject(raw); err != nil && strings.Contains(err.Error(), " twice") {
			return "mcp.json " + err.Error() + ": Arbor uses the last one and won't change the file until one copy is removed by hand"
		}
	}
	return ""
}

// logName is a name as the log and the errors write it: quoted when it is
// not one Arbor keeps, so an odd character can't reach the log as it is.
func logName(name string) string {
	if ValidMCPName(name) {
		return name
	}
	return strconv.Quote(name)
}

// onlyAsked checks that a change touched only the entries it was asked to:
// every other entry is there and as it was (also one that is left out, off,
// of an unknown form or with fields Arbor does not know), and nothing was
// added but through Put.
func (d *MCPDoc) onlyAsked(before map[string]json.RawMessage) error {
	names := make([]string, 0, len(before))
	for name := range before {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		now, ok := d.Servers[name]
		switch {
		case !ok && !d.removed[name]:
			return fmt.Errorf("it would drop the server %s, which it was not asked to remove; nothing changed", logName(name))
		case ok && !d.touched[name] && !sameJSON(before[name], now):
			return fmt.Errorf("it would change the server %s, which it was not asked to change; nothing changed", logName(name))
		}
	}
	for name := range d.Servers {
		if _, was := before[name]; !was && !d.touched[name] {
			return fmt.Errorf("it would add the server %s without being asked; nothing changed", logName(name))
		}
	}
	return nil
}

// SameJSON reports whether two JSON texts are the same once their spacing is
// set aside.
func SameJSON(a, b json.RawMessage) bool { return sameJSON(a, b) }

func sameJSON(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	if json.Compact(&x, a) != nil || json.Compact(&y, b) != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(x.Bytes(), y.Bytes())
}

// readMCPFile reads and checks the file. problem is a refusal of the whole
// file; note says it was made private.
func (w *Workspace) readMCPFile(tighten bool) (doc MCPDoc, exists bool, problem, note string) {
	path := w.MCPPath()
	// One open file is checked and read (as hooks.json). A symlink is
	// followed: the file it points to is the one that counts. Anything but a
	// plain file (a named pipe, a device) is never opened (OpenRegular).
	f, fi, err := OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return doc, false, "", ""
	}
	if errors.Is(err, ErrNotPlainFile) {
		return doc, true, "mcp.json is not a plain file, so no MCP server of Arbor's is passed on", ""
	}
	if err != nil {
		return doc, true, "mcp.json can't be read: " + err.Error(), ""
	}
	defer f.Close()
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return doc, true, "mcp.json is not your own file, so no MCP server of Arbor's is passed on (it must belong to you)", ""
	}
	perm := fi.Mode().Perm()
	if perm&0o022 != 0 {
		return doc, true, fmt.Sprintf("mcp.json can be changed by others (mode %04o), so no MCP server of Arbor's is passed on: chmod go-w it", perm), ""
	}
	if perm&0o044 != 0 {
		if !tighten {
			note = fmt.Sprintf("mcp.json can be read by others (mode %04o)", perm)
		} else if err := f.Chmod(perm &^ 0o077); err != nil {
			note = fmt.Sprintf("mcp.json can be read by others (mode %04o) and Arbor could not make it private: %v", perm, err)
		} else {
			note = fmt.Sprintf("mcp.json could be read by others (mode %04o); Arbor made it private (0600)", perm)
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxMCPFile+1))
	if err == nil && len(data) > maxMCPFile {
		err = fmt.Errorf("it is larger than %d bytes", maxMCPFile)
	}
	if err != nil {
		return doc, true, "mcp.json can't be read: " + err.Error(), note
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		why := "it is not one JSON object"
		if err != nil {
			why = err.Error()
		}
		return doc, true, "mcp.json is damaged, so no MCP server of Arbor's is passed on: " + why, note
	}
	if v, ok := raw["version"]; ok {
		var n int
		if json.Unmarshal(v, &n) != nil || n != MCPVersion {
			return doc, true, fmt.Sprintf("mcp.json is of another version (%s), so no MCP server of Arbor's is passed on", strings.TrimSpace(string(v))), note
		}
	}
	doc.Version = MCPVersion
	doc.read = data
	for k, v := range raw {
		if k != "version" && k != "servers" {
			if doc.rest == nil {
				doc.rest = map[string]json.RawMessage{}
			}
			doc.rest[k] = v
		}
	}
	if s, ok := raw["servers"]; ok && string(s) != "null" {
		doc.servers = s
		if err := json.Unmarshal(s, &doc.Servers); err != nil {
			return MCPDoc{}, true, "mcp.json is damaged, so no MCP server of Arbor's is passed on: \"servers\" is not an object", note
		}
	}
	return doc, true, "", note
}

// placement reads an entry's "all" and "projects", strictly.
func placement(fields map[string]json.RawMessage) (MCPEntry, error) {
	var e MCPEntry
	var err error
	if v, ok := fields["all"]; ok {
		if e.All, err = strictBool(v); err != nil {
			return e, fieldError("all", err)
		}
	}
	if v, ok := fields["off"]; ok {
		if e.Off, err = strictBool(v); err != nil {
			return e, fieldError("off", err)
		}
	}
	if v, ok := fields["projects"]; ok && string(bytes.TrimSpace(v)) != "null" {
		projects, err := strictObject(v)
		if err != nil {
			return e, fieldError("projects", errors.New("must be an object of project ids to true or false"))
		}
		e.Projects = map[string]bool{}
		for id, on := range projects {
			if e.Projects[id], err = strictBool(on); err != nil {
				return e, fieldError("projects", errors.New("must be an object of project ids to true or false"))
			}
		}
	}
	return e, nil
}

// MCPPlacement is where an entry of mcp.json is on (its "all",
// "projects" and "off"; with its "server" as kept), read as strictly as a start reads it but whatever its
// definition: a server that is left out for its definition keeps its place
// when it is replaced. ok is false when that can't be read.
func MCPPlacement(raw json.RawMessage) (e MCPEntry, ok bool) {
	fields, err := strictObject(raw)
	if err != nil {
		return MCPEntry{}, false
	}
	e, err = placement(fields)
	e.Server = fields["server"] // as kept, unchecked
	return e, err == nil
}

// ReadMCPDoc is mcp.json as it is, each entry as its JSON, without changing
// anything; an error when the file is refused. A missing file is an empty
// list.
func (w *Workspace) ReadMCPDoc() (MCPDoc, error) {
	doc, _, problem, _ := w.readMCPFile(false)
	if problem != "" {
		return MCPDoc{}, errors.New(problem)
	}
	return doc, nil
}

// decodeMCPEntry reads one entry strictly (exact keys, each once, of the
// right type), or says why it is left out.
func decodeMCPEntry(name string, raw json.RawMessage) (MCPEntry, MCPDef, string) {
	shown := name
	if len(shown) > 64 {
		shown = shown[:64] + "…"
	}
	if !ValidMCPName(name) {
		return MCPEntry{}, MCPDef{}, fmt.Sprintf("mcp.json: %q is left out: a server's name is letters, digits, _ and -, at most 64", shown)
	}
	out := func(err error) (MCPEntry, MCPDef, string) {
		return MCPEntry{}, MCPDef{}, fmt.Sprintf("mcp.json: %s is left out: %v", name, err)
	}
	fields, err := strictObject(raw)
	if err != nil {
		return out(fmt.Errorf("the entry %v", err))
	}
	if err := onlyKnown(fields, map[string]bool{"all": true, "projects": true, "off": true, "server": true}, "an entry of mcp.json"); err != nil {
		return out(err)
	}
	e, err := placement(fields)
	if err != nil {
		return out(err)
	}
	v, ok := fields["server"]
	if !ok || string(bytes.TrimSpace(v)) == "null" {
		return out(errors.New("it has no \"server\""))
	}
	def, err := ParseMCPDef(v)
	if err != nil {
		return out(err)
	}
	if e.Server, err = json.Marshal(def); err != nil {
		return out(err)
	}
	return e, def, ""
}

// MCPConfigFileFor is the file to hand a Claude agent of the project (id ""
// for an agent in no project) with --mcp-config: written when missing, as
// {"mcpServers": {...}} with the servers that are on for the project, mode
// 0600 in a 0700 folder, named by a hash of what is in it. "" when there is
// nothing to pass: no server is on there, mcp.json is refused, or a
// managed-mcp.json is deployed (Claude would not start). notes are what
// Arbor did about mcp.json on the way (it made a file others could read
// private), for the owner to hear once.
func (w *Workspace) MCPConfigFileFor(projectID string) (path string, notes []string, err error) {
	cfg := w.LoadMCP()
	notes = cfg.Notes
	if cfg.Managed != "" {
		return "", notes, nil
	}
	name, data, ok := mcpContent(cfg.For(projectID))
	if !ok {
		return "", notes, nil
	}
	path = filepath.Join(w.MCPDir(), name)
	if err := w.ensureMCPDir(); err != nil {
		return "", notes, fmt.Errorf("the MCP servers' file can't be written: %w", err)
	}
	if reuseMCPFile(path, data) {
		return path, notes, nil
	}
	if err := writeFileAtomicMode(path, data, fileMode); err != nil {
		return "", notes, fmt.Errorf("the MCP servers' file can't be written: %w", err)
	}
	return path, notes, nil
}

// MCPPrintFor is the fingerprint of what MCPConfigFileFor would hand an
// agent of the project now (MCPConfig.PrintFor). It reads mcp.json and writes
// nothing, not even its mode.
func (w *Workspace) MCPPrintFor(projectID string) string { return w.ReadMCP().PrintFor(projectID) }

// PrintFor is the fingerprint of what a start would hand an agent of the
// project with this list: the hash in the handed-out file's name (its name
// without ".json"), or "none" when the list was read and gives it no servers
// (or a managed-mcp.json stops them all). It is "" (unknown) when mcp.json
// could not be read or was refused: then nobody can be said to run with an
// old list. It is what Arbor compares with the fingerprint a running agent
// was started with (tmuxdesk.MCPOption) to tell an agent that runs with an
// old list.
func (c MCPConfig) PrintFor(projectID string) string {
	if c.Refused != "" {
		return ""
	}
	if c.Managed != "" {
		return "none"
	}
	name, _, ok := mcpContent(c.For(projectID))
	if !ok {
		return "none"
	}
	return strings.TrimSuffix(name, ".json")
}

// ProjectsForDirs is ProjectFor for several folders, from one read of the
// projects (the MCP look of every poll, agentsview mcp_old.go): the project of
// each folder that is in one.
func (w *Workspace) ProjectsForDirs(dirs []string) (map[string]Project, error) {
	w.mu.Lock()
	stored, err := w.loadProjects()
	w.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := map[string]Project{}
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		path, err := canonicalOrNearest(dir)
		if err != nil {
			continue
		}
		var best Project
		found := false
		for _, p := range stored {
			if isInside(pathKey(path), pathKey(p.Path)) && (!found || len(p.Path) > len(best.Path)) {
				best, found = p, true
			}
		}
		if found {
			out[dir] = best
		}
	}
	return out, nil
}

// mcpContent is the file's name and content for these servers; ok is false
// when there are none.
func mcpContent(servers []MCPServer) (name string, data []byte, ok bool) {
	if len(servers) == 0 {
		return "", nil, false
	}
	all := map[string]MCPDef{}
	for _, s := range servers {
		all[s.Name] = s.Def
	}
	// Written by Arbor from the checked values only (MCPDef.MarshalJSON), and
	// a map's keys are written sorted: the same servers always give the same
	// bytes.
	data, err := json.Marshal(map[string]any{"mcpServers": all})
	if err != nil {
		return "", nil, false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8]) + ".json", data, true
}

// PruneMCPFiles removes the files in the mcp folder that no project's agents
// would be handed now, that inUse does not claim (a running process names
// it) and that were not named for a start in the last few minutes. It
// returns how many it removed.
func (w *Workspace) PruneMCPFiles(inUse func(path string) bool, now time.Time) int {
	dir := w.MCPDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	cfg := w.LoadMCP()
	keep := map[string]bool{}
	ids := []string{""}
	if projects, err := w.ListProjects(); err == nil {
		for _, p := range projects {
			ids = append(ids, p.ID)
		}
	} else {
		return 0 // can't tell which files are current: keep them all
	}
	for _, id := range ids {
		if name, _, ok := mcpContent(cfg.For(id)); ok {
			keep[name] = true
		}
	}
	removed := 0
	for _, e := range entries {
		name := e.Name()
		if keep[name] || !strings.HasSuffix(name, ".json") || !e.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < mcpFreshFor || inUse(path) {
			continue
		}
		if os.Remove(path) == nil {
			removed++
		}
	}
	return removed
}

// ensureMCPDir makes the folder of handed-out files, or checks the one there:
// a real folder (not a link) of the owner's, private (0700; made so when it
// is not).
func (w *Workspace) ensureMCPDir() error {
	dir := w.MCPDir()
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return fmt.Errorf("%s is not your own folder", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}

// reuseMCPFile reports whether the handed-out file at path can be named
// again as it is: a plain file (a link is not followed, a named pipe can't
// hang the open) of the owner's, mode 0600, holding exactly data (its name is
// data's hash). It is then marked as named now (PruneMCPFiles keeps it a
// while). Anything else is replaced by the caller.
func reuseMCPFile(path string, data []byte) bool {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != fileMode || fi.Size() != int64(len(data)) {
		return false
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return false
	}
	old, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
	if err != nil || !bytes.Equal(old, data) {
		return false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
	return true
}
