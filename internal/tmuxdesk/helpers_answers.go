package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var lastLeft struct {
	sync.Mutex
	by    map[string]map[string][]workspace.HelperLeft
	flags map[string]StartOptions
}

func helperPrint(h workspace.HelperWorker) string {
	if inPlace(h) {
		h = h.Under(nil)
	}
	return fmt.Sprintf("%+v", h)
}

func rememberLeft(k programs.Kind, left []workspace.HelperLeft) {
	why := map[string][]workspace.HelperLeft{}
	for _, l := range left {
		if l.Print != "" {
			why[l.Print] = append(why[l.Print], l)
		}
	}
	lastLeft.Lock()
	defer lastLeft.Unlock()
	if lastLeft.by == nil {
		lastLeft.by = map[string]map[string][]workspace.HelperLeft{}
	}
	lastLeft.by[k.ID] = why
}

func rememberFlags(k programs.Kind, o StartOptions) {
	lastLeft.Lock()
	defer lastLeft.Unlock()
	delete(lastLeft.flags, k.ID)
	if len(o.ExtraFlags) == 0 && len(valuesOf(k.Launch().Helpers.Own.DirFlag, o.Args)) == 0 {
		return
	}
	if lastLeft.flags == nil {
		lastLeft.flags = map[string]StartOptions{}
	}
	lastLeft.flags[k.ID] = StartOptions{Program: k.Program, Dir: o.Dir, Args: slices.Clone(o.Args), ExtraFlags: slices.Clone(o.ExtraFlags)}
}

func (d *Desk) keptByFlags(k programs.Kind, h workspace.HelperWorker) []workspace.HelperLeft {
	lastLeft.Lock()
	o, ok := lastLeft.flags[k.ID]
	lastLeft.Unlock()
	if !ok {
		return nil
	}
	free, _ := d.withoutOwn(k, StartOptions{Program: o.Program, Dir: o.Dir}, []workspace.HelperWorker{h})
	_, left := d.withoutOwn(k, o, free)
	for i := range left {
		left[i].In = o.Dir
	}
	return left
}

func leftLast(k programs.Kind, h workspace.HelperWorker) []workspace.HelperLeft {
	lastLeft.Lock()
	defer lastLeft.Unlock()
	return slices.Clone(lastLeft.by[k.ID][helperPrint(h)])
}

func sameLeft(a, b workspace.HelperLeft) bool {
	return a.File == b.File && a.Own == b.Own && a.Why == b.Why && slices.Equal(a.Native, b.Native)
}

func (d *Desk) HelperAnswers(ctx context.Context, projects ...string) map[string]workspace.HelperAnswer {
	if HelpersFor == nil {
		return nil
	}
	out := map[string]workspace.HelperAnswer{}
	for _, id := range workspace.RoleBackends() {
		out[id] = d.helperAnswer(ctx, programs.ByID(id), projects)
	}
	return out
}

func (d *Desk) helperAnswer(ctx context.Context, k programs.Kind, projects []string) workspace.HelperAnswer {
	a := workspace.HelperAnswer{Calls: map[string]string{}, Left: map[string]workspace.HelperLeft{}}
	o := StartOptions{Program: k.Program}
	var given helpersGiven
	var left []workspace.HelperLeft
	path, err := d.lookProgram(k.Program)
	if err != nil {
		_, left = HelpersFor(k.ID)
		err = errors.New("Arbor did not find " + k.Name + " on this computer")
	} else {
		given, left, err = d.helpersOf(o, path, nameHelperFiles)
	}
	if err == nil && len(given.openCode) > 0 {
		given, left, err = d.openCodeAnswer(ctx, o, path, given, left)
	}
	if err != nil {
		a.None = err.Error()
	}
	for _, l := range left {
		if l.Spare != nil {
			if last := leftLast(k, *l.Spare); len(last) > 0 {
				l = last[0]
			}
		}
		if len(l.Native) > 0 && !l.Broken {
			a.Kept = append(a.Kept, l)
			continue
		}
		a.Left[l.File] = l
	}
	if err != nil {
		return a
	}
	for _, h := range given.workers {
		last := leftLast(k, h)
		switch {
		case len(last) == 0:
		case !inPlace(h):
			a.Left[h.File] = leftOut(h, last[0].Why)
			continue
		default:
			a.Kept = slices.DeleteFunc(a.Kept, func(l workspace.HelperLeft) bool { return l.Print == last[0].Print })
			for _, l := range last {
				h = h.Under(slices.DeleteFunc(slices.Clone(h.Native), func(n string) bool { return slices.Contains(l.Native, n) }))
			}
			if !inPlace(h) {
				a.Kept = append(a.Kept, last...)
				continue
			}
		}
		if inPlace(h) {
			here := d.keptInProjects(k, h, given.workers, path, projects)
			a.Kept = append(a.Kept, slices.DeleteFunc(last, func(l workspace.HelperLeft) bool {
				return slices.ContainsFunc(here, func(p workspace.HelperLeft) bool { return sameLeft(p, l) })
			})...)
			a.Kept = append(a.Kept, here...)
			a.Kept = append(a.Kept, d.keptByFlags(k, h)...)
		}
		a.Calls[h.File] = h.Name
	}
	return a
}

func (d *Desk) openCodeAnswer(ctx context.Context, o StartOptions, path string, given helpersGiven, left []workspace.HelperLeft) (helpersGiven, []workspace.HelperLeft, error) {
	l := startKind(o.Program).Launch()
	own, err := d.ownersOpenCodeSettings(ctx, l)
	if err != nil {
		return given, left, errors.New(bothSettingsSet(l))
	}
	if !own {
		return given, left, nil
	}
	data, err := plainJSON(map[string]any{l.Helpers.Key: given.openCode})
	if err != nil {
		return given, left, err
	}
	o.giveHelpers(&given)
	o, more, err := fitOpenCode(o, path, data)
	return o.helpersHeld(), append(left, more...), err
}

func bothSettingsSet(l programs.Launch) string {
	return "your tmux environment sets both " + l.ModelConfigEnv + " and " + l.ConfigContentEnv + ", and Arbor won't replace either of yours"
}
