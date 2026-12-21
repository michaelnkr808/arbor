package mcprun

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func currentHome(t *testing.T, entries map[string]workspace.MCPEntry) string {
	t.Helper()
	home := t.TempDir()
	ws := workspace.Open(home)
	err := ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		for name, e := range entries {
			if err := doc.Put(name, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func serverJSON(t *testing.T, def map[string]any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func runCurrent(home, name, stdin string, env ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Run(Options{
		Home: home, Name: name, Current: true,
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
		Env: append([]string{"PATH=" + os.Getenv("PATH")}, env...),
	})
	return code, out.String(), errOut.String()
}

func TestCurrentListServerRuns(t *testing.T) {
	home := currentHome(t, map[string]workspace.MCPEntry{
		"echo": {All: true, Server: serverJSON(t, selfServer("rpc", map[string]string{"TOKEN": "${MCPRUN_SECRET}"}))},
	})
	code, stdout, stderr := runCurrent(home, "echo", `{"id":3,"method":"initialize"}`+"\n", "MCPRUN_SECRET=abc")
	if code != 0 || !strings.Contains(stdout, `"token":"abc"`) || !strings.Contains(stdout, `"id":3`) {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	rec, ok := Lookup(home, CurrentKey, "echo")
	if !ok || rec.State != StateExit {
		t.Fatalf("record %+v", rec)
	}
}

func TestCurrentListRefusesOffAndUnplacedAndUnknown(t *testing.T) {
	def := serverJSON(t, selfServer("exit7", nil))
	home := currentHome(t, map[string]workspace.MCPEntry{
		"off":      {All: true, Off: true, Server: def},
		"nowhere":  {Server: def},
		"projects": {Projects: map[string]bool{"p1": true}, Server: def},
		"remote":   {All: true, Server: serverJSON(t, map[string]any{"type": "http", "url": "https://example.com/mcp"})},
	})
	for _, name := range []string{"off", "nowhere"} {
		code, _, stderr := runCurrent(home, name, "")
		if code != 1 || stderr == "" {
			t.Fatalf("%s: exit %d, stderr %q", name, code, stderr)
		}
		if rec, _ := Lookup(home, CurrentKey, name); rec.State != StateRefused {
			t.Fatalf("%s: record %+v", name, rec)
		}
	}
	if code, _, stderr := runCurrent(home, "remote", ""); code != 1 || !strings.Contains(stderr, "only stdio") {
		t.Fatalf("remote: exit %d, stderr %q", code, stderr)
	}
	if code, _, _ := runCurrent(home, "missing", ""); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if rec, _ := Lookup(home, CurrentKey, "missing"); rec.State != StateNotFound {
		t.Fatalf("record %+v", rec)
	}
}

func TestCurrentListProjectOnlyServerNeedsTheProjectFolder(t *testing.T) {
	home := t.TempDir()
	ws := workspace.Open(home)
	projDir := filepath.Join(t.TempDir(), "proj")
	otherDir := filepath.Join(t.TempDir(), "other")
	for _, d := range []string{projDir, otherDir} {
		if err := os.MkdirAll(filepath.Join(d, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	proj, err := ws.AddProject(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.AddProject(otherDir); err != nil {
		t.Fatal(err)
	}
	def := serverJSON(t, selfServer("exit7", nil))
	err = ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		return doc.Put("scoped", workspace.MCPEntry{Projects: map[string]bool{proj.ID: true}, Server: def})
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(dir string) (int, string) {
		var out, errOut bytes.Buffer
		code := Run(Options{Home: home, Name: "scoped", Current: true, Dir: dir, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Env: []string{"PATH=" + os.Getenv("PATH")}})
		return code, errOut.String()
	}
	if code, stderr := run(filepath.Join(projDir, "sub")); code != 7 {
		t.Fatalf("inside the project: exit %d, stderr %q", code, stderr)
	}
	for _, dir := range []string{otherDir, "", t.TempDir()} {
		if code, stderr := run(dir); code != 1 || !strings.Contains(stderr, "project") {
			t.Fatalf("dir %q: exit %d, stderr %q", dir, code, stderr)
		}
	}
}

func TestCurrentListAllProjectsServerRunsFromInsideAProject(t *testing.T) {
	home := t.TempDir()
	ws := workspace.Open(home)
	projDir := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.AddProject(projDir); err != nil {
		t.Fatal(err)
	}
	err := ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		return doc.Put("everywhere", workspace.MCPEntry{All: true, Server: serverJSON(t, selfServer("exit7", nil))})
	})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run(Options{Home: home, Name: "everywhere", Current: true, Dir: projDir, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, Env: []string{"PATH=" + os.Getenv("PATH")}})
	if code != 7 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
}

func TestCurrentListMissingFileIsNotFound(t *testing.T) {
	home := t.TempDir()
	if code, _, _ := runCurrent(home, "x", ""); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if rec, _ := Lookup(home, CurrentKey, "x"); rec.State != StateNotFound {
		t.Fatalf("record %+v", rec)
	}
}
