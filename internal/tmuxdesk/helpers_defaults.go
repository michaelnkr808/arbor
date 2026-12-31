package tmuxdesk

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var (
	HelperFits       func(program, model, effort string) (why string)
	HelperModelOf    func(program, model string) HelperModel
	HelperListOld    func(program string) (why string)
	LoadHelperModels func(program string)
)

type HelperModel struct {
	Listed, Missing, Checked bool
	Usual                    string
}

type ownDefault struct{ path, value string }

func takesDefaults(k programs.Kind, programPath string) (takes, older bool) {
	def := k.HelperDefaults()
	if !def.Set() {
		return false, false
	}
	yes, known := codexcli.AtLeast(programPath, def.Since)
	return yes, known && !yes
}

func (d *Desk) loadHelperModels(k programs.Kind, programPath string) {
	if LoadHelperModels == nil {
		return
	}
	workers, left := HelpersFor(k.ID)
	needs := func(h workspace.HelperWorker) bool { return inPlace(h) && h.Model+h.Effort != "" }
	if !slices.ContainsFunc(workers, needs) && !slices.ContainsFunc(left, func(l workspace.HelperLeft) bool { return l.Spare != nil && needs(*l.Spare) }) {
		return
	}
	if takes, _ := takesDefaults(k, programPath); takes {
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

func modelOf(k programs.Kind, model string) HelperModel {
	if HelperModelOf == nil || model == "" {
		return HelperModel{}
	}
	return HelperModelOf(k.ID, model)
}

func refused(k programs.Kind, models, efforts []string) (why string) {
	for _, model := range models {
		for _, effort := range efforts {
			if why = helperMisfit(k, model, effort); why == "" || !modelOf(k, model).Listed {
				return ""
			}
		}
	}
	return why
}

func ownDefaults(settings []ownFile, keys ...string) (map[string][]ownDefault, error) {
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
		for _, key := range keys {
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

func (d *Desk) leadModels(k programs.Kind, o StartOptions, settings []ownFile) ([]string, error) {
	if o.Model != "" {
		return []string{o.Model}, nil
	}
	s, key := k.SettingsFiles(), k.HelperDefaults().RunsModel
	system, preferences := filepath.Join(systemRoot, s.System.On(runtime.GOOS)), preferencePaths(s.Preferences.Domain)
	delivered := func(name string) bool {
		return slices.ContainsFunc(s.Delivered.Files, func(form string) bool { ok, _ := filepath.Match(form, name); return ok })
	}
	var ranks [5][]ownFile
	for _, f := range settings {
		rank, dir, name := 2, filepath.Dir(f.path), filepath.Base(f.path)
		switch {
		case slices.Contains(preferences, f.path):
			rank = 0
		case slices.Contains(s.Managed, name):
			rank = 1
		case delivered(name):
			rank = 3
		case dir == system:
			rank = 4
		}
		ranks[rank] = append(ranks[rank], f)
	}
	inOrder := slices.Concat(ranks[0], ranks[1], d.projectSettings(k, o), ranks[2], ranks[3], ranks[4])
	usual := settingsHome(k, settingsSet(k, o))
	var models []string
	for _, f := range inOrder {
		found, err := ownDefaults([]ownFile{f}, key)
		if err != nil {
			return nil, err
		}
		dir, name := filepath.Dir(f.path), filepath.Base(f.path)
		for _, m := range found[key] {
			if m.value != "" && !slices.Contains(models, m.value) {
				models = append(models, m.value)
			}
			if slices.Contains(preferences, f.path) || dir == system || dir == usual && !slices.Contains(s.Managed, name) && !delivered(name) {
				return models, nil
			}
		}
	}
	return append(models, ""), nil
}

type fileRole struct {
	ownRole
	worker int
}

func (r fileRole) said() string {
	if r.path != "" {
		return "your own helper in " + r.path
	}
	return "another worker of yours"
}

type defaultsGiven struct {
	model, effort, prompt string
	worker                workspace.HelperWorker
}

func (d *Desk) helperDefaults(k programs.Kind, workers []workspace.HelperWorker, o StartOptions, programPath string) (files []workspace.HelperWorker, set defaultsGiven, left []workspace.HelperLeft, err error) {
	def, at := k.HelperDefaults(), slices.IndexFunc(workers, inPlace)
	if at < 0 {
		return workers, set, nil, nil
	}
	h := workers[at]
	takes, older := takesDefaults(k, programPath)
	if older {
		return workers, set, []workspace.HelperLeft{keptFor(h.Under(def.Keys()), "a helper given the whole conversation gets nothing of your worker "+h.Worker+", as this "+k.Name+" is older than "+def.Since)}, nil
	}
	if !takes {
		return workers, set, nil, nil
	}
	_, settings := d.settingsAtHome(k, settingsSet(k, o), o.Dir)
	own, err := ownDefaults(append(slices.Clone(settings), d.projectSettings(k, o)...), def.Keys()...)
	if err != nil {
		return nil, set, nil, err
	}
	leads, err := d.leadModels(k, o, settings)
	if err != nil {
		return nil, set, nil, err
	}
	offList := ""
	roles, err := d.fileRoles(k, o, workers)
	if err != nil {
		return nil, set, nil, err
	}
	for _, m := range leads {
		if modelOf(k, m).Missing && modelOf(k, h.Model).Listed && len(own[def.Model]) == 0 {
			offList = "its lead runs on " + m + ", which " + k.Name + " doesn't list, and the lead's provider may not have " + h.Model
		}
	}
	if o.Model == "" && (o.Resume != "" || o.Fork != nil) {
		leads = nil
	}
	left = keptDefaults(h, def, own)
	set = defaultsGiven{h.Model, h.Effort, h.Prompt, h}
	if len(own[def.Model]) > 0 {
		set.model = ""
	}
	if len(own[def.Effort]) > 0 {
		set.effort = ""
	}
	if len(own[def.Prompt]) > 0 {
		set.prompt = ""
	}
	leave := func(why string, keys ...string) {
		l := leftOut(h, why)
		l.Native = keys
		left = append(left, l)
	}
	if offList != "" {
		leave(offList, def.Model)
		set.model = ""
	}
	if set.model != "" {
		if why := helperMisfit(k, set.model, append([]string{""}, valuesOwn(own[def.Effort])...)...); why != "" {
			keys := []string{def.Model}
			if set.effort != "" {
				keys = append(keys, def.Effort)
			}
			leave(why, keys...)
			set.model, set.effort = "", ""
		}
	}
	for {
		key, why := def.Effort, effortMisfit(k, set, valuesOwn(own[def.Model]), leads)
		if why == "" {
			key, why = rolesMisfit(k, set, roles, leads, len(own[def.Effort]) > 0)
		}
		if why == "" {
			break
		}
		leave(why, key)
		if key == def.Model {
			set.model = ""
		} else {
			set.effort = ""
		}
	}
	files = slices.Clone(workers)
	mine := &files[at]
	for mine.Model+mine.Effort != "" {
		models, efforts := []string{mine.Model}, []string{mine.Effort}
		if mine.Model == "" {
			if models = valuesOwn(own[def.Model]); len(models) == 0 {
				models = leads
			}
		}
		if mine.Effort == "" {
			efforts = valuesOwn(own[def.Effort])
		}
		why := refused(k, models, efforts)
		if why == "" {
			break
		}
		if mine.Effort == "" {
			mine.Model = ""
			continue
		}
		mine.Effort = ""
		if len(own[def.Effort]) > 0 {
			leave(why, def.Effort)
		}
	}
	for i, l := range left {
		left[i].InFiles = l.Own != "" || !(slices.Contains(l.Native, def.Model) && mine.Model == "" || slices.Contains(l.Native, def.Effort) && mine.Effort == "")
	}
	for _, r := range roles {
		if _, why := roleMisfit(k, set, r, len(own[def.Effort]) > 0); why != "" {
			files[r.worker].Model, files[r.worker].Effort, _ = wholeRole(k, r, leads)
		}
	}
	return files, set, left, nil
}

func (d *Desk) fileRoles(k programs.Kind, o StartOptions, workers []workspace.HelperWorker) ([]fileRole, error) {
	home, err := d.ownAtHome(k, o)
	if err != nil {
		return nil, err
	}
	here, err := d.ownInProject(k, o)
	if err != nil {
		return nil, err
	}
	var roles []fileRole
	for _, r := range append(home.roles, here.roles...) {
		roles = append(roles, fileRole{r, -1})
	}
	for i, h := range workers {
		if !inPlace(h) {
			roles = append(roles, fileRole{ownRole{model: h.Model, effort: h.Effort}, i})
		}
	}
	return slices.DeleteFunc(roles, func(r fileRole) bool { return (r.model == "") == (r.effort == "") }), nil
}

func effortMisfit(k programs.Kind, set defaultsGiven, ownModels, leads []string) string {
	runs, lead := leads, false
	switch {
	case set.effort == "":
		return ""
	case set.model != "":
		runs = []string{set.model}
	case len(ownModels) > 0:
		runs = ownModels
	case len(leads) == 0:
		return "it has no model set for " + k.Name + ", and the last start continued a conversation, whose model Arbor doesn't know"
	default:
		lead = true
		if HelperListOld != nil {
			if why := HelperListOld(k.ID); why != "" {
				return why
			}
		}
	}
	for _, m := range runs {
		if why := helperMisfit(k, m, set.effort); why != "" {
			if lead && m != "" {
				why += ", and a helper runs on its lead's model here"
			}
			return why
		}
	}
	return ""
}

func roleMisfit(k programs.Kind, set defaultsGiven, r fileRole, ownEffort bool) (key, why string) {
	def := k.HelperDefaults()
	if r.model == "" {
		if set.model == "" {
			return "", ""
		}
		if why = helperMisfit(k, set.model, r.effort); why != "" {
			why += ", and " + r.said() + " sets that effort and no model"
		}
		return def.Model, why
	}
	key, effort, usual := def.Effort, set.effort, ""
	if m := modelOf(k, r.model); m.Missing && !m.Checked {
		return "", ""
	}
	if effort == "" {
		if set.model == "" || ownEffort {
			return "", ""
		}
		key, effort = def.Model, modelOf(k, set.model).Usual
		usual = ", the usual effort of " + set.model
	}
	if effort == "" {
		return "", ""
	}
	if why = helperMisfit(k, r.model, effort); why != "" {
		why += usual + ", and " + r.said() + " sets that model and no effort"
	}
	return key, why
}

func rolesMisfit(k programs.Kind, set defaultsGiven, roles []fileRole, leads []string, ownEffort bool) (key, why string) {
	for _, r := range roles {
		if key, why = roleMisfit(k, set, r, ownEffort); why == "" {
			continue
		}
		if _, _, ok := wholeRole(k, r, leads); !ok {
			return key, why
		}
	}
	return "", ""
}

func wholeRole(k programs.Kind, r fileRole, leads []string) (model, effort string, ok bool) {
	model, effort = r.model, r.effort
	if r.worker < 0 {
		return model, effort, false
	}
	if model == "" && len(leads) == 1 {
		model = leads[0]
	}
	if effort == "" {
		effort = modelOf(k, model).Usual
	}
	return model, effort, model != "" && effort != "" && helperMisfit(k, model, effort) == ""
}

func giveDefaults(k programs.Kind, set defaultsGiven, o StartOptions, programPath string, given helpersGiven) (helpersGiven, []workspace.HelperLeft) {
	def, flag := k.HelperDefaults(), k.Launch().Helpers.Flag
	put := func(key, value string) helpersGiven {
		next := given
		next.args = append(slices.Clone(given.args), flag, key+"="+tomlText(value))
		return next
	}
	if set.model != "" {
		given = put(def.Model, set.model)
	}
	if set.effort != "" {
		given = put(def.Effort, set.effort)
	}
	if set.prompt == "" {
		return given, nil
	}
	next := put(def.Prompt, set.prompt)
	if o.giveHelpers(&next); !lineFits(o, programPath) {
		l := leftOut(set.worker, "a helper given the whole conversation gets your worker "+set.worker.Worker+" without its prompt, as "+noRoomForIt)
		l.Native = []string{def.Prompt}
		return given, []workspace.HelperLeft{l}
	}
	return next, nil
}
