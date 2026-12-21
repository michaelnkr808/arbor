package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hooksHome is an Arbor home with hooks.json holding text at mode perm.
func hooksHome(t *testing.T, text string, perm os.FileMode) *Workspace {
	t.Helper()
	w := Open(t.TempDir())
	p := w.HooksPath()
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, perm); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestNoHooksFileIsNoHooksAndNothingWritten(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	cfg := w.LoadHooks()
	if cfg.Exists || cfg.Any() || len(cfg.Problems) != 0 || cfg.Path != filepath.Join(home, "hooks.json") {
		t.Errorf("cfg = %+v", cfg)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("LoadHooks wrote into the home: %v", entries)
	}
}

func TestHooksFileIsRead(t *testing.T) {
	w := hooksHome(t, `{"needs_you": ["/bin/echo", "a b"], "blocked": ["/usr/bin/true"]}`, 0o600)
	cfg := w.LoadHooks()
	want := map[string][]string{"needs_you": {"/bin/echo", "a b"}, "blocked": {"/usr/bin/true"}}
	if !cfg.Exists || !reflect.DeepEqual(cfg.Hooks, want) || len(cfg.Problems) != 0 || !cfg.Has("blocked") || cfg.Has("finished") {
		t.Errorf("cfg = %+v", cfg)
	}
}

// Each way the file could be someone else's refuses the whole file, says why,
// and runs nothing.
func TestAHooksFileOthersCouldWriteIsRefused(t *testing.T) {
	const text = `{"needs_you": ["/bin/echo"]}`
	for name, c := range map[string]struct {
		perm  os.FileMode
		other bool
		want  string
	}{
		"group-writable": {perm: 0o620, want: "changed by others"},
		"world-writable": {perm: 0o602, want: "changed by others"},
		"someone else's": {perm: 0o600, other: true, want: "not your own file"},
	} {
		t.Run(name, func(t *testing.T) {
			w := hooksHome(t, text, c.perm)
			if c.other {
				was := currentUser
				currentUser = func() uint32 { return was() + 1 }
				defer func() { currentUser = was }()
			}
			cfg := w.LoadHooks()
			if cfg.Any() || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], c.want) {
				t.Errorf("cfg = %+v", cfg)
			}
		})
	}
	// Readable by others is fine: only writing matters.
	if cfg := hooksHome(t, text, 0o644).LoadHooks(); !cfg.Any() || len(cfg.Problems) != 0 {
		t.Errorf("a 0644 file: %+v", cfg)
	}
}

func TestADamagedHooksFileIsRefused(t *testing.T) {
	for _, text := range []string{`{"needs_you": `, `null`, `[]`} {
		cfg := hooksHome(t, text, 0o600).LoadHooks()
		if cfg.Any() || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], "damaged") {
			t.Errorf("%q: cfg = %+v", text, cfg)
		}
	}
}

// A bad entry is reported and left out; the good ones still run. An event
// word Arbor does not know is reported, never silently ignored.
func TestBadEntriesAreReportedOneByOne(t *testing.T) {
	w := hooksHome(t, `{"needs_you": ["/bin/echo"], "quiet": ["/bin/echo"], "finished": ["echo"], "blocked": [], "failed": "x", "exploded": ["/bin/echo"]}`, 0o600)
	cfg := w.LoadHooks()
	if !reflect.DeepEqual(cfg.Hooks, map[string][]string{"needs_you": {"/bin/echo"}}) {
		t.Errorf("hooks = %v", cfg.Hooks)
	}
	all := strings.Join(cfg.Problems, "\n")
	for _, want := range []string{`event Arbor does not know: "quiet"`, `event Arbor does not know: "exploded"`, "finished must be a full path", "blocked must be a list", "failed must be a list"} {
		if !strings.Contains(all, want) {
			t.Errorf("problems lack %q:\n%s", want, all)
		}
	}
}

// hooks.json must be a plain file: a folder or a named pipe there is refused
// (and the pipe does not hang the read).
func TestAHooksFileThatIsNotAPlainFileIsRefused(t *testing.T) {
	for name, mk := range map[string]func(string) error{
		"folder":     func(p string) error { return os.Mkdir(p, 0o700) },
		"named pipe": func(p string) error { return syscall.Mkfifo(p, 0o600) },
	} {
		w := Open(t.TempDir())
		if err := mk(w.HooksPath()); err != nil {
			t.Fatal(err)
		}
		done := make(chan HookConfig, 1)
		go func() { done <- w.LoadHooks() }()
		select {
		case cfg := <-done:
			if cfg.Any() || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], "not a plain file") {
				t.Errorf("%s: cfg = %+v", name, cfg)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: LoadHooks hung", name)
		}
	}
}

// A symlinked hooks.json is judged by the file it points to.
func TestASymlinkedHooksFileIsJudgedByItsTarget(t *testing.T) {
	for perm, ok := range map[os.FileMode]bool{0o600: true, 0o666: false} {
		target := filepath.Join(t.TempDir(), "real.json")
		if err := os.WriteFile(target, []byte(`{"needs_you": ["/bin/echo"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(target, perm); err != nil {
			t.Fatal(err)
		}
		w := Open(t.TempDir())
		if err := os.Symlink(target, w.HooksPath()); err != nil {
			t.Fatal(err)
		}
		if cfg := w.LoadHooks(); cfg.Any() != ok {
			t.Errorf("target mode %04o: cfg = %+v", perm, cfg)
		}
	}
}

// A hook's program must be a plain executable file that is the person's (or
// the system's) and that nobody else can change; each problem is reported
// and only that hook is left out.
func TestAHookProgramOthersCouldChangeIsRefused(t *testing.T) {
	dir := t.TempDir()
	prog := func(name string, perm os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, perm); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ path, want string }{
		"missing":        {filepath.Join(dir, "nope"), "does not exist"},
		"folder":         {sub, "is not a plain file"},
		"not executable": {prog("plain", 0o600), "is not executable"},
		"group-writable": {prog("gw", 0o770), "can be changed by others"},
		"world-writable": {prog("ww", 0o707), "can be changed by others"},
		"someone else's": {prog("theirs", 0o700), "is not your own file"},
	}
	was := fileOwner
	defer func() { fileOwner = was }()
	fileOwner = func(fi os.FileInfo) (uint32, bool) {
		if fi.Name() == "theirs" {
			return currentUser() + 1, true
		}
		return was(fi)
	}
	for name, c := range cases {
		good := prog("good-"+strings.ReplaceAll(name, " ", "-"), 0o700)
		b, _ := json.Marshal(map[string][]string{"needs_you": {c.path}, "finished": {good}})
		w := hooksHome(t, string(b), 0o600)
		cfg := w.LoadHooks()
		if cfg.Has("needs_you") || !cfg.Has("finished") || len(cfg.Problems) != 1 || !strings.Contains(cfg.Problems[0], c.want) {
			t.Errorf("%s: cfg = %+v", name, cfg)
		}
	}
	// The system's own programs (root's) are fine.
	if cfg := hooksHome(t, `{"needs_you": ["/bin/echo"]}`, 0o600).LoadHooks(); !cfg.Has("needs_you") {
		t.Errorf("/bin/echo: %+v", cfg)
	}
}

// docs/reference/hooks.md has a table row for every event word.
func TestHooksDocNamesEveryEvent(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference", "hooks.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range HookEvents {
		if !strings.Contains(string(data), "| `"+e+"` |") {
			t.Errorf("hooks.md has no table row for `%s`", e)
		}
	}
}

func TestOneWindowHoldsTheHooksLock(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	la, ok, err := a.HoldHooksLock()
	if err != nil || !ok {
		t.Fatalf("first window: %v %v", ok, err)
	}
	if _, ok, err := b.HoldHooksLock(); err != nil || ok {
		t.Fatalf("second window got the lock too (%v, %v)", ok, err)
	}
	la.Release()
	lb, ok, err := b.HoldHooksLock()
	if err != nil || !ok {
		t.Fatalf("after the first let go: %v %v", ok, err)
	}
	lb.Release()
}
