package workspace

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func roleIn(t *testing.T, w *Workspace, file string) Role {
	t.Helper()
	r, err := parseRole(file, readFile(t, w.RolePath(file)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSwitchingAnIdentitysProgramKeepsItsModelAndEffortForTheOldOne(t *testing.T) {
	own := map[string][2]string{
		BackendClaudeCode: {"opus", "high"}, BackendCodex: {"gpt-5.5", "xhigh"}, BackendOpenCode: {"opencode/big-pickle", ""},
		BackendGrok: {"grok-4", "low"}, BackendAntigravity: {"gemini-4-hydrogen-high", "low"}, BackendMuse: {"muse-large", "ultra"},
	}
	for _, was := range RoleBackends() {
		for _, now := range RoleBackends() {
			if was == now {
				continue
			}
			w := newWS(t)
			text := "---\nname: Fx\nkind: agent\nbackend: " + was + "\n# a note\nmodel: " + own[was][0] + "\n"
			if e := own[was][1]; e != "" {
				text += "effort: " + e + "\n"
			}
			writeRole(t, w, "fx.md", text+"---\nBody.\n")
			notice, err := w.SetRoleField("fx.md", "backend", now)
			if err != nil {
				t.Fatalf("%s to %s: %v", was, now, err)
			}
			if !strings.Contains(notice, programs.ByID(was).Name+" keeps model "+own[was][0]) {
				t.Errorf("%s to %s: notice %q", was, now, notice)
			}
			r := roleIn(t, w, "fx.md")
			if on := r.On(now); r.Backend != now || r.Model != "" || r.Effort != "" || on.Model != "" || on.Effort != "" {
				t.Errorf("%s to %s starts on model %q effort %q", was, now, on.Model, on.Effort)
			}
			if on := r.On(was); on.Model != own[was][0] || on.Effort != own[was][1] {
				t.Errorf("%s to %s: %s kept %q %q", was, now, was, on.Model, on.Effort)
			}
			if err := setField(w, "fx.md", "backend", was); err != nil {
				t.Fatal(err)
			}
			r = roleIn(t, w, "fx.md")
			if r.Model != own[was][0] || r.Effort != own[was][1] || len(r.Models) != 0 || len(r.Efforts) != 0 {
				t.Errorf("%s back from %s: %+v", was, now, r)
			}
			if got := readFile(t, w.RolePath("fx.md")); !strings.Contains(got, "# a note\n") || !strings.HasSuffix(got, "---\nBody.\n") {
				t.Errorf("file:\n%s", got)
			}
		}
	}
}

func TestSwitchingAnIdentitysProgramTakesTheNewProgramsOwnLines(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "fx.md", "---\nname: Fx\nkind: agent\nbackend: claudecode\nmodel: opus\nmodel.grok: grok-4\neffort.grok: low\nmodel.muse: muse-large\n---\nBody.\n")
	if err := setField(w, "fx.md", "backend", "grok"); err != nil {
		t.Fatal(err)
	}
	r := roleIn(t, w, "fx.md")
	if r.Model != "grok-4" || r.Effort != "low" || r.Models["claudecode"] != "opus" || r.Models["muse"] != "muse-large" || len(r.Models) != 2 || len(r.Efforts) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestSwitchingAnIdentitysProgramRefusesAModelTheOldOneNeverTook(t *testing.T) {
	w := newWS(t)
	text := "---\nname: Fx\nkind: agent\nbackend: codex\nmodel: opus\n---\nBody.\n"
	writeRole(t, w, "fx.md", text)
	err := setField(w, "fx.md", "backend", "grok")
	if err == nil || !strings.Contains(err.Error(), "clear the model line first") {
		t.Errorf("err %v", err)
	}
	if got := readFile(t, w.RolePath("fx.md")); got != text {
		t.Errorf("file:\n%s", got)
	}
}
