package agentops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestUFoldsAnOpenCodeAgentWithASummaryFromACopyOfItsSession(t *testing.T) {
	r := newFoldRig(t, false)
	ocChild(r)
	r.child.AgentModel = "openrouter/qwen/qwen3-coder"
	var built []string
	r.st.Factory = func(id, model, effort string) (llm.Provider, error) {
		built = append(built, id+"|"+model+"|"+effort)
		return r.fake, nil
	}
	r.open(t)
	if len(built) != 1 || built[0] != programs.IDOpenCode+"|openrouter/qwen/qwen3-coder|" {
		t.Fatalf("providers built %q", built)
	}
	reqs := r.fake.AllRequests()
	if len(reqs) != 1 || reqs[0].ForkFrom != ocSession || reqs[0].Dir != r.cwt || reqs[0].OneShot {
		t.Fatalf("requests %+v", reqs)
	}
	if f := r.st.fold; f.Summary != foldSummaryText || !f.Forked || f.Tail {
		t.Errorf("fold = summary %q forked %v tail %v", f.Summary, f.Forked, f.Tail)
	}
	r.press(t, "y")
	if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
		t.Errorf("the parent's branch does not have b.txt (notice %q)", r.h.notice)
	}
}

func TestTheFoldIdentityOnOpenCodeNamesTheModelOfTheCopy(t *testing.T) {
	r := newFoldRig(t, false)
	ocChild(r)
	r.child.AgentModel = "openrouter/qwen/qwen3-coder"
	if err := os.MkdirAll(r.h.ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(r.h.ws.RolesDir(), "fold.md"), "---\nname: Fold\nkind: headless\nbackend: opencode\nmodel: opencode/big-pickle\n---\nSummarize.\n")
	var built []string
	r.st.Factory = func(id, model, effort string) (llm.Provider, error) {
		built = append(built, id+"|"+model)
		return r.fake, nil
	}
	r.open(t)
	if len(built) != 1 || built[0] != programs.IDOpenCode+"|opencode/big-pickle" {
		t.Fatalf("providers built %q", built)
	}
}

func TestAnOpenCodeAgentWithNoSessionOfArborsIsNotFoldedWithoutASummary(t *testing.T) {
	r := newFoldRig(t, false)
	ocChild(r)
	r.child.ResumeID = ""
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Not folded") {
		t.Errorf("fold open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if len(r.fake.AllRequests()) != 0 {
		t.Errorf("a summary was asked for: %+v", r.fake.AllRequests())
	}
}
