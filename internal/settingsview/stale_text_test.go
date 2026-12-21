package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestRulesTextNamesWhichProgramsGetRules(t *testing.T) {
	why := RowRules.explanation()
	for _, stale := range []string{"outside any project get no rules yet", "does not rank"} {
		if strings.Contains(why, stale) {
			t.Errorf("the rules text still says %q: %s", stale, why)
		}
	}
	for _, want := range []string{"in a project", "Claude Code agents get it at every start, restart and resume", "Codex, OpenCode, Antigravity, Grok Build and Muse Code", "started with no prompt gets none"} {
		if !strings.Contains(why, want) {
			t.Errorf("the rules text lacks %q: %s", want, why)
		}
	}
}

func TestAutoReviewTextSaysOffOnANewInstall(t *testing.T) {
	if !keys.DefaultSettings().CodexAutoReviewOff {
		t.Fatal("a new install now has auto review on: the row's text must follow")
	}
	why := RowCodexAuto.explanation()
	if strings.Contains(why, "On by default") || !strings.Contains(why, "Off on a new install") {
		t.Errorf("auto review text: %s", why)
	}
}

func TestSummaryModelTextDoesNotNameSideChats(t *testing.T) {
	for _, r := range []SettingRow{RowSummaryModel, RowProvider, RowModel, RowEffort} {
		if why := r.explanation(); strings.Contains(strings.ToLower(why), "side chat") {
			t.Errorf("%s still names side chats: %s", r.Title(), why)
		}
	}
}

func TestNoTextNamesAnOldTab(t *testing.T) {
	texts := []string{notifyQuietHelp, notifyEnabledHelp, notifyMutedHelp}
	for _, r := range allSettingRows() {
		texts = append(texts, r.label(), r.Title(), r.explanation(), r.keysHint())
	}
	for _, text := range texts {
		for _, old := range []string{"General tab", "Backends tab", "Notifications tab", "Settings, General", "Look tab"} {
			if strings.Contains(text, old) {
				t.Errorf("%q names %q", text, old)
			}
		}
	}
}
