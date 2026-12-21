package agycli

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestOnlyTheConversationTheAgentsOwnProcessHoldsOpenIsLearned(t *testing.T) {
	agy, dir := t.TempDir(), t.TempDir()
	began := time.Now().Add(-time.Hour).Truncate(time.Second)
	after := began.Add(time.Minute)
	conversation(t, agy, idA, after)
	conversation(t, agy, idB, after.Add(time.Minute))
	lastList(t, agy, `{"`+dir+`": "`+idB+`"}`, after.Add(time.Minute))
	own := Proc{PID: 50, PPID: 1, Cwd: dir, Open: []string{filepath.Join(agy, "conversations", idA+".db")}}
	if got := Learned(agy, dir, began, nil, []Proc{own}, 50); got != "" {
		t.Errorf("a conversation run by hand in the folder, which the agent does not hold: learned %q", got)
	}
	hand := Proc{PID: 70, PPID: 1, Cwd: dir, Open: []string{filepath.Join(agy, "conversations", idB+".db")}}
	lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, after.Add(2*time.Minute))
	if got := Learned(agy, dir, began, nil, []Proc{own, hand}, 50); got != "" {
		t.Errorf("another Antigravity process works in the folder: learned %q", got)
	}
	if got := Learned(agy, dir, began, nil, []Proc{own}, 50); got != idA {
		t.Errorf("its own: learned %q", got)
	}
	child := own
	child.PID, child.PPID = 51, 50
	if got := Learned(agy, dir, began, nil, []Proc{child}, 50); got != idA {
		t.Errorf("a child of its pane's process: learned %q", got)
	}
	if got := Learned(agy, dir, began, nil, []Proc{own}, 60); got != "" {
		t.Errorf("another pane: learned %q", got)
	}
	if got := Learned(agy, dir, began, nil, nil, 50); got != "" {
		t.Errorf("no process: learned %q", got)
	}
	elsewhere := hand
	elsewhere.Cwd = t.TempDir()
	if got := Learned(agy, dir, began, nil, []Proc{own, elsewhere}, 50); got != idA {
		t.Errorf("another Antigravity in another folder: learned %q", got)
	}
}

func TestLsofOutputGivesEachAntigravityProcessItsFolderAndOpenFiles(t *testing.T) {
	out := "p100\ncantigravity\nR99\nfcwd\nn/w/a\nftxt\nn/bin/antigravity\nf12\nn/h/.gemini/antigravity-cli/conversations/" + idA + ".db\n" +
		"p200\ncantigravity-helper\nR1\nfcwd\nn/w/a\nf3\nn/x\n" +
		"p300\ncantigravity\nR1\nfcwd\nn/w/b\n"
	got := parseLsof([]byte(out))
	if len(got) != 2 || got[0].PID != 100 || got[0].PPID != 99 || got[0].Cwd != "/w/a" || len(got[0].Open) != 1 || got[0].Open[0] != "/h/.gemini/antigravity-cli/conversations/"+idA+".db" ||
		got[1].PID != 300 || got[1].Cwd != "/w/b" || len(got[1].Open) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestProcGivesEachAntigravityProcessItsFolderAndOpenFiles(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	db := filepath.Join(t.TempDir(), idA+".db")
	writeAt(t, db, "", time.Now())
	proc := func(pid int, comm string, ppid int) string {
		p := filepath.Join(root, strconv.Itoa(pid))
		writeAt(t, filepath.Join(p, "comm"), comm+"\n", time.Now())
		writeAt(t, filepath.Join(p, "stat"), strconv.Itoa(pid)+" ("+comm+") S "+strconv.Itoa(ppid)+" 1 1\n", time.Now())
		if err := os.Symlink(dir, filepath.Join(p, "cwd")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(p, "fd"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := os.Symlink(db, filepath.Join(proc(41, "antigravity", 40), "fd", "7")); err != nil {
		t.Fatal(err)
	}
	proc(42, "bash", 1)
	got, err := procProcesses(root)
	if err != nil || len(got) != 1 || got[0].PID != 41 || got[0].PPID != 40 || got[0].Cwd != dir || len(got[0].Open) != 1 || got[0].Open[0] != db {
		t.Errorf("%+v %v", got, err)
	}
}
