package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAWorkersModelAndEffortAreCheckedAgainstTheProgramsList(t *testing.T) {
	forgetHelperLists(t)
	was := knownModels
	t.Cleanup(func() { knownModels = was })
	list := modellist.Result{Names: []string{"gpt-a", "gpt-b"}, Models: []modellist.Model{
		{Name: "gpt-a", Display: "GPT A", Efforts: []string{"low", "high", "max"}},
		{Name: "gpt-b", Display: "GPT B", Efforts: []string{"low", "high"}},
	}}
	builtin := list
	builtin.Builtin = true
	for what, c := range map[string]struct {
		res           modellist.Result
		known         bool
		model, effort string
		want          string
	}{
		"it takes it":              {list, true, "gpt-a", "max", ""},
		"it does not":              {list, true, "gpt-b", "max", "GPT B doesn't take max"},
		"no effort":                {list, true, "gpt-b", "", ""},
		"not listed":               {list, true, "gpt-c", "", "doesn't list the model gpt-c"},
		"not in the built-in list": {builtin, true, "gpt-c", "low", "doesn't have the model gpt-c"},
		"no model, all take it":    {list, true, "", "high", ""},
		"no model, one does not":   {list, true, "", "max", "not every model Codex lists takes max"},
		"no list":                  {modellist.Result{}, false, "gpt-c", "max", ""},
		"an empty list":            {modellist.Result{}, true, "gpt-c", "max", ""},
	} {
		knownModels = func(programs.Kind) (modellist.Result, bool) { return c.res, c.known }
		if got := helperFits("codex", c.model, c.effort); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", what, got, c.want)
		}
	}
}
