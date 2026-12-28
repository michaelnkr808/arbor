package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type proof struct {
	test string
	ids  []string
}

type gap struct {
	why string
	ids []string
}

type cell struct {
	try   func(t *testing.T, k programs.Kind, why string)
	shown []proof
	open  []gap
}

type ability struct {
	name    string
	answer  func(programs.Kind) (bool, string)
	yes, no cell
}

const (
	claudeID      = programs.IDClaudeCode
	codexID       = programs.IDCodex
	openCodeID    = programs.IDOpenCode
	grokID        = programs.IDGrok
	antigravityID = programs.IDAntigravity
	museID        = programs.IDMuse
)

const (
	otherWords = "refused, but in other words than the table's: no screen reads this reason"
	onlyDocs   = "Arbor leaves it out and says nothing: only docs/reference/programs.md has these words"
	noChecker  = "nothing to ask: Settings' outside checker is Codex or a command of the person's own, so no other program can be named"
)

func byTest(test string, ids ...string) proof { return proof{test, ids} }

func left(why string, ids ...string) gap { return gap{why, ids} }

func shown(p ...proof) cell { return cell{shown: p} }

func notShown(why string) cell { return cell{open: []gap{left(why)}} }

func covers(ids []string, k programs.Kind) bool { return len(ids) == 0 || slices.Contains(ids, k.ID) }

func pressed(keys, state string, opens func(r stateRig, said string) bool) func(*testing.T, programs.Kind, string) {
	return func(t *testing.T, k programs.Kind, why string) {
		t.Helper()
		r := stateRigOf(t, k.ID)
		r.show(t, state)
		selectAgent(t, r.m, r.name)
		r.m.notice = ""
		if name, ok := strings.CutPrefix(keys, ":"); ok {
			command(r.m, name)
		} else {
			press(r.m, keys)
		}
		if why != "" {
			if r.m.notice != why && !strings.HasSuffix(r.m.notice, ": "+why) {
				t.Errorf("%s says %q, the table %q", keys, r.m.notice, why)
			}
			return
		}
		if !opens(r, bottomLine(r.m)) {
			t.Errorf("%s: notice %q, bottom line %q", keys, r.m.notice, bottomLine(r.m))
		}
	}
}

func asks(words string) func(stateRig, string) bool {
	return func(r stateRig, said string) bool {
		return strings.HasPrefix(said, words) && strings.Contains(said, r.name) && strings.Contains(said, "y/n")
	}
}

func roleRefused(kind workspace.RoleKind) func(*testing.T, programs.Kind, string) {
	return func(t *testing.T, k programs.Kind, _ string) {
		t.Helper()
		if workspace.CanDo(k.ID, kind) {
			t.Errorf("an identity of kind %s runs on %s", kind, k.Name)
		}
		if kind == workspace.RoleReview && review.Refusal(workspace.Role{Name: "reader", Kind: kind, Backend: k.ID}) == "" {
			t.Errorf("a review on %s is not refused", k.Name)
		}
	}
}

func idleNeedsNobody(t *testing.T, k programs.Kind, _ string) {
	t.Helper()
	if row := stateRigOf(t, k.ID).show(t, "idle"); row.NeedsYou() {
		t.Errorf("an idle agent needs you: %q", row.State)
	}
}

func planLimitsSaid(t *testing.T, k programs.Kind, why string) {
	t.Helper()
	if !k.Allows(programs.Usage) {
		t.Logf("NOT COVERED: the usage page shows why it has no usage on %s, never this reason", k.Name)
		return
	}
	r := stateRigOf(t, k.ID)
	key := r.show(t, "idle").Key
	r.m.agents.Inner().Tokens[key] = tokens.Figure{Tokens: 1, Spent: tokens.Spent{In: 9000, Out: 500}}
	if got := strings.Join(strings.Fields(r.m.oneUsageDetails(240)), " "); !strings.Contains(got, why) {
		t.Errorf("the usage page lacks %q:\n%s", why, got)
	}
}

func actionCells() map[programs.Action]ability {
	return map[programs.Action]ability{
		programs.StartPicker: {name: "start from the picker", yes: shown(byTest("internal/app.TestEveryProgramThePickerStartsRunsInItsOwnPane"))},
		programs.StartIdentity: {name: "start from an identity", yes: shown(
			byTest("internal/app.TestStartingARoleThroughThePickerPassesItsPromptAndEffort", claudeID),
			byTest("internal/app.TestPickerStartsACodexRoleWithItsFlagsAndTypesThePromptAfterStart", codexID),
			byTest("internal/agentsview.TestAnOpenCodeIdentityStartsOpenCodeWithItsPromptFileAndModel", openCodeID),
			byTest("internal/agentsview.TestAGrokIdentityStartsGrokBuildWithOnlyItsPromptAsTheArgument", grokID),
			byTest("internal/agentsview.TestAnAntigravityIdentityGivesItsPromptToPromptInteractive", antigravityID),
			byTest("internal/agentsview.TestAMuseCodeIdentityGivesItsPromptAsTheLaunchArgument", museID))},
		programs.Reply:  {name: "reply", yes: shown(byTest("internal/agentsview.TestMailSentRightBeforeArborRestartsTheAgentIsTypedOnce"), byTest("internal/app.TestTheLeadSenderTypesIntoEveryProgramOnlyAtItsOwnEmptyBox"))},
		programs.Notify: {name: "needs you", yes: cell{try: idleNeedsNobody, shown: []proof{byTest("internal/app.TestThePipelineShowsTheQuestionOfAnAgentOfEveryProgram", claudeID, codexID, openCodeID, grokID, antigravityID, museID)}}},
		programs.Usage: {name: "usage",
			yes: shown(byTest("internal/agentsview.TestEveryProgramKeepsItsFiguresWhenStartedAgain")),
			no:  shown(byTest("internal/app.TestTheUsagePageSaysWhyMuseCodeIsNotShown", museID))},
		programs.Pause: {name: "pause", yes: shown(
			byTest("internal/scenario.TestPauseAndResume", claudeID),
			byTest("internal/agentops.TestWPausesAndResumesACodexAgentInItsLearnedConversation", codexID),
			byTest("internal/agentops.TestWPausesAnOpenCodeAgentWithItsOwnExitAndResumesTheSessionArborNamed", openCodeID),
			byTest("internal/agentops.TestWPausesAGrokBuildAgentSeenIdleWithItsOwnExit", grokID),
			byTest("internal/agentops.TestWPausesAndResumesAnAntigravityAgentInTheSameConversation", antigravityID),
			byTest("internal/agentops.TestWPausesAndResumesAMuseCodeAgentInTheSameSession", museID))},
		programs.Branch: {name: "branch",
			yes: shown(
				byTest("internal/agentsview.TestAgentBranchOrderForkArgsAndNesting", claudeID),
				byTest("internal/agentsview.TestBForksTheConversationACodexResumedByHandIsIn", codexID),
				byTest("internal/agentsview.TestAnOpenCodeAgentBranchesIntoANewSessionOfArborsOnItsModel", openCodeID),
				byTest("internal/agentsview.TestAGrokBuildAgentBranchesWithNoSessionIDOfArbors", grokID)),
			no: cell{try: pressed("b", "idle", nil)}},
		programs.Fold: {name: "fold",
			yes: shown(
				byTest("internal/agentops.TestAgentFoldCommitsSummarizesAndShowsThePane", claudeID),
				byTest("internal/agentops.TestFoldAndShipReadACopyOfTheAgentsOwnConversation", codexID, openCodeID)),
			no: cell{try: pressed("u", "idle", nil)}},
		programs.Close: {name: "close", yes: cell{try: pressed(":close", "idle", asks("Close ")), shown: []proof{byTest("internal/app.TestACloseCutOffAfterItsNewStartLeavesOneProcessAndItsRecord")}}},
		programs.Restart: {name: "restart", yes: cell{try: pressed(":restart", "idle", asks("Restart ")), shown: []proof{
			byTest("internal/agentops.TestALeadAndThreeHelpersInOneFolderAreAllRestartedAndClosed", claudeID, codexID, openCodeID, grokID, museID),
			byTest("internal/agentops.TestRestartRestartsAnAntigravityAgentInItsOwnConversation", antigravityID)}}},
		programs.BringBack: {name: "bring back", yes: shown(byTest("internal/app.TestRAndYBringBackThirteenAgentsOfEachProgram"))},
		programs.Delete:    {name: "delete", yes: cell{try: pressed("d", "idle", asks("Delete ")), shown: []proof{byTest("internal/agentops.TestYAfterDEndsTheAgentAndItsRecordOnEveryProgram")}}},
		programs.ReviewManual: {name: "a review a person asks for",
			yes: shown(
				byTest("internal/app.TestHeadlessReviewSendsTheDiffAsOneShotWithTheRolePromptAsSystem", claudeID),
				byTest("internal/app.TestCodexReviewRunsReviewFullThenDeletesItsThread", codexID),
				byTest("internal/review.TestAReviewIdentityOnOpenCodeReviewsTheDiffThroughOpenCode", openCodeID)),
			no: cell{try: roleRefused(workspace.RoleReview), open: []gap{left(otherWords)}}},
		programs.AutoReview: {name: "the automatic review",
			yes: shown(
				byTest("internal/outsidecheck.TestAutopilotFallsBackToClaudeAtTheCap", claudeID),
				byTest("internal/outsidecheck.TestUnderTheCapTheReviewRunsOnCodexWithItsHeader", codexID)),
			no: notShown(noChecker)},
		programs.OutsideCheck: {name: "arbor check", yes: shown(byTest("internal/outsidecheck.TestCheckPRPostsOneComment", codexID)), no: notShown(noChecker)},
		programs.Headless: {name: "Arbor's own small jobs",
			yes: shown(
				byTest("internal/app.TestProviderForRoleBuildsFromTheRolesBackendModelAndEffort", claudeID, codexID),
				byTest("internal/agentops.TestTheFoldIdentityOnOpenCodeNamesTheModelOfTheCopy", openCodeID)),
			no: cell{try: roleRefused(workspace.RoleHeadless), open: []gap{left(otherWords)}}},
		programs.Drive: {name: "autopilot",
			yes: shown(byTest("internal/app.TestAutopilotOnALeadItCantTakeSaysWhatIsNotBuilt")),
			no:  cell{try: pressed(":autopilot 8am", "idle", nil)}},
		programs.Lead: {name: "lead", yes: shown(byTest("internal/app.TestAnyProgramLeadsAndGetsTheStaleBriefNudgeOnce"))},
	}
}

func featureCells() map[programs.Feature]ability {
	const (
		settings = "internal/settingsview.TestSettingsLinesTakeTheirGapsFromTheProgramsTable"
		handed   = "internal/tmuxdesk.TestTheTableSaysWhichProgramsAreHandedServersAndTools"
		codexMCP = "internal/tmuxdesk.TestACodexAgentIsHandedArborsServersAndRecordsTheList"
		openMCP  = "internal/tmuxdesk.TestAnOpenCodeAgentIsHandedArborsServersInItsSettingsFile"
		museMCP  = "internal/tmuxdesk.TestAMuseAgentIsHandedArborsServersBeforeItsPrompt"
		listed   = "cmd/arbor.TestListJSONHasEachAgentWithItsFacts"
	)
	return map[programs.Feature]ability{
		programs.ModelList: {
			yes: shown(
				byTest("internal/modellist.TestListedReadsCodexsOwnCatalog", codexID),
				byTest("internal/modellist.TestListedKeepsOpenCodeOnItsGuardedCommand", openCodeID),
				byTest("internal/modellist.TestGrokBuildAndMuseCodeListTheirModels", grokID, museID),
				byTest("internal/modellist.TestAgyModelsAreReadFromAgyAndTheSavedModelPicksTheLevel", antigravityID)),
			no: notShown(onlyDocs)},
		programs.Effort: {
			yes: shown(byTest("internal/agentsview.TestEveryProgramStartsFromThePickerWithItsPickedModelAndEffort", claudeID, codexID, grokID, antigravityID, museID)),
			no:  shown(byTest("internal/settingsview.TestAnIdentitysEffortLineGivesTheTablesWords"))},
		programs.PermissionModes: {yes: shown(byTest("internal/agentsview.TestAnIdentitysOwnPermissionModeIsNotSaidToAsk", claudeID)), no: notShown(onlyDocs)},
		programs.ExtraFlags: {
			yes: shown(byTest("internal/scenario.TestExtraFlagsSurvivePauseAndReboot", claudeID)),
			no:  shown(byTest("internal/agentsview.TestTheFlagsBoxStaysShutOnEveryProgramThatTakesNone"))},
		programs.PlainStart:    {yes: shown(byTest("internal/agentsview.TestAPlainStartKnowsItsTeamWithNoLead")), no: shown(byTest(settings))},
		programs.AgainOnResume: {yes: shown(byTest("internal/agentsview.TestAResumedAgentIsToldItsPositionOnceAndAgainOnlyWhenItChanges")), no: shown(byTest(settings))},
		programs.LeadPrompt:    {yes: shown(byTest("internal/agentsview.TestALeadOfEveryProgramGetsItsPositionAndTheLeadPromptOnce")), no: shown(byTest(settings))},
		programs.MCPServers:    {yes: shown(byTest("internal/scenario.TestMCPServersReachStartResumeAndRestart", claudeID), byTest(codexMCP, codexID), byTest(openMCP, openCodeID), byTest(museMCP, museID)), no: shown(byTest(handed), byTest("internal/agentsview.TestGrokAndAntigravityKeepTheirOwnMCPList", grokID, antigravityID))},
		programs.ArborTools:    {yes: shown(byTest("internal/tmuxdesk.TestAClaudeStartIsHandedAFileWithArborsOwnTools", claudeID), byTest(codexMCP, codexID), byTest(openMCP, openCodeID), byTest(museMCP, museID)), no: shown(byTest(handed), byTest(settings))},
		programs.LeadAsksSpecialist: {
			yes: shown(byTest("internal/agentsview.TestALeadGetsASpecialistOnEveryProgramTheTableAllows")),
			no:  cell{shown: []proof{byTest("internal/agentsview.TestALeadsRequestForAnOpenCodeIdentityIsRefused", openCodeID)}, open: []gap{left(otherWords)}}},
		programs.WorkersWithoutAsking: {
			yes: shown(byTest("internal/agentsview.TestAWorkerStartsWithoutAYOnlyWhereTheTableSaysSo")),
			no:  shown(byTest("internal/agentsview.TestAWorkerStartsWithoutAYOnlyWhereTheTableSaysSo"), byTest(settings))},
		programs.NumberedAnswers: {
			yes: shown(
				byTest("internal/agentsview.TestDigitAnswersAPermissionPrompt", claudeID),
				byTest("internal/agentsview.TestCodexApprovalCanBeAnswered", codexID),
				byTest("internal/agentsview.TestAThenADigitAnswersAGrokApproval", grokID)),
			no: cell{try: pressed("A", "needs you", nil)}},
		programs.AnswerAll: {
			yes: shown(byTest("internal/app.TestAnswerAllYAnswersTheOthers", claudeID)),
			no: cell{shown: []proof{
				byTest("internal/agentsview.TestAnswerAllNeverTypesIntoACodexPane", codexID),
				byTest("internal/agentsview.TestAGrokAnswerIsNeverOfferedToTheOthers", grokID)},
				open: []gap{left(onlyDocs)}}},
		programs.TrustQuestion: {
			yes: shown(
				byTest("internal/agentsview.TestTrustQuestionOfClaude2335IsAnsweredWithA", claudeID),
				byTest("internal/agentsview.TestOpenCodeFirstRunScreenIsItsIdleHome", openCodeID)),
			no: cell{shown: []proof{byTest("internal/agentsview.TestAOnAGrokCardArborCannotAnswerSaysWhy", grokID)},
				open: []gap{left("A on its trust question gives another sentence, and no test compares it with the table", codexID, antigravityID, museID)}}},
		programs.LastMessage: {yes: shown(byTest("internal/app.TestTheSummaryWorksForAnAgentOfEveryProgram")), no: shown(byTest("internal/app.TestTheSummaryWorksForAnAgentOfEveryProgram"), byTest(settings))},
		programs.Recap:       {yes: shown(byTest("internal/agentsview.TestCatchLineIsTheNewestOfRecapAndHandoff", claudeID)), no: shown(byTest(settings))},
		programs.Asked: {yes: shown(
			byTest("internal/scenario.TestAQuestionInWordsInTheBackgroundIsNoRequestForYou", claudeID),
			byTest("internal/agentsview.TestAnIdleCodexAgentThatAskedSaysSoUntilSomethingIsSaid", codexID),
			byTest("internal/tokens.TestOpenCodesLastAnswerAsksOnlyWhileNothingCameAfterIt", openCodeID),
			byTest("internal/agentsview.TestAnIdleOpenCodeAgentThatAskedSaysSoAndWStopsThere", openCodeID),
			byTest("internal/agentsview.TestAnIdleAgentWhoseAnswerOnScreenAsksSaysSoAndWStopsThere", grokID, antigravityID, museID))},
		programs.Quiet: {yes: shown(byTest("internal/agentsview.TestTheQuietCheckReachesEveryoneOfSixty"), byTest("internal/app.TestThePipelineSaysTheListsWordsForQuietAndAskedOnEveryProgram"))},
		programs.Failed: {
			yes: shown(byTest("internal/agentsview.TestAFailureRunsTheFailedHook", claudeID), byTest("internal/agentsview.TestAFailedOpenCodeTurnIsAnnouncedAsFailed", openCodeID)),
			no:  notShown(onlyDocs)},
		programs.Subagents: {yes: shown(byTest("internal/agentsview.TestWorkersNestUnderTheirLeadFoldedByDefault", claudeID)), no: notShown(onlyDocs)},
		programs.PullRequestSummary: {
			yes: shown(
				byTest("internal/agentops.TestShipPaneShowsBranchMessageAndStatThenCommitsPushesAndOpensAPR", claudeID),
				byTest("internal/agentops.TestFoldAndShipReadACopyOfTheAgentsOwnConversation", codexID, openCodeID)),
			no: shown(byTest("internal/agentops.TestShipSaysASummaryIsNotBuiltForTheProgram", grokID, antigravityID, museID))},
		programs.Search: {
			yes: shown(byTest("internal/app.TestSearchFindsWhatWasSaidNewestFirstAndEnterGoesToTheAgent", claudeID), byTest("internal/convsearch.TestCodexThreadsOfTheFoldersOnly", codexID)),
			no:  cell{shown: []proof{byTest("internal/app.TestSearchNamesTheProgramsItDidNotSearch")}, open: []gap{left("the Search page names the program it left out, in other words than the table's")}}},
		programs.PlanLimits: {yes: shown(byTest("internal/app.TestHomeFigureAndUsagePageShowTheClaudeFigureAge", claudeID), byTest("internal/app.TestOneUsageDetailsCodexAge", codexID)), no: cell{try: planLimitsSaid}},
		programs.SetupScan: {
			yes: shown(byTest("internal/setupscan.TestRecentFoldersFromTranscripts", claudeID)),
			no:  shown(byTest("internal/setupscan.TestSetupSaysWhichProgramsItDoesNotLookFor"))},
		programs.OutsideTmux: {yes: shown(byTest("cmd/arbor.TestListNoTmuxServerMeansTerminalSessions", claudeID)), no: notShown(onlyDocs)},
		programs.SplitPanes:  {yes: shown(byTest("internal/scenario.TestRestartBesideAPersonsPane", claudeID)), no: notShown(onlyDocs)},
		programs.HandStartedDiff: {
			yes: shown(byTest("internal/agentsview.TestDOnAnAdoptedAgentDiffsItsFolderAgainstHEAD", claudeID)),
			no:  shown(byTest("internal/agentsview.TestDOnAnAgentStartedByHandGivesTheTablesWordsOnEveryProgram"))},
		programs.ListFolder:        {yes: cell{shown: []proof{byTest(listed, claudeID)}, open: []gap{left("no test checks the folder of a running Codex agent in arbor list", codexID)}}, no: notShown(onlyDocs)},
		programs.ListOrigin:        {yes: shown(byTest(listed, claudeID)), no: notShown(onlyDocs)},
		programs.OwnCloseCommand:   {yes: shown(byTest("internal/app.TestCloseAsksWithAUserCloseSkill", claudeID)), no: notShown(onlyDocs)},
		programs.LeftoverWorktrees: {yes: shown(byTest("internal/agentsview.TestLeftoverWorktreesAreHiddenByDefaultAndListedByTheCommand", claudeID)), no: notShown(onlyDocs)},
		programs.WorkerHelpers: {
			yes: shown(byTest("internal/tmuxdesk.TestEveryProgramThatCanGetsTheWorkersAsItsOwnSubagents", claudeID, codexID, openCodeID, museID)),
			no:  shown(byTest("internal/workspace.TestAWorkersPageGivesTheTablesWordsOnEveryProgram"))},
		programs.OwnEvents: {yes: shown(byTest("internal/tmuxdesk.TestAnAgentThatCanReportGetsItsReporterAndAFileOfItsOwn", openCodeID)), no: notShown(onlyDocs)},
	}
}

func conversationCells() map[programs.Conversation]cell {
	return map[programs.Conversation]cell{
		programs.ConversationListed:     shown(byTest("internal/scenario.TestPauseAndResume", claudeID)),
		programs.ConversationReported:   shown(byTest("internal/agentops.TestTwoCodexAgentsInOneFolderEachKeepTheConversationTheyReported", codexID)),
		programs.ConversationNamed:      shown(byTest("internal/agentops.TestWPausesAnOpenCodeAgentWithItsOwnExitAndResumesTheSessionArborNamed", openCodeID), byTest("internal/agentops.TestWPausesAGrokBuildAgentSeenIdleWithItsOwnExit", grokID)),
		programs.ConversationHeld:       shown(byTest("internal/agentops.TestWPausesAndResumesAMuseCodeAgentInTheSameSession", museID)),
		programs.ConversationInTitle:    shown(byTest("internal/app.TestWReadsTheSessionTheOpenCodePaneShows", openCodeID)),
		programs.ConversationInOpenList: shown(byTest("internal/app.TestWReadsWhichOfItsSessionsAGrokPaneShows", grokID)),
		programs.ConversationInOpenFile: shown(byTest("internal/agentops.TestWLeavesAnAntigravityAgentRunningWhenItsProcessHasAnotherConversationOpen", antigravityID)),
		programs.ConversationOwnFolder: shown(
			byTest("internal/agentops.TestWPausesAndResumesACodexAgentInItsLearnedConversation", codexID),
			byTest("internal/agentops.TestWPausesAndResumesAnAntigravityAgentInTheSameConversation", antigravityID),
			byTest("internal/agentops.TestWPausesAndResumesAMuseCodeAgentInTheSameSession", museID)),
	}
}

func checkCell(t *testing.T, index *testkit.TestIndex, k programs.Kind, c cell, why string) {
	t.Helper()
	covered := false
	if c.try != nil {
		covered = true
		c.try(t, k, why)
	}
	for _, p := range c.shown {
		if !covers(p.ids, k) {
			continue
		}
		covered = true
		dir, name, _ := strings.Cut(p.test, ".")
		text, err := index.Text(dir, name)
		if err != nil {
			t.Error(err)
			continue
		}
		walks := strings.Contains(text, "programs.All()") || strings.Contains(text, "programs.Without(")
		if len(p.ids) == 0 && !walks {
			t.Errorf("%s does not walk the programs table", p.test)
		}
		if len(p.ids) > 1 && !walks && !strings.Contains(text, k.Name) && !strings.Contains(text, k.ID) && !strings.Contains(text, "\""+k.Runtime+"\"") && !strings.Contains(strings.ToLower(text), "id"+k.ID) {
			t.Errorf("%s never names %s", p.test, k.Name)
		}
	}
	for _, g := range c.open {
		if covers(g.ids, k) {
			covered = true
			t.Logf("NOT COVERED: %s", g.why)
		}
	}
	if !covered {
		t.Errorf("nothing shows this for %s: add a test, or say why none can", k.Name)
	}
}

func TestEveryAnswerOfTheProgramsTableIsShown(t *testing.T) {
	index := testkit.NewTestIndex("../..")
	abilities := map[string]ability{}
	for a, cells := range actionCells() {
		cells.answer = func(k programs.Kind) (bool, string) { return k.Allows(a), k.Rule(a).Reason }
		abilities[cells.name] = cells
	}
	for _, a := range programs.Actions() {
		if _, ok := actionCells()[a]; !ok {
			t.Errorf("action %d is in no case of this test", a)
		}
	}
	for f, cells := range featureCells() {
		cells.answer = func(k programs.Kind) (bool, string) { return k.Has(f), k.Lacks(f) }
		abilities[f.String()] = cells
	}
	for _, f := range programs.Features() {
		if _, ok := abilities[f.String()]; !ok {
			t.Errorf("the feature %q is in no case of this test", f)
		}
	}
	if want := len(programs.Actions()) + len(programs.Features()); len(abilities) != want {
		t.Fatalf("%d abilities, want %d", len(abilities), want)
	}
	for name, a := range abilities {
		for _, k := range programs.All() {
			t.Run(k.Name+"/"+name, func(t *testing.T) {
				if ok, why := a.answer(k); ok {
					checkCell(t, index, k, a.yes, "")
				} else if why == "" {
					t.Error("refused with no reason")
				} else {
					checkCell(t, index, k, a.no, why)
				}
			})
		}
	}
}

func TestEveryWayToLearnAConversationIsShown(t *testing.T) {
	index := testkit.NewTestIndex("../..")
	cells := conversationCells()
	for _, k := range programs.All() {
		learns := 0
		for c := programs.Conversation(1); int(c) <= 2*len(cells); c++ {
			if !k.Learns(c) {
				continue
			}
			learns++
			t.Run(k.Name, func(t *testing.T) { checkCell(t, index, k, cells[c], "") })
		}
		if learns == 0 {
			t.Errorf("%s learns its conversation in no way this test knows", k.Name)
		}
	}
}

func TestAnUnknownProgramCanDoNothing(t *testing.T) {
	for _, k := range []programs.Kind{programs.ByRuntime("zzz"), programs.ByID("zzz"), programs.ByProgram("zzz")} {
		if k.Known() || k.IsClaudeCode() {
			t.Errorf("taken for a program Arbor knows: %+v", k.ID)
		}
		for _, a := range programs.Actions() {
			if k.Allows(a) || k.Rule(a).Reason == "" {
				t.Errorf("action %d: allowed %v, %q", a, k.Allows(a), k.Rule(a).Reason)
			}
		}
		for _, f := range programs.Features() {
			if k.Has(f) || k.Lacks(f) == "" {
				t.Errorf("%s: has %v, %q", f, k.Has(f), k.Lacks(f))
			}
		}
	}
	for _, kind := range []workspace.RoleKind{workspace.RoleAgent, workspace.RoleReview, workspace.RoleHeadless} {
		if workspace.CanDo("zzz", kind) {
			t.Errorf("an identity of kind %s runs on a program Arbor does not know", kind)
		}
	}
}
