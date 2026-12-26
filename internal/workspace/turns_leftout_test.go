package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func manyLeftOut(entries, paths int) Timeline {
	tl := Timeline{Version: timelineVersion, Trees: []TurnTree{{Root: "/w/a", NextSeq: entries + 1}, {Root: "/w/b", NextSeq: 1, Turns: []TurnEntry{}}}}
	for i := range entries {
		e := TurnEntry{Seq: i + 1, At: turnNow.Add(time.Duration(i) * time.Minute), Kind: TurnKindTurn, Attribution: TurnShared, Trigger: TurnTrigger{Agent: "fa", Edge: TurnEdgeEnd}}
		for p := range paths {
			if p%97 == i%97 {
				continue
			}
			why := "over the capture size budget"
			if (p+i)%50 == 0 {
				why = "could not be read"
			}
			e.LeftOut = append(e.LeftOut, TurnLeftOut{Path: fmt.Sprintf("results/run-with-a-long-name/checkpoints/part-%05d.bin", p), Why: why})
		}
		tl.Trees[0].Turns = append(tl.Trees[0].Turns, e)
	}
	return tl
}

func TestATimelineWithManyLeftOutPathsStaysSmallAndWhole(t *testing.T) {
	w := Open(t.TempDir())
	want := manyLeftOut(TurnsKeepPerTree, 2000)
	if err := w.writeTimeline(turnRepo, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(w.TimelinePath(turnRepo))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 4<<20 {
		t.Errorf("the timeline takes %d KB for 100 turns that left out the same 2000 paths", info.Size()>>10)
	}
	got, err := w.ReadTimeline(turnRepo)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Error("the timeline read back differs from the one written")
	}
}

func TestATimelineAnEarlierArborWroteInFullIsRead(t *testing.T) {
	w := Open(t.TempDir())
	want := manyLeftOut(3, 900)
	data, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := w.TimelinePath(turnRepo)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReadTimeline(turnRepo)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("read of the full form: %v, same %v", err, reflect.DeepEqual(got, want))
	}
}

func TestATimelineWithFewLeftOutPathsKeepsItsForm(t *testing.T) {
	w := Open(t.TempDir())
	tl := manyLeftOut(3, 20)
	if err := w.writeTimeline(turnRepo, tl); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(w.TimelinePath(turnRepo))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := json.MarshalIndent(tl, "", "  ")
	if strings.TrimSpace(string(data)) != string(want) {
		t.Error("a small timeline changed its form")
	}
}
