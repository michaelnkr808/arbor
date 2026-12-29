package settingsview

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var moreLeft = regexp.MustCompile("↓ (\\d+) more, ↵ shows")

func TestASmallPaneSaysHowManyProgramsItDoesNotShow(t *testing.T) {
	for _, on := range []bool{false, true} {
		s, h := theWorker(t)
		if on {
			setField(t, s, h, workspace.ReplacesKey, "yes")
			keysPress(s, h, "esc")
		}
		answerAsHanded(t, h)
		for _, width := range []int{20, 34, 51, 96} {
			for height := 4; height <= 40; height++ {
				drawn := ansi.Strip(s.Detail(h, width, height))
				text, seen := strings.Join(strings.Fields(drawn), " "), 0
				for _, id := range workspace.RoleBackends() {
					if strings.Contains(text, programs.ByID(id).Name+": ") {
						seen++
					}
				}
				left := 0
				if m := moreLeft.FindStringSubmatch(text); m != nil {
					left, _ = strconv.Atoi(m[1])
				}
				if seen+left != len(workspace.RoleBackends()) {
					t.Errorf("on %v, %dx%d: %d programs and %d more:\n%s", on, width, height, seen, left, drawn)
				}
				if rows := strings.Count(drawn, "\n") + 1; rows > height {
					t.Errorf("%dx%d: %d rows", width, height, rows)
				}
				if left > 0 && strings.Contains(text, "When:") {
					t.Errorf("%dx%d: the when line is before the programs:\n%s", width, height, drawn)
				}
			}
		}
	}
}

func TestTheFormSaysWhatHappensOnEachProgramAtEverySize(t *testing.T) {
	s, h := theWorker(t)
	setField(t, s, h, workspace.ReplacesKey, "yes")
	answerAsHanded(t, h)
	codex := h.answers.On["codex"]
	codex.Calls, codex.Kept = nil, []workspace.HelperLeft{{File: "worker.md", Native: []string{"default", "worker"}, Own: "/a.md"}}
	h.answers.On["codex"] = codex
	for _, size := range [][2]int{{96, 40}, {51, 8}, {22, 20}} {
		all := ""
		for at := range s.formKeys() {
			s.page.roles.formRow = at
			all += " " + words(s.Detail(h, size[0], size[1]))
		}
		for _, want := range []string{"Claude Code: this Worker (sonnet)", "Codex: you have your own, and yours is kept: /a.md", "OpenCode: this Worker", "Muse Code: this Worker", "Grok Build keeps its own: ", "Antigravity keeps its own: "} {
			if !strings.Contains(all, want) {
				t.Errorf("%v lacks %q:\n%s", size, want, all)
			}
		}
	}
}

func TestAnAgentThatWouldGetTheNewFileIsNamedWithTheWayOut(t *testing.T) {
	s, h := theWorker(t)
	if err := os.Remove(h.real.RolePath("worker.md")); err != nil {
		t.Fatal(err)
	}
	p, err := h.real.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := tree.NewManager("p")
	n, err := m.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRole, n.Process.TmuxSession, n.ClaudeID, n.Kept = "Worker", "keen", "keen", true
	if err := tree.Save(h.real.SessionPath(p.ID), m.State()); err != nil {
		t.Fatal(err)
	}
	s.reloadRoles(h, "")
	onNoWorkerRow(t, s)
	keysPress(s, h, "enter")
	text := words(s.Detail(h, 100, 40))
	for _, want := range []string{"Not made: the agent keen still has the identity Worker on its record", "Give keen another identity (:close it, then i)", "press ↵ again"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	for _, no := range []string{"Worker 2", "Worker 99", "Pick another name"} {
		if strings.Contains(text, no) {
			t.Errorf("says %q:\n%s", no, text)
		}
	}
	if roles, problems, _ := h.real.LoadRoles(); !workspace.NoWorkerFile(roles, problems) {
		t.Error("the file was made")
	}
	n.AgentRole = "Lead"
	if err := tree.Save(h.real.SessionPath(p.ID), m.State()); err != nil {
		t.Fatal(err)
	}
	keysPress(s, h, "enter")
	if sel := s.SelectedRole(); sel.Role == nil || sel.Role.File != "worker.md" || sel.Role.Name != "Worker" {
		t.Errorf("after the way out: %+v %q", sel.Role, s.RoleMessage())
	}
}
