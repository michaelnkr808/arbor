package agentsview

import "testing"

// Screens of OpenCode that show a key row with "enter" and "esc" but ask
// nothing. They stand in for OpenCode's terminal program at tag v2.4.6 of
// github.com/anomalyco/opencode: routes/session/find-view.tsx (the Find
// bar's row "enter next", "shift+enter previous", "esc close", only "esc
// close" below 50 columns), ui/dialog.tsx (a dialog's title row ends in
// "esc"; its footer reads title then key, as "submit enter", "back esc"),
// component/command-palette.tsx ("Commands"), component/dialog-model.tsx,
// component/dialog-session-list.tsx ("Sessions"),
// component/dialog-session-rename.tsx ("Rename session"),
// component/dialog-theme-list.tsx ("Themes"), routes/session/composer
// (its tab row ends in "esc"). A dialog is drawn over the conversation, so the
// prompt's status row stays at the bottom. The prompt here is drawn as with a
// theme whose prompt background is clear: its bottom border line is blank.
const (
	ocLookPrompt       = "┃\n┃  Build · Big Pickle OpenCode Zen\n\n"
	ocLookIdleFooter   = " ~/code/app:main                                         12.3K (6%) · ctrl+p commands\n"
	ocLookConversation = "  Fix the typo in the README\n\n   → Read README.md\n\n"
)

func TestOpenCodeScreensThatAskNothingReadRunningAndFireNothing(t *testing.T) {
	for name, screen := range map[string]string{
		"find bar":                          ocLookConversation + "┃  typo                                   1/3\n╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n                         enter next  shift+enter previous  esc close\n",
		"find bar, narrow":                  ocLookConversation + "┃  typo   1/3\n╹▀▀▀▀▀▀▀▀▀▀▀▀\n                    esc close\n",
		"find row inside a box":             ocLookConversation + "┃  enter next  shift+enter previous  esc close\n",
		"command palette":                   ocLookConversation + "      Commands                                   esc\n      Search\n      New session        ctrl+x n\n      Switch model       ctrl+x m\n" + ocLookPrompt + ocLookIdleFooter,
		"model picker":                      ocLookConversation + "      Select model                               esc\n      Search\n      Big Pickle   OpenCode Zen\n" + ocLookPrompt + ocLookIdleFooter,
		"session picker":                    ocLookConversation + "      Sessions                                   esc\n      Fix the typo   2m\n      delete ctrl+d   rename ctrl+r\n" + ocLookPrompt + ocLookIdleFooter,
		"rename":                            ocLookConversation + "      Rename session                             esc\n      Fix the typo\n      submit enter\n" + ocLookPrompt + ocLookIdleFooter,
		"theme picker":                      ocLookConversation + "      Themes                                     esc\n      opencode\n      system\n" + ocLookPrompt + ocLookIdleFooter,
		"a dialog footer at the bottom":     ocLookConversation + "      submit enter  back esc\n",
		"a dialog footer inside a box":      ocLookConversation + "┃  submit enter  back esc\n",
		"composer":                          ocLookConversation + "┃  shell  terminals  subagents                      esc\n┃  $ go test ./...\n┃  ok   ./internal/app   12.3s\n",
		"draft holding a form's row":        ocLookConversation + "┃  enter submit  esc dismiss\n" + ocLookPrompt + ocLookIdleFooter,
		"draft holding a permission row":    ocLookConversation + "  △ Permission required\n┃  Allow once  Reject  ⇆ select  enter confirm\n" + ocLookPrompt + ocLookIdleFooter,
		"draft, no footer text":             ocLookConversation + "┃  enter submit  esc dismiss\n" + ocLookPrompt,
		"form words with an unknown action": ocLookConversation + "┃  Which one?\n┃  enter next  esc close\n",
		"form words out of order":           ocLookConversation + "┃  Which one?\n┃  esc dismiss  enter submit\n",
		"permission row with no title":      ocLookConversation + "┃  Allow once  Reject      ⇆ select  enter confirm\n",
		"rejection row with no title":       ocLookConversation + "┃  no        enter confirm  esc cancel\n",
	} {
		state, _ := OpenCodeScreen(screen)
		if state != CodexStarting {
			t.Errorf("%s: %q, want running", name, state)
			continue
		}
		m, _, _, _ := newState(t)
		for _, evs := range ocEvents(m, CodexWorking, state) {
			if len(evs) != 0 {
				t.Errorf("%s fired %+v", name, evs)
			}
		}
	}
}

// The question boxes in each shape their source draws, every row included:
// the permission request and the rejection box as described above
// ocPermissionScreen and ocRejectScreen (permission.tsx 501-613 and 309-402;
// "minimize" in place of "fullscreen" once the box is expanded, 498; no
// "Always allow" for a request that can't be saved, 233-239), the question
// form as described above ocFormScreen (form.tsx 770-1176) with: many
// fields, the field counter (785-795) and "⇆ tab" (1139); the review page
// (788 "Review", the answers 1065-1124) and "↑↓ scroll" (1149) when they
// don't fit; a link to open (851-880) with "enter open link" and "c copy"
// (1164); an error the form shows after its keys (1171-1173).
func TestOpenCodeQuestionBoxesInEveryShapeTheSourceDraws(t *testing.T) {
	form := func(top, rows, keys string) string {
		return ocLookConversation + "┃\n┃  " + top + "\n┃\n" + rows + "┃\n┃  " + keys + "\n┃\n"
	}
	for name, screen := range map[string]string{
		"permission, wide":       ocPermissionScreen,
		"permission, no always":  ocConversation + ocPermissionTop + "┃   Allow once   Reject                ctrl+f fullscreen  ⇆ select  enter confirm\n┃\n",
		"permission, expanded":   ocConversation + ocPermissionTop + "┃   Allow once   Reject                  ctrl+f minimize  ⇆ select  enter confirm\n┃\n",
		"permission, narrow":     ocNarrowPermissionScreen,
		"rejection, wide":        ocRejectScreen,
		"rejection, narrow":      ocNarrowRejectScreen,
		"form, one field":        ocFormScreen,
		"form, editing a choice": ocFormEditingScreen,
		"form, many fields": form("Setup", "┃  Field 1 of 2 · 0/2 completed\n┃\n┃  Which tools?\n┃\n┃  1. [ ] go vet\n┃  2. [ ] staticcheck\n",
			"⇆ tab  ↑↓ select  enter toggle  esc dismiss"),
		"form, review": form("Setup", "┃  Review · 2/2 completed\n┃\n┃  Which tools?: go vet\n┃  Port: 8080\n",
			"⇆ tab  ↑↓ scroll  enter submit  esc dismiss"),
		"form, a link to open": form("Sign in", "┃  https://example.com/login\n┃\n┃  Open or copy the URL, complete the external action, then confirm.\n",
			"enter open link  c copy  esc dismiss"),
		"form, an error beside its keys": form("Port", "┃  Which port?\n┃\n┃  80800\n",
			"enter submit  esc dismiss                     Not a valid port"),
	} {
		if state, _ := OpenCodeScreen(screen); state != CodexNeedsYou {
			t.Errorf("%s: %q, want needs you", name, state)
		}
	}
}

// Screens whose bottom line looks like an idle session's status row but is
// not one, or whose status row is not an idle session's: they read running.
// The status row's parts are as described above ocPromptRows; the shell mode
// row ("esc exit shell mode") is footer.tsx 128-135.
func TestOpenCodeScreensThatAreNotAnIdleSessionReadRunning(t *testing.T) {
	for name, screen := range map[string]string{
		"usage too wide for a narrow pane":      ocConversation + ocPromptRows + "  /…/code/app:main\n",
		"shell mode":                            ocConversation + ocPromptRows + "  ~/code/app:main                                    esc exit shell mode\n",
		"no bottom rule (a clear prompt theme)": ocConversation + "  ┃\n  ┃  Build · Big Pickle OpenCode\n\n  ~/code/app:main                     12.3K (6%)  ctrl+p commands\n",
		"the status row in the conversation":    ocConversation + "  ~/code/app:main                     12.3K (6%)  ctrl+p commands\n\n   Done.\n",
		"no prompt box above the rule":          ocConversation + "  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n  ~/code/app:main                     12.3K (6%)  ctrl+p commands\n",
		"no folder before the usage":            ocConversation + ocPromptRows + "  ↓ 1 shell · 12.3K (6%)  ctrl+p commands\n",
		"armed, cut short":                      ocConversation + ocPromptRows + "   ■⬝⬝⬝⬝⬝⬝esc...upt  12.3K (6%)\n",
		"a row under the status row":            ocIdleScreen + "  ▲ 1 error  devtools\n",
		"find bar":                              ocConversation + "┃  typo                                   1/3\n╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n                         enter next  shift+enter previous  esc close\n",
	} {
		if state, _ := OpenCodeScreen(screen); state != CodexStarting {
			t.Errorf("%s: %q, want running", name, state)
		}
	}
}
