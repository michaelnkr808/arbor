package review

import (
	"errors"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm/headless"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the model choice of the picker.
//
// The idea in plain words: the reviewer identity names a model, and that stays
// the default. At the moment of a review you can step to a stronger or a
// cheaper one with h and l (or the arrows). The choice lives in the picker
// only; nothing is written back to the identity file, and a review started
// without the picker (the automatic one, arbor check, an agent action) never
// sees it.

// MaxModelText is how much of a model name is kept: generous, so the posted
// comment names the model in full; the screen clips by width where it draws.
const MaxModelText = 120

// DefaultWord is how the picker and the pane name "no model of its own": the
// last entry of a Claude list, and a Codex role that names no model.
const DefaultWord = "default"

// ModelRow is the model choice of one role in the picker.
type ModelRow struct {
	Options []string // "" is "default"
	Start   int      // the option the role itself resolves to
	At      int      // the option chosen now
}

// Changed says the choice is not the role's own.
func (m ModelRow) Changed() bool { return m.At != m.Start }

// Model is the chosen option, "" for default.
func (m ModelRow) Model() string { return m.Options[m.At] }

// Step moves the choice by delta and stops at the ends: no wrap.
func (m *ModelRow) Step(delta int) {
	m.At = min(max(m.At+delta, 0), len(m.Options)-1)
}

// ModelWord is a model as shown: "" is "default".
func ModelWord(model string) string {
	if model == "" {
		return DefaultWord
	}
	return model
}

// ResolvedModel is the model a review of this role runs on when nobody
// chooses: the role's own, else (Claude Code) the model chosen in Settings,
// else Arbor's default. A Codex role that names none gives "" (Codex picks).
func ResolvedModel(h Host, role workspace.Role) string {
	if role.Model != "" || role.Backend == workspace.BackendCodex || role.Backend == workspace.BackendOpenCode {
		return role.Model
	}
	id := providerID(role.Backend)
	if m := h.ModelSetting(id); m != "" {
		return m
	}
	return keys.DefaultModel(id)
}

// modelRow builds the list of a role: Claude Code has the shared Claude list
// only (a Claude review always runs on a named model, so there is no
// "default" word); Codex has the role's own model (if any) then "default",
// which passes no -m. The
// role's own model starts selected, and is added first when it is not in the
// list (a full name in the identity file).
func modelRow(h Host, role workspace.Role) ModelRow {
	own := ResolvedModel(h, role)
	var opts []string
	switch role.Backend {
	case workspace.BackendCodex:
		opts = codexOptions(h, own)
	case workspace.BackendOpenCode:
		opts = openCodeOptions(own)
	default:
		opts = slices.Clone(keys.ClaudeModels)
		if own != "" && !slices.Contains(opts, own) {
			opts = append([]string{own}, opts...)
		}
	}
	at := slices.Index(opts, own)
	return ModelRow{Options: opts, Start: at, At: at}
}

func openCodeOptions(own string) []string {
	if own == "" {
		return []string{""}
	}
	return []string{own, ""}
}

// modelRows builds the rows for the picker's roles.
func modelRows(h Host, roles []workspace.Role) []ModelRow {
	rows := make([]ModelRow, len(roles))
	for i, r := range roles {
		rows[i] = modelRow(h, r)
	}
	return rows
}

// providers is every provider a review can run on, in the order Tab cycles
// through them. A new provider is one more entry here and one more case in
// modelsFor (and in start, where it is run).
var providers = []string{workspace.BackendClaudeCode, workspace.BackendCodex}

func reviewProviders() []string {
	out := slices.Clone(providers)
	if programs.ByID(programs.IDOpenCode).OnPath(nil) {
		out = append(out, workspace.BackendOpenCode)
	}
	return out
}

// ProviderChoice is the provider choice of one role in the picker: Tab steps
// At through Backends (and wraps), and each provider keeps its own model row
// while you look at another.
type ProviderChoice struct {
	Backends []string   // the providers on offer; empty for a role that can't switch
	Start    int        // the role's own provider
	At       int        // the provider chosen now
	Rows     []ModelRow // the model row of each provider (the one at At is rv.Models)
	Problem  string     // why the provider chosen now can't run, "" when it can
}

// Switched says the provider is not the role's own.
func (c ProviderChoice) Switched() bool { return len(c.Backends) > 1 && c.At != c.Start }

// modelsFor is the one place that says which models a provider offers a role.
// On the role's own provider it is the role's own list. On another provider it
// never carries a name over from the role's provider: Claude Code gets its
// list, starting on the Settings model; Codex gets Codex's own list once it is
// read (see codexOptions), starting on the Settings model (else Arbor's
// default), and "default" (no -m), without repeats.
func modelsFor(h Host, role workspace.Role, backend string) ModelRow {
	if backend == role.Backend {
		return modelRow(h, role)
	}
	other := workspace.Role{Backend: backend}
	own := ResolvedModel(h, other)
	var opts []string
	switch backend {
	case workspace.BackendCodex:
		own = h.ModelSetting(keys.Codex)
		if own == "" {
			own = keys.DefaultModel(keys.Codex)
		}
		opts = codexOptions(h, own)
	case workspace.BackendOpenCode:
		opts = openCodeOptions(own)
	default:
		opts = slices.Clone(keys.ClaudeModels)
		if own != "" && !slices.Contains(opts, own) {
			opts = append([]string{own}, opts...)
		}
	}
	at := slices.Index(opts, own)
	return ModelRow{Options: opts, Start: at, At: at}
}

// providerChoices builds the provider choice of each role, and the model rows
// to start from (each role's own).
func providerChoices(h Host, roles []workspace.Role) ([]ModelRow, []ProviderChoice) {
	rows := make([]ModelRow, len(roles))
	choices := make([]ProviderChoice, len(roles))
	for i, r := range roles {
		rows[i] = modelRow(h, r)
		backends := reviewProviders()
		start := slices.Index(backends, r.Backend)
		if start < 0 { // another backend: refused anyway, nothing to switch
			continue
		}
		c := ProviderChoice{Backends: backends, Start: start, At: start}
		for _, b := range backends {
			c.Rows = append(c.Rows, modelsFor(h, r, b))
		}
		choices[i] = c
	}
	return rows, choices
}

// modelNote is the dim words after a changed choice: what the role usually
// runs on. One wording for every case (an identity with no model of its own
// runs on the Settings model or Arbor's default, which is not "says"). After a
// provider switch it names the provider too.
func modelNote(m ModelRow, c ProviderChoice) string {
	if c.Switched() {
		own := c.Rows[c.Start]
		return "(usually " + common.BackendName(c.Backends[c.Start]) + ", " + common.CleanLine(ModelWord(own.Options[own.Start]), 30) + ")"
	}
	if !m.Changed() {
		return ""
	}
	return "(usually " + common.CleanLine(ModelWord(m.Options[m.Start]), 30) + ")"
}

// notReady is why a review can't run on this provider right now, or "". It
// asks the same places Start does, so the row and Enter agree.
func notReady(h Host, backend, model string) string {
	switch backend {
	case workspace.BackendCodex:
		if !h.Deps().CodexClient().Available() {
			return common.CleanLine(h.CodexMissing().Error(), 160)
		}
	default:
		_, err := h.NewProvider(providerID(backend), model, "")
		switch {
		case errors.Is(err, headless.ErrNotInstalled):
			return common.CleanLine(h.ClaudeMissing().Error(), 160)
		case errors.Is(err, opencodep.ErrNotInstalled):
			return errOpenCodeMissing.Error()
		}
	}
	return ""
}

// cycleProvider is Tab: the next provider for the role under the cursor, with
// that provider's own models. Nothing is written to the role.
func (rv *State) cycleProvider(h Host) {
	if rv.Cursor >= len(rv.Switch) || rv.Cursor >= len(rv.Models) || len(rv.Switch[rv.Cursor].Backends) < 2 {
		return
	}
	c := &rv.Switch[rv.Cursor]
	c.Rows[c.At] = rv.Models[rv.Cursor]
	c.At = (c.At + 1) % len(c.Backends)
	rv.Models[rv.Cursor] = c.Rows[c.At]
	rv.refreshProblem(h)
}

// refreshProblem looks again at why the provider chosen for the role under the
// cursor can't run (its own provider or another one: one check for both), so the
// row is marked and Enter's refusal agrees with it.
func (rv *State) refreshProblem(h Host) {
	i := rv.Cursor
	if i >= len(rv.Switch) || i >= len(rv.Models) || len(rv.Switch[i].Backends) < 2 {
		return
	}
	c := &rv.Switch[i]
	c.Problem = notReady(h, c.Backends[c.At], rv.Models[i].Model())
}

// choice is what Enter starts the role cursor is on with: nil when nothing was
// changed (the same start as without the picker).
func (rv *State) choice() *choice {
	i := rv.Cursor
	if i >= len(rv.Models) {
		return nil
	}
	var c ProviderChoice
	if i < len(rv.Switch) {
		c = rv.Switch[i]
	}
	if !c.Switched() && !rv.Models[i].Changed() {
		return nil
	}
	ch := &choice{backend: rv.Roles[i].Backend, model: rv.Models[i].Model()}
	if c.Switched() {
		ch.backend = c.Backends[c.At]
	}
	return ch
}

// switchedNotes are the plain dim lines about what a provider switch does to
// the role: Codex's review takes no prompt, and the role's effort is not passed
// on (its words differ between the providers). Nothing for a role that was not
// switched.
func switchedNotes(r workspace.Role, c ProviderChoice) []string {
	var notes []string
	if promptIgnored(r, c) {
		notes = append(notes, "Codex reviews with its own instructions: this identity's prompt is not used.")
	}
	if c.Switched() && r.Effort != "" {
		notes = append(notes, "Effort: the provider's default, not this identity's.")
	}
	return notes
}

// promptIgnored says the role has a prompt that the provider it runs on now
// will not use (Codex's review takes none), whether it is the role's own
// provider or a switch.
func promptIgnored(r workspace.Role, c ProviderChoice) bool {
	active := r.Backend
	if len(c.Backends) > 0 {
		active = c.Backends[c.At]
	}
	return active == workspace.BackendCodex && (strings.TrimSpace(r.Prompt) != "" || r.PromptFile != "")
}
