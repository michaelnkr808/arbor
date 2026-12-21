package pipeline

import (
	"strings"
	"testing"
)

const taskBranch = "worktree-agent-af7017d24e650e3f"
const taskName = "Answered notice names agents"

func taskFacts() Facts {
	f := tracksFacts()
	f.Agents = append(f.Agents,
		Agent{Key: "k7", ProjectID: "p1", Name: taskName, Role: "worker", State: StateWorking, Branch: taskBranch, Top: "/w/7"},
		Agent{Key: "k8", ProjectID: "p1", Name: "Tidy the guide", Role: "worker", State: StateWorking, Branch: "worktree-agent-b81c0de5", Top: "/w/8"},
		Agent{Key: "k9", ProjectID: "p1", Name: "Fix the footer", Role: "worker", State: StateWorking, Branch: "polish/footer", Top: "/w/9"},
	)
	f.PRs = append(f.PRs, PR{Repo: "maker/lantern", Number: 31, Title: "tidy the guide", HeadRef: "worktree-agent-b81c0de5", ProjectID: "p1", Updated: at(60), Pull: pull(31, oid('d'))})
	return f
}

func taskItems(f Facts) map[string]Item {
	out := map[string]Item{}
	for _, it := range BuildFlow(f)[0].Items() {
		out[it.Branch] = it
	}
	return out
}

func TestLabelNamesHarnessWorkByItsTask(t *testing.T) {
	items := taskItems(taskFacts())
	if got := items[taskBranch].Label(); got != taskName {
		t.Errorf("harness work with no pull request: %q", got)
	}
	if got, want := items["worktree-agent-b81c0de5"].Label(), "#31 tidy the guide"; got != want {
		t.Errorf("harness work with a pull request: %q, want %q", got, want)
	}
	if got := items["polish/footer"].Label(); got != "polish/footer" {
		t.Errorf("other branch: %q", got)
	}
	blank := Item{Branch: taskBranch, Agents: []Agent{{Name: "  "}}}
	if got := blank.Label(); got != taskBranch {
		t.Errorf("first agent has a blank name: %q", got)
	}
	if got := (Item{Branch: taskBranch}).Label(); got != taskBranch {
		t.Errorf("nobody on it: %q", got)
	}
}

func TestTracksNameHarnessWorkByItsTask(t *testing.T) {
	f := taskFacts()
	var names []string
	for _, r := range tracksOf(f).Projects[0].Rows {
		names = append(names, r.Name)
	}
	joined := "|" + strings.Join(names, "|") + "|"
	for _, want := range []string{"|" + taskName + "|", "|#31 tidy the guide|", "|footer|"} {
		if !strings.Contains(joined, want) {
			t.Errorf("rows %q lack %q", joined, want)
		}
	}
	if strings.Contains(joined, "worktree-agent") {
		t.Errorf("rows show a harness branch: %q", joined)
	}
	if text := TracksText(tracksOf(f)); !strings.Contains(text, taskName) || strings.Contains(text, "worktree-agent") {
		t.Errorf("picture text:\n%s", text)
	}
}
