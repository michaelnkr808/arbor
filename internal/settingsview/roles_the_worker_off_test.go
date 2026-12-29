package settingsview

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func workerFile(t *testing.T, text string) (*State, *answeringHost) {
	t.Helper()
	s, h := theWorker(t)
	writeTo(t, h.real.RolePath("worker.md"), text)
	s.reloadRoles(h, "worker.md")
	return s, h
}

func words(text string) string { return strings.Join(strings.Fields(ansi.Strip(text)), " ") }

func TestOnAndOffAgainGivesTheFileBack(t *testing.T) {
	for _, backend := range append(workspace.RoleBackends(), workspace.BackendAny) {
		plain := "model: acme/m1\neffort: high\n"
		if backend == workspace.BackendAny {
			plain = ""
		}
		if backend == "opencode" {
			plain = "model: acme/m1\n"
		}
		if backend == "claudecode" {
			plain = "model: opus\neffort: high\n"
		}
		text := "---\n# my notes\nname: Worker\nbackend: " + backend + "\n" + plain + "kind: worker\nmodel.muse: spark\nreplaces:  off\nwhen: small fixes\n---\n\nMy words.\n\n"
		s, h := workerFile(t, text)
		path := h.real.RolePath("worker.md")
		if tag := workerRow(t, s); tag != "off" {
			t.Fatalf("%s: %q, %q", backend, tag, s.RoleMessage())
		}
		setField(t, s, h, workspace.ReplacesKey, "no")
		if copies, _ := os.ReadDir(h.real.BackupsDir()); len(copies) != 0 {
			t.Errorf("%s: no on no wrote the file", backend)
		}
		setField(t, s, h, workspace.ReplacesKey, "yes")
		if tag := workerRow(t, s); tag != "on" {
			t.Errorf("%s: tag %q", backend, tag)
		}
		setField(t, s, h, workspace.ReplacesKey, "no")
		if data, _ := os.ReadFile(path); string(data) != text {
			t.Errorf("%s came back as\n%s", backend, data)
		}
	}
}

func TestOffSaysWhichOtherWorkerTakesThePlace(t *testing.T) {
	s, h := theWorker(t)
	writeTo(t, h.real.RolePath("mine.md"), "---\nname: Mine\nkind: worker\nwhen: any task\nreplaces: own\nmodel.codex: gpt-test\n---\nDo it.\n")
	s.reloadRoles(h, "worker.md")
	selectRow(t, s, "Worker")
	if text := words(s.Detail(h, 100, 40)); !strings.Contains(text, "Codex: Arbor is checking") {
		t.Errorf("%s", text)
	}
	roles, _, _ := h.real.LoadRoles()
	on := map[string]workspace.HelperAnswer{}
	for _, id := range workspace.RoleBackends() {
		if programs.ByID(id).Has(programs.WorkerHelpers) {
			on[id] = workspace.HelperAnswer{Calls: map[string]string{"mine.md": "x"}}
		}
	}
	on["muse"] = workspace.HelperAnswer{Kept: []workspace.HelperLeft{{File: "mine.md", Native: []string{"general-purpose"}, Own: "/a.md"}}}
	on["opencode"] = workspace.HelperAnswer{None: "it is not on this computer"}
	h.answers = workspace.NewHelperAnswers(roles, on)
	text := words(s.Detail(h, 100, 40))
	for _, want := range []string{"Claude Code: your worker Mine ", "Codex: your worker Mine (gpt-test) ", "OpenCode: its own ", "Muse Code: you have your own, and yours is kept: /a.md ", "Off: no agent is handed this Worker"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "each program uses its own helper") {
		t.Errorf("%s", text)
	}
}

func TestACopyOfTheOffWorkerSaysItIsOff(t *testing.T) {
	s, h := theWorker(t)
	selectRow(t, s, "Worker")
	keysPress(s, h, "v")
	s.page.roles.input.SetValue("Mine")
	keysPress(s, h, "enter")
	if !strings.Contains(h.notice, "It is off too") || !strings.Contains(h.notice, "replaces") {
		t.Errorf("%q", h.notice)
	}
}

func TestTheTurnQuestionShowsItsAnswerKeysInASmallWindow(t *testing.T) {
	s, h := identities(t)
	selectRow(t, s, "Worker")
	keysPress(s, h, "t")
	for _, size := range [][2]int{{96, 32}, {22, 20}, {22, 11}, {22, 8}, {22, 6}, {12, 4}, {22, 3}} {
		text := words(s.Detail(h, size[0], size[1]))
		if !strings.Contains(text, "y/n") {
			t.Errorf("%v: no y/n:\n%s", size, text)
		}
		if size[0] >= 22 && size[1] >= 6 && (!strings.Contains(text, "becomes kind: worker") || !strings.Contains(text, "replaces: off is added")) {
			t.Errorf("%v: not what would change:\n%s", size, text)
		}
	}
}

func TestAnIdentityOfAnotherKindNamedWorkerIsExplainedAndHasAWayOut(t *testing.T) {
	for _, kind := range []string{"agent", "review"} {
		for _, key := range []string{"t", "enter"} {
			s, h := workerFile(t, "---\nname: Worker\nkind: "+kind+"\nbackend: codex\n---\nMine.\n")
			before, _ := os.ReadFile(h.real.RolePath("worker.md"))
			if tag := workerRow(t, s); tag != "off" {
				t.Fatalf("%s: tag %q", kind, tag)
			}
			at := slices.IndexFunc(s.page.roles.entries(), func(e roleEntry) bool { return e.kind == entryNoWorker })
			s.page.cursors[TabRoles] = at
			if text := words(s.Detail(h, 100, 40)); !strings.Contains(text, "worker.md") || !strings.Contains(text, "kind "+kind) || !strings.Contains(text, "t makes it the Worker") {
				t.Errorf("%s: %s", kind, text)
			}
			keysPress(s, h, key)
			if text := words(s.Detail(h, 100, 40)); s.RoleMode() != RoleTurn || !strings.Contains(text, "kind: "+kind+" becomes kind: worker") {
				t.Errorf("%s: %s", kind, text)
			}
			keysPress(s, h, "n")
			if after, _ := os.ReadFile(h.real.RolePath("worker.md")); string(after) != string(before) {
				t.Errorf("%s: changed without a yes", kind)
			}
			keysPress(s, h, key, "y")
			if sel := s.SelectedRole(); sel.Role == nil || !sel.Role.IsOff() || sel.Role.Prompt != "Mine." {
				t.Errorf("%s: %+v %q", kind, sel, s.RoleMessage())
			}
		}
	}
}

func TestAPromptChangedInTheEditorSaysOnceThatRunningAgentsKeepTheirs(t *testing.T) {
	for _, own := range []bool{true, false} {
		s, h := theWorker(t)
		path := h.real.RolePath("worker.md")
		if !own {
			path = h.home + "/prompt.md"
			writeTo(t, path, "One.\n")
			writeTo(t, h.real.RolePath("worker.md"), "---\nname: Worker\nkind: worker\nwhen: x\nreplaces: off\nbackend: codex\nprompt_file: "+path+"\n---\n")
			s.reloadRoles(h, "worker.md")
		}
		edit := func(more string) string {
			selectRow(t, s, "Worker")
			h.notice = ""
			keysPress(s, h, "e")
			data, _ := os.ReadFile(path)
			writeTo(t, path, string(data)+more)
			s.HandleRoleEdited(h, RoleEditedMsg{File: "worker.md"})
			return h.notice
		}
		if got := edit("More.\n"); got != "" {
			t.Errorf("said while off: %q", got)
		}
		if _, err := h.real.SetRoleField("worker.md", workspace.ReplacesKey, workspace.ReplacesOwn); err != nil {
			t.Fatal(err)
		}
		s.reloadRoles(h, "worker.md")
		if got := edit(""); got != "" {
			t.Errorf("said with nothing changed: %q", got)
		}
		if got := edit("More.\n"); !strings.Contains(got, runningNotice) {
			t.Errorf("not said: %q", got)
		}
		if got := edit("More.\n"); got != "" {
			t.Errorf("said twice: %q", got)
		}
	}
}
