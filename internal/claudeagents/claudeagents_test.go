package claudeagents

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAPipeAndALinkToAPipeAreSkippedWithoutHanging(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.md")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skip("no fifo here:", err)
	}
	if err := os.Symlink(fifo, filepath.Join(dir, "linked-pipe.md")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "ok.md", "---\nname: ok\n---\n")
	done := make(chan []Agent, 1)
	go func() { done <- Load(Folder{Dir: dir}) }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Name != "ok" {
			t.Errorf("got %+v, want only the regular file", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Load hung on a pipe")
	}
}

func write(t *testing.T, dir, file, text string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadReadsUserAndRepoAgentsInOrder(t *testing.T) {
	user, repo := filepath.Join(t.TempDir(), "agents"), filepath.Join(t.TempDir(), "agents")
	write(t, user, "worker.md", "---\nname: worker\ndescription: Does the task\nmodel: sonnet\neffort: high\ntools: Read, Edit\nisolation: worktree\ncolor: blue\n---\nYou are a worker.\n\nDo it well.\n")
	write(t, user, "notes.txt", "not an agent")
	write(t, repo, "helper.md", "---\ndescription: \"Quoted: yes\"\n---\nHelp.\n")
	got := Load(Folder{Dir: user}, Folder{Dir: repo, InRepo: true}, Folder{Dir: filepath.Join(user, "missing")})
	if len(got) != 2 {
		t.Fatalf("agents = %+v", got)
	}
	w, h := got[0], got[1]
	if w.Name != "worker" || w.InRepo || w.Problem != "" || len(w.Fields) != 7 {
		t.Errorf("worker = %+v", w)
	}
	if v, _ := w.Value("tools"); v != "Read, Edit" {
		t.Errorf("tools = %q", v)
	}
	if v, _ := w.Value("color"); v != "blue" { // a key beyond the core ones is kept as written
		t.Errorf("color = %q", v)
	}
	if len(w.Body) != 2 || w.Body[0] != "You are a worker." {
		t.Errorf("body = %q", w.Body)
	}
	if h.Name != "helper" || !h.InRepo { // no name line: the file name stands in
		t.Errorf("helper = %+v", h)
	}
	if v, _ := h.Value("description"); v != "Quoted: yes" {
		t.Errorf("description = %q", v)
	}
}

func TestParseFrontmatterShapes(t *testing.T) {
	text := "---\nname: multi\ndescription: >\n  folded text\n  second line\ntools:\n  - Read\n  - Grep\nnote: 'it''s fine'\nlong: \"line one\n  line two\"\n# a comment\n---\nbody\n"
	fields, body, err := ParseFrontmatter(text)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"name": "multi", "description": "folded text second line", "tools": "Read, Grep",
		"note": "it's fine", "long": "line one line two",
	}
	for _, f := range fields {
		if want[f.Key] != f.Value {
			t.Errorf("%s = %q, want %q", f.Key, f.Value, want[f.Key])
		}
	}
	if len(fields) != len(want) || strings.TrimSpace(body) != "body" {
		t.Errorf("fields = %+v body = %q", fields, body)
	}
}

func TestBadFrontmatterShowsAReasonAndDoesNotStopTheRest(t *testing.T) {
	dir := t.TempDir()
	bad := map[string]string{
		"nohead.md":   "just words",
		"noclose.md":  "---\nname: x\n",
		"notkey.md":   "---\nthis is not yaml\n---\n",
		"tab.md":      "---\nname: x\n\tdescription: y\n---\n",
		"quote.md":    "---\ndescription: \"never closed\n---\n",
		"twice.md":    "---\nname: a\nname: b\n---\n",
		"orphan.md":   "---\n  indented: first\n---\n",
		"emptyhd.md":  "---\n---\nbody",
		"zz-good.md":  "---\nname: ok\n---\nbody",
		"binary.md":   "---\nname: \x00\x01\n---\n",
		"deep.md":     "---\nname: " + strings.Repeat("x", 30000) + "\n---\n",
		"crlf.md":     "---\r\nname: win\r\n---\r\nbody\r\n",
		"flowlist.md": "---\ntools: [Read, Edit]\n---\n",
	}
	for f, text := range bad {
		write(t, dir, f, text)
	}
	got := Load(Folder{Dir: dir})
	if len(got) != len(bad) {
		t.Fatalf("got %d agents, want %d", len(got), len(bad))
	}
	reasons := map[string]string{}
	for _, a := range got {
		reasons[a.File] = a.Problem
	}
	for file, want := range map[string]string{
		"nohead.md": "no --- header", "noclose.md": "closing ---", "notkey.md": "not \"key: value\"",
		"tab.md": "tab", "quote.md": "never closed", "twice.md": "twice", "orphan.md": "no key comes before",
	} {
		if !strings.Contains(reasons[file], want) {
			t.Errorf("%s problem = %q, want it to mention %q", file, reasons[file], want)
		}
	}
	for _, file := range []string{"zz-good.md", "crlf.md", "flowlist.md", "emptyhd.md", "binary.md", "deep.md"} {
		if reasons[file] != "" {
			t.Errorf("%s should read, got problem %q", file, reasons[file])
		}
	}
	for _, a := range got {
		if a.File == "deep.md" {
			if v, _ := a.Value("name"); len(v) > 500 {
				t.Errorf("a huge value was not cut: %d bytes", len(v))
			}
		}
	}
}

func TestReadsAreBounded(t *testing.T) {
	dir := t.TempDir()
	// A header that never closes within the first 64 KB reads as unclosed
	// rather than loading the whole file.
	write(t, dir, "big.md", "---\nname: big\n"+strings.Repeat("a: b\n", 40000))
	got := Load(Folder{Dir: dir})
	if len(got) != 1 || !strings.Contains(got[0].Problem, "closing ---") {
		t.Errorf("got %+v", got)
	}
}

func TestFoldersAreNotAgentsAndSymlinkedFilesAre(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, elsewhere, "real.md", "---\nname: linked\n---\n")
	if err := os.Symlink(filepath.Join(elsewhere, "real.md"), filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	got := Load(Folder{Dir: dir})
	if len(got) != 1 || got[0].Name != "linked" {
		t.Errorf("got %+v", got)
	}
}
