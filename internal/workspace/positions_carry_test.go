package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A position follows its agent to a new name (a restart gave name-2 its plain
// name back): a specialist in place, a lead as the lead, a stale entry for the
// new name folded in; nothing moves onto the lead's name, and a name with no
// position changes nothing.
func TestCarryPositionsMovesTheMark(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "plan-2"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"lit", "exp-2", "exp", "pres"} {
		if err := w.AddSpecialist(p.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.CarryPositions(p.ID, "exp-2", "exp"); err != nil {
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); !slices.Equal(got.Specialists, []string{"lit", "exp", "pres"}) {
		t.Errorf("specialist moved: %q", got.Specialists)
	}
	if err := w.CarryPositions(p.ID, "plan-2", "plan"); err != nil {
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); got.Lead != "plan" {
		t.Errorf("lead moved: %+v", got)
	}
	if err := w.CarryPositions(p.ID, "lit", "plan"); err != nil {
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); got.Lead != "plan" || !got.IsSpecialist("lit") || got.IsSpecialist("plan") {
		t.Errorf("a specialist was moved onto the lead's name: %+v", got)
	}
	if err := w.CarryPositions(p.ID, "nobody-2", "nobody"); err != nil {
		t.Fatal(err)
	}
	if got := projectOf(t, w, p.ID); got.IsSpecialist("nobody") {
		t.Errorf("a name with no position got one: %+v", got)
	}
}

// A compose with FormerName gives the renamed agent the position it held
// under its old name, before projects.json has caught up.
func TestComposeWithFormerNameKeepsThePosition(t *testing.T) {
	w, p := briefProject(t)
	if err := w.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddSpecialist(p.ID, "exp-2"); err != nil {
		t.Fatal(err)
	}
	read := func(pos Positions) string {
		t.Helper()
		path, _, err := w.ComposeAgentPromptWith(p.ID, "exp", "", false, pos)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		return string(data)
	}
	if got := read(Positions{}); strings.Contains(got, "You are a specialist in") {
		t.Errorf("without the former name:\n%s", got)
	}
	if got := read(Positions{FormerName: "exp-2"}); !strings.HasPrefix(got, "You are a specialist in") {
		t.Errorf("with the former name:\n%s", got)
	}
	if got := projectOf(t, w, p.ID); !slices.Equal(got.Specialists, []string{"exp-2"}) {
		t.Errorf("a compose changed projects.json: %q", got.Specialists)
	}
}

// A conversation's kept identity is found by its id only, never stores one of
// Arbor's composed prompts as the identity, and refuses ids that are no
// plain session ids.
func TestKeptIdentityRecords(t *testing.T) {
	w, p := briefProject(t)
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("Role words.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.KeepIdentity("conv-1", KeptIdentity{Source: role, Text: "Role words.\n", IdentityBody: "own"}); err != nil {
		t.Fatal(err)
	}
	if k, ok := w.KeptIdentityOf("conv-1"); !ok || k.Source != role || k.Text != "Role words.\n" || k.IdentityBody != "own" {
		t.Errorf("read back: %+v %v", k, ok)
	}
	if _, ok := w.KeptIdentityOf("conv-2"); ok {
		t.Error("another conversation has the record")
	}
	composed := w.BriefPromptPath(p.ID, "exp")
	if err := w.KeepIdentity("conv-3", KeptIdentity{Source: composed, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.KeptIdentityOf("conv-3"); ok {
		t.Error("a composed prompt was kept as an identity")
	}
	if err := w.KeepIdentity("../x", KeptIdentity{Source: role, Text: "x"}); err == nil {
		t.Error("a path as session id was taken")
	}
}
