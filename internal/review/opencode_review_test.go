package review

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type idHost struct {
	*fakeHost
	ids []string
}

func (h *idHost) NewProvider(id, model, effort string) (llm.Provider, error) {
	h.ids = append(h.ids, id)
	return h.fakeHost.NewProvider(id, model, effort)
}

func openCodeRole(model string) workspace.Role {
	return workspace.Role{Name: "Other eyes", Kind: workspace.RoleReview, Backend: workspace.BackendOpenCode, Model: model, Prompt: "BE STRICT"}
}

func openCodeOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAReviewIdentityOnOpenCodeReviewsTheDiffThroughOpenCode(t *testing.T) {
	role := openCodeRole("openrouter/qwen/qwen3-coder")
	if why := Refusal(role); why != "" {
		t.Fatalf("refused: %s", why)
	}
	fake := &testkit.FakeProvider{Chunks: []string{"- bug at f.txt:2"}}
	h := &idHost{fakeHost: newHost()}
	h.provider = fake
	rv := &State{Phase: Picking, Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}, Roles: []workspace.Role{role}}
	cmd, closed := rv.HandleKey(h, key("enter"))
	if closed || rv.Phase != Running {
		t.Fatalf("enter did not start the review: notice %q", h.notice)
	}
	done, ok := run(t, cmd).(DoneMsg)
	if !ok || done.Err != nil || !strings.Contains(done.Text, "- bug at f.txt:2") {
		t.Fatalf("done %+v", done)
	}
	if !slices.Equal(h.ids, []string{programs.IDOpenCode}) || !slices.Equal(h.models, []string{"openrouter/qwen/qwen3-coder"}) {
		t.Errorf("built %q with models %q", h.ids, h.models)
	}
	reqs := fake.AllRequests()
	if len(reqs) != 1 || reqs[0].System != "BE STRICT" || !reqs[0].OneShot || !strings.Contains(reqs[0].Conversation[0].Blocks[0].Text, "BUGGY two") {
		t.Errorf("requests %+v", reqs)
	}
}

func TestAnOpenCodeReviewWithNoModelLeavesTheChoiceToOpenCode(t *testing.T) {
	h := newHost()
	h.setting = "sonnet"
	role := openCodeRole("")
	if got := ResolvedModel(h, role); got != "" {
		t.Errorf("resolved %q", got)
	}
	rv := pickerOn(h, newReviewRepo(t), role)
	if got := rv.Models[0].Options; !slices.Equal(got, []string{""}) {
		t.Errorf("options %q", got)
	}
	if got := pickerOn(h, newReviewRepo(t), openCodeRole("opencode/big-pickle")).Models[0].Options; !slices.Equal(got, []string{"opencode/big-pickle", ""}) {
		t.Errorf("options with a model %q", got)
	}
}

func TestTabOffersOpenCodeWhenItIsInstalledSoAReviewCanRunOnAnotherProgram(t *testing.T) {
	h := &idHost{fakeHost: newHost()}
	h.provider = &testkit.FakeProvider{Chunks: []string{"ok"}}
	if got := pickerOn(h.fakeHost, newReviewRepo(t), claudeRole("opus")).Switch[0].Backends; slices.Contains(got, workspace.BackendOpenCode) {
		t.Fatalf("OpenCode is offered while it is not installed: %q", got)
	}
	openCodeOnPath(t)
	rv := pickerOn(h.fakeHost, newReviewRepo(t), promptRole(claudeRole("opus")))
	if got := rv.Switch[0].Backends; !slices.Equal(got, []string{workspace.BackendClaudeCode, workspace.BackendCodex, workspace.BackendOpenCode}) {
		t.Fatalf("backends %q", got)
	}
	tab(rv, h)
	tab(rv, h)
	if got := rv.Models[0].Options; !slices.Equal(got, []string{""}) || rv.Switch[0].Problem != "" {
		t.Errorf("OpenCode row %q problem %q", got, rv.Switch[0].Problem)
	}
	cmd, _ := rv.HandleKey(h, key("enter"))
	if rv.Phase != Running || rv.Provider != "OpenCode" {
		t.Fatalf("phase %v provider %q notice %q", rv.Phase, rv.Provider, h.notice)
	}
	run(t, cmd)
	if last := h.ids[len(h.ids)-1]; last != programs.IDOpenCode || h.models[len(h.models)-1] != "" || h.efforts[len(h.efforts)-1] != "" {
		t.Errorf("built %q models %q efforts %q", h.ids, h.models, h.efforts)
	}
}

func TestAMissingOpenCodeRefusesTheReviewInPlainWords(t *testing.T) {
	h := newHost()
	h.provErr = opencodep.ErrNotInstalled
	rv := &State{Phase: Picking, Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}, Roles: []workspace.Role{openCodeRole("")}}
	rv.HandleKey(h, key("enter"))
	if rv.Phase != Picking || !strings.Contains(h.notice, "OpenCode isn't installed") {
		t.Errorf("phase %v notice %q", rv.Phase, h.notice)
	}
}
