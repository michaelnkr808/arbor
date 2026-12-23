package agentsview

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func listedEffortModel(ctx context.Context, opts tmuxdesk.StartOptions) (tmuxdesk.StartOptions, error) {
	k := programs.ByProgram(opts.Program)
	if opts.Effort == "" || !k.Launch().ListedEfforts {
		return opts, nil
	}
	level, model := common.CleanLine(opts.Effort, 20), common.CleanLine(opts.Model, 60)
	if opts.Model == "" {
		return opts, tmuxdesk.NothingStarted(fmt.Errorf("%s takes an effort only as part of a listed model's name, so effort %s needs a model too", k.Name, level))
	}
	res, err := listModels(ctx, k)
	if err != nil {
		return opts, tmuxdesk.NothingStarted(fmt.Errorf("%s's models could not be listed, so Arbor can't tell whether %s takes effort %s: %w", k.Name, model, level, err))
	}
	lm, _, ok := listedVariant(res.Models, opts.Model)
	if !ok {
		return opts, tmuxdesk.NothingStarted(fmt.Errorf("%s doesn't list %s, so Arbor can't set effort %s for it", k.Name, model, level))
	}
	slug := lm.Variants[opts.Effort]
	switch {
	case len(lm.Variants) == 0:
		return opts, tmuxdesk.NothingStarted(fmt.Errorf("%s lists no effort levels for %s", k.Name, common.CleanLine(lm.Shown(), 40)))
	case slug == "":
		return opts, tmuxdesk.NothingStarted(fmt.Errorf("%s doesn't take effort %s; its levels are %s", common.CleanLine(lm.Shown(), 40), level, strings.Join(lm.Efforts, ", ")))
	}
	opts.Model, opts.Effort = slug, ""
	return opts, nil
}

func listedVariant(models []modellist.Model, name string) (m modellist.Model, level string, ok bool) {
	if at := slices.IndexFunc(models, func(m modellist.Model) bool { return m.Name == name }); at >= 0 {
		return models[at], "", true
	}
	for _, m := range models {
		for level, slug := range m.Variants {
			if slug == name {
				return m, level, true
			}
		}
	}
	return modellist.Model{}, "", false
}

func (p *agentPicker) foldIdentityVariant() {
	if p.Identity == nil || p.ModelSet || p.Model == "" || p.modelsFor != p.runWord() || !programs.ByProgram(p.runWord()).Launch().ListedEfforts {
		return
	}
	lm, level, ok := listedVariant(p.models.models, p.Model)
	if !ok || level == "" {
		return
	}
	p.Model = lm.Name
	if p.Effort == "" && !p.EffortSet {
		p.Effort = level
	}
}
