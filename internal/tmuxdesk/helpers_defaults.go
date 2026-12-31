package tmuxdesk

import (
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var HelperFits func(program, model, effort string) (why string)

var LoadHelperModels func(program string)

type ownDefault struct{ path, value string }

func takesDefaults(k programs.Kind, programPath string) (takes, older bool) {
	if !k.HelperDefaults().Set() {
		return false, false
	}
	way := notifyWayOf(programPath)
	return way == codexcli.NotifyChain, way == codexcli.NotifyPlain
}

func (d *Desk) loadHelperModels(k programs.Kind, programPath string) {
	if LoadHelperModels == nil {
		return
	}
	if takes, _ := takesDefaults(k, programPath); !takes {
		return
	}
	workers, _ := HelpersFor(k.ID)
	if slices.ContainsFunc(workers, func(h workspace.HelperWorker) bool { return inPlace(h) && h.Model+h.Effort != "" }) {
		LoadHelperModels(k.ID)
	}
}

func helperMisfit(k programs.Kind, model string, efforts ...string) string {
	if HelperFits == nil {
		return ""
	}
	for _, effort := range efforts {
		if why := HelperFits(k.ID, model, effort); why != "" {
			return why
		}
	}
	return ""
}

func withFittingEffort(k programs.Kind, programPath string, workers []workspace.HelperWorker) []workspace.HelperWorker {
	if takes, _ := takesDefaults(k, programPath); !takes {
		return workers
	}
	workers = slices.Clone(workers)
	for i, h := range workers {
		if inPlace(h) && h.Model != "" && h.Effort != "" && helperMisfit(k, h.Model, "") == "" && helperMisfit(k, h.Model, h.Effort) != "" {
			workers[i].Effort = ""
		}
	}
	return workers
}

func ownDefaults(def programs.HelperDefaults, settings []ownFile) (map[string][]ownDefault, error) {
	own := map[string][]ownDefault{}
	for _, f := range settings {
		data, err := f.text()
		if err != nil {
			return nil, cantTell(f.path, err)
		}
		doc, err := settingsDoc(data)
		if err != nil {
			return nil, cantTell(f.path, err)
		}
		for _, key := range def.Keys() {
			if v := valueAt(doc, strings.Split(key, ".")); v != nil {
				text, _ := v.(string)
				own[key] = append(own[key], ownDefault{f.path, text})
			}
		}
	}
	return own, nil
}

func keptDefaults(h workspace.HelperWorker, def programs.HelperDefaults, own map[string][]ownDefault) []workspace.HelperLeft {
	by := map[string][]string{}
	var paths []string
	for _, key := range def.Keys() {
		if len(own[key]) == 0 {
			continue
		}
		path := own[key][0].path
		if by[path] == nil {
			paths = append(paths, path)
		}
		by[path] = append(by[path], key)
	}
	var left []workspace.HelperLeft
	for _, path := range paths {
		l := keptFor(h.Under(by[path]), "")
		l.Own = path
		left = append(left, l)
	}
	return left
}

func valuesOwn(own []ownDefault) []string {
	var out []string
	for _, o := range own {
		out = append(out, o.value)
	}
	return out
}

func (d *Desk) helperDefaults(k programs.Kind, h workspace.HelperWorker, o StartOptions, programPath string, given helpersGiven) (helpersGiven, []workspace.HelperLeft, error) {
	def := k.HelperDefaults()
	takes, older := takesDefaults(k, programPath)
	if older {
		return given, []workspace.HelperLeft{keptFor(h.Under(def.Keys()), "this "+k.Name+" is older than "+def.Since+", so a helper that is given the whole conversation stays a full copy of the agent that starts it")}, nil
	}
	if !takes {
		return given, nil, nil
	}
	_, settings := d.settingsAtHome(k, settingsSet(k, o), o.Dir)
	own, err := ownDefaults(def, append(settings, d.projectSettings(k, o)...))
	if err != nil {
		return given, nil, err
	}
	left := keptDefaults(h, def, own)
	model, effort := h.Model, h.Effort
	if len(own[def.Model]) > 0 {
		model = ""
	}
	if len(own[def.Effort]) > 0 {
		effort = ""
	}
	leave := func(why string, keys ...string) {
		l := leftOut(h, why)
		l.Native = keys
		left = append(left, l)
	}
	if model != "" {
		if why := helperMisfit(k, model, append([]string{""}, valuesOwn(own[def.Effort])...)...); why != "" {
			keys := []string{def.Model}
			if effort != "" {
				keys = append(keys, def.Effort)
			}
			leave(why, keys...)
			model, effort = "", ""
		}
	}
	if effort != "" {
		runs := valuesOwn(own[def.Model])
		switch {
		case model != "":
			runs = []string{model}
		case len(runs) == 0:
			runs = []string{o.Model}
		}
		for _, m := range runs {
			if why := helperMisfit(k, m, effort); why != "" {
				leave(why, def.Effort)
				effort = ""
				break
			}
		}
	}
	flag := k.Launch().Helpers.Flag
	put := func(key, value string) helpersGiven {
		next := given
		next.args = append(slices.Clone(given.args), flag, key+"="+tomlText(value))
		return next
	}
	if model != "" {
		given = put(def.Model, model)
	}
	if effort != "" {
		given = put(def.Effort, effort)
	}
	if len(own[def.Prompt]) > 0 {
		return given, left, nil
	}
	next := put(def.Prompt, h.Prompt)
	if o.giveHelpers(&next); !lineFits(o, programPath) {
		leave(noRoomForIt+", so a helper that is given the whole conversation keeps the prompt of the agent that starts it", def.Prompt)
		return given, left, nil
	}
	return next, left, nil
}
