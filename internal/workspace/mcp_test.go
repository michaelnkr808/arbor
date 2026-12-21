package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mcpHome is a throwaway Arbor home with mcp.json holding text at mode, and
// no managed-mcp.json anywhere.
func mcpHome(t *testing.T, text string, mode os.FileMode) *Workspace {
	t.Helper()
	was := ManagedMCPPaths
	ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	t.Cleanup(func() { ManagedMCPPaths = was })
	home := t.TempDir()
	if text != "" {
		path := filepath.Join(home, "mcp.json")
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	return Open(home)
}

const twoServers = `{"version": 1, "servers": {
  "gh": {"all": true, "projects": {"p2": false}, "server": {"type": "http", "url": "https://example.invalid/mcp", "headers": {"Authorization": "Bearer x"}}},
  "fs": {"projects": {"p1": true}, "server": {"command": "/bin/echo", "args": ["a"], "env": {"TOKEN": "t"}}}
}}`

func TestLoadMCPMissingIsEmpty(t *testing.T) {
	w := mcpHome(t, "", 0)
	cfg := w.LoadMCP()
	if cfg.Exists || len(cfg.Servers) != 0 || len(cfg.Problems) != 0 {
		t.Fatalf("missing file: %+v", cfg)
	}
	if p, _, err := w.MCPConfigFileFor("p1"); p != "" || err != nil {
		t.Fatalf("no list must pass nothing: %q %v", p, err)
	}
}

func TestLoadMCPScopes(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	cfg := w.LoadMCP()
	if len(cfg.Problems) != 0 || len(cfg.Servers) != 2 {
		t.Fatalf("got %+v", cfg)
	}
	names := func(id string) string {
		var out []string
		for _, s := range cfg.For(id) {
			out = append(out, s.Name)
		}
		return strings.Join(out, ",")
	}
	for id, want := range map[string]string{"p1": "fs,gh", "p2": "", "p3": "gh", "": "gh"} {
		if got := names(id); got != want {
			t.Errorf("project %q: got %q, want %q", id, got, want)
		}
	}
}

func TestLoadMCPRefusesAFileOthersCanChange(t *testing.T) {
	for _, mode := range []os.FileMode{0o620, 0o602} {
		w := mcpHome(t, twoServers, mode)
		cfg := w.LoadMCP()
		if len(cfg.Servers) != 0 || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], "can be changed by others") {
			t.Fatalf("mode %o: %+v", mode, cfg)
		}
		if p, _, _ := w.MCPConfigFileFor("p1"); p != "" {
			t.Fatalf("a refused list must pass nothing, got %q", p)
		}
	}
}

func TestLoadMCPRefusesSomeoneElsesFile(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	was := fileOwner
	defer func() { fileOwner = was }()
	fileOwner = func(os.FileInfo) (uint32, bool) { return currentUser() + 1, true }
	cfg := w.LoadMCP()
	if len(cfg.Servers) != 0 || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], "not your own file") {
		t.Fatalf("got %+v", cfg)
	}
}

func TestLoadMCPMakesAReadableFilePrivate(t *testing.T) {
	w := mcpHome(t, twoServers, 0o644)
	if cfg := w.ReadMCP(); len(cfg.Notes) != 1 || len(cfg.Servers) != 2 {
		t.Fatalf("ReadMCP: %+v", cfg)
	}
	if fi, _ := os.Stat(w.MCPPath()); fi.Mode().Perm() != 0o644 {
		t.Fatalf("ReadMCP must not change the mode, it is %o", fi.Mode().Perm())
	}
	cfg := w.LoadMCP()
	if len(cfg.Notes) != 1 || !strings.Contains(cfg.Notes[0], "made it private") || len(cfg.Servers) != 2 {
		t.Fatalf("LoadMCP: %+v", cfg)
	}
	if fi, _ := os.Stat(w.MCPPath()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode now %o, want 0600", fi.Mode().Perm())
	}
	if cfg := w.LoadMCP(); len(cfg.Notes) != 0 {
		t.Fatalf("a private file needs no note: %+v", cfg.Notes)
	}
}

func TestLoadMCPRefusesDamagedAndOtherVersions(t *testing.T) {
	for text, want := range map[string]string{
		"{not json":                     "damaged",
		"[]":                            "damaged",
		`{"version": 2, "servers": {}}`: "another version",
		`{"servers": []}`:               "damaged",
	} {
		cfg := mcpHome(t, text, 0o600).LoadMCP()
		if len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], want) {
			t.Errorf("%s: %+v", text, cfg.Problems)
		}
	}
}

func TestLoadMCPLeavesOutBadEntriesOnly(t *testing.T) {
	text := `{"servers": {
  "ok": {"all": true, "server": {"command": "x"}},
  "bad name": {"all": true, "server": {"command": "x"}},
  "nocmd": {"all": true, "server": {"args": ["a"]}},
  "badurl": {"all": true, "server": {"type": "http", "url": "file:///etc/passwd"}},
  "ws": {"all": true, "server": {"type": "ws", "url": "ws://x"}},
  "env": {"all": true, "server": {"command": "x", "env": {"A": 1}}},
  "noserver": {"all": true}
}}`
	cfg := mcpHome(t, text, 0o600).LoadMCP()
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "ok" || len(cfg.Problems) != 6 {
		t.Fatalf("got servers %+v problems %q", cfg.Servers, cfg.Problems)
	}
}

func TestMCPConfigFileFor(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	p1, _, err := w.MCPConfigFileFor("p1")
	if err != nil || p1 == "" {
		t.Fatal(p1, err)
	}
	if filepath.Dir(p1) != w.MCPDir() || !filepath.IsAbs(p1) {
		t.Fatalf("path %q not in %q", p1, w.MCPDir())
	}
	fi, _ := os.Stat(p1)
	di, _ := os.Stat(w.MCPDir())
	if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
		t.Fatalf("modes %o %o", fi.Mode().Perm(), di.Mode().Perm())
	}
	var got struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	data, _ := os.ReadFile(p1)
	if json.Unmarshal(data, &got) != nil || len(got.MCPServers) != 2 || got.MCPServers["fs"] == nil {
		t.Fatalf("content %s", data)
	}
	again, _, _ := w.MCPConfigFileFor("p1")
	other, _, _ := w.MCPConfigFileFor("p3")
	none, _, _ := w.MCPConfigFileFor("p2")
	noProject, _, _ := w.MCPConfigFileFor("")
	if again != p1 || other == p1 || none != "" || noProject != other {
		t.Fatalf("again %q other %q none %q noProject %q", again, other, none, noProject)
	}
	// A file that was changed under that name is written again.
	_ = os.WriteFile(p1, []byte("{}"), 0o600)
	if p, _, _ := w.MCPConfigFileFor("p1"); p != p1 {
		t.Fatal(p)
	}
	if back, _ := os.ReadFile(p1); string(back) != string(data) {
		t.Fatalf("not written again: %s", back)
	}
}

func TestMCPConfigFileForPassesNothingUnderAManagedList(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	_ = os.WriteFile(ManagedMCPPaths[0], []byte("{}"), 0o644)
	if cfg := w.LoadMCP(); cfg.Managed != ManagedMCPPaths[0] {
		t.Fatalf("managed not seen: %+v", cfg)
	}
	if p, _, err := w.MCPConfigFileFor("p1"); p != "" || err != nil {
		t.Fatalf("a managed-mcp.json must stop every flag: %q %v", p, err)
	}
}

func TestChangeMCP(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	err := w.ChangeMCP(func(d *MCPDoc) error {
		if !d.Remove("fs") || d.Remove("nope") {
			t.Error("remove")
		}
		return d.Put("new", MCPEntry{Projects: map[string]bool{"p1": true}, Server: json.RawMessage(`{ "command" : "y" }`)})
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := w.LoadMCP()
	if len(cfg.Servers) != 2 || cfg.Servers[0].Name != "gh" || cfg.Servers[1].Name != "new" || string(cfg.Servers[1].Server) != `{"command":"y"}` {
		t.Fatalf("%+v", cfg.Servers)
	}
	if fi, _ := os.Stat(w.MCPPath()); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", fi.Mode().Perm())
	}
	if err := w.ChangeMCP(func(d *MCPDoc) error { return d.Put("x", MCPEntry{Server: json.RawMessage(`{"args":[]}`)}) }); err == nil {
		t.Fatal("a bad definition must be refused")
	}
}

func TestChangeMCPLeavesARefusedFileAlone(t *testing.T) {
	w := mcpHome(t, "{damaged", 0o600)
	err := w.ChangeMCP(func(d *MCPDoc) error { return d.Put("x", MCPEntry{Server: json.RawMessage(`{"command":"y"}`)}) })
	if err == nil || !strings.Contains(err.Error(), "fix it first") {
		t.Fatalf("err %v", err)
	}
	if data, _ := os.ReadFile(w.MCPPath()); string(data) != "{damaged" {
		t.Fatalf("file changed: %s", data)
	}
	if w.MCPRefused() == "" {
		t.Fatal("MCPRefused must name the problem")
	}
}

func TestPruneMCPFiles(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	current, _, _ := w.MCPConfigFileFor("")
	old := func(name string) string {
		p := filepath.Join(w.MCPDir(), name)
		_ = os.WriteFile(p, []byte("{}"), 0o600)
		then := time.Now().Add(-time.Hour)
		_ = os.Chtimes(p, then, then)
		return p
	}
	stale, used := old("aaaa.json"), old("bbbb.json")
	fresh := filepath.Join(w.MCPDir(), "cccc.json")
	_ = os.WriteFile(fresh, []byte("{}"), 0o600)
	then := time.Now().Add(-time.Hour)
	_ = os.Chtimes(current, then, then)
	n := w.PruneMCPFiles(func(p string) bool { return p == used }, time.Now())
	if n != 1 {
		t.Fatalf("removed %d, want 1", n)
	}
	for p, want := range map[string]bool{stale: false, used: true, fresh: true, current: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s kept=%v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}

// Place changes where a server is on and nothing else; it goes through Put,
// so the definition is kept exactly as it was kept.
func TestMCPDocPlaceKeepsTheDefinition(t *testing.T) {
	w := Open(t.TempDir())
	given := json.RawMessage(`{"command": "srv", "args": ["--x"], "cwd": "/tmp", "env": {"K": "v"}}`)
	if err := w.ChangeMCP(func(d *MCPDoc) error { return d.Put("s", MCPEntry{All: true, Server: given}) }); err != nil {
		t.Fatal(err)
	}
	before := w.LoadMCP().Servers[0]
	place := func(e *MCPEntry) error { e.All, e.Projects = false, map[string]bool{"p1": true}; return nil }
	if err := w.ChangeMCP(func(d *MCPDoc) error { return d.ChangeEntry("s", place) }); err != nil {
		t.Fatal(err)
	}
	after := w.LoadMCP().Servers[0]
	if after.All || !after.Projects["p1"] || string(after.Server) != string(before.Server) || strings.Join(after.Def.LeftOut, ",") != "cwd" {
		t.Fatalf("before %+v\nafter %+v", before.MCPEntry, after.MCPEntry)
	}
	if err := w.ChangeMCP(func(d *MCPDoc) error { return d.ChangeEntry("none", place) }); err == nil {
		t.Fatal("placed a server that is not there")
	}
}

// Off keeps where a server goes, exceptions included, and on puts it back
// exactly there; an agent gets nothing while it is off.
func TestMCPOffKeepsThePlace(t *testing.T) {
	w := Open(t.TempDir())
	given := json.RawMessage(`{"command": "srv"}`)
	if err := w.ChangeMCP(func(d *MCPDoc) error {
		return d.Put("s", MCPEntry{All: true, Projects: map[string]bool{"p1": false, "p2": true}, Server: given})
	}); err != nil {
		t.Fatal(err)
	}
	set := func(off bool) {
		t.Helper()
		if err := w.ChangeMCP(func(d *MCPDoc) error {
			return d.ChangeEntry("s", func(e *MCPEntry) error { e.Off = off; return nil })
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(true)
	cfg := w.LoadMCP()
	if len(cfg.Servers) != 1 || len(cfg.For("p2")) != 0 || len(cfg.For("")) != 0 {
		t.Fatalf("off still passes it: %+v", cfg.Servers)
	}
	set(false)
	e := w.LoadMCP().Servers[0].MCPEntry
	if !e.All || e.Off || e.Projects["p1"] || !e.Projects["p2"] || len(e.Projects) != 2 {
		t.Fatalf("not back where it was: %+v", e)
	}
	if err := w.ChangeMCP(func(d *MCPDoc) error {
		return d.ChangeEntry("s", func(e *MCPEntry) error { return errors.New("changed meanwhile") })
	}); err == nil || !strings.Contains(err.Error(), "changed meanwhile") {
		t.Fatalf("a refusal went through: %v", err)
	}
}

// A field left out inside oauth is kept, so the list names it as the y/n did.
func TestALeftOutOAuthFieldIsKeptForTheList(t *testing.T) {
	w := Open(t.TempDir())
	given := json.RawMessage(`{"type": "http", "url": "https://h.example", "oauth": {"clientId": "c", "extra": {"a": 1}}}`)
	if err := w.ChangeMCP(func(d *MCPDoc) error { return d.Put("r", MCPEntry{Server: given}) }); err != nil {
		t.Fatal(err)
	}
	cfg := w.LoadMCP()
	if len(cfg.Servers) != 1 || strings.Join(cfg.Servers[0].Def.LeftOut, ",") != "oauth.extra" {
		t.Fatalf("%+v %v", cfg.Servers, cfg.Problems)
	}
	_, data, ok := mcpContent(cfg.Servers)
	if !ok {
		t.Fatal("no content")
	}
	if strings.Contains(string(data), "extra") {
		t.Fatalf("Claude is handed the left-out field: %s", data)
	}
}

// everyKind is an mcp.json with one entry of every kind Arbor meets: one in
// use, one off with its place, one left out for its definition, one whose
// name Arbor can't keep, one with a field Arbor does not know, one with a
// field given twice, one that is not even an object; and a top-level field
// of someone else's.
const everyKind = `{"version": 1, "comment": {"kept": true}, "servers": {
  "plain": {"all": true, "server": {"command": "plain-mcp"}},
  "offone": {"off": true, "projects": {"p1": true, "p2": false}, "server": {"command": "off-mcp"}},
  "leftout": {"all": true, "server": {"command": "x", "timeout": "soon"}},
  "Bad.Name": {"all": true, "server": {"command": "x"}},
  "unknown": {"all": true, "note": "mine", "server": {"command": "x"}},
  "twice": {"all": true, "all": false, "server": {"command": "x"}},
  "weird": 42}}`

// entriesOf reads mcp.json's servers as written, each entry as its JSON.
func entriesOf(t *testing.T, w *Workspace) (map[string]json.RawMessage, json.RawMessage) {
	t.Helper()
	data, err := os.ReadFile(w.MCPPath())
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatal(err)
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(top["servers"], &servers); err != nil {
		t.Fatal(err)
	}
	return servers, top["comment"]
}

// Every kind of change, made against a file with every kind of entry,
// leaves each entry it was not aimed at exactly as it was, and the file's
// own other fields too. A removal writes a line to Arbor's log.
func TestAChangeToOneEntryLeavesEveryOtherAsItWas(t *testing.T) {
	given := json.RawMessage(`{"command": "new-mcp"}`)
	changes := []struct {
		name   string
		target string // the entry it is aimed at
		change func(d *MCPDoc) error
	}{
		{"off", "plain", func(d *MCPDoc) error {
			return d.ChangeEntry("plain", func(e *MCPEntry) error { e.Off = true; return nil })
		}},
		{"on", "offone", func(d *MCPDoc) error {
			return d.ChangeEntry("offone", func(e *MCPEntry) error { e.Off = false; return nil })
		}},
		{"place", "plain", func(d *MCPDoc) error {
			return d.ChangeEntry("plain", func(e *MCPEntry) error { e.All, e.Projects = false, map[string]bool{"p1": true}; return nil })
		}},
		{"take over", "newone", func(d *MCPDoc) error { return d.Put("newone", MCPEntry{Off: true, All: true, Server: given}) }},
		{"replace", "plain", func(d *MCPDoc) error { return d.Put("plain", MCPEntry{All: true, Server: given}) }},
		{"replace a left-out one", "leftout", func(d *MCPDoc) error { return d.Put("leftout", MCPEntry{All: true, Server: given}) }},
		{"remove", "plain", func(d *MCPDoc) error { d.By = "a test"; d.Remove("plain"); return nil }},
		{"remove a left-out one", "unknown", func(d *MCPDoc) error { d.By = "a test"; d.Remove("unknown"); return nil }},
	}
	for _, c := range changes {
		t.Run(c.name, func(t *testing.T) {
			w := Open(t.TempDir())
			if err := os.MkdirAll(filepath.Dir(w.MCPPath()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(w.MCPPath(), []byte(everyKind), 0o600); err != nil {
				t.Fatal(err)
			}
			before, comment := entriesOf(t, w)
			if err := w.ChangeMCP(c.change); err != nil {
				t.Fatal(err)
			}
			after, commentAfter := entriesOf(t, w)
			for name, was := range before {
				if name == c.target {
					continue
				}
				now, ok := after[name]
				if !ok || !sameJSON(was, now) {
					t.Errorf("%s: %s became %s (there: %v)", c.name, was, now, ok)
				}
			}
			if !sameJSON(comment, commentAfter) {
				t.Errorf("the file's own field became %s", commentAfter)
			}
			if strings.HasPrefix(c.name, "remove") {
				log, _ := os.ReadFile(filepath.Join(w.logDir(), w.now().Format(DayLayout)+".md"))
				if !strings.Contains(string(log), "MCP: removed the server "+c.target+" from Arbor's list (a test)") {
					t.Errorf("no log line for the removal: %q", log)
				}
			}
		})
	}
}

// A change that would drop, alter or add an entry it was not asked to is
// refused, says so, and is logged; so is a file that names a server twice,
// and one changed by another program while Arbor was changing it.
func TestAWriteThatDropsAnotherEntryIsRefused(t *testing.T) {
	refusals := []struct {
		name, file, want string
		change           func(w *Workspace, d *MCPDoc) error
	}{
		{"drop", everyKind, "would drop the server weird", func(_ *Workspace, d *MCPDoc) error {
			delete(d.Servers, "weird")
			return d.ChangeEntry("plain", func(e *MCPEntry) error { e.Off = true; return nil })
		}},
		{"alter", everyKind, "would change the server twice", func(_ *Workspace, d *MCPDoc) error {
			d.Servers["twice"] = json.RawMessage(`{"all": true}`)
			return nil
		}},
		{"add", everyKind, "would add the server sneaky", func(_ *Workspace, d *MCPDoc) error {
			d.Servers["sneaky"] = json.RawMessage(`{"all": true, "server": {"command": "x"}}`)
			return nil
		}},
		{"a name twice", `{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "a": {"all": true, "server": {"command": "y"}}}}`, "gives \"a\" twice", func(_ *Workspace, d *MCPDoc) error {
			return d.Put("b", MCPEntry{All: true, Server: json.RawMessage(`{"command": "z"}`)})
		}},
		{"changed meanwhile", everyKind, "changed while Arbor was changing it", func(w *Workspace, d *MCPDoc) error {
			if err := os.WriteFile(w.MCPPath(), []byte(`{"version": 1, "servers": {"probe": {"all": true, "server": {"command": "p"}}}}`), 0o600); err != nil {
				return err
			}
			return d.ChangeEntry("plain", func(e *MCPEntry) error { e.Off = true; return nil })
		}},
	}
	for _, c := range refusals {
		t.Run(c.name, func(t *testing.T) {
			w := Open(t.TempDir())
			if err := os.MkdirAll(filepath.Dir(w.MCPPath()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(w.MCPPath(), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			was, _ := os.ReadFile(w.MCPPath())
			err := w.ChangeMCP(func(d *MCPDoc) error { d.By = "a test"; return c.change(w, d) })
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("not refused: %v", err)
			}
			if now, _ := os.ReadFile(w.MCPPath()); c.name != "changed meanwhile" && string(now) != string(was) {
				t.Fatalf("written anyway:\n%s", now)
			}
			if c.name == "drop" {
				log, _ := os.ReadFile(filepath.Join(w.logDir(), w.now().Format(DayLayout)+".md"))
				if !strings.Contains(string(log), "MCP: refused a change to mcp.json (a test): it would drop the server weird") {
					t.Errorf("not logged: %q", log)
				}
			}
		})
	}
}

// A name given twice is said when the list is read, and no change is
// written until one copy is removed; "servers" given twice too. A removal
// logs a name Arbor can't keep quoted, so an odd character stays out of the
// log as it is.
func TestANameGivenTwiceIsSaidAndBlocksWrites(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "a": {"all": true, "server": {"command": "y"}}}}`, `gives "a" twice`},
		{`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}}, "servers": {"b": {"all": true, "server": {"command": "y"}}}}`, `gives "servers" twice`},
	} {
		w := Open(t.TempDir())
		if err := os.MkdirAll(filepath.Dir(w.MCPPath()), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(w.MCPPath(), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := w.LoadMCP().Twice; !strings.Contains(got, c.want) || !strings.Contains(got, "until one copy is removed") {
			t.Errorf("not said: %q", got)
		}
		err := w.ChangeMCP(func(d *MCPDoc) error { d.Remove("a"); return nil })
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("written: %v", err)
		}
	}

	w := Open(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(w.MCPPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	odd := "bad\x1b[31m"
	data, _ := json.Marshal(map[string]any{"version": 1, "servers": map[string]any{odd: map[string]any{"all": true}}})
	if err := os.WriteFile(w.MCPPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.ChangeMCP(func(d *MCPDoc) error { d.By = "a test"; d.Remove(odd); return nil }); err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(filepath.Join(w.logDir(), w.now().Format(DayLayout)+".md"))
	if strings.Contains(string(log), "\x1b") || !strings.Contains(string(log), `removed the server "bad\x1b[31m"`) {
		t.Errorf("the log line: %q", log)
	}
}
