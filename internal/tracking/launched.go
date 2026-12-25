package tracking

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	Model                      string
}

func (l Left) NewlyAsking() Left {
	if !l.Skipped {
		l.Identity, l.Asks = "", l.Asks && flagwords.Limits(l.Lost)
	}
	return l
}

func (l Left) None() bool { return l.Lost == "" && l.Identity == "" }

type Again struct {
	PromptKept   func() bool
	IdentityGone func(role string, k programs.Kind) bool
	Mode         func(skip bool, permission string) (bool, string)
}

func (a Again) kept() bool { return a.PromptKept != nil && a.PromptKept() }

func (a Again) lostIdentity(n *tree.Node) string {
	k := programs.ByRuntime(n.AgentRuntime)
	if n.AgentRole == "" || a.IdentityGone == nil || k.FirstPrompt == programs.PromptTyped || k.FirstPrompt == programs.PromptArg {
		return ""
	}
	if !a.IdentityGone(n.AgentRole, k) || k.FirstPrompt != programs.PromptConfig && a.kept() {
		return ""
	}
	return common.CleanLine(n.AgentRole, 20)
}

func LeftOut(n *tree.Node, name string, a Again) Left {
	l := Left{Name: name, Lost: LostNow(n), Identity: a.lostIdentity(n)}
	if PromptFileGone(n) && !a.kept() {
		l.Lost = flagwords.Lost(l.Lost, promptFileFlag)
	}
	if l.Barred = l.Identity != "" || flagwords.Limits(flagwords.Lost(n.LaunchGone, l.Lost)); !l.Barred {
		return l
	}
	skip, permission := n.SkipPermissions, n.AgentPermission
	if a.Mode != nil {
		skip, permission = a.Mode(skip, permission)
	}
	l.Skipped = skip
	_, permission = AskingMode(skip, permission)
	canAsk := slices.Contains(programs.ByRuntime(n.AgentRuntime).Launch().Permissions, ModeThatAsks)
	switch {
	case l.Identity != "" || flagwords.Limits(l.Lost):
		l.Asks = canAsk && permission == ModeThatAsks
	case skip && canAsk:
		l.Gone = n.LaunchGone
	}
	return l
}

const ModeThatAsks = "default"

func AskingMode(skip bool, permission string) (bool, string) {
	if skip || permission == "" {
		return false, ModeThatAsks
	}
	return false, permission
}

const AsksWords = ", so it asks for permissions"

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
	switch {
	case l.Asks:
		return said + AsksWords
	case l.Gone == LostAll:
		return said + ", asking for permissions since Arbor could not read its settings at an earlier start"
	case l.Gone != "":
		return said + ", asking for permissions since an earlier start left out its " + strings.ReplaceAll(l.Gone, " ", " and ")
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
	var lost, identities, gone, said []string
	for _, l := range all {
		if l.Model != "" {
			said = append(said, l.Name+" "+l.Model)
		}
		if l.Identity != "" {
			what := l.Identity
			if l.Asks {
				what += AsksWords
			}
			identities = append(identities, l.Name+" ("+what+")")
		}
		if l.Lost != "" {
			what := flags(l.Lost)
			if l.Asks {
				what += AsksWords
			}
			lost = append(lost, l.Name+" ("+what+")")
		}
		if l.Gone != "" {
			gone = append(gone, l.Name+" ("+flags(l.Gone)+")")
		}
	}
	if len(lost) > 0 {
		said = append(said, "without flags Arbor can't bring back: "+strings.Join(lost, ", "))
	}
	if len(identities) > 0 {
		said = append(said, "without an identity Arbor can't bring back: "+strings.Join(identities, ", "))
	}
	if len(gone) > 0 {
		said = append(said, "asking for permissions since an earlier start left out flags: "+strings.Join(gone, ", "))
	}
	return strings.Join(said, "; ")
}

type noSkipKey struct{}

func StartAgainContext(ctx context.Context, barred bool) context.Context {
	return context.WithValue(ctx, noSkipKey{}, barred)
}

func SkipBarredIn(ctx context.Context) bool {
	barred, _ := ctx.Value(noSkipKey{}).(bool)
	return barred
}
