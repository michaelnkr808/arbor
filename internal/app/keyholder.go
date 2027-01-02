package app

import (
	"github.com/michaelnkr808/arbor/internal/ui"
)

type keyKind int

const (
	kindNone keyKind = iota
	kindText
	kindAsk
	kindList
	kindPage
	kindShown
	kindWait
)

type keyHolder int

const (
	holdNone keyHolder = iota
	holdReplyComing
	holdAnswerComing
	holdLabel
	holdLine
	holdDiffGone
	holdRemoteReply
	holdRemoteAnswer
	holdRemoteStart
	holdRemoteClose
	holdAnswerAll
	holdProjectAsk
	holdQuitAsk
	holdCloseAsk
	holdHelp
	holdSwitcherText
	holdSwitcherAsk
	holdSwitcher
	holdModelName
	holdStartPicker
	holdFiling
	holdLineAsk
	holdReviewAsk
	holdReviewPicker
	holdReview
	holdSettingsText
	holdSettingsAsk
	holdRequestText
	holdSearchText
	holdPipelineDone
	holdPipelineSwap
	holdSettings
	holdIdentities
	holdUsage
	holdBrief
	holdTeam
	holdSweep
	holdAutopilot
	holdRequest
	holdHome
	holdGuide
	holdMachines
	holdCloseAll
	holdPauseAll
	holdPipeline
	holdSearch
	holdReply
	holdNoteBox
	holdNoteAsk
	holdDiffKeys
	holdRestoreAsk
	holdStopAsk
	holdFoldAsk
	holdPromptAsk
	holdPrompt
	holdMotion
	holdFoldKey
	holdChoices
	holdInbox
	holdFoldPane
	holdDiff
	holdRecord
	holdEnd
)

type keySet [2]uint64

func keysOf(hs ...keyHolder) keySet {
	return keySet{}.with(hs...)
}

func keysOfKind(kinds ...keyKind) keySet {
	var s keySet
	for h := holdNone + 1; h < holdEnd; h++ {
		for _, k := range kinds {
			if h.kind() == k {
				s = s.with(h)
			}
		}
	}
	return s
}

func (s keySet) has(h keyHolder) bool { return s[h/64]&(1<<(h%64)) != 0 }

func (s keySet) with(hs ...keyHolder) keySet {
	for _, h := range hs {
		s[h/64] |= 1 << (h % 64)
	}
	return s
}

func (s keySet) minus(o keySet) keySet { return keySet{s[0] &^ o[0], s[1] &^ o[1]} }

func (s keySet) without(hs ...keyHolder) keySet {
	for _, h := range hs {
		s[h/64] &^= 1 << (h % 64)
	}
	return s
}

func (s keySet) plus(o keySet) keySet { return keySet{s[0] | o[0], s[1] | o[1]} }

var (
	ofSwitcher = keysOf(holdSwitcher, holdSwitcherText, holdSwitcherAsk)
	ofPicker   = keysOf(holdStartPicker, holdModelName, holdFiling)
	ofReview   = keysOf(holdReview, holdReviewPicker, holdReviewAsk)
	ofPipeline = keysOf(holdPipeline, holdPipelineDone, holdPipelineSwap)
	ofRemote   = keysOf(holdRemoteReply, holdRemoteAnswer, holdRemoteStart, holdRemoteClose)
	ofFlow     = keysOf(holdRestoreAsk, holdStopAsk, holdFoldAsk)
	ofPrompt   = keysOf(holdPrompt, holdPromptAsk)
	ofOverlay  = ofPipeline.with(
		holdSettings, holdSettingsText, holdSettingsAsk, holdIdentities, holdUsage, holdBrief, holdTeam, holdSweep, holdAutopilot,
		holdRequest, holdRequestText, holdHome, holdGuide, holdMachines, holdCloseAll, holdPauseAll, holdSearch, holdSearchText,
	)
)

var onlyRead = keysOf(holdHelp, holdHome, holdGuide, holdUsage, holdBrief, holdTeam, holdMachines, holdPipeline, holdPipelineDone, holdSettings, holdIdentities, holdSearch)

var stopsRemote = openBoxes.minus(onlyRead)

func (m *Model) firstHolding(set keySet) keyHolder {
	for h := holdNone + 1; h < holdEnd; h++ {
		if set.has(h) && m.holds(h) {
			return h
		}
	}
	return holdNone
}

func (m *Model) remoteStopper() keyHolder {
	if h := m.firstHolding(stopsRemote); h != holdNone {
		return h
	}
	page := m.firstHolding(keysOf(holdSettings, holdIdentities))
	if page != holdNone && m.keys != nil && m.keys.State != nil && m.keys.CapturesKeys() {
		return page
	}
	return holdNone
}

func (m *Model) anyHolds(set keySet) bool { return m.firstHolding(set) != holdNone }

func (h keyHolder) kind() keyKind {
	switch h {
	case holdLine, holdRemoteReply, holdSwitcherText, holdModelName, holdSettingsText, holdRequestText, holdSearchText, holdReply, holdNoteBox, holdPrompt:
		return kindText
	case holdRemoteAnswer, holdRemoteClose, holdAnswerAll, holdProjectAsk, holdQuitAsk, holdCloseAsk, holdSwitcherAsk, holdLineAsk, holdReviewAsk, holdSettingsAsk, holdSweep, holdAutopilot, holdRequest, holdCloseAll, holdPauseAll, holdNoteAsk, holdRestoreAsk, holdStopAsk, holdFoldAsk, holdPromptAsk, holdChoices:
		return kindAsk
	case holdRemoteStart, holdSwitcher, holdStartPicker, holdFiling, holdReviewPicker, holdPipelineDone, holdPipelineSwap, holdInbox:
		return kindList
	case holdHelp, holdReview, holdSettings, holdIdentities, holdUsage, holdBrief, holdTeam, holdHome, holdGuide, holdMachines, holdPipeline, holdSearch, holdDiffKeys:
		return kindPage
	case holdFoldPane, holdDiff, holdRecord:
		return kindShown
	case holdReplyComing, holdAnswerComing, holdLabel, holdDiffGone, holdMotion, holdFoldKey:
		return kindWait
	case holdNone, holdEnd:
	}
	return kindNone
}

func (h keyHolder) String() string {
	switch h {
	case holdReplyComing:
		return "a reply box on its way"
	case holdAnswerComing:
		return "the choices on their way"
	case holdLabel:
		return "the second letter of a label"
	case holdLine:
		return "the : or / line"
	case holdDiffGone:
		return "keys held after a diff went"
	case holdRemoteReply:
		return "a reply to another computer"
	case holdRemoteAnswer:
		return "an answer to another computer"
	case holdRemoteStart:
		return "a start on another computer"
	case holdRemoteClose:
		return "a close on another computer"
	case holdAnswerAll:
		return "the offer to answer all"
	case holdProjectAsk:
		return "the project reply question"
	case holdQuitAsk:
		return "the quit question"
	case holdCloseAsk:
		return "the :close question"
	case holdHelp:
		return "the key list"
	case holdSwitcherText:
		return "a typed folder or project name"
	case holdSwitcherAsk:
		return "the remove project question"
	case holdSwitcher:
		return "the project list"
	case holdModelName:
		return "a typed model name"
	case holdStartPicker:
		return "the start picker"
	case holdFiling:
		return "the project picker for an agent"
	case holdLineAsk:
		return "a question on the : line"
	case holdReviewAsk:
		return "a question of the review"
	case holdReviewPicker:
		return "the review picker"
	case holdReview:
		return "the review"
	case holdSettingsText:
		return "a typed setting"
	case holdSettingsAsk:
		return "a question of the settings"
	case holdRequestText:
		return "a typed answer to a request"
	case holdSearchText:
		return "the search box"
	case holdPipelineDone:
		return "the finished list of the pipeline"
	case holdPipelineSwap:
		return "a picked-up box of the pipeline or row of the list"
	case holdSettings:
		return "a list or form of Settings"
	case holdIdentities:
		return "a list or form of Identities"
	case holdUsage:
		return "usage"
	case holdBrief:
		return "brief"
	case holdTeam:
		return "team"
	case holdSweep:
		return "the tmux sweep question"
	case holdAutopilot:
		return "the autopilot question"
	case holdRequest:
		return "an agent's request"
	case holdHome:
		return "home"
	case holdGuide:
		return "guide"
	case holdMachines:
		return "machines"
	case holdCloseAll:
		return "the close question of a project"
	case holdPauseAll:
		return "the pause question of a project"
	case holdPipeline:
		return "pipeline"
	case holdSearch:
		return "search"
	case holdReply:
		return "the reply box"
	case holdNoteBox:
		return "the note box of a diff"
	case holdNoteAsk:
		return "the drop notes question"
	case holdDiffKeys:
		return "the notes of a diff"
	case holdRestoreAsk:
		return "the restore question"
	case holdStopAsk:
		return "the stop question"
	case holdFoldAsk:
		return "the question of a fold, ship or pause pane"
	case holdPromptAsk:
		return "a question about an agent"
	case holdPrompt:
		return "a typed name or instruction"
	case holdMotion:
		return "the second key of g or z"
	case holdFoldKey:
		return "the second key of a fold"
	case holdChoices:
		return "the choices of an agent"
	case holdInbox:
		return "the inbox"
	case holdFoldPane:
		return "a fold, ship or pause pane at work"
	case holdDiff:
		return "a diff"
	case holdRecord:
		return "the record of a finished agent"
	case holdNone, holdEnd:
	}
	return "nothing"
}

func (m *Model) holds(h keyHolder) bool {
	switch h {
	case holdReplyComing:
		return m.replyWait.on
	case holdAnswerComing:
		return m.agents.AnswerWaiting()
	case holdLabel:
		return m.agents.LabelWaiting() != ""
	case holdLine:
		return m.lineOverQuestion()
	case holdDiffGone:
		return m.agents.NotesHoldNotice() != ""
	case holdRemoteReply:
		return m.remote.mode == remoteReply
	case holdRemoteAnswer:
		return m.remote.mode == remoteAnswer
	case holdRemoteStart:
		return m.remote.mode == remoteStart
	case holdRemoteClose:
		return m.remote.mode == remoteClose
	case holdAnswerAll:
		return m.agents.AnswerAllOn()
	case holdProjectAsk:
		return m.agents.ProjectAskOn()
	case holdQuitAsk:
		return m.quitAsk
	case holdCloseAsk:
		return m.closing.phase == closeConfirm
	case holdHelp:
		return m.helpOpen
	case holdSwitcherText:
		return m.switcherOpen() && (m.switcher.mode == ui.SwitchAdd || m.switcher.mode == ui.SwitchRename)
	case holdSwitcherAsk:
		return m.switcher.QuestionOpen()
	case holdSwitcher:
		return m.switcherOpen()
	case holdModelName:
		return m.agents.PickerOpen() && m.agents.PickerView().Menu != nil && m.agents.PickerView().Menu.Typing
	case holdStartPicker:
		return m.agents.PickerOpen()
	case holdFiling:
		return m.agents.FilingOpen()
	case holdLineAsk:
		return m.line.open() && m.line.ask != nil
	case holdReviewAsk:
		return m.review.QuestionOpen()
	case holdReviewPicker:
		return m.reviewPickerOpen()
	case holdReview:
		return m.reviewPaneShowing()
	case holdSettingsText:
		return m.settingsPageShowing() && m.keys != nil && m.keys.State != nil && m.keys.TypesText()
	case holdSettingsAsk:
		return m.settingsPageShowing() && m.keys != nil && m.keys.State != nil && m.keys.QuestionOpen()
	case holdRequestText:
		return m.requestTyping()
	case holdSearchText:
		return m.one.overlay == ovSearch && m.search.typing && !m.line.open()
	case holdPipelineDone:
		return m.one.overlay == ovPipeline && m.oneOverlayOpen() && m.pipe.doneOpen
	case holdPipelineSwap:
		return m.listPicked() || m.one.overlay == ovPipeline && m.oneOverlayOpen() && m.pipe.pick != ""
	case holdSettings:
		return m.settingsPageShowing() && m.one.overlay != ovIdentities
	case holdIdentities:
		return m.one.overlay == ovIdentities
	case holdUsage:
		return m.one.overlay == ovUsage
	case holdBrief:
		return m.one.overlay == ovBrief
	case holdTeam:
		return m.one.overlay == ovTeam
	case holdSweep:
		return m.one.overlay == ovSweep
	case holdAutopilot:
		return m.one.overlay == ovAutopilot
	case holdRequest:
		return m.one.overlay == ovRequest
	case holdHome:
		return m.one.overlay == ovHome
	case holdGuide:
		return m.one.overlay == ovGuide
	case holdMachines:
		return m.one.overlay == ovMachines
	case holdCloseAll:
		return m.one.overlay == ovCloseAll || m.closeAll != nil && m.closeAll.confirm
	case holdPauseAll:
		return m.one.overlay == ovPauseAll
	case holdPipeline:
		return m.one.overlay == ovPipeline && m.oneOverlayOpen()
	case holdSearch:
		return m.one.overlay == ovSearch
	case holdReply:
		return m.agents.ReplyOpen()
	case holdNoteBox:
		return m.agents.NoteBoxOpen()
	case holdNoteAsk:
		return m.agents.QuestionOpen() && !m.agents.AnswerAllOn() && !(m.agents.PromptOpen() && m.agents.Prompt().Stage.IsQuestion())
	case holdDiffKeys:
		return m.agents.NotesTakeKeys() && m.agents.NotesHoldNotice() == ""
	case holdRestoreAsk:
		return m.tv.RestorePending()
	case holdStopAsk:
		return m.tv.StopPending()
	case holdFoldAsk:
		return m.tv.ConfirmOpen()
	case holdPromptAsk:
		return m.agents.PromptOpen() && m.agents.Prompt().Stage.IsQuestion()
	case holdPrompt:
		return m.agents.PromptOpen() && !m.agents.Prompt().Stage.IsQuestion()
	case holdMotion:
		return m.motion.prefix != ""
	case holdFoldKey:
		return m.agents.FoldPrefixPending()
	case holdChoices:
		return m.agents.AnswerModeOn()
	case holdInbox:
		return m.inboxShowing()
	case holdFoldPane:
		return m.tv.AgentFoldOpen() && !m.tv.ConfirmOpen()
	case holdDiff:
		return m.agents.DiffShown()
	case holdRecord:
		return m.oneRecordOpen()
	case holdNone, holdEnd:
	}
	return false
}
