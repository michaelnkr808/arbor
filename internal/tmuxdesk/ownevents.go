package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (d *Desk) withOwnEvents(ctx context.Context, o StartOptions, name, programPath string) StartOptions {
	k := startKind(o.Program)
	r, l := k.Reporter(), k.Launch()
	if !r.Set() || l.ModelConfigEnv == "" || l.ConfigContentEnv == "" || !ValidName(name) || !filepath.IsAbs(d.ReportHome) || !filepath.IsAbs(d.OpenCodeConfigDir) {
		return o
	}
	ws := workspace.Open(d.ReportHome)
	events, err := ws.OpenOwnEvents(name)
	if err != nil {
		return o
	}
	own, err := d.ownersOpenCodeSettings(ctx, l)
	if err != nil {
		return o
	}
	settings, err := settingsGiven(o.openCodeConfig)
	if err != nil {
		return o
	}
	reporter, err := ws.PlaceReporter(k)
	if err != nil {
		return o
	}
	settings[r.SettingsKey] = []string{reporter}
	given, inline := "", own || strings.HasPrefix(o.openCodeConfig, "{")
	if inline {
		text, err := plainJSON(settings)
		if err != nil {
			return o
		}
		given = string(text)
	} else if given, _, err = writeSettingsFile(d.OpenCodeConfigDir, settings); err != nil {
		return o
	}
	next, variables := o, map[string]string{programs.OwnEventsEnv: events}
	switch {
	case o.openCodeConfig != "":
		next.openCodeConfig = given
	case inline:
		variables[l.ConfigContentEnv] = given
	default:
		variables[l.ModelConfigEnv] = given
	}
	next = next.withVariables(variables)
	if !lineFits(next, programPath) {
		return o
	}
	return next
}

func settingsGiven(config string) (map[string]any, error) {
	settings := map[string]any{}
	if config == "" {
		return settings, nil
	}
	data := []byte(config)
	if !strings.HasPrefix(config, "{") {
		var err error
		if data, err = os.ReadFile(config); err != nil {
			return nil, err
		}
	}
	return settings, json.Unmarshal(data, &settings)
}
