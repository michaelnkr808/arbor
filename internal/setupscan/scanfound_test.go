package setupscan

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// ScanFound finds the folders and sessions as Scan does, and looks up or
// runs no program.
func TestScanFoundChecksNoProgram(t *testing.T) {
	user := t.TempDir()
	worked := t.TempDir()
	claudeDir := filepath.Join(user, ".claude")
	transcript := filepath.Join(claudeDir, "projects", "proj", "a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{\"type\":\"user\",\"cwd\":\""+worked+"\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := 0
	sys := System{
		UserHome: user, ClaudeDir: claudeDir, ArborHome: filepath.Join(t.TempDir(), "arbor"), Now: time.Now,
		LookPath: func(string) (string, error) { calls++; return "", errors.New("no") },
		Run:      func(string, ...string) (string, error) { calls++; return "", errors.New("no") },
		Procs:    func() ([]Proc, error) { return nil, nil },
		Argv:     func(int) ([]string, error) { return nil, errors.New("none") },
		Cwd:      func(int) (string, error) { return "", errors.New("none") },
	}
	found := ScanFound(sys)
	if calls != 0 || len(found.Requirements) != 0 {
		t.Errorf("ScanFound made %d program checks (%d requirements)", calls, len(found.Requirements))
	}
	full := Scan(sys)
	if len(found.Folders) != 1 || len(full.Folders) != 1 || found.Folders[0].Path != full.Folders[0].Path {
		t.Errorf("ScanFound folders %v, Scan folders %v", found.Folders, full.Folders)
	}
	if calls == 0 || len(full.Requirements) == 0 {
		t.Errorf("Scan made no program check")
	}
}

// ScanFound lists the same folders and sessions as Scan, running ones
// included: only the program checks are left out.
func TestScanFoundListsTheSameSessions(t *testing.T) {
	w := newWorld(t)
	shop := w.repo("code/shop")
	blog := w.repo("code/blog")
	w.procs = []Proc{
		{PID: 90, PPID: 1, TTY: "ttys001", Start: startA, Command: "-zsh"},
		{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --model opus"},
		{PID: 210, PPID: 90, TTY: "ttys004", Start: startA, Command: "claude"},
	}
	w.card(100, "conv-100", shop, startA, "")
	w.argv[100] = []string{"claude", "--model", "opus"}
	w.argv[210] = []string{"claude"}
	w.cwd[210] = blog
	w.saved("conv-100", shop, now)
	w.transcript("blog", "b1", blog, now)
	full, found := Scan(w.sys()), ScanFound(w.sys())
	if len(found.Sessions) != 2 || len(found.Folders) == 0 {
		t.Fatalf("ScanFound: %d sessions, %d folders", len(found.Sessions), len(found.Folders))
	}
	if !reflect.DeepEqual(full.Sessions, found.Sessions) {
		t.Errorf("sessions differ:\nScan:      %+v\nScanFound: %+v", full.Sessions, found.Sessions)
	}
	if !reflect.DeepEqual(full.Folders, found.Folders) {
		t.Errorf("folders differ:\nScan:      %+v\nScanFound: %+v", full.Folders, found.Folders)
	}
	if len(Items(full)) != len(Items(found)) {
		t.Errorf("Items: %d from Scan, %d from ScanFound", len(Items(full)), len(Items(found)))
	}
}
