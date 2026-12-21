package programs

import (
	"slices"
	"testing"
)

func TestLaunchIsACopy(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		for _, list := range [][]string{l.Fixed, l.Permissions, l.Sandboxes, l.Efforts, l.StripEnv, l.Models.List, l.Models.Fixed} {
			if len(list) > 0 {
				list[0] = "CHANGED"
			}
		}
		if len(l.Order) > 0 {
			l.Order[0] = 0
		}
		again := k.Launch()
		for _, list := range [][]string{again.Fixed, again.Permissions, again.Sandboxes, again.Efforts, again.StripEnv, again.Models.List, again.Models.Fixed} {
			if slices.Contains(list, "CHANGED") {
				t.Errorf("%s: a list is shared", k.Name)
			}
		}
		if slices.Contains(again.Order, 0) {
			t.Errorf("%s: the order is shared", k.Name)
		}
	}
}

func TestEveryPassedPartHasItsFlag(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		for _, p := range l.Order {
			flag := map[Part]string{PartSkip: l.SkipFlag, PartPermission: l.PermissionFlag, PartModel: l.ModelFlag,
				PartEffort: l.EffortFlag, PartSandbox: l.SandboxFlag, PartPromptFile: l.PromptFlag, PartPromptArg: "--"}[p]
			if flag == "" {
				t.Errorf("%s passes part %d but has no flag for it", k.Name, p)
			}
		}
		if l.PassConfigDir && l.ConfigDirEnv == "" {
			t.Errorf("%s passes a config folder with no variable", k.Name)
		}
	}
}

func TestLimitedProgramsSkipAndPromptFlagsAreTheirLaunchs(t *testing.T) {
	for _, k := range All() {
		if !k.Limited() {
			continue
		}
		if l := k.Launch(); l.SkipFlag != k.SkipFlag() || l.PromptFlag != k.PromptFlag() {
			t.Errorf("%s: launch %q %q, row %q %q", k.Name, l.SkipFlag, l.PromptFlag, k.SkipFlag(), k.PromptFlag())
		}
	}
}

func TestModelsListIsWhatTheListerRuns(t *testing.T) {
	for _, k := range All() {
		if !slices.Equal(k.Launch().Models.List, k.ModelsArgs()) {
			t.Errorf("%s: %v and %v", k.Name, k.Launch().Models.List, k.ModelsArgs())
		}
	}
}
