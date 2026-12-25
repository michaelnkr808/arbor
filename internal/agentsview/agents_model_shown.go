package agentsview

import (
	"context"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type shownModel struct{ seen, now, ran string }

type wasOnKey struct{}

func shownOf(n *tree.Node) shownModel { return shownModel{n.ModelSeen, n.ModelShown, n.ModelRan} }

func (s shownModel) changedFrom(recorded string) bool {
	return s.now != "" && s.now != s.seen && nameWords(s.now) != nameWords(recorded)
}

func nameWords(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.')
	}), "-")
}

func nameAtLevel(model, level string) string {
	if model == "" || level == "" {
		return model
	}
	return model + " (" + level + ")"
}

func listedAs(k programs.Kind, res modellist.Result, shown string) string {
	found, best := map[string]bool{}, 1
	match := func(name string) int {
		switch {
		case name != "" && nameWords(name) == nameWords(shown):
			return 1
		case k.ScreenModel == programs.ScreenModelUntilSent:
			return openCodeMatch(name, shown)
		}
		return 0
	}
	look := func(id, display string) {
		got := max(match(id), match(display))
		if got < best || !usableModel(k, id) {
			return
		}
		if got > best {
			found, best = map[string]bool{}, got
		}
		found[id] = true
	}
	model, _, _ := strings.Cut(shown, " (")
	for _, id := range res.Names {
		look(id, "")
	}
	for _, m := range res.Models {
		look(m.Name, "")
		if len(m.Variants) == 0 {
			look(m.Name, m.Display)
			if nameWords(m.Display) == nameWords(model) {
				look(m.Name, shown)
			}
		}
		for level, id := range m.Variants {
			look(id, nameAtLevel(m.Display, level))
		}
	}
	if len(found) != 1 || res.Builtin {
		return ""
	}
	for id := range found {
		return id
	}
	return ""
}

func (m *State) modelNow(ctx context.Context, opts *tmuxdesk.StartOptions, role, from string, shown shownModel) context.Context {
	k, was := programs.ByProgram(programOf(opts.Program)), ""
	if from != "" && shown.ran != "" && usableModel(k, shown.ran) {
		opts.Model = shown.ran
		ctx = context.WithValue(ctx, wasOnKey{}, "kept on "+common.CleanLine(modellist.ShortTitle(k, shown.ran), 40)+", it was switched while it ran")
		return m.identityModelNow(ctx, opts, role, tree.ModelPicked)
	}
	if from != "" && shown.changedFrom(opts.Model) {
		id := ""
		if res, err := listModels(ctx, k); err == nil {
			id = listedAs(k, res, shown.now)
		}
		switch id {
		case "":
			was = shown.now
		case opts.Model:
		default:
			opts.Model, from = id, tree.ModelPicked
		}
	}
	ctx = m.identityModelNow(ctx, opts, role, from)
	if was == "" || nameWords(was) == nameWords(opts.Model) {
		return ctx
	}
	on := common.CleanLine(opts.Model, 60)
	if on == "" {
		on = k.Name + "'s own default"
	}
	return context.WithValue(ctx, wasOnKey{}, "was on "+common.CleanLine(was, 40)+", started on "+on)
}
