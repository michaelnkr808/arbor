package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type keyState struct {
	name string
	open func(t *testing.T) (*Model, func() bool)
}

func overlayState(ov oneOverlayKind) keyState {
	return keyState{"the page " + ov.name(), func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		m.openOverlay(ov)
		return m, func() bool { return m.one.overlay == ov }
	}}
}

func remoteState(mode remoteMode, key string) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		g := newGuardScene(t, false)
		stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
			res := machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks"}
			switch req.Act {
			case machines.ActPrompt:
				res.Block, res.Above = "Run it?\n1. Yes\n2. No", []string{"Bash command", "make test"}
				res.Options = []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}
			case machines.ActChoices:
				res.Start = studioChoices()
			}
			return res, nil
		})
		g.pressOn(t, alphaRow, key)
		return g.m, func() bool { return g.m.remote.mode == mode }
	}
}

func replyState(t *testing.T) *previewEnv {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(projIdle)
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	return e
}

func answerState(t *testing.T) *previewEnv {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(treePermScreen)
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	e.m.View()
	return e
}

func pipelineAgent(t *testing.T, screen string) *previewEnv {
	e := newInboxPreviewEnv(t, screen)
	command(e.m, "pipeline")
	e.m.View()
	diaChoose(t, e.m, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	return e
}

func diffState(t *testing.T, keys ...string) *diffEnv {
	e := newDiffEnv(t)
	oneOnAt(e.m, 120, 40)
	e.pick(t, "arbor-live-one")
	e.D()
	e.m.View()
	e.pressDrawn(keys...)
	return e
}

func switcherState(mode ui.SwitcherMode, keys ...string) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		sc := oneScene(t, 120, 40)
		openSwitcherOn(t, sc.m, sc.a.ID)
		pressAll(sc.m, keys...)
		return sc.m, func() bool { return sc.m.switcher != nil && sc.m.switcher.mode == mode }
	}
}

func settingsState(is func(m *Model) bool, tab settingsview.Tab, keys ...string) func(t *testing.T) (*Model, func() bool) {
	return func(t *testing.T) (*Model, func() bool) {
		m := settingsEnv(t).m
		goTab(t, m, tab)
		pressK(m, keys...)
		return m, func() bool { return is(m) }
	}
}

func typesInSettings(m *Model) bool { return m.keys.TypesText() }

var otherKeyStates = []keyState{
	{"nothing", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		return m, func() bool { return true }
	}},
	{"the reply box", func(t *testing.T) (*Model, func() bool) {
		e := replyState(t)
		e.key("r")
		return e.m, func() bool { return e.m.agents.ReplyOpen() }
	}},
	{"the reply box of a project", func(t *testing.T) (*Model, func() bool) {
		e := newProjectReplyEnv(t)
		e.key("r")
		return e.m, func() bool { return e.m.agents.ProjectReplyOpen() }
	}},
	{"a reply to another computer", remoteState(remoteReply, "r")},
	{"the choices of another computer's agent", remoteState(remoteAnswer, "A")},
	{"a start on another computer", remoteState(remoteStart, "c")},
	{"the choices of A", func(t *testing.T) (*Model, func() bool) {
		e := answerState(t)
		e.key("A")
		return e.m, func() bool { return e.m.agents.AnswerModeOn() }
	}},
	{"A reading the screen", func(t *testing.T) (*Model, func() bool) {
		e, _ := waitOnAnUnreadRow(t)
		return e.m, func() bool { return e.m.agents.AnswerWaiting() }
	}},
	{"a diff", func(t *testing.T) (*Model, func() bool) {
		e := diffState(t)
		return e.m, func() bool { return e.m.agents.DiffShown() && !e.m.agents.NotesTakeKeys() }
	}},
	{"a diff's notes", func(t *testing.T) (*Model, func() bool) {
		e := diffState(t, "tab")
		return e.m, func() bool { return e.m.agents.NotesTakeKeys() && !e.m.agents.NoteBoxOpen() }
	}},
	{"a diff's note box", func(t *testing.T) (*Model, func() bool) {
		e := diffState(t, "tab", "enter")
		return e.m, func() bool { return e.m.agents.NoteBoxOpen() }
	}},
	{"keys held after a diff", func(t *testing.T) (*Model, func() bool) {
		e, _ := heldScene(t)
		return e.m, func() bool { return e.m.agents.NotesHoldNotice() != "" }
	}},
	{"a record", func(t *testing.T) (*Model, func() bool) {
		sc := oneScene(t, 120, 40)
		recent := func(r agentsview.Row) bool { return r.ProjectID == agentsview.RecentKey }
		sc.pointAgents(t, "Recent heading", func(r agentsview.Row) bool { return r.Head && recent(r) })
		sc.m.agents.Fold("o")
		sc.pointAgents(t, "record", func(r agentsview.Row) bool { return !r.Head && recent(r) })
		press(sc.m, "enter")
		return sc.m, func() bool { return sc.m.oneRecordOpen() }
	}},
	{"the : line", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		press(m, ":")
		return m, func() bool { return m.line.open() && m.line.kind == common.LineCommand }
	}},
	{"the / line", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		press(m, "/")
		return m, func() bool { return m.line.open() && m.line.kind == common.LineSearch }
	}},
	{"the key list", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		press(m, "?")
		return m, func() bool { return m.helpOpen }
	}},
	{"the Projects page", switcherState(ui.SwitchList)},
	{"a folder on the Projects page", switcherState(ui.SwitchAdd, "a")},
	{"a new name on the Projects page", switcherState(ui.SwitchRename, "r")},
	{"the start picker", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		press(m, "c")
		return m, func() bool { return m.agents.PickerOpen() }
	}},
	{"a model name in the start picker", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		press(m, "c")
		openMore(m)
		pickerLine(t, m, "Model")
		press(m, "enter")
		for menuView(m).Cursor < len(menuView(m).Choices)-1 {
			press(m, "j")
		}
		press(m, "enter")
		return m, func() bool { return menuView(m) != nil && menuView(m).Typing }
	}},
	{"a new agent's name", func(t *testing.T) (*Model, func() bool) {
		e, _ := ocNameQuestion(t, 120, 40)
		return e.m, func() bool { return e.m.agents.PromptOpen() }
	}},
	{"the project list of m", func(t *testing.T) (*Model, func() bool) {
		sc := oneScene(t, 120, 40)
		sc.pointAgents(t, "far agent", func(r agentsview.Row) bool { return r.Name == "far-one" })
		press(sc.m, "m")
		return sc.m, func() bool { return sc.m.agents.FilingOpen() }
	}},
	{"the review picker", func(t *testing.T) (*Model, func() bool) {
		e := newReviewEnv(t)
		e.openPicker(t)
		return e.m, func() bool { return e.m.reviewPickerOpen() }
	}},
	{"a running review", func(t *testing.T) (*Model, func() bool) {
		e, _, _ := runningReviewEnv(t)
		return e.m, func() bool { return e.m.reviewPaneShowing() }
	}},
	{"a review's findings", func(t *testing.T) (*Model, func() bool) {
		e := newReviewEnv(t)
		e.openPicker(t)
		e.runReview(t, "Quick")
		return e.m, func() bool { return e.m.reviewPaneShowing() }
	}},
	{"a value on Settings", func(t *testing.T) (*Model, func() bool) {
		m := settingsEnv(t).m
		onRow(m, settingsview.RowEditor)
		press(m, "enter")
		return m, func() bool { return typesInSettings(m) }
	}},
	{"the search of Settings", settingsState(typesInSettings, settingsview.TabMCP, "/")},
	{"a server to add on Settings", settingsState(typesInSettings, settingsview.TabMCP, "a")},
	{"the kind of a new identity", func(t *testing.T) (*Model, func() bool) {
		m := rolesEnv(t).m
		press(m, "n")
		return m, func() bool { return m.keys.RoleMode() == settingsview.RoleKind }
	}},
	{"the name of a new identity", func(t *testing.T) (*Model, func() bool) {
		m := rolesEnv(t).m
		pressAll(m, "n", "3")
		return m, func() bool { return m.keys.RoleMode() == settingsview.RoleName }
	}},
	{"search results", func(t *testing.T) (*Model, func() bool) {
		m := newSearchScene(t, 120, 40).m
		openSearch(t, m)
		typeWords(m, "lantern")
		settleSearch(t, m, pressCmd(m, "enter"))
		return m, func() bool { return m.one.overlay == ovSearch && !m.search.typing }
	}},
	{"the program of a request", func(t *testing.T) (*Model, func() bool) {
		m := pickScene(t, anyoneAsks).m
		settlePick(m, pressCmd(m, "y"))
		return m, func() bool { return m.reqPanel.pick != nil }
	}},
	{"the model name of a request", func(t *testing.T) (*Model, func() bool) {
		sc := pickScene(t, anyoneAsks)
		openNameBox(t, sc)
		return sc.m, func() bool { return sc.m.requestTyping() }
	}},
	{"the inbox", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		tabFeed(m)
		return m, func() bool { return m.inboxShowing() }
	}},
	{"the identity of a close", func(t *testing.T) (*Model, func() bool) {
		r := newCloseEnv(t)
		r.writeRole(t, "aa.md", "---\nname: aa\nkind: agent\nbackend: any\n---\nYou are aa.\n")
		selectAgent(t, r.m, "spec")
		colon(r.m, "close")
		pressCmd(r.m, "i")
		return r.m, func() bool { return r.m.closing.picking != nil }
	}},
	{"a close that waits", func(t *testing.T) (*Model, func() bool) {
		r := newCloseEnv(t)
		selectAgent(t, r.m, "spec")
		colon(r.m, "close")
		closeStep(r.m, pressCmd(r.m, "y"))
		return r.m, func() bool { return r.m.closing.phase == closeWaiting }
	}},
	{"the second letter of a label", func(t *testing.T) (*Model, func() bool) {
		g, _ := labelScene(t, false)
		g.m.agents.SetCursorKey(localAgentKey(t, g.m))
		g.pressKeys(t, "O")
		return g.m, func() bool { return g.m.agents.LabelWaiting() != "" }
	}},
	{"the second key of z", func(t *testing.T) (*Model, func() bool) {
		g := newGuardScene(t, false)
		press(g.m, "z")
		return g.m, func() bool { return g.m.agents.FoldPrefixPending() }
	}},
	{"the second key of g", func(t *testing.T) (*Model, func() bool) {
		m := newGuardScene(t, true).m
		press(m, "g")
		return m, func() bool { return m.motion.prefix != "" }
	}},
	{"a reply box on its way", func(t *testing.T) (*Model, func() bool) {
		m := replyState(t).m
		m.Update(keyMsg("r"))
		return m, func() bool { return m.replyWait.on && !m.agents.ReplyOpen() }
	}},
	{"a ship at work", func(t *testing.T) (*Model, func() bool) {
		m, _ := foldQuestion("P", false, false, false)(t)
		_, cmd := m.Update(keyMsg("y"))
		t.Cleanup(func() { feed(m, cmd) })
		return m, func() bool { return m.tv.AgentFoldOpen() && !m.tv.ConfirmOpen() }
	}},
	{"another agent as the lead", func(t *testing.T) (*Model, func() bool) {
		sc := catchScene(t, 160, 45)
		cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
		command(sc.m, "lead")
		cursorWhere(t, sc, func(name string, head bool, id string) bool { return !head && id == sc.a.ID && name != "needy" })
		command(sc.m, "lead")
		return sc.m, func() bool { return sc.m.agents.PromptOpen() && sc.m.agents.Prompt().Stage.IsQuestion() }
	}},
	{"everything done on the pipeline", func(t *testing.T) (*Model, func() bool) {
		m := flowTeamScene(t).m
		press(m, "d")
		return m, func() bool { return m.pipe.doneOpen }
	}},
	{"a box picked up on the pipeline", func(t *testing.T) (*Model, func() bool) {
		m := swapScene(t).m
		press(m, "s")
		return m, func() bool { return m.pipe.pick != "" }
	}},
	{"a reply over the pipeline", func(t *testing.T) (*Model, func() bool) {
		m := pipelineAgent(t, treeIdleScreen).m
		feed(m, pressCmd(m, "r"))
		return m, func() bool { return m.one.overlay == ovPipeline && m.agents.ReplyOpen() }
	}},
	{"the choices of A over the pipeline", func(t *testing.T) (*Model, func() bool) {
		m := pipelineAgent(t, treePermScreen).m
		feed(m, pressCmd(m, "A"))
		return m, func() bool { return m.one.overlay == ovPipeline && m.agents.AnswerModeOn() }
	}},
	{"a close's question over the pipeline", func(t *testing.T) (*Model, func() bool) {
		m := newCloseEnv(t).m
		feed(m, command(m, "pipeline"))
		m.View()
		diaChoose(t, m, "solo")
		feed(m, pressCmd(m, "r"))
		command(m, "close")
		return m, func() bool { return m.one.overlay == ovPipeline && m.closing.phase == closeConfirm }
	}},
	{"the page machines", func(t *testing.T) (*Model, func() bool) {
		m := oneScene(t, 120, 40).m
		fleet := machines.NewFleet(machines.Config{SSH: "/usr/bin/false"})
		t.Cleanup(fleet.Stop)
		m.EnableMachines(fleet)
		m.openOverlay(ovMachines)
		return m, func() bool { return m.one.overlay == ovMachines }
	}},
	overlayState(ovSettings), overlayState(ovIdentities), overlayState(ovUsage), overlayState(ovBrief), overlayState(ovTeam),
	overlayState(ovHome), overlayState(ovGuide), overlayState(ovPipeline), overlayState(ovSearch),
}

func allKeyStates() []keyState {
	out := slices.Clone(otherKeyStates)
	for _, q := range openQuestions {
		out = append(out, keyState{"asks: " + q.name, q.open})
	}
	return out
}

var keyWindows = []struct {
	name string
	w, h int
}{{"wide", 160, 45}, {"narrow", 72, 24}}

func eachKeyState(t *testing.T, check func(t *testing.T, m *Model, state, window string)) {
	for _, s := range allKeyStates() {
		for _, w := range keyWindows {
			t.Run(s.name+" ("+w.name+")", func(t *testing.T) {
				m, is := s.open(t)
				m.Update(tea.WindowSizeMsg{Width: w.w, Height: w.h})
				m.View()
				if !is() {
					t.Fatalf("not open: notice %q\n%s", m.notice, oneScreenText(m))
				}
				check(t, m, s.name, w.name)
			})
		}
	}
}

func busyAnswers(m *Model) []string {
	var out []string
	for _, a := range []struct {
		name string
		yes  bool
	}{
		{"waitBusy", m.waitBusy()}, {"heldBusy", m.heldBusy()}, {"ownerBusy", m.ownerBusy()}, {"closeEscFree", m.closeEscFree()},
		{"answerAllFree", m.answerAllFree()}, {"mouseCalm", m.mouseCalm()}, {"oneLabelsReach", m.oneLabelsReach()},
		{"notesHoldFirst", m.notesHoldFirst()}, {"listSideOpen", m.listSideOpen()}, {"takesText", m.takesText()}, {"listTakesR", m.listTakesR(keyMsg("r"))},
	} {
		if a.yes {
			out = append(out, a.name)
		}
	}
	return out
}

const busyBeforeFile = "testdata/key_answers_before.txt"

func busyBefore(t *testing.T) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(busyBeforeFile)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		name, answers, ok := strings.Cut(l, " => ")
		if !ok {
			t.Fatalf("a line without an answer: %q", l)
		}
		out[name] = strings.Fields(answers)
	}
	return out
}

var changedAnswers = map[string][]string{
	"+heldBusy": {
		"a reply to another computer",
		"the choices of another computer's agent",
		"a start on another computer",
		"a diff's note box",
		"the : line",
		"the / line",
		"the key list",
		"the Projects page",
		"a folder on the Projects page",
		"a new name on the Projects page",
		"asks: the person's own command",
		"asks: remove a project",
		"asks: answer all",
		"asks: :close on another computer's agent",
		"asks: the notes' drop question",
	},
	"+ownerBusy": {
		"the identity of a close",
		"a close's question over the pipeline",
		"asks: delete the agent",
		"asks: :close one agent",
		"asks: message to a project's agents",
		"asks: Restore",
	},
	"+waitBusy": {
		"a reply to another computer",
		"the choices of another computer's agent",
		"a start on another computer",
		"the choices of A",
		"a diff's notes",
		"a diff's note box",
		"the identity of a close",
		"the choices of A over the pipeline",
		"a close's question over the pipeline",
		"asks: :close one agent",
		"asks: message to a project's agents",
		"asks: answer all",
		"asks: :close on another computer's agent",
		"asks: the notes' drop question",
		"asks: quit with diff notes not sent",
	},
	"-answerAllFree": {
		"a reply to another computer",
		"the choices of another computer's agent",
		"a start on another computer",
		"asks: message to a project's agents",
		"asks: the person's own command",
		"asks: :close on another computer's agent",
	},
	"-closeEscFree": {
		"a reply to another computer",
		"the choices of another computer's agent",
		"a start on another computer",
		"the choices of A",
		"a running review",
		"a review's findings",
		"the identity of a close",
		"a box picked up on the pipeline",
		"the choices of A over the pipeline",
		"a close's question over the pipeline",
		"asks: :close one agent",
		"asks: message to a project's agents",
		"asks: post a review",
		"asks: answer all",
		"asks: :close on another computer's agent",
	},
	"-listTakesR": {
		"the choices of another computer's agent",
		"a start on another computer",
		"the key list",
		"the Projects page",
		"the project list of m",
		"the review picker",
		"a running review",
		"a review's findings",
		"asks: remove a project",
		"asks: post a review",
	},
}

var stateHolders = map[string]keyHolder{
	"nothing":                                        holdNone,
	"the reply box":                                  holdReply,
	"the reply box of a project":                     holdReply,
	"a reply to another computer":                    holdRemoteReply,
	"the choices of another computer's agent":        holdRemoteAnswer,
	"a start on another computer":                    holdRemoteStart,
	"the choices of A":                               holdChoices,
	"A reading the screen":                           holdAnswerComing,
	"a diff":                                         holdDiff,
	"a diff's notes":                                 holdDiffKeys,
	"a diff's note box":                              holdNoteBox,
	"keys held after a diff":                         holdDiffGone,
	"a record":                                       holdRecord,
	"the : line":                                     holdLine,
	"the / line":                                     holdLine,
	"the key list":                                   holdHelp,
	"the Projects page":                              holdSwitcher,
	"a folder on the Projects page":                  holdSwitcherText,
	"a new name on the Projects page":                holdSwitcherText,
	"the start picker":                               holdStartPicker,
	"a model name in the start picker":               holdModelName,
	"a new agent's name":                             holdPrompt,
	"the project list of m":                          holdFiling,
	"the review picker":                              holdReviewPicker,
	"a running review":                               holdReview,
	"a review's findings":                            holdReview,
	"a value on Settings":                            holdSettingsText,
	"the search of Settings":                         holdSettingsText,
	"a server to add on Settings":                    holdSettingsText,
	"the kind of a new identity":                     holdSettingsAsk,
	"the name of a new identity":                     holdSettingsText,
	"search results":                                 holdSearch,
	"the program of a request":                       holdRequest,
	"the model name of a request":                    holdRequestText,
	"the inbox":                                      holdInbox,
	"the identity of a close":                        holdCloseAsk,
	"a close that waits":                             holdNone,
	"the second letter of a label":                   holdLabel,
	"the second key of z":                            holdFoldKey,
	"everything done on the pipeline":                holdPipelineDone,
	"a box picked up on the pipeline":                holdPipelineSwap,
	"a reply over the pipeline":                      holdReply,
	"the choices of A over the pipeline":             holdChoices,
	"a close's question over the pipeline":           holdCloseAsk,
	"the page machines":                              holdMachines,
	"the page settings":                              holdSettings,
	"the page identities":                            holdIdentities,
	"the page usage":                                 holdUsage,
	"the page brief":                                 holdBrief,
	"the page team":                                  holdTeam,
	"the page home":                                  holdHome,
	"the page guide":                                 holdGuide,
	"the page pipeline":                              holdPipeline,
	"the page search":                                holdSearchText,
	"asks: delete the agent":                         holdStopAsk,
	"asks: fold":                                     holdFoldAsk,
	"asks: ship":                                     holdFoldAsk,
	"asks: pause one agent":                          holdFoldAsk,
	"asks: :close one agent":                         holdCloseAsk,
	"asks: message to a project's agents":            holdProjectAsk,
	"asks: :close a project":                         holdCloseAll,
	"asks: pause a project":                          holdPauseAll,
	"asks: the person's own command":                 holdLineAsk,
	"asks: delete an identity":                       holdSettingsAsk,
	"asks: remove a project":                         holdSwitcherAsk,
	"asks: post a review":                            holdReviewAsk,
	"asks: answer all":                               holdAnswerAll,
	"asks: sweep":                                    holdSweep,
	"asks: autopilot":                                holdAutopilot,
	"asks: approve a request":                        holdInbox,
	"asks: :close on another computer's agent":       holdRemoteClose,
	"asks: the OpenCode start's name":                holdPrompt,
	"asks: the : line on the review's post question": holdLine,
	"asks: Restore":                                  holdRestoreAsk,
	"asks: the notes' drop question":                 holdNoteAsk,
	"asks: MCP: remove a server":                     holdSettingsAsk,
	"asks: MCP: turn a server on":                    holdSettingsAsk,
	"asks: quit with diff notes not sent":            holdQuitAsk,
	"the second key of g":                            holdMotion,
	"a reply box on its way":                         holdReplyComing,
	"a ship at work":                                 holdFoldPane,
	"another agent as the lead":                      holdPromptAsk,
}

func answersNow(before []string, state string) []string {
	out := slices.Clone(before)
	for change, states := range changedAnswers {
		if !slices.Contains(states, state) {
			continue
		}
		check := change[1:]
		if change[0] == '-' {
			out = slices.DeleteFunc(out, func(a string) bool { return a == check })
		} else {
			out = append(out, check)
		}
	}
	slices.Sort(out)
	return out
}

func TestTheAnswersAboutOpenBoxesAreTheOnesOnRecord(t *testing.T) {
	before := busyBefore(t)
	seen := map[string]bool{}
	eachKeyState(t, func(t *testing.T, m *Model, state, window string) {
		name := state + " (" + window + ")"
		seen[name] = true
		was, ok := before[name]
		if !ok {
			t.Fatalf("RECORD %s => %s", name, strings.Join(busyAnswers(m), " "))
		}
		got := busyAnswers(m)
		slices.Sort(got)
		if want := answersNow(was, state); !slices.Equal(got, want) {
			t.Errorf("yes from %v, want %v", got, want)
		}
	})
	for name := range before {
		if !seen[name] {
			t.Errorf("%s is on record but nothing opens it", name)
		}
	}
}

func TestEveryOpenBoxIsNamedAndBusy(t *testing.T) {
	opened := map[keyHolder]bool{}
	seen := map[string]bool{}
	eachKeyState(t, func(t *testing.T, m *Model, state, window string) {
		seen[state] = true
		want, ok := stateHolders[state]
		if !ok {
			t.Fatalf("%q has the keys: say in stateHolders which box %s opens", m.keyHolder(), state)
		}
		if got := m.keyHolder(); got != want {
			t.Errorf("%q has the keys, want %q", got, want)
		}
		for h := holdNone + 1; h < holdEnd; h++ {
			if m.holds(h) {
				opened[h] = true
			}
		}
		free := want == holdNone || want == holdInbox || want.kind() == kindShown || want.kind() == kindWait
		if got := m.waitBusy(); got == free {
			t.Errorf("waitBusy %v with %q open", got, want)
		}
	})
	for state := range stateHolders {
		if !seen[state] {
			t.Errorf("nothing opens %q", state)
		}
	}
	for h := holdNone + 1; h < holdEnd; h++ {
		if !opened[h] {
			t.Errorf("no state opens %q: add one to otherKeyStates", h)
		}
	}
}
