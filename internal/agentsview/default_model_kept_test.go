package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func litIdentity(t *testing.T, ws *workspace.Workspace, k programs.Kind, kind, model string) {
	t.Helper()
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	lines := "kind: agent\nbackend: " + k.ID + "\n"
	if kind == "worker" {
		lines = "kind: worker\nwhen: a small job\n"
	}
	if model != "" {
		lines += "model." + k.ID + ": " + model + "\n"
	}
	if err := os.WriteFile(ws.RolePath("lit.md"), []byte("---\nname: Lit\n"+lines+"---\nHi.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	roles, problems, err := ws.LoadRoles()
	if r, ok := workspace.FindRole(roles, "Lit"); err != nil || !ok || r.WorkerOn(k.ID).Model != model {
		t.Fatalf("the identity file: %+v %v %v", r, problems, err)
	}
}

func startedAsIdentity(t *testing.T, k programs.Kind, named, model string, set bool) StartedAgent {
	t.Helper()
	standIns(t, "codex", "grok", "agy", "muse", "opencode")
	r := newRoleRig(t)
	r.s.desk.CodexBin = "/usr/bin/true"
	litIdentity(t, r.h.ws, k, "agent", named)
	program := k.Program
	if k.IsClaudeCode() {
		program = ""
	}
	withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: program, Model: named, PromptFile: r.role}})
	role := workspace.Role{Name: "Lit", Kind: workspace.RoleAgent, Backend: k.ID, Model: named}
	c := AgentChoice{Kind: choiceRole, Role: role, Target: startTarget{Id: r.alpha.ID, Dir: r.alpha.Path}, onProgram: k.ID, Model: model, ModelSet: set, from: &agentPicker{}}
	cmd := r.s.startAgent(c, "lit")
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	r.run(t, cmd)
	got, ok := r.s.agents.Started["lit"]
	if !ok || got.Role != "Lit" || got.Model != model {
		t.Fatalf("started %v, noted %+v, notice %q", ok, got, r.h.notice)
	}
	return got
}

func eachIdentityProgram(t *testing.T, check func(t *testing.T, k programs.Kind)) {
	t.Helper()
	n := 0
	for _, k := range programs.All() {
		if k.Allows(programs.StartIdentity) {
			n++
			t.Run(k.Name, func(t *testing.T) { check(t, k) })
		}
	}
	if n != 6 {
		t.Errorf("%d programs start identities, want 6", n)
	}
}

func modelsFor(k programs.Kind) (before, now string) {
	switch {
	case k.IsClaudeCode():
		return "sonnet", "opus"
	case k.IsCodex():
		return "gpt-5.4", "gpt-5.5"
	case k.IsOpenCode():
		return "opencode/big-pickle", ocPicked
	}
	return "model-before", "model-now"
}

func TestAStartRecordsWhereItsModelCameFrom(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		before, now := modelsFor(k)
		for _, c := range []struct {
			named, model string
			set          bool
			want         string
		}{
			{now, now, false, tree.ModelOfIdentity},
			{now, "", true, tree.ModelDefault},
			{now, before, true, tree.ModelPicked},
			{now, now, true, tree.ModelPicked},
			{"", "", false, tree.ModelUnnamed},
			{"", "", true, tree.ModelUnnamed},
			{"", now, true, tree.ModelPicked},
		} {
			if got := startedAsIdentity(t, k, c.named, c.model, c.set); got.ModelFrom != c.want {
				t.Errorf("identity on %q, started on %q (set %v): from %q, want %q", c.named, c.model, c.set, got.ModelFrom, c.want)
			}
		}
	})
}

func TestAWorkersStartRecordsWhereItsModelCameFrom(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		before, now := modelsFor(k)
		for _, c := range []struct{ named, asked, want string }{
			{now, "", tree.ModelOfIdentity},
			{now, before, tree.ModelPicked},
			{"", "", tree.ModelUnnamed},
			{"", before, tree.ModelPicked},
		} {
			r, _ := workerRig(t)
			litIdentity(t, r.h.ws, k, "worker", c.named)
			withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: k.Program, Model: c.named, PromptFile: promptFileWith(t, "Hi.\n")}})
			s := approvedWorker(t, r, k.ID, "")
			s.Craft, s.Model = "Lit", c.asked
			cmd, why := r.s.StartWorker(s)
			if cmd == nil || why != "" {
				t.Fatalf("why %q", why)
			}
			msg, _ := cmd().(AgentStartedMsg)
			if msg.Err != nil || msg.Role != "Lit" || msg.ModelFrom != c.want {
				t.Errorf("identity on %q, asked for %q: %v, role %q, model %q from %q, want %q", c.named, c.asked, msg.Err, msg.Role, msg.Model, msg.ModelFrom, c.want)
			}
		}
	})
}

func closedAndStarted(t *testing.T, s *State, k programs.Kind, dir string) error {
	t.Helper()
	var err error
	switch {
	case k.IsClaudeCode():
		_, err = s.StartFreshAs(t.Context(), dir, "lit", false, "")
	case k.IsCodex():
		_, err = s.StartCodexFresh(t.Context(), dir, "lit", false, "", "")
	case k.IsOpenCode():
		id, idErr := tmuxdesk.NewOpenCodeSessionID()
		if idErr != nil {
			return idErr
		}
		_, err = s.StartOpenCodeFresh(t.Context(), dir, "lit", id)
	case k.IsGrok():
		_, err = s.StartGrokFresh(t.Context(), dir, "lit", "5b6c7d8e-4444-4abc-9def-0123456789ab")
	default:
		_, err = s.StartScreenFresh(t.Context(), k, dir, "lit", false, "")
	}
	return err
}

type modelRecord struct{ model, from string }

func againOnEveryPath(t *testing.T, k programs.Kind, kind string, had modelRecord, identity, started string, want modelRecord) {
	t.Helper()
	standIns(t, "codex", "grok", "agy", "muse", "opencode")
	for _, path := range []string{"w and :restart", "R", ":close"} {
		r, calls := resumeRig(t)
		r.s.desk.CodexBin = "/usr/bin/true"
		r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return nil })
		litIdentity(t, r.h.ws, k, kind, identity)
		withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: k.Program, Model: identity, PromptFile: promptFileWith(t, "Hi.\n")}})
		n, err := r.h.tree.AddAgentNode(tree.RootID, "lit", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		id := "sess-1"
		if k.IsOpenCode() {
			id = ocNamed
		} else if !k.IsClaudeCode() {
			id = againConversation
		}
		if k.IsCodex() {
			codexThreadForRig(t, r, id)
		}
		for _, a := range againAgents() {
			if a.id == k.ID {
				a.onPath(t)
				a.keeps(t, r.h.home, r.alpha.Path)
			}
		}
		n.ClaudeID, n.Kept, n.AgentRuntime, n.AgentRole, n.Process.TmuxSession, n.ResumeID = "lit", true, k.Runtime, "Lit", "lit", id
		n.AgentModel, n.ModelFrom = had.model, had.from
		r.s.syncRoles()
		spec := RestoreSpec{Runtime: k.Runtime, ID: id, Dir: r.alpha.Path, Name: "lit", Role: "Lit", Model: had.model, ModelFrom: had.from}
		switch path {
		case "R":
			_, err = r.s.RestoreAgent(t.Context(), spec)
		case ":close":
			err = closedAndStarted(t, r.s, k, r.alpha.Path)
		default:
			_, err = r.s.ResumeAgent(t.Context(), k.Runtime, id, r.alpha.Path, "lit", false)
		}
		if err != nil || len(*calls) != 1 {
			t.Fatalf("%s: err %v, starts %+v", path, err, *calls)
		}
		if got := (*calls)[0].Model; got != started {
			t.Errorf("%s: started on %q, want %q", path, got, started)
		}
		n.Process.TmuxPane, n.Process.TmuxPID = "%5", 55
		r.s.NoteRestarted(spec, Restored{Name: "lit", Pane: "%5", PID: 55})
		st := r.s.agents.Started["lit"]
		if (modelRecord{n.AgentModel, n.ModelFrom}) != want || (modelRecord{st.Model, st.ModelFrom}) != want {
			t.Errorf("%s: recorded %q from %q, noted %q from %q, want %+v", path, n.AgentModel, n.ModelFrom, st.Model, st.ModelFrom, want)
		}
	}
}

func TestAStartAgainFollowsTheIdentityUnlessThePersonChoseTheModel(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		before, now := modelsFor(k)
		asBefore := ""
		if k.IsClaudeCode() || k.IsOpenCode() {
			asBefore = now
		}
		for name, c := range map[string]struct {
			had               modelRecord
			identity, started string
			want              modelRecord
		}{
			"the identity's model was edited":     {modelRecord{before, tree.ModelOfIdentity}, now, now, modelRecord{now, tree.ModelOfIdentity}},
			"the identity got a model":            {modelRecord{"", tree.ModelUnnamed}, now, now, modelRecord{now, tree.ModelOfIdentity}},
			"the identity's model was taken away": {modelRecord{before, tree.ModelOfIdentity}, "", "", modelRecord{"", tree.ModelUnnamed}},
			"nobody named one, still":             {modelRecord{before, tree.ModelUnnamed}, "", before, modelRecord{before, tree.ModelUnnamed}},
			"picked by name":                      {modelRecord{before, tree.ModelPicked}, now, before, modelRecord{before, tree.ModelPicked}},
			"default picked":                      {modelRecord{"", tree.ModelDefault}, now, "", modelRecord{"", tree.ModelDefault}},
			"no record, no model":                 {modelRecord{}, now, asBefore, modelRecord{}},
			"no record, a model":                  {modelRecord{before, ""}, now, before, modelRecord{before, ""}},
		} {
			for _, kind := range []string{"agent", "worker"} {
				t.Run(name+", "+kind, func(t *testing.T) { againOnEveryPath(t, k, kind, c.had, c.identity, c.started, c.want) })
			}
		}
	})
}

func TestTheIdentitysModelIsLookedAtBeforeAnAgentIsStopped(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		before, now := modelsFor(k)
		r, _ := resumeRig(t)
		was, known := knownModels, false
		t.Cleanup(func() { knownModels = was })
		knownModels = func(programs.Kind) (modellist.Result, bool) {
			return modellist.Result{Models: []modellist.Model{{Name: before}}}, known
		}
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentRole: "Lit", AgentModel: before, ModelFrom: tree.ModelOfIdentity}
		litIdentity(t, r.h.ws, k, "agent", now)
		if why := r.s.identityModelProblem(n); why != "" {
			t.Errorf("no list known: %q", why)
		}
		known = true
		if why := r.s.StartAgainRefusal(n); !strings.Contains(why, now) || !strings.Contains(why, k.Name+" doesn't list") {
			t.Errorf("a model %s does not list: %q", k.Name, why)
		}
		n.ModelFrom = tree.ModelPicked
		if why := r.s.identityModelProblem(n); why != "" {
			t.Errorf("a picked model: %q", why)
		}
		n.ModelFrom = tree.ModelOfIdentity
		litIdentity(t, r.h.ws, k, "agent", before)
		if why := r.s.identityModelProblem(n); why != "" {
			t.Errorf("the model it runs on: %q", why)
		}
	})
}

func TestAStartTakenBackKeepsTheModelItWasGiven(t *testing.T) {
	shortLateWait(t)
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		before, now := modelsFor(r.k)
		n := r.stopped(t, "keen")
		n.AgentRole, n.AgentModel, n.ModelFrom = "Lit", before, tree.ModelOfIdentity
		litIdentity(t, r.h.ws, r.k, "agent", now)
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "keen", Dir: r.alpha.Path, Resume: r.conv(), ProjectID: r.alpha.ID, NoLeftover: true, Model: before}
		ctx := r.s.identityModelNow(context.Background(), &opts, "Lit", n.ModelFrom)
		r.lateOnce()
		if _, _, err := r.s.startAgain()(ctx, opts, 0); !tmuxdesk.StartUnsure(err) {
			t.Fatalf("err %v", err)
		}
		r.heal(t)
		if n.AgentModel != now || n.ModelFrom != tree.ModelOfIdentity {
			t.Errorf("recorded %q from %q", n.AgentModel, n.ModelFrom)
		}
	})
}

func TestAClaudeAgentOnDefaultComesBackOnDefault(t *testing.T) {
	r := newRoleRig(t)
	r.h.resolved.Model = "opus"
	r.recordNode(t, "picked", "Lead", "", "")
	r.recordNode(t, "unmarked", "Lead", "", "")
	for _, n := range r.h.tree.State().Nodes {
		if n.Process.TmuxSession == "picked" {
			n.ModelFrom = tree.ModelDefault
		}
	}
	r.s.syncRoles()
	for name, want := range map[string]string{"picked": "", "unmarked": "opus"} {
		if got := r.resume(t, name); got.Model != want || got.PromptFile != r.role {
			t.Errorf("%s resumed on %q, want %q", name, got.Model, want)
		}
		if got := r.restore(t, RestoreSpec{Name: name, Role: "Lead", ModelFrom: map[bool]string{true: tree.ModelDefault}[want == ""]}); got.Model != want {
			t.Errorf("%s restored on %q, want %q", name, got.Model, want)
		}
		if _, err := r.s.StartFreshAs(context.Background(), r.alpha.Path, name, false, ""); err != nil {
			t.Fatal(err)
		}
		if got := r.opts[len(r.opts)-1]; got.Model != want {
			t.Errorf("%s closed and started on %q, want %q", name, got.Model, want)
		}
	}
}

func TestAnOpenCodeAgentOnDefaultComesBackOnDefault(t *testing.T) {
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ox := tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt, Model: ocPicked}
	paths := map[string]func(r *branchRig, byDefault bool) error{
		"w and :restart": func(r *branchRig, _ bool) error {
			_, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false)
			return err
		},
		"R": func(r *branchRig, byDefault bool) error {
			_, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: ocNamed, Dir: r.alpha.Path, Name: "oc", Role: "Ox", ModelFrom: map[bool]string{true: tree.ModelDefault}[byDefault]})
			return err
		},
		":close": func(r *branchRig, _ bool) error {
			id, err := tmuxdesk.NewOpenCodeSessionID()
			if err == nil {
				_, err = r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", id)
			}
			return err
		},
	}
	for path, again := range paths {
		for _, byDefault := range []bool{true, false} {
			r, made := ocIdentityAgainRig(t, ox, "")
			for _, n := range r.h.tree.Children(tree.RootID) {
				if n.ClaudeID == "oc" {
					n.AgentModel, n.ModelFrom = "", map[bool]string{true: tree.ModelDefault}[byDefault]
				}
			}
			r.s.syncRoles()
			if err := again(r, byDefault); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			args := made()
			i := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "OPENCODE_CONFIG=") })
			named := false
			if i >= 0 {
				data, err := os.ReadFile(strings.TrimPrefix(args[i], "OPENCODE_CONFIG="))
				if err != nil {
					t.Fatal(err)
				}
				named = strings.Contains(string(data), ocPicked)
			}
			if named == byDefault {
				t.Errorf("%s, default picked %v: the identity's model in the start %v", path, byDefault, named)
			}
		}
	}
}

func TestEveryProgramOnDefaultIsRestoredOnDefault(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Allows(programs.StartIdentity) || k.IsOpenCode() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			standIns(t, "codex", "grok", "agy", "muse")
			r, calls := resumeRig(t)
			r.s.desk.CodexBin = "/usr/bin/true"
			r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return nil })
			withOnHost(r.s, r.h, map[string]tmuxdesk.StartOptions{k.ID: {Program: k.Program, Model: "named", PromptFile: promptFileWith(t, "Hi.\n")}})
			spec := RestoreSpec{Runtime: k.Runtime, Dir: r.alpha.Path, Name: "lit", Role: "Lit", NoConversation: true, ModelFrom: tree.ModelDefault}
			if k.IsClaudeCode() {
				spec.ID, spec.NoConversation = "sess-1", false
			}
			res, err := r.s.RestoreAgent(t.Context(), spec)
			if err != nil || len(*calls) != 1 || (*calls)[0].Model != "" {
				t.Fatalf("err %v, starts %+v", err, *calls)
			}
			r.s.NoteRestarted(spec, res)
			if got := r.s.agents.Started[res.Name]; got.ModelFrom != tree.ModelDefault {
				t.Errorf("the start again forgot it: %+v", got)
			}
		})
	}
}

func TestACopyOfAnOpenCodeAgentOnDefaultIsOnDefaultToo(t *testing.T) {
	r := ocBranchRig(t)
	r.parent.AgentModel, r.parent.AgentRole, r.parent.ModelFrom = "", "Ox", tree.ModelDefault
	r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: promptFileWith(t, "You are Ox.\n"), Model: ocPicked}
	r.branch(t, "try the other way")
	if len(r.opts) != 1 || r.opts[0].Model != "" {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	for name, st := range r.s.agents.Started {
		if st.Role != "Ox" || st.ModelFrom != tree.ModelDefault {
			t.Errorf("%s noted as %+v", name, st)
		}
	}
	if len(r.s.agents.Started) != 1 {
		t.Errorf("started %+v", r.s.agents.Started)
	}
}
