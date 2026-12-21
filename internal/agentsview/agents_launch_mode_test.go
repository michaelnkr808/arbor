package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func userLine(mode string) string {
	return `{"type":"user","message":{"role":"user","content":"hi"},"permissionMode":"` + mode + `"}`
}

func toolResultLine(size int) string {
	return `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"` + strings.Repeat("y", size) + `"}]}}`
}

func writeConversation(t *testing.T, r *branchRig, lines ...string) {
	t.Helper()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "sess-1.jsonl"), lines...)
}

func noBoth(t *testing.T, o tmuxdesk.StartOptions) {
	t.Helper()
	if o.SkipPermissions && o.Permission != "" {
		t.Errorf("both flags given: skip and --permission-mode %s", o.Permission)
	}
}

func restartIn(t *testing.T, argv []string, skipSetting bool, transcript ...string) tmuxdesk.StartOptions {
	t.Helper()
	r, calls := resumeRig(t)
	r.h.defaultSkip = skipSetting
	if len(transcript) > 0 {
		writeConversation(t, r, transcript...)
	}
	l, why := ParseLaunch(argv)
	if why != "" {
		t.Fatalf("ParseLaunch refused: %q", why)
	}
	l = r.s.WithoutStraySkip(l)
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "hand", l); err != nil {
		t.Fatal(err)
	}
	o := (*calls)[0]
	noBoth(t, o)
	return o
}

var skipAndAuto = []string{"claude", "--dangerously-skip-permissions", "--permission-mode", "auto", "--model", "opus"}

func TestRestartComesBackInAutoWhenThatWasTheLastModeRecorded(t *testing.T) {
	o := restartIn(t, skipAndAuto, false, userLine("bypassPermissions"), `{"type":"assistant"}`, userLine("auto"), `{"type":"assistant"}`)
	if o.SkipPermissions || o.Permission != "auto" || o.Model != "opus" {
		t.Errorf("skip %v mode %q model %q, want auto alone", o.SkipPermissions, o.Permission, o.Model)
	}
}

func TestRestartComesBackSkippingWhenBypassWasTheLastModeRecorded(t *testing.T) {
	o := restartIn(t, []string{"claude", "--permission-mode", "auto"}, false, userLine("auto"), userLine("bypassPermissions"))
	if !o.SkipPermissions || o.Permission != "" {
		t.Errorf("skip %v mode %q, want the skip flag alone", o.SkipPermissions, o.Permission)
	}
}

func TestRestartTakesEveryModeArborPasses(t *testing.T) {
	for _, want := range []string{"default", "acceptEdits", "plan", "auto"} {
		if o := restartIn(t, skipAndAuto, true, userLine(want)); o.SkipPermissions || o.Permission != want {
			t.Errorf("%s: skip %v mode %q", want, o.SkipPermissions, o.Permission)
		}
	}
}

func TestRestartWithNoModeRecordedDropsTheSkipUnlessTheSettingIsSkip(t *testing.T) {
	cases := []struct {
		name     string
		argv     []string
		setting  bool
		lines    []string
		wantSkip bool
		wantMode string
	}{
		{"skip alone, no record", []string{"claude", "--dangerously-skip-permissions"}, false, []string{`{}`}, false, ""},
		{"skip alone, setting skip", []string{"claude", "--dangerously-skip-permissions"}, true, []string{`{}`}, true, ""},
		{"skip and auto, no record", skipAndAuto, false, []string{`{}`}, false, "auto"},
		{"skip and auto, setting skip", skipAndAuto, true, []string{`{}`}, true, ""},
		{"plan alone, no record", []string{"claude", "--permission-mode", "plan"}, false, []string{`{}`}, false, "plan"},
		{"unknown mode recorded", skipAndAuto, false, []string{userLine("someNewMode")}, false, "auto"},
		{"a subagent's line", skipAndAuto, false, []string{userLine("plan"), `{"type":"user","isSidechain":true,"permissionMode":"bypassPermissions"}`}, false, "plan"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if o := restartIn(t, c.argv, c.setting, c.lines...); o.SkipPermissions != c.wantSkip || o.Permission != c.wantMode {
				t.Errorf("start: skip %v mode %q, want skip %v mode %q", o.SkipPermissions, o.Permission, c.wantSkip, c.wantMode)
			}
		})
	}
}

func TestTheModeIsFoundFarBackInALongTranscript(t *testing.T) {
	r, _ := resumeRig(t)
	lines := []string{userLine("plan"), userLine("bypassPermissions")}
	for range 900 {
		lines = append(lines, toolResultLine(3000), `{"type":"assistant","message":{"content":"`+strings.Repeat("x", 2500)+`"}}`)
	}
	writeConversation(t, r, lines...)
	if got := r.s.RecordedMode("sess-1", r.alpha.Path); got != "bypassPermissions" {
		t.Errorf("mode = %q, want the last prompt line's, about 5 MB back", got)
	}
}

func TestTheModeLineMayCrossAReadBoundary(t *testing.T) {
	r, _ := resumeRig(t)
	long := `{"type":"user","permissionMode":"acceptEdits","message":{"content":"` + strings.Repeat("z", 3*modeChunk) + `"}}`
	writeConversation(t, r, userLine("plan"), long, toolResultLine(modeChunk))
	if got := r.s.RecordedMode("sess-1", r.alpha.Path); got != "acceptEdits" {
		t.Errorf("mode = %q", got)
	}
}

func TestAnAgentArborStartedComesBackInItsLastMode(t *testing.T) {
	r, calls := resumeRig(t)
	writeConversation(t, r, userLine("bypassPermissions"), userLine("auto"))
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "own", true); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.SkipPermissions || o.Permission != "auto" {
		t.Errorf("skip %v mode %q, want auto alone", o.SkipPermissions, o.Permission)
	}
}

func TestAnAgentArborStartedKeepsItsRecordWithNoModeRecorded(t *testing.T) {
	r, calls := resumeRig(t)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "own", true); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; !o.SkipPermissions || o.Permission != "" {
		t.Errorf("skip %v mode %q, want its record's skip", o.SkipPermissions, o.Permission)
	}
}

func TestWOnAStoppedAdoptedAgentTakesItsLastBypass(t *testing.T) {
	r, calls := resumeRig(t)
	writeConversation(t, r, userLine("bypassPermissions"))
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "hand", false); err != nil {
		t.Fatal(err)
	}
	o := (*calls)[0]
	noBoth(t, o)
	if !o.SkipPermissions {
		t.Errorf("options = %+v, want the skip flag", o)
	}
}

func TestRestoreComesBackInItsLastMode(t *testing.T) {
	s, dir, calls := restoreRig(t)
	writeLines(t, filepath.Join(claudeSessionDir(s.host.UserHome(), dir), "conv.jsonl"), userLine("plan"))
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen", Skip: true}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.SkipPermissions || o.Permission != "plan" {
		t.Errorf("skip %v mode %q, want plan alone", o.SkipPermissions, o.Permission)
	}
}

func TestANewConversationOfCloseTakesTheKeptMode(t *testing.T) {
	r, calls := resumeRig(t)
	if _, err := r.s.StartFreshAs(WithKeptMode(context.Background(), "acceptEdits"), r.alpha.Path, "own", true, ""); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.SkipPermissions || o.Permission != "acceptEdits" {
		t.Errorf("skip %v mode %q, want acceptEdits alone", o.SkipPermissions, o.Permission)
	}
}

func TestOneHugeLineIsSkippedWithBoundedMemory(t *testing.T) {
	r, _ := resumeRig(t)
	path := filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "sess-1.jsonl")
	writeConversation(t, r, userLine("plan"))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	huge := `{"type":"user","permissionMode":"bypassPermissions","message":{"content":"` + strings.Repeat("h", 40<<20) + `"}}` + "\n"
	if _, err := f.WriteString(huge + toolResultLine(1000) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	huge = ""
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	got := r.s.RecordedMode("sess-1", r.alpha.Path)
	runtime.ReadMemStats(&after)
	if got != "plan" {
		t.Errorf("mode = %q, want the earlier prompt line's", got)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 3*maxModeLine {
		t.Errorf("allocated %d bytes for one huge line, want at most %d", used, 3*maxModeLine)
	}
}
