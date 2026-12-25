package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type givenModel struct{ model, from, was string }

type modelFromKey struct{}

var knownModels = modellist.Known

func (m *State) identityOn(role string, k programs.Kind) (workspace.Role, bool) {
	ws := m.host.Workspace()
	if role == "" || ws == nil || !k.Known() {
		return workspace.Role{}, false
	}
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return workspace.Role{}, false
	}
	r, ok := workspace.FindRole(roles, role)
	return r.WorkerOn(k.ID), ok
}

func identityModel(ctx context.Context, opts tmuxdesk.StartOptions, on workspace.Role) (string, bool) {
	if on.Model == "" || on.Effort == "" || !programs.ByProgram(opts.Program).Launch().ListedEfforts {
		return on.Model, true
	}
	opts.Model, opts.Effort = on.Model, on.Effort
	leveled, err := listedEffortModel(ctx, opts)
	return leveled.Model, err == nil
}

func (m *State) startedModelFrom(ctx context.Context, opts tmuxdesk.StartOptions, role string, pos startPos) string {
	if role == "" {
		return plainModelFrom(opts.Model)
	}
	k := programs.ByProgram(programOf(opts.Program))
	on, ok := m.identityOn(role, k)
	if !ok {
		return ""
	}
	own, _ := identityModel(ctx, opts, on)
	named := pos.named
	if pos.request != "" {
		named = opts.Model != own && !(pos.shown && opts.Model == m.host.AgentModelSetting())
	}
	switch {
	case opts.Model == "" && on.Model != "":
		return tree.ModelDefault
	case opts.Model == "" || on.Model == "" && !named:
		return tree.ModelUnnamed
	case opts.Model == own && !named:
		return tree.ModelOfIdentity
	}
	return tree.ModelPicked
}

func plainModelFrom(model string) string {
	if model == "" {
		return tree.ModelUnnamed
	}
	return tree.ModelPicked
}

func (m *State) identityModelNow(ctx context.Context, opts *tmuxdesk.StartOptions, role, from string) context.Context {
	if tree.FollowsIdentity(from) {
		k := programs.ByProgram(programOf(opts.Program))
		on, ok := m.identityOn(role, k)
		switch {
		case !ok || on.Model != "" && workspace.CheckProgramModel(k.ID, on.Model) != "":
		case on.Model != "":
			if model, known := identityModel(ctx, *opts, on); known || opts.Model == "" {
				opts.Model, from = model, tree.ModelOfIdentity
			}
		case from == tree.ModelOfIdentity:
			opts.Model, from = "", tree.ModelUnnamed
		}
	}
	return context.WithValue(ctx, modelFromKey{}, from)
}

func modelGiven(ctx context.Context, opts tmuxdesk.StartOptions) givenModel {
	if from, _ := ctx.Value(modelFromKey{}).(string); from != "" {
		was, _ := ctx.Value(wasOnKey{}).(string)
		return givenModel{opts.Model, from, was}
	}
	return givenModel{}
}

func (b *roleBook) give(st tmuxdesk.Started, g givenModel) {
	if g.from == "" || st.Pane == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.given == nil {
		b.given = map[startedProcess]givenModel{}
	}
	b.given[startedProcess{st.Pane, st.PID}] = g
}

func (b *roleBook) takeGiven(pane string, pid int) (givenModel, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := startedProcess{pane, pid}
	g, ok := b.given[at]
	delete(b.given, at)
	return g, ok
}

func giveModel(t *tree.Manager, pane string, pid int, g givenModel) bool {
	given := false
	for _, n := range t.State().Nodes {
		if g.from != "" && n.Type == tree.NodeAgent && !n.Outside && n.Process.TmuxPane == pane && n.Process.TmuxPID == pid {
			n.AgentModel, n.ModelFrom, n.ModelWas, given = g.model, g.from, g.was, true
		}
	}
	return given
}

func (m *State) identityModelProblem(n *tree.Node) string {
	if n == nil || n.ModelRan != "" || !tree.FollowsIdentity(n.ModelFrom) {
		return ""
	}
	k := programs.ByRuntime(n.AgentRuntime)
	on, ok := m.identityOn(n.AgentRole, k)
	if !ok || on.Model == "" || on.Model == n.AgentModel {
		return ""
	}
	res, known := knownModels(k)
	if known && shownOf(n).changedFrom(n.AgentModel) && listedAs(k, res, n.ModelShown) != "" {
		return ""
	}
	says := "its identity " + common.CleanLine(n.AgentRole, 30) + " names the model " + common.CleanLine(on.Model, 60)
	if why := workspace.CheckProgramModel(k.ID, on.Model); why != "" {
		return says + ", which can't go to " + k.Name + ": " + common.CleanLine(why, 100)
	}
	if !known || res.Builtin || len(res.Models) == 0 {
		return ""
	}
	if _, _, listed := listedVariant(res.Models, on.Model); !listed {
		return says + ", which " + k.Name + " doesn't list: change it in the identity"
	}
	return ""
}
