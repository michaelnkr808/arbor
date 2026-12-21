package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/machines"
)

type fakeStartDesk struct {
	mu   sync.Mutex
	home string
	seen []map[string]any
}

func (d *fakeStartDesk) answer(t *testing.T, done, final bool, said string, start *machines.ActStartChoices, after time.Duration) {
	t.Helper()
	go func() {
		for range 200 {
			found, _ := filepath.Glob(filepath.Join(d.home, "act-start-*.json"))
			if len(found) == 1 {
				data, err := os.ReadFile(found[0])
				if err != nil {
					continue
				}
				var req map[string]any
				if json.Unmarshal(data, &req) != nil {
					continue
				}
				d.mu.Lock()
				d.seen = append(d.seen, req)
				d.mu.Unlock()
				time.Sleep(after)
				token := req["token"].(string)
				out, _ := json.Marshal(map[string]any{"token": token, "done": done, "final": final, "said": said, "start": start})
				_ = os.WriteFile(filepath.Join(d.home, "act-start-"+token+".answer"), out, 0o600)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
}

func shortStartWaits(t *testing.T, pickup, wait time.Duration) {
	p, w := actStartPickup, actStartWait
	actStartPickup, actStartWait = pickup, wait
	t.Cleanup(func() { actStartPickup, actStartWait = p, w })
}

func TestActStartWithNoDeskRunningSaysToOpenItAndLeavesNothing(t *testing.T) {
	shortStartWaits(t, 300*time.Millisecond, time.Second)
	home := t.TempDir()
	for _, act := range []string{machines.ActChoices, machines.ActStart} {
		r := startThroughDesk(context.Background(), home, machines.ActRequest{Version: machines.ActVersion, Act: act, ID: "head:p1"}, time.Now)
		if r.Done || !strings.Contains(r.Said, "no Arbor is running there") || !strings.Contains(r.Said, "then c again") {
			t.Fatalf("%s: %+v", act, r)
		}
	}
	left, _ := filepath.Glob(filepath.Join(home, "*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %q", left)
	}
}

func TestActStartReturnsTheDesksFinalAnswer(t *testing.T) {
	shortStartWaits(t, 2*time.Second, 4*time.Second)
	home := t.TempDir()
	d := &fakeStartDesk{home: home}
	d.answer(t, true, true, "started calm-fern in arbor (the project folder)", nil, 0)
	r := startThroughDesk(context.Background(), home, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActStart, ID: "head:p1", Program: "codex", Model: "gpt-5", Effort: "high"}, time.Now)
	if !r.Done || r.Said != "started calm-fern in arbor (the project folder)" {
		t.Fatalf("%+v", r)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.seen) != 1 || d.seen[0]["act"] != "start" || d.seen[0]["row"] != "head:p1" || d.seen[0]["program"] != "codex" || d.seen[0]["model"] != "gpt-5" || d.seen[0]["effort"] != "high" {
		t.Fatalf("the desk was asked %v", d.seen)
	}
	left, _ := filepath.Glob(filepath.Join(home, "*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %q", left)
	}
}

func TestActStartStillStartingAtTheDeadlineSaysSo(t *testing.T) {
	shortStartWaits(t, time.Second, 600*time.Millisecond)
	home := t.TempDir()
	d := &fakeStartDesk{home: home}
	d.answer(t, true, false, "starting it there", nil, 0)
	r := startThroughDesk(context.Background(), home, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActStart, ID: "head:p1"}, time.Now)
	if !r.Done || r.Said != "starting it there" {
		t.Fatalf("start: %+v", r)
	}
	d = &fakeStartDesk{home: home}
	d.answer(t, true, false, "reading what can start there", nil, 0)
	r = startThroughDesk(context.Background(), home, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActChoices, ID: "head:p1"}, time.Now)
	if r.Done || !strings.Contains(r.Said, "did not finish reading") {
		t.Fatalf("choices: %+v", r)
	}
}

func TestActChoicesGoToTheDeskAndNeverOpenTheAgentsPoll(t *testing.T) {
	shortStartWaits(t, 2*time.Second, 4*time.Second)
	home := t.TempDir()
	old := actStartHome
	actStartHome = func(string) (string, error) { return home, nil }
	t.Cleanup(func() { actStartHome = old })
	d := &fakeStartDesk{home: home}
	choices := &machines.ActStartChoices{Project: "arbor", Opening: "", Programs: []machines.ActProgram{{Word: "", Name: "Claude Code", Models: []machines.ActLine{{Name: "default"}}}}}
	d.answer(t, true, true, "what can start in arbor", choices, 0)
	var in, out, errOut bytes.Buffer
	if err := machines.EncodeRequest(&in, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActChoices, ID: "head:p1"}); err != nil {
		t.Fatal(err)
	}
	opened := false
	code := runAct(nil, &in, &out, &errOut, func(string) (actOps, error) { opened = true; return nil, errors.New("not here") })
	r, err := machines.DecodeResult(out.Bytes())
	if code != 0 || err != nil || opened || !r.Done || r.Start == nil || r.Start.Project != "arbor" || len(r.Start.Programs) != 1 {
		t.Fatalf("exit %d, opened %v, %+v (%v) stderr %q", code, opened, r, err, errOut.String())
	}
}

func TestActStartWaitsFitInsideTheSSHWait(t *testing.T) {
	if app.RemoteStartWait >= machines.ActTimeout || app.RemoteStartPickup >= app.RemoteStartWait {
		t.Fatalf("pickup %v, wait %v, ssh %v", app.RemoteStartPickup, app.RemoteStartWait, machines.ActTimeout)
	}
}
