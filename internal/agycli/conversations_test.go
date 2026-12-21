package agycli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

const (
	idA = "c6dc6887-6a6e-423a-8889-ad004a08a56c"
	idB = "75028604-f1ac-417d-aaac-d8545d3e6d62"
)

func writeAt(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// learn is Learned with the agent's own process (pid 50, its pane's)
// holding both test conversations' files open.
func learn(agy, dir string, since time.Time, ended []string) string {
	open := []string{filepath.Join(agy, "conversations", idA+".db"), filepath.Join(agy, "conversations", idB+".db")}
	return Learned(agy, dir, since, ended, []Proc{{PID: 50, PPID: 1, Cwd: dir, Open: open}}, 50)
}

func lastList(t *testing.T, agy, body string, at time.Time) {
	t.Helper()
	writeAt(t, filepath.Join(agy, "cache", "last_conversations.json"), body, at)
}

func conversation(t *testing.T, agy, id string, at time.Time) {
	t.Helper()
	writeAt(t, filepath.Join(agy, "conversations", id+".db"), "", at)
}

func TestTheConversationLearnedIsTheOneAntigravityNamesForTheFolderSinceTheStart(t *testing.T) {
	agy, dir, other := t.TempDir(), t.TempDir(), t.TempDir()
	began := time.Now().Add(-time.Hour).Truncate(time.Second)
	after := began.Add(time.Minute)
	lastList(t, agy, `{"`+other+`": "`+idB+`", "`+dir+`": "`+idA+`"}`, after)
	conversation(t, agy, idA, after)
	conversation(t, agy, idB, after)
	if got := learn(agy, dir, began, nil); got != idA {
		t.Errorf("learned %q, want %q", got, idA)
	}
	if got := learn(agy, dir, time.Time{}, nil); got != "" {
		t.Errorf("no start time: learned %q", got)
	}
	if got := learn(agy, dir, began, []string{idA}); got != "" {
		t.Errorf("one the record left behind: learned %q", got)
	}
	if got := learn(agy, filepath.Join(dir, "sub"), began, nil); got != "" {
		t.Errorf("a folder inside it: learned %q", got)
	}
	if got := StandingOf(agy, idA, dir); got != codexcli.Alone {
		t.Errorf("standing %v", got)
	}
}

func TestAnEntryWrittenBeforeTheAgentStartedIsNotTaken(t *testing.T) {
	agy, dir := t.TempDir(), t.TempDir()
	began := time.Now().Add(-time.Hour).Truncate(time.Second)
	before := began.Add(-time.Minute)
	lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, before)
	conversation(t, agy, idA, before)
	if got := learn(agy, dir, began, nil); got != "" {
		t.Errorf("an entry from before the start: learned %q", got)
	}
	lastList(t, agy, `{"`+dir+`": "`+idA+`", "/elsewhere": "`+idB+`"}`, began.Add(time.Minute))
	if got := learn(agy, dir, began, nil); got != "" {
		t.Errorf("an old entry kept while another folder's was written: learned %q", got)
	}
	conversation(t, agy, idA, began.Add(2*time.Minute))
	if got := learn(agy, dir, began, nil); got != idA {
		t.Errorf("its conversation written since the start: learned %q", got)
	}
}

func TestNothingIsLearnedFromAListThatDoesNotProveOne(t *testing.T) {
	began := time.Now().Add(-time.Hour).Truncate(time.Second)
	after := began.Add(time.Minute)
	for name, body := range map[string]string{
		"not json":  `{"`,
		"not an id": `{"DIR": "../../etc"}`,
		"no entry":  `{"/elsewhere": "` + idA + `"}`,
		"a list":    `["DIR"]`,
		"no db":     `{"DIR": "` + idB + `"}`,
	} {
		agy, dir := t.TempDir(), t.TempDir()
		conversation(t, agy, idA, after)
		lastList(t, agy, replaceDir(body, dir), after)
		if got := learn(agy, dir, began, nil); got != "" {
			t.Errorf("%s: learned %q", name, got)
		}
	}
	if got := learn(t.TempDir(), t.TempDir(), began, nil); got != "" {
		t.Errorf("no files: learned %q", got)
	}
}

func replaceDir(body, dir string) string {
	out := ""
	for i := 0; i < len(body); i++ {
		if i+3 <= len(body) && body[i:i+3] == "DIR" {
			out += dir
			i += 2
			continue
		}
		out += string(body[i])
	}
	return out
}

func TestTwoEntriesForOneFolderNamingTwoConversationsProveNone(t *testing.T) {
	agy := t.TempDir()
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	began := time.Now().Add(-time.Hour).Truncate(time.Second)
	after := began.Add(time.Minute)
	conversation(t, agy, idA, after)
	conversation(t, agy, idB, after)
	lastList(t, agy, `{"`+real+`": "`+idA+`"}`, after)
	if got := learn(agy, link, began, nil); got != idA {
		t.Errorf("the same folder through a link: learned %q", got)
	}
	lastList(t, agy, `{"`+link+`": "`+idA+`", "`+real+`": "`+idB+`"}`, after)
	if got := learn(agy, link, began, nil); got != "" {
		t.Errorf("two conversations for one folder: learned %q", got)
	}
}

func TestStandingFollowsWhatAntigravityNamesForTheFolderNow(t *testing.T) {
	agy, dir := t.TempDir(), t.TempDir()
	at := time.Now()
	if got := StandingOf(agy, idA, dir); got != codexcli.Missing {
		t.Errorf("no files: %v", got)
	}
	conversation(t, agy, idA, at)
	lastList(t, agy, `{"/elsewhere": "`+idB+`"}`, at)
	if got := StandingOf(agy, idA, dir); got != codexcli.Missing {
		t.Errorf("no entry for the folder: %v", got)
	}
	lastList(t, agy, `{"`+dir+`": "`+idB+`"}`, at)
	if got := StandingOf(agy, idA, dir); got != codexcli.NotAlone {
		t.Errorf("another conversation ran there since: %v", got)
	}
	lastList(t, agy, `{"`+dir+`": "`+idA+`"}`, at)
	if got := StandingOf(agy, idA, dir); got != codexcli.Alone {
		t.Errorf("its own: %v", got)
	}
	if got := StandingOf(agy, "../"+idA, dir); got != codexcli.Missing {
		t.Errorf("an id that is not one: %v", got)
	}
}
