package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAListedEffortBecomesTheModelsNameOrIsRefused(t *testing.T) {
	listsOf(t)
	for _, c := range []struct{ model, effort, want, why string }{
		{"gemini-4-hydrogen-high", "low", "gemini-4-hydrogen-low", ""},
		{"gemini-4-hydrogen-low", "high", "gemini-4-hydrogen-high", ""},
		{"anything", "", "anything", ""},
		{"", "low", "", "needs a model too"},
		{"gemini-4-hydrogen-high", "max", "", "Gemini 4 Hydrogen doesn't take effort max; its levels are low, high"},
		{"plain", "low", "", "lists no effort levels for Plain Model"},
		{"typed", "low", "", "doesn't list typed"},
	} {
		got, err := listedEffortModel(t.Context(), tmuxdesk.StartOptions{Program: "agy", Model: c.model, Effort: c.effort})
		if c.why == "" && (err != nil || got.Model != c.want || got.Effort != "") {
			t.Errorf("%s %s: %+v %v", c.model, c.effort, got, err)
		}
		if c.why != "" && (err == nil || !strings.Contains(err.Error(), c.why) || !tmuxdesk.StartedNothing(err)) {
			t.Errorf("%s %s: %v", c.model, c.effort, err)
		}
	}
	listModels = func(context.Context, programs.Kind) (modellist.Result, error) {
		return modellist.Result{}, errors.New("offline")
	}
	if _, err := listedEffortModel(t.Context(), tmuxdesk.StartOptions{Program: "agy", Model: "gemini-4-hydrogen-high", Effort: "low"}); err == nil || !strings.Contains(err.Error(), "could not be listed") {
		t.Errorf("no list: %v", err)
	}
}
