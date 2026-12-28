package ownevents

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type sent struct {
	ID      string         `json:"id,omitempty"`
	Type    string         `json:"type"`
	Created int64          `json:"created"`
	Data    map[string]any `json:"data"`
	noID    bool
}

func turn(word, session string) sent {
	return sent{Type: "session.execution." + word, Data: map[string]any{"sessionID": session, "error": "PRIVATE"}}
}

func asks(session, id string) sent {
	return sent{Type: "permission.asked", Data: map[string]any{"sessionID": session, "id": id, "resources": "PRIVATE"}}
}

func answers(session, id string) sent {
	return sent{Type: "permission.replied", Data: map[string]any{"sessionID": session, "requestID": id, "reply": "PRIVATE"}}
}

func makes(session, parent string) sent {
	data := map[string]any{"sessionID": session, "title": "PRIVATE"}
	if parent != "" {
		data["parentID"] = parent
	}
	return sent{Type: "session.created", Data: data}
}

func ownCommand(word, session string) sent {
	return sent{Type: "session.shell." + word, Data: map[string]any{"sessionID": session, "shell": map[string]any{"id": "sh_1", "command": "PRIVATE"}}}
}

func manyHelpers(of string) (out []sent) {
	for i := range 400 {
		id := fmt.Sprintf("ses_helper%d", i)
		out = append(out, makes(id, of), turn("started", id), turn("succeeded", id))
	}
	return out
}

func runReporter(t *testing.T, node string, events []sent) string {
	t.Helper()
	dir := t.TempDir()
	for i := range events {
		if events[i].Created == 0 {
			events[i].Created = int64(1000 + i)
		}
		if !events[i].noID {
			events[i].ID = fmt.Sprintf("evt_%d", i)
		}
	}
	data, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	given, reporter, out := filepath.Join(dir, "events.json"), filepath.Join(dir, "reporter.js"), filepath.Join(dir, "out.jsonl")
	if err := os.WriteFile(given, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reporter, []byte(programs.ByID(programs.IDOpenCode).Reporter().Text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, filepath.Join("testdata", "drive.mjs"), reporter, dir, given)
	cmd.Env = append(os.Environ(), programs.OwnEventsEnv+"="+out)
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, said)
	}
	return out
}

func decideAll(t *testing.T, path, session string, now time.Time) (Said, string) {
	t.Helper()
	l, err := Read(path)
	return Decide(l, err, Seen{Session: session, Now: now, Runs: func(pid int) bool { return pid == l.PID }})
}

func nodeProgram(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed to run the reporter; TestAShortenedFileKeepsItsOpenQuestion reads a recorded file without it")
	}
	return node
}

func TestAHelpersStartIsKeptWhenTheFileIsShortened(t *testing.T) {
	node := nodeProgram(t)
	events := append([]sent{makes(mine, ""), turn("started", mine), makes(child, mine), turn("started", child)}, manyHelpers(mine)...)
	path := runReporter(t, node, append(events, turn("succeeded", mine)))
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "\"ses_helper0\"") {
		t.Fatalf("the file was never shortened: %v", err)
	}
	began := time.UnixMilli(1003)
	for age, want := range map[time.Duration]Said{
		helperCounts - time.Millisecond: {State: Working},
		helperCounts:                    {State: Idle, SecondLook: true},
	} {
		if got, screen := decideAll(t, path, mine, began.Add(age)); got != want || screen != "" {
			t.Errorf("after %v: got %+v, the screen decides because %q, want %+v", age, got, screen, want)
		}
	}
}

func TestAHelpersAnswerIsKeptWhenTheFileIsShortened(t *testing.T) {
	node := nodeProgram(t)
	answeredAt := time.UnixMilli(1003).Add(40 * time.Minute)
	answered := answers(child, "per_1")
	answered.Created = answeredAt.UnixMilli()
	begun := []sent{makes(mine, ""), turn("started", mine), makes(child, mine), turn("started", child), asks(child, "per_1")}
	for name, events := range map[string][]sent{
		"answered before the shortening": append(append(begun[:5:5], answered), manyHelpers(mine)...),
		"answered after the shortening":  append(append(begun[:5:5], manyHelpers(mine)...), answered),
	} {
		path := runReporter(t, node, append(events, turn("succeeded", mine)))
		data, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(data), "\"ses_helper0\"") {
			t.Fatalf("%s: the file was never shortened: %v", name, err)
		}
		if kept := strings.Contains(string(data), "per_1"); kept != strings.HasPrefix(name, "answered after") {
			t.Errorf("%s: the file holds the question: %v", name, kept)
		}
		for age, want := range map[time.Duration]Said{
			0:                               {State: Working},
			helperCounts - time.Millisecond: {State: Working},
			helperCounts:                    {State: Idle, SecondLook: true},
		} {
			if got, screen := decideAll(t, path, mine, answeredAt.Add(age)); got != want || screen != "" {
				t.Errorf("%s, %v later: got %+v, the screen decides because %q, want %+v", name, age, got, screen, want)
			}
		}
	}
}

func TestAnEventWithAMissingIDLeavesItToTheScreen(t *testing.T) {
	node := nodeProgram(t)
	noID := turn("started", mine)
	noID.noID = true
	for name, e := range map[string]sent{
		"the event's own": noID,
		"the session's":   {Type: "session.execution.started", Data: map[string]any{}},
		"the question's":  {Type: "permission.asked", Data: map[string]any{"sessionID": mine}},
	} {
		path := runReporter(t, node, []sent{turn("started", mine), e})
		if got, screen := decideAll(t, path, mine, time.UnixMilli(10_000)); screen != NoEvent {
			t.Errorf("%s: got %+v, the screen decides because %q", name, got, screen)
		}
	}
}

func TestWhatTheReporterWritesIsReadAsItHappened(t *testing.T) {
	node := nodeProgram(t)
	begun := []sent{makes(mine, ""), turn("started", mine)}
	for _, c := range []struct {
		name  string
		first []sent
		then  []sent
		want  Said
	}{
		{"two questions open, the second answered", []sent{asks(mine, "per_1"), asks(mine, "per_2")}, []sent{answers(mine, "per_2")}, Said{State: Asking}},
		{"two questions open, both answered", []sent{asks(mine, "per_1"), asks(mine, "per_2")}, []sent{answers(mine, "per_2"), answers(mine, "per_1")}, Said{State: Working}},
		{"two asked, one answered before", []sent{asks(mine, "per_1"), asks(mine, "per_2"), answers(mine, "per_2")}, nil, Said{State: Asking}},
		{"a question open and a command of the person's own", []sent{asks(mine, "per_1"), ownCommand("started", mine)}, nil, Said{State: Asking}},
		{"a helper asks", []sent{makes(child, mine), turn("started", child), asks(child, "per_1")}, nil, Said{State: Asking}},
		{"a helper still works after its parent", []sent{makes(child, mine), turn("started", child), turn("succeeded", mine)}, nil, Said{State: Working}},
		{"it works", nil, nil, Said{State: Working}},
		{"it failed at a question", []sent{asks(mine, "per_1")}, []sent{turn("failed", mine)}, Said{State: Idle, Failed: true}},
		{"it finished while a command of the person's own runs", []sent{ownCommand("started", mine)}, []sent{turn("succeeded", mine)}, Said{State: Idle}},
	} {
		for _, long := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, shortened %v", c.name, long), func(t *testing.T) {
				events := append(append([]sent{}, begun...), c.first...)
				if long {
					events = append(events, manyHelpers(mine)...)
				}
				path := runReporter(t, node, append(events, c.then...))
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "PRIVATE") {
					t.Error("the file holds more than ids, times and states")
				}
				if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 || info.Size() > 64<<10 {
					t.Errorf("mode %v, %d bytes, %v", info.Mode(), info.Size(), err)
				}
				if shortened := !strings.Contains(string(data), "\"ses_helper0\""); long && !shortened {
					t.Error("the file was never shortened")
				}
				if got, screen := decideAll(t, path, mine, time.UnixMilli(10_000)); got != c.want || screen != "" {
					t.Errorf("got %+v, the screen decides because %q, want %+v", got, screen, c.want)
				}
			})
		}
	}
}

func TestAShortenedFileKeepsItsOpenQuestion(t *testing.T) {
	path := filepath.Join("testdata", "shortened.jsonl")
	if got, screen := decideAll(t, path, mine, time.UnixMilli(10_000)); got != (Said{State: Asking}) || screen != "" {
		t.Errorf("got %+v, the screen decides because %q", got, screen)
	}
}
