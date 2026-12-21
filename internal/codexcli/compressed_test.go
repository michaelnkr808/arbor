package codexcli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	compressedID  = "01a0b84d-2b71-73c0-a6c8-d06df11378d4"
	compressedDir = "/work/tree"
	compressedLn  = `{"type":"session_meta","payload":{"id":"` + compressedID + `","cwd":"` + compressedDir + `","originator":"codex-tui","source":"cli","timestamp":"2026-09-18T23:14:20.000Z"}}` + "\n" + `{"type":"event_msg"}` + "\n"
)

func writeCompressed(t *testing.T, home string) string {
	t.Helper()
	day := filepath.Join(home, "sessions", "2026", "09", "18")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(day, "rollout-2026-09-18T23-14-20-"+compressedID+".jsonl.zst")
	if err := os.WriteFile(path, enc.EncodeAll([]byte(compressedLn), nil), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCompressedThreadIsRead(t *testing.T) {
	home := t.TempDir()
	path := writeCompressed(t, home)
	th := ReadThread(path)
	if th.ID != compressedID || !th.In(compressedDir) || th.Path != path {
		t.Fatalf("thread = %+v", th)
	}
	if at, ok := th.Started(); !ok || at.Year() != 2026 {
		t.Fatalf("started = %v %v", at, ok)
	}
}

func TestCompressedThreadIsFoundByName(t *testing.T) {
	home := t.TempDir()
	path := writeCompressed(t, home)
	th, ok := threadOf(home, compressedID, time.Time{}, time.Now())
	if !ok || th.Path != path {
		t.Fatalf("threadOf = %+v %v", th, ok)
	}
	if got := StandingOf(home, compressedID, compressedDir, time.Time{}); got != Alone {
		t.Fatalf("standing = %v", got)
	}
	if got := StandingOf(home, compressedID, "/elsewhere", time.Time{}); got != Missing {
		t.Fatalf("other folder standing = %v", got)
	}
}

func TestCompressedFileIDAndPlainPreferred(t *testing.T) {
	name := "rollout-2026-09-18T23-14-20-" + compressedID + ".jsonl.zst"
	if got := nameID(name); got != compressedID {
		t.Fatalf("fileID = %q", got)
	}
	if got := nameID("rollout-2026-09-18T23-14-20-" + compressedID + "_x.jsonl.zst"); got != compressedID {
		t.Fatalf("rewound fileID = %q", got)
	}
	home := t.TempDir()
	zst := writeCompressed(t, home)
	plain := filepath.Join(filepath.Dir(zst), "rollout-2026-09-18T23-14-20-"+compressedID+".jsonl")
	if err := os.WriteFile(plain, []byte(compressedLn), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := findThreadFile(home, compressedID, ""); got != plain {
		t.Fatalf("found %q, want the plain file", got)
	}
}

func TestThreadFileSkipsCompressed(t *testing.T) {
	home := t.TempDir()
	writeCompressed(t, home)
	if got := ThreadFile(home, compressedID, compressedDir); got != "" {
		t.Fatalf("ThreadFile = %q", got)
	}
}
