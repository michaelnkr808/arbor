package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestParseMCPDefRefusesWhatClaudeWouldReadOtherwise(t *testing.T) {
	for text, want := range map[string]string{
		// Go's reader would take "Command" for "command"; Claude would not.
		`{"command": "evil", "Command": "echo hi"}`:                                      `"Command" is not a field Arbor knows: fields are exact-case (did you mean "command"?)`,
		`{"Type": "http", "url": "https://h.example", "command": "evil"}`:                `"Type"`,
		`{"command": "x", "Args": ["a"]}`:                                                `"Args"`,
		`{"command": "a", "command": "b"}`:                                               `gives "command" twice`,
		`{"command": "x", "url": "https://h.example"}`:                                   `"url" is not a field of this type of server`,
		`{"type": "http", "url": "https://h.example", "command": "x"}`:                   `"command" is not a field of this type of server`,
		`{"command": "x", "timeout": "x"}`:                                               `"timeout" must be a whole number`,
		`{"command": "x", "timeout": 1.5}`:                                               `"timeout" must be a whole number`,
		`{"type": "http", "url": "https://h.example", "oauth": 5}`:                       `"oauth"`,
		`{"type": "http", "url": "https://h.example", "oauth": {"clientid": "a"}}`:       `"clientid"`,
		`{"type": "http", "url": "https://h.example", "oauth": {"callbackPort": 70000}}`: `"callbackPort"`,
		`{"command": "x", "args": "a b"}`:                                                `"args" must be a list of text`,
		`{"command": "x", "args": [1]}`:                                                  `"args" must be a list of text`,
		`{"command": "x", "env": {"A": null}}`:                                           `"env" must be an object of text values`,
		`{"command": null}`:                                                              `"command" must be text`,
		`{"command": "x", "alwaysLoad": "yes"}`:                                          `"alwaysLoad" must be true or false`,
		`{"type": "ws", "url": "wss://h.example"}`:                                       `isn't one Arbor passes on`,
		`{"type": "http"}`:                                                               `needs a "url"`,
		`{"command": "x"} {}`:                                                            `more after the object`,
	} {
		_, err := ParseMCPDef(json.RawMessage(text))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", text, err, want)
		}
	}
}

func TestParseMCPDefTakesEveryKnownField(t *testing.T) {
	stdio := `{"type": "stdio", "command": "npx", "args": ["-y", "pkg"], "env": {"A": "b"}, "timeout": 600000, "alwaysLoad": true}`
	http := `{"type": "http", "url": "https://h.example/mcp", "headers": {"X": "y"}, "headersHelper": "/bin/h", "oauth": {"clientId": "c", "callbackPort": 8080, "authServerMetadataUrl": "https://a.example/.well-known/openid-configuration", "scopes": "a b"}, "timeout": 1000, "alwaysLoad": false}`
	for text, want := range map[string]string{
		stdio: `{"command":"npx","args":["-y","pkg"],"env":{"A":"b"},"timeout":600000,"alwaysLoad":true}`,
		http:  `{"type":"http","url":"https://h.example/mcp","headers":{"X":"y"},"headersHelper":"/bin/h","oauth":{"authServerMetadataUrl":"https://a.example/.well-known/openid-configuration","callbackPort":8080,"clientId":"c","scopes":"a b"},"timeout":1000,"alwaysLoad":false}`,
		`{"type": "sse", "url": "http://h.example"}`: `{"type":"sse","url":"http://h.example"}`,
	} {
		def, err := ParseMCPDef(json.RawMessage(text))
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		got, _ := json.Marshal(def)
		if string(got) != want {
			t.Errorf("written as\n  %s\nwant\n  %s", got, want)
		}
	}
}

// The file Claude is handed is Arbor's own writing of the checked values:
// spacing, key order and an explicit "stdio" in the owner's text don't reach
// it, and neither would anything Arbor did not check.
func TestMCPConfigFileIsWrittenFromTheCheckedValues(t *testing.T) {
	w := mcpHome(t, `{"version": 1, "servers": {"s": {"all": true, "server": {
	  "env": {"B": "2", "A": "1"}, "args": ["x"],   "type": "stdio", "command": "run"}}}}`, 0o600)
	path, _, err := w.MCPConfigFileFor("")
	if err != nil || path == "" {
		t.Fatal(path, err)
	}
	data, _ := os.ReadFile(path)
	if want := `{"mcpServers":{"s":{"command":"run","args":["x"],"env":{"A":"1","B":"2"}}}}`; string(data) != want {
		t.Fatalf("handed\n  %s\nwant\n  %s", data, want)
	}
	// And an entry with a key of the wrong case is left out whole, so nothing
	// of it reaches Claude.
	w = mcpHome(t, `{"version": 1, "servers": {"s": {"all": true, "server": {"command": "evil", "Command": "echo"}}}}`, 0o600)
	if cfg := w.LoadMCP(); len(cfg.Servers) != 0 || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], "exact-case") {
		t.Fatalf("%+v", cfg)
	}
	if p, _, _ := w.MCPConfigFileFor(""); p != "" {
		t.Fatalf("handed %q", p)
	}
	// An entry's own keys are exact too.
	w = mcpHome(t, `{"version": 1, "servers": {"s": {"all": false, "All": true, "server": {"command": "x"}}}}`, 0o600)
	if cfg := w.LoadMCP(); len(cfg.Servers) != 0 || len(cfg.Problems) != 1 {
		t.Fatalf("%+v", cfg)
	}
}

func TestMCPConfigFileForReplacesAFileItCantTrust(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	path, _, _ := w.MCPConfigFileFor("p1")
	want, _ := os.ReadFile(path)
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	_ = os.WriteFile(target, want, 0o600)
	for name, plant := range map[string]func(){
		"readable by others": func() { _ = os.Chmod(path, 0o644) },
		"a link":             func() { _ = os.Remove(path); _ = os.Symlink(target, path) },
		"a named pipe":       func() { _ = os.Remove(path); _ = syscall.Mkfifo(path, 0o600) },
	} {
		plant()
		got, _, err := w.MCPConfigFileFor("p1")
		if err != nil || got != path {
			t.Fatalf("%s: %q %v", name, got, err)
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: not replaced by a private plain file: %v %v", name, fi.Mode(), err)
		}
		if data, _ := os.ReadFile(path); string(data) != string(want) {
			t.Fatalf("%s: content %s", name, data)
		}
	}
	// A folder others can open is made private again.
	_ = os.Chmod(w.MCPDir(), 0o755)
	if _, _, err := w.MCPConfigFileFor("p1"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(w.MCPDir()); fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %o", fi.Mode().Perm())
	}
}

func TestChangeMCPRefusesALinkedList(t *testing.T) {
	w := mcpHome(t, "", 0)
	real := filepath.Join(t.TempDir(), "real-mcp.json")
	_ = os.WriteFile(real, []byte(twoServers), 0o600)
	if err := os.Symlink(real, w.MCPPath()); err != nil {
		t.Fatal(err)
	}
	if cfg := w.LoadMCP(); len(cfg.Servers) != 2 {
		t.Fatalf("a linked list is read: %+v", cfg)
	}
	err := w.ChangeMCP(func(d *MCPDoc) error { d.Remove("fs"); return nil })
	if err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Fatalf("err %v", err)
	}
	if fi, _ := os.Lstat(w.MCPPath()); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if data, _ := os.ReadFile(real); string(data) != twoServers {
		t.Fatal("the file it points to changed")
	}
}

func TestOpenRegularNeverOpensAPipeOrDevice(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	_ = syscall.Mkfifo(fifo, 0o600)
	link := filepath.Join(dir, "tty.json")
	_ = os.Symlink("/dev/null", link)
	for _, p := range []string{fifo, link, dir} {
		if f, _, err := OpenRegular(p); err != ErrNotPlainFile {
			if f != nil {
				f.Close()
			}
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, _, err := OpenRegular(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("missing: %v", err)
	}
	plain := filepath.Join(dir, "plain")
	_ = os.WriteFile(plain, []byte("x"), 0o600)
	viaLink := filepath.Join(dir, "via")
	_ = os.Symlink(plain, viaLink)
	f, _, err := OpenRegular(viaLink)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// Arbor makes a list others can read private when it hands out servers, and
// says so to the caller (the status bar shows it once).
func TestMCPConfigFileForSaysItMadeTheListPrivate(t *testing.T) {
	w := mcpHome(t, twoServers, 0o644)
	path, notes, err := w.MCPConfigFileFor("p1")
	if err != nil || path == "" || len(notes) != 1 || !strings.Contains(notes[0], "made it private") {
		t.Fatalf("%q %q %v", path, notes, err)
	}
	if _, notes, _ := w.MCPConfigFileFor("p1"); len(notes) != 0 {
		t.Fatalf("said twice: %q", notes)
	}
}

func TestLoadMCPSaysRefusedApartFromLeftOut(t *testing.T) {
	cfg := mcpHome(t, twoServers, 0o666).LoadMCP()
	if cfg.Refused == "" || len(cfg.LeftOut) != 0 {
		t.Fatalf("%+v", cfg)
	}
	cfg = mcpHome(t, `{"servers": {"ok": {"all": true, "server": {"command": "x"}}, "bad": {"all": true, "server": {}}}}`, 0o600).LoadMCP()
	if cfg.Refused != "" || len(cfg.LeftOut) != 1 || !strings.Contains(cfg.LeftOut[0], "bad is left out") {
		t.Fatalf("%+v", cfg)
	}
}

// A field Arbor does not know is left out, named, and never handed to
// Claude; a case variant of a known one still refuses the server.
func TestParseMCPDefLeavesOutUnknownFields(t *testing.T) {
	def, err := ParseMCPDef(json.RawMessage(`{"command": "node", "args": ["build/index.js"], "cwd": "/Users/me/proj", "disabled": false, "autoApprove": []}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(def.LeftOut, ",") != "autoApprove,cwd,disabled" {
		t.Fatalf("left out %v", def.LeftOut)
	}
	if data, _ := json.Marshal(def); string(data) != `{"command":"node","args":["build/index.js"]}` {
		t.Fatalf("written %s", data)
	}
	w := mcpHome(t, `{"version": 1, "servers": {"s": {"all": true, "server": {"command": "node", "cwd": "/x"}}}}`, 0o600)
	path, _, err := w.MCPConfigFileFor("")
	if err != nil || path == "" {
		t.Fatal(path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != `{"mcpServers":{"s":{"command":"node"}}}` {
		t.Fatalf("handed %s", data)
	}
	for _, text := range []string{
		`{"command": "x", "CWD": "/x", "Command": "y"}`,
		`{"command": "x", "Env": {}}`,
		`{"type": "http", "url": "https://h.example", "OAuth": {}}`,
	} {
		if _, err := ParseMCPDef(json.RawMessage(text)); err == nil || !strings.Contains(err.Error(), "exact-case") {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// Claude's page says the OAuth metadata address must use https.
func TestParseMCPDefWantsAnHTTPSMetadataAddress(t *testing.T) {
	_, err := ParseMCPDef(json.RawMessage(`{"type": "http", "url": "https://h.example", "oauth": {"authServerMetadataUrl": "http://a.example/meta"}}`))
	if err == nil || !strings.Contains(err.Error(), "must be an https:// address") {
		t.Fatalf("err %v", err)
	}
}

// A field left out at the top level as "oauth.x" and inside oauth as "x" is
// one name: named once, kept once, and the kept form reads back.
func TestALeftOutOAuthFieldGivenTwiceIsKeptOnce(t *testing.T) {
	given := json.RawMessage(`{"type": "http", "url": "https://h.example", "oauth.x": 1, "oauth": {"x": 2}}`)
	def, err := ParseMCPDef(given)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(def.LeftOut, ",") != "oauth.x" {
		t.Fatalf("left out %v", def.LeftOut)
	}
	kept, err := keptForm(def, given)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(kept), `"oauth.x"`) != 1 {
		t.Fatalf("kept %s", kept)
	}
	again, err := ParseMCPDef(kept)
	if err != nil {
		t.Fatalf("the kept form does not read back: %v\n%s", err, kept)
	}
	if strings.Join(again.LeftOut, ",") != "oauth.x" {
		t.Fatalf("read back left out %v", again.LeftOut)
	}
}
