package tracking

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const LostAll = flagwords.Unread

type Launched struct {
	Role, Model, Effort, Permission, PromptFile, Flags, Name, Lost, Gone string
	ModelFrom                                                            string
}

func LaunchedOf(n *tree.Node) Launched {
	return Launched{Role: n.AgentRole, Model: n.AgentModel, Effort: n.AgentEffort, Permission: n.AgentPermission,
		PromptFile: n.AgentPromptFile, Flags: n.AgentFlags, Name: n.AgentName, Lost: n.LaunchLost, Gone: n.LaunchGone, ModelFrom: n.ModelFrom}
}

func KeepLaunched(n *tree.Node, l Launched) {
	if l.ModelFrom != "" || n.AgentModel != l.Model {
		n.ModelFrom = l.ModelFrom
	}
	n.AgentModel, n.AgentEffort, n.AgentPermission = l.Model, l.Effort, l.Permission
	n.AgentPromptFile, n.AgentFlags, n.AgentName, n.LaunchLost = l.PromptFile, l.Flags, l.Name, l.Lost
	if l.Lost == LostAll {
		l.Gone = flagwords.Lost(n.LaunchGone, l.Gone)
	}
	n.LaunchGone = l.Gone
}

func NoteLaunched(e *workspace.StopNote, l Launched) {
	e.Model, e.Effort, e.Permission, e.PromptFile = l.Model, l.Effort, l.Permission, l.PromptFile
	e.Flags, e.OwnerName, e.Lost = l.Flags, l.Name, l.Lost
}

func NotedLaunch(e workspace.StopNote) Launched {
	return Launched{Model: e.Model, Effort: e.Effort, Permission: e.Permission, PromptFile: e.PromptFile, Flags: e.Flags, Name: e.OwnerName, Lost: e.Lost}
}

func LostMarks(lost string) []string {
	switch lost {
	case "":
		return nil
	case LostAll:
		return []string{"without its own settings, which Arbor could not read", "its settings were not read", "settings not read"}
	}
	names := strings.Fields(lost)
	marks := []string{"comes back without " + strings.Join(names, ", "), "without " + strings.Join(names, ", ")}
	more := strconv.Itoa(len(names) - 1)
	if more == "0" {
		return append(marks, "no "+names[0], "not all its flags")
	}
	marks = append(marks, "without "+names[0]+" and "+more+" more")
	for _, name := range names {
		marks = append(marks, "no "+name+", "+more+" more")
	}
	return append(marks, "not all its flags")
}

func LostWords(lost string) string {
	switch lost {
	case "":
		return ""
	case LostAll:
		return "without the settings it was started with, which Arbor could not read"
	}
	return "without its " + strings.ReplaceAll(lost, " ", " and ") + ", which Arbor can't bring back"
}

type launchedKey struct{}

func WithLaunched(ctx context.Context, l Launched) context.Context {
	return context.WithValue(ctx, launchedKey{}, l)
}

func LaunchedIn(ctx context.Context) (Launched, bool) {
	l, ok := ctx.Value(launchedKey{}).(Launched)
	return l, ok
}

func KeptOf(kept, whole string) bool {
	k, dropped := flagwords.Keep(whole)
	return dropped != "" && k == kept
}

func WholeAgain(n *tree.Node, whole string) bool {
	if n.Outside || n.AgentFlags == whole || !KeptOf(n.AgentFlags, whole) {
		return false
	}
	_, dropped := flagwords.Keep(whole)
	if known := flagwords.Lost(n.LaunchLost, n.LaunchGone); known != LostAll && flagwords.Without(dropped, known) != "" {
		return false
	}
	n.AgentFlags, n.LaunchLost, n.LaunchGone = whole, flagwords.Without(n.LaunchLost, dropped), flagwords.Without(n.LaunchGone, dropped)
	return true
}

func LostNow(n *tree.Node) string {
	if _, err := tmuxdesk.ParseExtraFlags(n.AgentFlags, ""); err != nil {
		return flagwords.Lost(n.LaunchLost, flagwords.Names(n.AgentFlags))
	}
	return n.LaunchLost
}

func SkipBarred(n *tree.Node) bool {
	return flagwords.Limits(flagwords.Lost(n.LaunchGone, LostNow(n)))
}

func SkipAgain(n *tree.Node) bool { return n.SkipPermissions && !SkipBarred(n) }

const promptFileFlag = "--append-system-prompt-file"

func PromptFileGone(n *tree.Node) bool {
	file := n.AgentPromptFile
	if file == "" || n.AgentRole != "" {
		return false
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(n.ClaudeCwd, file)
	}
	info, err := os.Stat(file)
	return err != nil || info.IsDir()
}

type Left struct {
	Name, Lost, Gone, Identity string
	Barred, Asks, Skipped      bool
	MayRun                     bool
	Model                      string
	Mode, ModeOf               string
	Switched                   bool
}

func (l Left) NewlyAsking() Left {
	if !l.Skipped {
		l.Identity, l.Asks = "", l.Asks && flagwords.Limits(l.Lost)
	}
	return l
}

func (l Left) None() bool { return l.Lost == "" && l.Identity == "" && l.ModeOf == "" }

type Again struct {
	PromptKept   func() bool
	IdentityGone func(role string, k programs.Kind) bool
	IdentityMode func(role string) string
	Mode         func(skip bool, permission string) (bool, string)
	ModeAt       func() time.Time
	Fresh        bool
}

const IdentityWayOut = ":close NAME, then i, gives it one"

func (l Left) WayOut(name string) string {
	if l.Identity == "" {
		return ""
	}
	return "; " + strings.Replace(IdentityWayOut, "NAME", name, 1)
}

func (a Again) kept() bool { return a.PromptKept != nil && a.PromptKept() }

func (a Again) lostIdentity(n *tree.Node) string {
	k := programs.ByRuntime(n.AgentRuntime)
	inConversation := k.FirstPrompt == programs.PromptTyped || k.FirstPrompt == programs.PromptArg
	if n.AgentRole == "" || a.IdentityGone == nil || inConversation && !a.Fresh {
		return ""
	}
	if !a.IdentityGone(n.AgentRole, k) || !a.Fresh && k.FirstPrompt != programs.PromptConfig && a.kept() {
		return ""
	}
	return common.CleanLine(n.AgentRole, 20)
}

func (a Again) now(n *tree.Node) (skip bool, permission string) {
	if a.Mode != nil {
		return a.Mode(n.SkipPermissions, n.AgentPermission)
	}
	return n.SkipPermissions, n.AgentPermission
}

func startedByArbor(n *tree.Node) time.Time {
	if n.Outside {
		return time.Time{}
	}
	if at := ParseStart(n.Process.ClaudeStart); !at.IsZero() {
		return at.Add(time.Second)
	}
	if n.Process.ProcAt > 0 {
		return time.UnixMilli(n.Process.ProcAt)
	}
	return time.Time{}
}

func (a Again) switchedByHand(n *tree.Node) bool {
	at := startedByArbor(n)
	return at.IsZero() || a.ModeAt != nil && !a.ModeAt().Before(at)
}

func (a Again) unchosenSkip(n *tree.Node, l Left) Left {
	skip, permission := a.now(n)
	if !n.SkipPermissions && !skip || n.SkipPermissions && n.SkipChosen {
		return l
	}
	if !n.SkipPermissions && a.switchedByHand(n) {
		l.Switched = true
		return l
	}
	if n.AgentRole != "" && a.IdentityMode != nil {
		l.Mode = common.CleanLine(a.IdentityMode(n.AgentRole), 20)
	}
	if l.Mode == "" && n.SkipPermissions {
		return l
	}
	l.Barred = true
	if !n.SkipPermissions {
		l.Mode = cmp.Or(l.Mode, n.AgentPermission)
	}
	if n.SkipPermissions && skip && (a.Mode != nil || permission == "") && programs.ByRuntime(n.AgentRuntime).Launch().SkipFlag != "" {
		l.ModeOf = common.CleanLine(n.AgentRole, 20)
	}
	return l
}

func LeftOut(n *tree.Node, name string, a Again) Left {
	l := Left{Name: name, Lost: LostNow(n), Identity: a.lostIdentity(n), MayRun: programs.ByRuntime(n.AgentRuntime).DefaultMayRun}
	if PromptFileGone(n) && !a.kept() {
		l.Lost = flagwords.Lost(l.Lost, promptFileFlag)
	}
	if l.Barred = l.Identity != "" || flagwords.Limits(flagwords.Lost(n.LaunchGone, l.Lost)); !l.Barred {
		return a.unchosenSkip(n, l)
	}
	skip, permission := a.now(n)
	l.Skipped = skip
	_, permission = AskingMode(skip, permission, "")
	k := programs.ByRuntime(n.AgentRuntime)
	canAsk := slices.Contains(k.Launch().Permissions, ModeThatAsks)
	without := a.Fresh && skip && !canAsk && k.Launch().SkipFlag != ""
	switch {
	case l.Identity != "" || flagwords.Limits(l.Lost):
		l.Asks = canAsk && permission == ModeThatAsks || without
	case skip && canAsk || without:
		l.Gone = n.LaunchGone
	}
	return l
}

const ModeThatAsks = "default"

func AskingMode(skip bool, permission, named string) (bool, string) {
	switch {
	case !skip && permission != "":
		return false, permission
	case named != "":
		return false, named
	}
	return false, ModeThatAsks
}

const (
	AsksWords     = ", so it asks for permissions"
	noSkipWords   = ", so Arbor starts it without skip"
	askingSince   = "asking for permissions since "
	withoutSkip   = "started without Arbor's skip since "
	unreadEarlier = "Arbor could not read its settings at an earlier start"
	leftOutBefore = "an earlier start left out "
)

func AsksWordsOf(k programs.Kind) string { return asksWords(k.DefaultMayRun) }

func asksWords(mayRun bool) string {
	if mayRun {
		return noSkipWords
	}
	return AsksWords
}

func sinceWords(mayRun bool) string {
	if mayRun {
		return withoutSkip
	}
	return askingSince
}

func (l Left) Words() string {
	said := ""
	if l.Model != "" {
		said = ", " + l.Model
	}
	if l.Lost != "" {
		said += ", " + LostWords(l.Lost)
	}
	if l.Identity != "" {
		said += ", without its " + l.Identity + " identity, which Arbor can't bring back"
	}
	if l.ModeOf != "" {
		said += ", without skip: its " + l.ModeOf + " identity names " + l.Mode + " mode now"
	}
	switch {
	case l.Asks:
		return said + asksWords(l.MayRun)
	case l.Gone == LostAll:
		return said + ", " + sinceWords(l.MayRun) + unreadEarlier
	case l.Gone != "":
		return said + ", " + sinceWords(l.MayRun) + leftOutBefore + "its " + strings.ReplaceAll(l.Gone, " ", " and ")
	}
	return said
}

func LeftList(all []Left) string {
	flags := func(names string) string {
		if names == LostAll {
			return "its own settings"
		}
		return strings.ReplaceAll(names, " ", ", ")
	}
	var lost, identities, unskipped, gone, goneMayRun, said []string
	for _, l := range all {
		if l.Model != "" {
			said = append(said, l.Name+" "+l.Model)
		}
		if l.Identity != "" {
			what := l.Identity
			if l.Asks {
				what += asksWords(l.MayRun)
			}
			identities = append(identities, l.Name+" ("+what+")")
		}
		if l.ModeOf != "" {
			unskipped = append(unskipped, l.Name+" ("+l.ModeOf+", "+l.Mode+")")
		}
		if l.Lost != "" {
			what := flags(l.Lost)
			if l.Asks {
				what += asksWords(l.MayRun)
			}
			lost = append(lost, l.Name+" ("+what+")")
		}
		switch what := l.Name + " (" + flags(l.Gone) + ")"; {
		case l.Gone == "":
		case l.MayRun:
			goneMayRun = append(goneMayRun, what)
		default:
			gone = append(gone, what)
		}
	}
	if len(lost) > 0 {
		said = append(said, "without flags Arbor can't bring back: "+strings.Join(lost, ", "))
	}
	switch {
	case len(identities) == 1:
		said = append(said, "without an identity Arbor can't bring back: "+identities[0]+" ("+IdentityWayOut+")")
	case len(identities) > 1:
		said = append(said, "without an identity Arbor can't bring back ("+IdentityWayOut+"): "+strings.Join(identities, ", "))
	}
	if len(unskipped) > 0 {
		said = append(said, "without skip, because the identity names a mode now: "+strings.Join(unskipped, ", "))
	}
	if len(gone) > 0 {
		said = append(said, askingSince+leftOutBefore+"flags: "+strings.Join(gone, ", "))
	}
	if len(goneMayRun) > 0 {
		said = append(said, withoutSkip+leftOutBefore+"flags: "+strings.Join(goneMayRun, ", "))
	}
	return strings.Join(said, "; ")
}

type leftKey struct{}

func StartAgainContext(ctx context.Context, l Left) context.Context {
	return context.WithValue(ctx, leftKey{}, l)
}

func LeftIn(ctx context.Context) Left {
	l, _ := ctx.Value(leftKey{}).(Left)
	return l
}
