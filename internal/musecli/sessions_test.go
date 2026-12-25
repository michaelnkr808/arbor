package musecli

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	idA = "01a286a5-e6bd-7522-90f9-08f98ffb5131"
	idB = "01a286a7-2293-7762-b920-4b09f3b98ce6"
	idC = "01a286ac-1157-75e3-8603-a4c153e25493"
)

func session(t *testing.T, data string, day time.Time, id, workspace, lockText string) string {
	t.Helper()
	dir := filepath.Join(data, "sessions", day.Format("2006"), day.Format("01"), day.Format("02"), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	head := `{"retained_frame":"session_permission_transaction","frame_schema_version":1}` + "\n" +
		`{"schema_version":1,"stream":{"kind":"session","id":"` + id + `"},"payload_type":"runtime.session.metadata","payload":{"kind":"metadata","record":{"build":{"semver":"1.4.28"},"provider_id":"echo","workspace_root":"` + workspace + `"}}}` + "\n" +
		`{"schema_version":1,"payload_type":"runtime.session.route_facts","payload":{"kind":"route_facts","record":{"cwd":"` + workspace + `","pid":4242}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".session.lock"), []byte(lockText), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func lockOf(pid int, host string) string { return "pid=" + strconv.Itoa(pid) + "\nhost=" + host + "\n" }

func TestAMuseCodeSessionIsLearnedOnlyFromTheLockOfTheAgentsOwnProcessInItsFolder(t *testing.T) {
	data, work, other := t.TempDir(), t.TempDir(), t.TempDir()
	now := time.Now()
	since := now.Add(-time.Hour)
	session(t, data, now, idA, work, lockOf(4242, "mac"))
	session(t, data, now, idB, work, lockOf(5151, "mac"))
	session(t, data, now, idC, other, lockOf(4242, "mac"))
	if got := Learned(data, work, since, nil, 4242, "mac"); got != idA {
		t.Errorf("learned %q, want %q", got, idA)
	}
	for name, c := range map[string]struct {
		dir   string
		pane  int
		host  string
		ended []string
		since time.Time
	}{
		"another process":        {work, 9999, "mac", nil, since},
		"another computer":       {work, 4242, "far", nil, since},
		"an ended session":       {work, 4242, "mac", []string{idA}, since},
		"no pane process":        {work, 0, "mac", nil, since},
		"no start time":          {work, 4242, "mac", nil, time.Time{}},
		"a folder with no match": {t.TempDir(), 4242, "mac", nil, since},
	} {
		if got := Learned(data, c.dir, c.since, c.ended, c.pane, c.host); got != "" {
			t.Errorf("%s: learned %q", name, got)
		}
	}
	session(t, data, now, "01a286b3-9561-73c0-91de-6d3e27c891f9", work, lockOf(4242, "mac"))
	if got := Learned(data, work, since, nil, 4242, "mac"); got != "" {
		t.Errorf("two sessions with the same lock: learned %q", got)
	}
}

func TestOldDaysAreNotReadForANewAgent(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, data, now.AddDate(0, 0, -10), idA, work, lockOf(4242, "mac"))
	if got := Learned(data, work, now.Add(-time.Hour), nil, 4242, "mac"); got != "" {
		t.Errorf("learned %q from a day long before the agent started", got)
	}
	if got := Learned(data, work, now.AddDate(0, 0, -10), nil, 4242, "mac"); got != idA {
		t.Errorf("learned %q, want %q", got, idA)
	}
}

func TestAMuseCodeSessionIsResumedOnlyInItsOwnFolderAndNotWhileAnotherHasItOpen(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, data, now, idA, work, "")
	session(t, data, now, idB, work, lockOf(os.Getpid(), "mac"))
	if why := Refusal(data, idA, work, 0, "mac"); why != "" {
		t.Errorf("a closed session: %q", why)
	}
	if why := Refusal(data, idB, work, os.Getpid(), "mac"); why != "" {
		t.Errorf("the agent's own process: %q", why)
	}
	museRunning(t, time.Now().Add(-time.Hour))
	if why := Refusal(data, idB, work, 0, "mac"); !strings.Contains(why, "open in another Muse Code right now") {
		t.Errorf("open elsewhere: %q", why)
	}
	if why := Refusal(data, idB, work, 0, "far"); !strings.Contains(why, "open in another Muse Code right now") {
		t.Errorf("open here, under another name of this computer: %q", why)
	}
	for name, c := range map[string]struct{ id, dir string }{
		"another folder": {idA, t.TempDir()},
		"no such id":     {"01a286ff-1157-75e3-8603-a4c153e25493", work},
		"not an id":      {"../" + idA, work},
	} {
		if why := Refusal(data, c.id, c.dir, 0, "mac"); !strings.Contains(why, "can't find Muse Code's session") {
			t.Errorf("%s: %q", name, why)
		}
	}
	moved := t.TempDir()
	f, err := os.OpenFile(filepath.Join(session(t, data, now, idC, work, ""), "session.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"payload":{"kind":"metadata","record":{"workspace_root":"` + moved + `"}}}` + "\n")
	_ = f.Close()
	if why := Refusal(data, idC, moved, 0, "mac"); why != "" {
		t.Errorf("a session resumed in another folder: %q", why)
	}
	if why := Refusal(data, idC, work, 0, "mac"); why == "" {
		t.Error("a session that moved on to another folder is resumed in its first one")
	}
	if f := SessionFile(data, idA); filepath.Base(f) != "session.jsonl" {
		t.Errorf("session file %q", f)
	}
}

func TestMuseCodesDataFolderFollowsXDGDataHome(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/x/data")
	if d := DataDir("/home/me"); d != "/x/data/muse" {
		t.Errorf("%q", d)
	}
	t.Setenv("XDG_DATA_HOME", "")
	if d := DataDir("/home/me"); d != "/home/me/.local/share/muse" {
		t.Errorf("%q", d)
	}
}
