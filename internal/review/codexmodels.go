package review

import (
	"context"
	"errors"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// ModelsMsg is the answer of the read of Codex's own model list. Builtin
// says it is the list built into the installed Codex, read because Codex
// could not refresh its own.
type ModelsMsg struct {
	Names   []string
	Builtin bool
	Err     error
}

func readCodexModelsCmd(client *codexcli.Client) tea.Cmd {
	return func() tea.Msg {
		if !client.Available() {
			return ModelsMsg{Err: codexcli.ErrNotInstalled}
		}
		res, err := modellist.FreshAt(context.Background(), programs.ByID(programs.IDCodex), client.Bin)
		return ModelsMsg{Names: res.Names, Builtin: res.Builtin, Err: err}
	}
}

func (rv *State) activeBackend(i int) string {
	if i < len(rv.Switch) && len(rv.Switch[i].Backends) > 0 {
		return rv.Switch[i].Backends[rv.Switch[i].At]
	}
	return rv.Roles[i].Backend
}

func (rv *State) readCodexModels(h Host) tea.Cmd {
	if rv == nil || rv.Phase != Picking || rv.Cursor >= len(rv.Roles) {
		return nil
	}
	if rv.activeBackend(rv.Cursor) != workspace.BackendCodex || !h.ClaimCodexModels() {
		return nil
	}
	return readCodexModelsCmd(h.Deps().CodexClient())
}

func codexOptions(h Host, own string) []string {
	opts := slices.Clone(h.CodexModels())
	if own != "" && !slices.Contains(opts, own) {
		opts = append([]string{own}, opts...)
	}
	return append(opts, "")
}

// HandleModels keeps the list that was read and puts it in the Codex rows of
// the open picker, if there is one. A failure only leaves a line in the log.
func HandleModels(h Host, rv *State, msg ModelsMsg) {
	if msg.Err != nil {
		if retryable(msg.Err) {
			h.ReleaseCodexModels()
		}
		_ = h.LogEvent("Codex model list not read, the short list stays: " + common.CleanLine(msg.Err.Error(), 160))
		return
	}
	if msg.Builtin {
		_ = h.LogEvent("Codex could not refresh its model list, so the review offers the list built into the installed Codex; it may be out of date")
	}
	h.SetCodexModels(msg.Names)
	if rv == nil || rv.Phase != Picking {
		return
	}
	for i, r := range rv.Roles {
		if i >= len(rv.Models) {
			break
		}
		if i < len(rv.Switch) && len(rv.Switch[i].Backends) > 0 {
			c := &rv.Switch[i]
			c.Rows[c.At] = rv.Models[i]
			for j, b := range c.Backends {
				if b == workspace.BackendCodex && j < len(c.Rows) {
					c.Rows[j] = carryChoice(c.Rows[j], modelsFor(h, r, b))
				}
			}
			rv.Models[i] = c.Rows[c.At]
		} else if r.Backend == workspace.BackendCodex {
			rv.Models[i] = carryChoice(rv.Models[i], modelRow(h, r))
		}
	}
}

func retryable(err error) bool {
	var e *codexcli.Error
	return errors.Is(err, codexcli.ErrNotInstalled) || errors.Is(err, modellist.ErrNotInstalled) || errors.Is(err, modellist.ErrTimedOut) || (errors.As(err, &e) && e.TimedOut)
}

func carryChoice(old, fresh ModelRow) ModelRow {
	if old.At < 0 || old.At >= len(old.Options) {
		return fresh
	}
	if at := slices.Index(fresh.Options, old.Model()); at >= 0 {
		fresh.At = at
	}
	return fresh
}
