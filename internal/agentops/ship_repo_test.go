package agentops

import (
	"context"
	"strings"
	"testing"
)

// shipRepoGit records how pushAndPR pushes and opens the pull request.
type shipRepoGit struct {
	foldGit // anything else is not called
	remote  string
	calls   []string
}

func (g *shipRepoGit) RemoteURL(_ context.Context, _, remote string) (string, error) {
	g.calls = append(g.calls, "url "+remote)
	return g.remote, nil
}

func (g *shipRepoGit) PushTarget(_ context.Context, _, remote, url string) error {
	g.calls = append(g.calls, "target "+remote+" "+url)
	return nil
}

func (g *shipRepoGit) Push(_ context.Context, _, remote, branch string) error {
	g.calls = append(g.calls, "push "+remote+" "+branch)
	return nil
}

func (g *shipRepoGit) PRCreateIn(_ context.Context, _, repo, head, base, _, _ string) (string, error) {
	g.calls = append(g.calls, "pr "+repo+" "+head+" "+base)
	return "https://github.com/" + repo + "/pull/2", nil
}

// P (and a fold's p) in a fork clone: the push goes only to origin's checked
// push address, and the pull request is opened in the repository that address
// names, with head and base given explicitly, never wherever gh guesses (the
// upstream project of a fork).
func TestPushAndPRNamesTheRepositoryOfOrigin(t *testing.T) {
	g := &shipRepoGit{remote: "git@github.com:me/app.git"}
	pushed, url, err := pushAndPR(context.Background(), g, "/wt", "arbor/fix", "main", "Fix", "body")
	if err != nil || !pushed || url != "https://github.com/me/app/pull/2" {
		t.Fatalf("pushAndPR = %v %q %v (calls %v)", pushed, url, err, g.calls)
	}
	want := "url origin|target origin git@github.com:me/app.git|push origin arbor/fix|pr me/app arbor/fix main"
	if got := strings.Join(g.calls, "|"); got != want {
		t.Errorf("calls = %s\nwant    %s", got, want)
	}

	// An origin that is not on GitHub: pushed, but no pull request is guessed.
	g = &shipRepoGit{remote: "https://gitlab.com/me/app.git"}
	pushed, url, err = pushAndPR(context.Background(), g, "/wt", "arbor/fix", "main", "Fix", "body")
	if err == nil || !pushed || url != "" || strings.Contains(strings.Join(g.calls, "|"), "pr ") {
		t.Errorf("non-GitHub origin = %v %q %v (calls %v)", pushed, url, err, g.calls)
	}
}
