package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var lastLeft struct {
	sync.Mutex
	by map[string]map[string]string
}

func helperPrint(h workspace.HelperWorker) string { return fmt.Sprintf("%+v", h) }

func rememberLeft(k programs.Kind, left []workspace.HelperLeft) {
	why := map[string]string{}
	for _, l := range left {
		if l.Print != "" {
			why[l.Print] = l.Why
		}
	}
	lastLeft.Lock()
	defer lastLeft.Unlock()
	if lastLeft.by == nil {
		lastLeft.by = map[string]map[string]string{}
	}
	lastLeft.by[k.ID] = why
}

func leftLast(k programs.Kind, h workspace.HelperWorker) string {
	lastLeft.Lock()
	defer lastLeft.Unlock()
	return lastLeft.by[k.ID][helperPrint(h)]
}

func (d *Desk) HelperAnswers(ctx context.Context) map[string]workspace.HelperAnswer {
	if HelpersFor == nil {
		return nil
	}
	out := map[string]workspace.HelperAnswer{}
	for _, id := range workspace.RoleBackends() {
		out[id] = d.helperAnswer(ctx, programs.ByID(id))
	}
	return out
}

func (d *Desk) helperAnswer(ctx context.Context, k programs.Kind) workspace.HelperAnswer {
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
		a.Left[l.File] = l
	}
	if err != nil {
		return a
	}
	for _, h := range given.workers {
		if why := leftLast(k, h); why != "" {
			a.Left[h.File] = leftOut(h, why)
			continue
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
