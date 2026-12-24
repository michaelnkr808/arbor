package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestEveryAgentOfEveryProgramIsListedWhateverTheirNumber(t *testing.T) {
	kinds := otherPrograms()
	ids := []string{"mixed"}
	for _, k := range kinds {
		ids = append(ids, k.ID)
	}
	for _, id := range ids {
		for _, n := range []int{13, 30, 100} {
			t.Run(fmt.Sprintf("%s/%d", id, n), func(t *testing.T) {
				s, _, alpha, _ := newState(t)
				r := newUnreadRig(t, kinds[0], 0)
				r.desk.ScreenTime = 10 * time.Millisecond
				list := filepath.Join(t.TempDir(), "panes")
				t.Setenv("FAKE_TMUX_PANES", list)
				var events []common.AgentEvent
				s.AddListener(func(evs []common.AgentEvent) { events = append(events, evs...) })
				names := map[string]bool{}
				var lines []string
				for i := range n {
					k := kinds[i%len(kinds)]
					if id != "mixed" {
						k = programs.ByID(id)
					}
					_, working := idleAndWorkingScreens(t, k)
					r.show(t, i+1, working)
					name := fmt.Sprintf("a%03d", n-i)
					names[name] = true
					lines = slices.Insert(lines, 0, strings.Join([]string{name, fmt.Sprintf("%%%d", i+1), k.Process(), alpha.Path, "1700000000", "/usr/bin/env /opt/bin/" + k.Program}, "\t"))
				}
				for _, listed := range []int{12, n, n, n, n, n} {
					if err := os.WriteFile(list, []byte(strings.Join(lines[n-listed:], "\n")+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
					codex, openCode, basic := askAllPanes(context.Background(), r.desk, s.host.Workspace())
					if !codex.Ok || !openCode.Ok || !basic.Ok {
						t.Fatal("tmux gave no answer")
					}
					pollPanes(t, s, codex.Panes, openCode.Panes, basic.Panes)
				}
				rows := map[string]int{}
				for _, row := range s.AgentRows() {
					if !names[row.Name] {
						continue
					}
					rows[row.Name]++
					if !slices.Contains([]string{"working", "starting", "running", "unknown"}, strings.Fields(row.State + " -")[0]) {
						t.Errorf("%s is %q while it works", row.Name, row.State)
					}
				}
				for name := range names {
					if rows[name] != 1 {
						t.Errorf("%s has %d rows, want one", name, rows[name])
					}
				}
				if got := historyByName(t, s); len(got) != 0 {
					t.Errorf("%d running agents went to Recent", len(got))
				}
				if len(events) != 0 {
					t.Errorf("%d notices about running agents, the first %+v", len(events), events[0])
				}
			})
		}
	}
}
