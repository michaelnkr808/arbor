package tmuxdesk

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

type launchCheck func(t *testing.T, k programs.Kind, l programs.Launch)

func rowStart(k programs.Kind, o StartOptions) []string {
	o.Program, o.Dir = k.Program, "/work/proj"
	return startArgs("ag", "/bin/"+k.Program, o)
}

func hasRun(words, run []string) bool {
	for i := 0; i+len(run) <= len(words); i++ {
		if slices.Equal(words[i:i+len(run)], run) {
			return true
		}
	}
	return false
}

func wantRun(t *testing.T, words, run []string, want bool) {
	t.Helper()
	if hasRun(words, run) != want {
		t.Errorf("%q in %q: want %v", run, words, want)
	}
}

func passes(l programs.Launch, p programs.Part) bool { return slices.Contains(l.Order, p) }

func shownIn(names ...string) launchCheck {
	return func(t *testing.T, _ programs.Kind, _ programs.Launch) {
		t.Helper()
		index := testkit.NewTestIndex("../..")
		for _, name := range names {
			dir, test, _ := strings.Cut(name, ".")
			if _, err := index.Text(dir, test); err != nil {
				t.Error(err)
			}
		}
	}
}

func launchChecks() map[string]launchCheck {
	keys := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		words := rowStart(k, StartOptions{})
		for _, key := range slices.Concat(keyVariables, l.StripEnv) {
			wantRun(t, words, []string{"-u", key}, !l.KeepsKeys)
		}
	}
	permission := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		for _, mode := range l.Permissions {
			wantRun(t, rowStart(k, StartOptions{Permission: mode}), []string{l.PermissionFlag, mode}, passes(l, programs.PartPermission))
		}
	}
	sandbox := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		for _, mode := range l.Sandboxes {
			wantRun(t, rowStart(k, StartOptions{Sandbox: mode}), []string{l.SandboxFlag, mode}, true)
		}
	}
	effort := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		for _, level := range l.Efforts {
			o := StartOptions{Effort: level}
			if !passes(l, programs.PartEffort) {
				o = StartOptions{Args: WithClaudeEffort(nil, level)}
			}
			wantRun(t, rowStart(k, o), []string{l.EffortFlag, l.EffortPrefix + level}, true)
		}
	}
	listedEffort := shownIn("internal/agentsview.TestAntigravityPickerShowsOneModelWithItsFourEfforts")
	prompt := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		if passes(l, programs.PartPromptFile) {
			wantRun(t, rowStart(k, StartOptions{PromptFile: "/p/role.md"}), []string{l.PromptFlag, "/p/role.md"}, true)
			return
		}
		want := []string{l.PromptFlag, "be kind"}
		if l.PromptJoined {
			want = []string{l.PromptFlag + "=be kind"}
		} else if l.PromptFlag == "" {
			want = []string{"--", "be kind"}
		}
		wantRun(t, rowStart(k, StartOptions{Args: []string{"be kind"}}), want, true)
	}
	configDir := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		t.Setenv(l.ConfigDirEnv, "/abs/cfg")
		wantRun(t, rowStart(k, StartOptions{}), []string{l.ConfigDirEnv + "=/abs/cfg"}, l.PassConfigDir)
	}
	report := func(t *testing.T, k programs.Kind, l programs.Launch) {
		t.Helper()
		if words := l.ReportWords([]string{"/bin/tell"}); !slices.Equal(words, []string{l.ReportFlag, l.ReportKey + "=[\"/bin/tell\"]"}) {
			t.Errorf("%q", words)
		}
		shownIn("internal/tmuxdesk.TestACodexStartCarriesItsReportThroughTmuxIntact")(t, k, l)
	}
	settingsFile := shownIn("internal/tmuxdesk.TestAnOpenCodeIdentityStartNamesItsPromptFileInOpenCodesInstructions", "internal/tmuxdesk.TestAnOpenCodeStartKeepsTheOwnersOwnSettingsFileAndAddsArborsBesideIt")
	return map[string]launchCheck{
		"Fixed": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{}), append([]string{"/bin/" + k.Program}, l.Fixed...), true)
		},
		"Order": func(t *testing.T, k programs.Kind, l programs.Launch) {
			at := map[programs.Part]string{programs.PartSkip: l.SkipFlag, programs.PartPermission: l.PermissionFlag, programs.PartModel: l.ModelFlag, programs.PartEffort: l.EffortFlag,
				programs.PartSandbox: l.SandboxFlag, programs.PartPromptFile: l.PromptFlag, programs.PartPromptArg: "be kind"}
			o := StartOptions{SkipPermissions: true, Permission: "p", Model: "m", Effort: "e", Sandbox: "s", PromptFile: "f"}
			if passes(l, programs.PartPromptArg) {
				o.Args = []string{"be kind"}
			}
			words, last := launchFlags(l, o), -1
			for _, part := range l.Order {
				flag, ok := at[part]
				i := slices.IndexFunc(words, func(w string) bool { return w == flag || strings.HasSuffix(w, "="+flag) })
				if !ok || i <= last {
					t.Errorf("part %d (%q) is at %d after %d in %q", part, flag, i, last, words)
				}
				last = i
			}
		},
		"SkipFlag": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{}), []string{l.SkipFlag}, false)
			wantRun(t, rowStart(k, StartOptions{SkipPermissions: true}), []string{l.SkipFlag}, true)
		},
		"PermissionFlag": permission, "Permissions": permission,
		"SandboxFlag": sandbox, "Sandboxes": sandbox,
		"AskSandbox": func(t *testing.T, k programs.Kind, l programs.Launch) {
			if !slices.Contains(l.Sandboxes, l.AskSandbox) {
				t.Errorf("%q is not in %q", l.AskSandbox, l.Sandboxes)
			}
		},
		"ModelFlag": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{Model: "some-model"}), []string{l.ModelFlag, "some-model"}, true)
		},
		"ModelConfigEnv": settingsFile, "PromptConfigKey": settingsFile, "ConfigContentEnv": settingsFile,
		"EffortFlag": effort, "EffortPrefix": effort, "Efforts": effort,
		"ListedEfforts": listedEffort, "HelpEfforts": listedEffort,
		"EffortNote": shownIn("internal/agentsview.TestTheModelAndEffortLinesAreThePickedPrograms"),
		"PromptFlag": prompt, "PromptJoined": prompt, "PromptLines": prompt,
		"ExtraFlags": func(t *testing.T, k programs.Kind, l programs.Launch) {
			o := StartOptions{Program: k.Program, Dir: t.TempDir(), ExtraFlags: []string{"--verbose"}}
			if _, err := checkStartOptions(&o); (err == nil) != l.ExtraFlags {
				t.Errorf("extra flags on %s: %v", k.Name, err)
			}
		},
		"OwnEnv": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{ExtraFlags: []string{"FOO=1"}}), []string{"FOO=1"}, l.OwnEnv)
		},
		"ConfigDirEnv": configDir, "PassConfigDir": configDir,
		"StripEnv": keys, "StripOnlyShared": keys, "KeepsKeys": keys,
		"Models": func(t *testing.T, k programs.Kind, l programs.Launch) {
			for _, name := range l.Models.Fixed {
				if owner, ok := programs.ModelOwner(name); !ok || owner.ID != k.ID {
					t.Errorf("%s belongs to %q", name, owner.Name)
				}
			}
			for _, family := range l.Models.Family {
				if owner, ok := programs.ModelOwner(family + "x"); !ok || owner.ID != k.ID {
					t.Errorf("%sx belongs to %q", family, owner.Name)
				}
			}
			if l.Models.Default != "" && !slices.Contains(l.Models.Fixed, l.Models.Default) {
				t.Errorf("the default %q is not in %q", l.Models.Default, l.Models.Fixed)
			}
		},
		"ReportFlag": report, "ReportKey": report,
		"Resume": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{Resume: "conv-1"}), programs.Filled(l.Resume, "conv-1", "/work/proj"), true)
		},
		"Fork": func(t *testing.T, k programs.Kind, l programs.Launch) {
			o := StartOptions{SessionID: "conv-1", Fork: &ForkOptions{From: "conv-1", Instruction: "carry on"}}
			wantRun(t, rowStart(k, o), programs.Filled(l.Fork, "conv-1", "/work/proj"), true)
		},
		"NewSession": func(t *testing.T, k programs.Kind, l programs.Launch) {
			wantRun(t, rowStart(k, StartOptions{SessionID: "conv-1"}), programs.Filled(l.NewSession, "conv-1", "/work/proj"), true)
		},
		"FirstTurn": shownIn("internal/tmuxdesk.TestAFirstTurnGoesLastOnTheProgramsOwnCommand"),
		"Export": func(t *testing.T, k programs.Kind, l programs.Launch) {
			if !slices.Contains(l.Export, programs.WordID) {
				t.Errorf("%q names no conversation", l.Export)
			}
			t.Log("NOT COVERED: only the words are checked; no stand-in prints a conversation")
		},
		"Helpers": shownIn("internal/tmuxdesk.TestEveryProgramThatCanGetsTheWorkersAsItsOwnSubagents"),
	}
}

func TestEveryLaunchFieldOfEveryProgramReachesItsStart(t *testing.T) {
	checks := launchChecks()
	for i := range reflect.TypeFor[programs.Launch]().NumField() {
		field := reflect.TypeFor[programs.Launch]().Field(i).Name
		check, ok := checks[field]
		if !ok {
			t.Errorf("%s is in no case of this test", field)
			continue
		}
		for _, k := range programs.All() {
			if l := k.Launch(); !reflect.ValueOf(l).Field(i).IsZero() {
				t.Run(k.Name+"/"+field, func(t *testing.T) { check(t, k, l) })
			}
		}
	}
}

func TestAStartOfAnUnknownProgramIsRefused(t *testing.T) {
	for _, program := range []string{"zzz", "Claude", "claude2", " claude"} {
		o := StartOptions{Program: program, Dir: t.TempDir()}
		if _, err := checkStartOptions(&o); err == nil {
			t.Errorf("%q was not refused", program)
		}
		if k := startKind(program); k.Known() {
			t.Errorf("%q starts as %s", program, k.Name)
		}
	}
}
