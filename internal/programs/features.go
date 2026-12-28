package programs

import (
	"slices"
	"strings"
)

type Feature int

const (
	ModelList Feature = iota + 1
	Effort
	PermissionModes
	ExtraFlags
	PlainStart
	AgainOnResume
	LeadPrompt
	MCPServers
	ArborTools
	LeadAsksSpecialist
	WorkersWithoutAsking
	NumberedAnswers
	AnswerAll
	TrustQuestion
	LastMessage
	Recap
	Asked
	Quiet
	Failed
	Subagents
	PullRequestSummary
	Search
	PlanLimits
	SetupScan
	OutsideTmux
	SplitPanes
	HandStartedDiff
	ListFolder
	ListOrigin
	OwnCloseCommand
	LeftoverWorktrees
	WorkerHelpers
	OwnEvents
)

var featureNames = map[Feature]string{
	ModelList:            "listing models",
	Effort:               "setting the effort",
	PermissionModes:      "finer permission modes",
	ExtraFlags:           "extra flags of your own",
	PlainStart:           "project lines on a start with no identity",
	AgainOnResume:        "project lines again on :restart and resume",
	LeadPrompt:           "the lead prompt",
	MCPServers:           "MCP servers from Arbor's list",
	ArborTools:           "Arbor's own tools",
	LeadAsksSpecialist:   "a specialist a lead asks for",
	WorkersWithoutAsking: "workers started without asking",
	NumberedAnswers:      "numbered answers with A",
	AnswerAll:            "one answer for every agent with the same question",
	TrustQuestion:        "the trust question of a first start",
	LastMessage:          "the last-said line",
	Recap:                "recap and handoff lines",
	Asked:                "the asked? mark",
	Quiet:                "the quiet mark",
	Failed:               "telling a failed turn from a finished one",
	Subagents:            "an agent's own subagents",
	PullRequestSummary:   "a written pull request description (P)",
	Search:               "searching its conversations",
	PlanLimits:           "plan limits",
	SetupScan:            "finding earlier work in arbor setup",
	OutsideTmux:          "agents running outside tmux",
	SplitPanes:           "several agents in one tmux session",
	HandStartedDiff:      "D on an agent started by hand",
	ListFolder:           "folder and start time of a running agent in arbor list",
	ListOrigin:           "origin of a running agent in arbor list",
	OwnCloseCommand:      "your own /close command",
	LeftoverWorktrees:    "leftover worktrees",
	WorkerHelpers:        "your workers as its own subagents",
	OwnEvents:            "reporting its own state to Arbor",
}

const programWord = "{program}"

const (
	noModelList            = "Arbor hasn't built reading the model list of {program} yet: the picker offers the model names it knows"
	noEffort               = "Arbor hasn't built setting an effort for {program} yet"
	noPermissionModes      = "Arbor hasn't built choosing the finer permission modes of {program} yet"
	noExtraFlags           = "Arbor hasn't built passing extra flags to {program} yet"
	toldOnce               = "once, in a message Arbor types while it is idle, and again only when its position changed"
	readFirst              = "Arbor puts a copy in its own home and the start tells the lead to read it first"
	askedOnScreen          = "only while Arbor can read its last answer on its screen"
	wholeCard              = "only its approval card for a command, an edit or a tool, while Arbor can read all of it on its screen and the card has the keys"
	askedInFile            = "only while Arbor can read its last answer in its file or on its screen"
	noMCPServers           = "Arbor hasn't built handing its MCP servers to {program} yet"
	noArborTools           = "Arbor hasn't built handing its own tools (team, messages, workers) to {program} yet"
	noLeadAsksSpecialist   = "Arbor hasn't built a safe way for a lead to ask for a specialist on {program} yet, so only you start one"
	noWorkersWithoutAsking = "Arbor hasn't built a safe way to start {program} workers without your y yet"
	noNumberedAnswers      = "Arbor never answers {program}'s questions; answer them in its pane"
	noAnswerAll            = "Arbor hasn't built answering the same question on every {program} agent at once yet"
	noTrustQuestion        = "Arbor hasn't built answering the trust question of {program} yet: answer it in its pane"
	noLastMessage          = "Arbor hasn't built reading the last message of {program} agents yet"
	noRecap                = "Arbor hasn't built recap and handoff lines for {program} yet"
	noFailed               = "Arbor hasn't built telling a failed turn from a finished one for {program} yet"
	noSubagents            = "Arbor hasn't built showing the subagents of {program} yet"
	noPullRequestSummary   = "Arbor hasn't built pull request summaries for {program} yet"
	noSearch               = "Arbor hasn't built searching the conversations of {program} yet"
	noPlanLimits           = "Arbor hasn't built showing the plan limits of {program} yet"
	noSetupScan            = "Arbor hasn't built looking for {program} work yet"
	noOutsideTmux          = "Arbor hasn't built finding {program} agents outside tmux yet"
	noSplitPanes           = "Arbor hasn't built listing more than one {program} agent in a tmux session yet"
	noHandStartedDiff      = "Arbor hasn't built D for {program} agents it did not start yet"
	noListFolder           = "Arbor hasn't built the folder and start time of running {program} agents in arbor list yet"
	noListOrigin           = "Arbor hasn't built the origin of running {program} agents in arbor list yet"
	noOwnCloseCommand      = "Arbor hasn't built typing a /close command of yours into {program} yet: it types its own wrap-up message"
	noLeftoverWorktrees    = "Arbor hasn't built listing the leftover worktrees of {program} yet"
	noWorkerHelpers        = "Arbor hasn't built handing your workers to {program} as its own subagents yet; asking Arbor for the worker (arbor worker request) works there"
	noOwnEvents            = "Arbor hasn't built having {program} report its own state yet"
)

var claudeCodeFeatures = map[Feature]Rule{
	ModelList:            {Reason: noModelList},
	Effort:               {Allowed: true},
	PermissionModes:      {Allowed: true},
	ExtraFlags:           {Allowed: true},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true},
	LeadPrompt:           {Allowed: true},
	MCPServers:           {Allowed: true},
	ArborTools:           {Allowed: true},
	LeadAsksSpecialist:   {Allowed: true},
	WorkersWithoutAsking: {Allowed: true},
	NumberedAnswers:      {Allowed: true},
	AnswerAll:            {Allowed: true},
	TrustQuestion:        {Allowed: true},
	LastMessage:          {Allowed: true},
	Recap:                {Allowed: true},
	Asked:                {Allowed: true},
	Quiet:                {Allowed: true},
	Failed:               {Allowed: true},
	Subagents:            {Allowed: true},
	PullRequestSummary:   {Allowed: true},
	Search:               {Allowed: true},
	PlanLimits:           {Allowed: true},
	SetupScan:            {Allowed: true},
	OutsideTmux:          {Allowed: true},
	SplitPanes:           {Allowed: true},
	HandStartedDiff:      {Allowed: true},
	ListFolder:           {Allowed: true},
	ListOrigin:           {Allowed: true},
	OwnCloseCommand:      {Allowed: true},
	LeftoverWorktrees:    {Allowed: true},
	WorkerHelpers:        {Allowed: true},
	OwnEvents:            {Reason: noOwnEvents},
}

var codexFeatures = map[Feature]Rule{
	ModelList:            {Allowed: true},
	Effort:               {Allowed: true},
	PermissionModes:      {Reason: noPermissionModes},
	ExtraFlags:           {Reason: noExtraFlags},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true, Note: toldOnce},
	LeadPrompt:           {Allowed: true, Note: readFirst},
	MCPServers:           {Allowed: true},
	ArborTools:           {Allowed: true},
	LeadAsksSpecialist:   {Allowed: true},
	WorkersWithoutAsking: {Allowed: true},
	NumberedAnswers:      {Allowed: true},
	AnswerAll:            {Reason: noAnswerAll},
	TrustQuestion:        {Reason: noTrustQuestion},
	LastMessage:          {Allowed: true},
	Recap:                {Reason: noRecap},
	Asked:                {Allowed: true},
	Quiet:                {Allowed: true},
	Failed:               {Reason: noFailed},
	Subagents:            {Reason: noSubagents},
	PullRequestSummary:   {Allowed: true},
	Search:               {Allowed: true},
	PlanLimits:           {Allowed: true},
	SetupScan:            {Reason: noSetupScan},
	OutsideTmux:          {Reason: noOutsideTmux},
	SplitPanes:           {Reason: noSplitPanes},
	HandStartedDiff:      {Reason: noHandStartedDiff},
	ListFolder:           {Allowed: true},
	ListOrigin:           {Reason: noListOrigin},
	OwnCloseCommand:      {Reason: noOwnCloseCommand},
	LeftoverWorktrees:    {Reason: noLeftoverWorktrees},
	WorkerHelpers:        {Allowed: true},
	OwnEvents:            {Reason: noOwnEvents},
}

var openCodeFeatures = map[Feature]Rule{
	ModelList:            {Allowed: true},
	Effort:               {Reason: noEffort},
	PermissionModes:      {Reason: noPermissionModes},
	ExtraFlags:           {Reason: noExtraFlags},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true},
	LeadPrompt:           {Allowed: true},
	MCPServers:           {Allowed: true},
	ArborTools:           {Allowed: true},
	LeadAsksSpecialist:   {Reason: noLeadAsksSpecialist},
	WorkersWithoutAsking: {Reason: noWorkersWithoutAsking},
	NumberedAnswers:      {Reason: noNumberedAnswers},
	AnswerAll:            {Reason: noAnswerAll},
	TrustQuestion:        {Allowed: true, Note: "it asks no such question"},
	LastMessage:          {Allowed: true},
	Recap:                {Reason: noRecap},
	Asked:                {Allowed: true},
	Quiet:                {Allowed: true},
	Failed:               {Allowed: true},
	Subagents:            {Reason: noSubagents},
	PullRequestSummary:   {Allowed: true, Note: "only one Arbor started with a session id of its own"},
	Search:               {Reason: noSearch},
	PlanLimits:           {Reason: noPlanLimits},
	SetupScan:            {Reason: noSetupScan},
	OutsideTmux:          {Reason: noOutsideTmux},
	SplitPanes:           {Reason: noSplitPanes},
	HandStartedDiff:      {Reason: noHandStartedDiff},
	ListFolder:           {Reason: noListFolder},
	ListOrigin:           {Reason: noListOrigin},
	OwnCloseCommand:      {Reason: noOwnCloseCommand},
	LeftoverWorktrees:    {Reason: noLeftoverWorktrees},
	WorkerHelpers:        {Allowed: true},
	OwnEvents:            {Allowed: true, Note: "only an agent Arbor started, and not while both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT are set"},
}

var grokFeatures = map[Feature]Rule{
	ModelList:            {Allowed: true},
	Effort:               {Allowed: true},
	PermissionModes:      {Reason: noPermissionModes},
	ExtraFlags:           {Reason: noExtraFlags},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true, Note: toldOnce},
	LeadPrompt:           {Allowed: true, Note: readFirst},
	MCPServers:           {Reason: noMCPServers},
	ArborTools:           {Reason: noArborTools},
	LeadAsksSpecialist:   {Allowed: true},
	WorkersWithoutAsking: {Allowed: true},
	NumberedAnswers:      {Allowed: true, Note: wholeCard},
	AnswerAll:            {Reason: noAnswerAll},
	TrustQuestion:        {Reason: noTrustQuestion},
	LastMessage:          {Allowed: true},
	Recap:                {Reason: noRecap},
	Asked:                {Allowed: true, Note: askedInFile},
	Quiet:                {Allowed: true},
	Failed:               {Reason: noFailed},
	Subagents:            {Reason: noSubagents},
	PullRequestSummary:   {Reason: noPullRequestSummary},
	Search:               {Reason: noSearch},
	PlanLimits:           {Reason: noPlanLimits},
	SetupScan:            {Reason: noSetupScan},
	OutsideTmux:          {Reason: noOutsideTmux},
	SplitPanes:           {Reason: noSplitPanes},
	HandStartedDiff:      {Reason: noHandStartedDiff},
	ListFolder:           {Reason: noListFolder},
	ListOrigin:           {Reason: noListOrigin},
	OwnCloseCommand:      {Reason: noOwnCloseCommand},
	LeftoverWorktrees:    {Reason: noLeftoverWorktrees},
	WorkerHelpers:        {Reason: noWorkerHelpers},
	OwnEvents:            {Reason: noOwnEvents},
}

var antigravityFeatures = map[Feature]Rule{
	ModelList:            {Allowed: true},
	Effort:               {Allowed: true},
	PermissionModes:      {Reason: noPermissionModes},
	ExtraFlags:           {Reason: noExtraFlags},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true, Note: toldOnce},
	LeadPrompt:           {Allowed: true, Note: readFirst},
	MCPServers:           {Reason: noMCPServers},
	ArborTools:           {Reason: noArborTools},
	LeadAsksSpecialist:   {Allowed: true},
	WorkersWithoutAsking: {Allowed: true},
	NumberedAnswers:      {Reason: noNumberedAnswers},
	AnswerAll:            {Reason: noAnswerAll},
	TrustQuestion:        {Reason: noTrustQuestion},
	LastMessage:          {Allowed: true},
	Recap:                {Reason: noRecap},
	Asked:                {Allowed: true, Note: askedInFile},
	Quiet:                {Allowed: true},
	Failed:               {Reason: noFailed},
	Subagents:            {Reason: noSubagents},
	PullRequestSummary:   {Reason: noPullRequestSummary},
	Search:               {Reason: noSearch},
	PlanLimits:           {Reason: noPlanLimits},
	SetupScan:            {Reason: noSetupScan},
	OutsideTmux:          {Reason: noOutsideTmux},
	SplitPanes:           {Reason: noSplitPanes},
	HandStartedDiff:      {Reason: noHandStartedDiff},
	ListFolder:           {Reason: noListFolder},
	ListOrigin:           {Reason: noListOrigin},
	OwnCloseCommand:      {Reason: noOwnCloseCommand},
	LeftoverWorktrees:    {Reason: noLeftoverWorktrees},
	WorkerHelpers:        {Reason: noWorkerHelpers},
	OwnEvents:            {Reason: noOwnEvents},
}

var museFeatures = map[Feature]Rule{
	ModelList:            {Allowed: true},
	Effort:               {Allowed: true},
	PermissionModes:      {Reason: noPermissionModes},
	ExtraFlags:           {Reason: noExtraFlags},
	PlainStart:           {Allowed: true},
	AgainOnResume:        {Allowed: true, Note: toldOnce},
	LeadPrompt:           {Allowed: true, Note: readFirst},
	MCPServers:           {Allowed: true},
	ArborTools:           {Allowed: true},
	LeadAsksSpecialist:   {Allowed: true},
	WorkersWithoutAsking: {Allowed: true},
	NumberedAnswers:      {Reason: noNumberedAnswers},
	AnswerAll:            {Reason: noAnswerAll},
	TrustQuestion:        {Reason: noTrustQuestion},
	LastMessage:          {Reason: noLastMessage},
	Recap:                {Reason: noRecap},
	Asked:                {Allowed: true, Note: askedOnScreen},
	Quiet:                {Allowed: true},
	Failed:               {Reason: noFailed},
	Subagents:            {Reason: noSubagents},
	PullRequestSummary:   {Reason: noPullRequestSummary},
	Search:               {Reason: noSearch},
	PlanLimits:           {Reason: noPlanLimits},
	SetupScan:            {Reason: noSetupScan},
	OutsideTmux:          {Reason: noOutsideTmux},
	SplitPanes:           {Reason: noSplitPanes},
	HandStartedDiff:      {Reason: noHandStartedDiff},
	ListFolder:           {Reason: noListFolder},
	ListOrigin:           {Reason: noListOrigin},
	OwnCloseCommand:      {Reason: noOwnCloseCommand},
	LeftoverWorktrees:    {Reason: noLeftoverWorktrees},
	WorkerHelpers:        {Allowed: true},
	OwnEvents:            {Reason: noOwnEvents},
}

func Features() []Feature {
	out := make([]Feature, 0, len(featureNames))
	for f := range featureNames {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

func (f Feature) String() string { return featureNames[f] }

func (k Kind) Feature(f Feature) Rule {
	r, ok := k.features[f]
	if !ok {
		return Rule{Reason: k.refusal()}
	}
	r.Reason = strings.ReplaceAll(r.Reason, programWord, k.Name)
	return r
}

func (k Kind) Has(f Feature) bool { return k.Feature(f).Allowed }

func (k Kind) Lacks(f Feature) string { return k.Feature(f).Reason }

func With(f Feature) string {
	var names []string
	for _, k := range kinds {
		if k.Has(f) {
			names = append(names, k.Name)
		}
	}
	return JoinNames(names, "and")
}

func Without(f Feature) string {
	var order []string
	names := map[string][]string{}
	for _, k := range kinds {
		r, ok := k.features[f]
		if !ok || r.Allowed {
			continue
		}
		if names[r.Reason] == nil {
			order = append(order, r.Reason)
		}
		names[r.Reason] = append(names[r.Reason], k.Name)
	}
	var out []string
	for _, reason := range order {
		out = append(out, strings.ReplaceAll(reason, programWord, JoinNames(names[reason], "or"))+".")
	}
	return strings.Join(out, " ")
}

func JoinNames(names []string, last string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + last + " " + names[len(names)-1]
}
