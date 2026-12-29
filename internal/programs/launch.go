package programs

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Part is one kind of word a start hands to a program after its name.
type Part int

// The parts. A row's Launch.Order lists the ones Arbor passes to that program,
// in the order they go on its command line; a part the order leaves out is
// never passed, whatever the program itself would take.
const (
	// PartSkip is the flag that lets the agent act without asking
	// (Launch.SkipFlag), given only when the person chose that.
	PartSkip Part = iota + 1
	// PartPermission is Launch.PermissionFlag and one of Launch.Permissions.
	PartPermission
	// PartModel is Launch.ModelFlag and the model's name.
	PartModel
	// PartEffort is Launch.EffortFlag and Launch.EffortPrefix joined to the
	// level.
	PartEffort
	// PartSandbox is Launch.SandboxFlag and one of Launch.Sandboxes.
	PartSandbox
	// PartPromptFile is Launch.PromptFlag and the path of the identity's
	// prompt file.
	PartPromptFile
	// PartPromptArg is the identity's prompt as the program's launch
	// argument: after Launch.PromptFlag when there is one, else after "--".
	PartPromptArg
)

// Launch is how a program is started in its pane. The program itself is
// Kind.Program, found on the PATH. Each fact comes from the program's own
// --help or documentation; a field left empty is one Arbor has not verified.
// A Launch is a copy: changing it changes nothing for the next caller.
type Launch struct {
	// Fixed are the words that follow the program on every start.
	Fixed []string
	// Order are the parts Arbor passes, in command-line order.
	Order []Part
	// SkipFlag lets the agent act without asking.
	SkipFlag string
	// PermissionFlag and Permissions are the program's finer permission
	// modes. A mode that skips every prompt is never listed: that choice
	// goes through SkipFlag.
	PermissionFlag string
	Permissions    []string
	// SandboxFlag and Sandboxes are the program's sandbox modes.
	SandboxFlag string
	Sandboxes   []string
	// AskSandbox is the one of Sandboxes a start gets when the person did not
	// choose to skip the permission prompts, whatever started it.
	AskSandbox string
	// ModelFlag names the model on the command line.
	ModelFlag string
	// ModelConfigEnv is a variable that names a JSON settings file whose
	// "model" key Arbor writes, for a program whose model is set that way.
	ModelConfigEnv   string
	PromptConfigKey  string
	ConfigContentEnv string
	// EffortFlag, EffortPrefix and Efforts set the reasoning effort: the
	// word after the flag is the prefix joined to one of the levels.
	EffortFlag   string
	EffortPrefix string
	Efforts      []string
	// ListedEfforts is true when the levels are only those the program's
	// own model list gives (Efforts stays empty).
	ListedEfforts bool
	HelpEfforts   []string
	EffortNote    string
	// PromptFlag is the flag before the identity's prompt (a file for
	// PartPromptFile, the text for PartPromptArg).
	PromptFlag string
	// PromptJoined is true when the prompt goes in the same word as its flag
	// (flag=text), so a prompt that starts with "-" is never read as a flag.
	PromptJoined bool
	// PromptLines is true when the prompt keeps its line breaks: it goes in
	// as one argument and is never typed.
	PromptLines bool
	// ExtraFlags is true when the person's own extra flags (the picker's
	// Command line) are passed to the program.
	ExtraFlags bool
	// OwnEnv is true when the NAME=value words at the start of the person's
	// extra flags are set in the program's environment.
	OwnEnv bool
	// ConfigDirEnv is the program's variable for its own settings folder.
	// When PassConfigDir is set, Arbor hands the agent Arbor's own value of
	// it, so the agent keeps its files where Arbor reads them.
	ConfigDirEnv  string
	PassConfigDir bool
	// StripEnv are the program's own key variables, removed from its
	// environment on top of the ones removed from every program's.
	StripEnv []string
	// StripOnlyShared is true when the row chose to remove only the key
	// variables removed from every program's environment.
	StripOnlyShared bool
	// KeepsKeys is true for a program people run on their own API keys: its
	// start removes no key variable, neither the ones removed from every
	// program's environment nor another row's StripEnv. A row says exactly
	// one of StripEnv, StripOnlyShared and KeepsKeys.
	KeepsKeys bool
	// Models are the program's models.
	Models Models
	// ReportFlag and ReportKey make the program run a command of Arbor's
	// after each turn of the agent, with the conversation's id
	// (ConversationReported): the flag, then the key, "=" and the command as
	// a TOML list of strings, for that one start (ReportWords), right after
	// the program and its fixed words. Empty when the program has no such
	// setting.
	ReportFlag, ReportKey string
	// Resume are the words after the program that continue the agent's own
	// earlier conversation (w, :restart, R), Fork the words that start a
	// copy of another conversation (an agent branch), and NewSession the
	// words that start a new conversation under an id Arbor gives (Resume's
	// when nil), with WordID and WordDir standing for the conversation's id
	// and the agent's folder. nil when the row does not start its program
	// that way.
	Resume, Fork, NewSession []string
	// FirstTurn are the words before a message the program takes as the first
	// turn of a new conversation at its start, always last on its command
	// line. nil when it has none, or takes one another way (FirstPrompt).
	FirstTurn []string
	// Export are the words after the program that print one of its
	// conversations, with WordID for its id. nil when Arbor knows none.
	Export  []string
	Helpers HelperGive
}

type HelperWay int

const (
	HelpersPlugin HelperWay = iota + 1
	HelpersFiles
	HelpersSettings
	HelpersJSON
)

type HelperGive struct {
	Way         HelperWay
	Flag, Key   string
	Prefix      string
	LettersOnly bool
	Native      []string
	NativeFlag  string
	Advice      string
	Copies      string
	Keeps       string
	KeepsBrief  string
	Own         OwnHelpers
}

type OwnHelpers struct {
	Folders   []string
	Projects  []string
	Above     Above
	Managed   string
	DirFlag   string
	Checkout  bool
	DirFiles  []string
	DirKeys   []string
	Keys      []string
	FileKey   string
	FileNames bool
}

type Above int

const (
	AboveNone Above = iota
	AboveToRepo
	AboveToRoot
)

type SettingsFiles struct {
	Own, Managed, Project []string
	Above                 Above
	RootKey               string
	FolderEnv             string
	Overlays              string
	System                SystemFolder
	Preferences           Preferences
	Delivered             Delivered
}

type SystemFolder struct{ Mac, Linux string }

func (s SystemFolder) On(goos string) string {
	switch goos {
	case "darwin":
		return s.Mac
	case "linux":
		return s.Linux
	}
	return ""
}

type Preferences struct{ Domain, Base64Key string }

type Delivered struct {
	Files     []string
	At        []string
	Text      string
	Stored    string
	StoredKey string
}

func (k Kind) SettingsFiles() SettingsFiles {
	s := k.settingsFiles
	s.Own, s.Managed, s.Project = slices.Clone(s.Own), slices.Clone(s.Managed), slices.Clone(s.Project)
	s.Delivered.Files, s.Delivered.At = slices.Clone(s.Delivered.Files), slices.Clone(s.Delivered.At)
	return s
}

func (g HelperGive) Given() bool { return g.Way != 0 }

// WordID and WordDir stand for the conversation's id and the agent's folder
// in a row's Resume and Fork words.
const (
	WordID  = "{id}"
	WordDir = "{dir}"
)

// Filled is words with WordID and WordDir replaced by id and dir (a new
// slice).
func Filled(words []string, id, dir string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		switch w {
		case WordID:
			w = id
		case WordDir:
			w = dir
		}
		out[i] = w
	}
	return out
}

// ReportWords are the words that make l's program run command after each
// turn (ReportFlag, ReportKey=[...]), nil when it has no such setting, or
// command is empty or not UTF-8 (TOML strings are).
func (l Launch) ReportWords(command []string) []string {
	if l.ReportFlag == "" || l.ReportKey == "" || len(command) == 0 {
		return nil
	}
	for _, w := range command {
		if !utf8.ValidString(w) {
			return nil
		}
	}
	var b strings.Builder
	b.WriteString(l.ReportKey + "=[")
	for i, w := range command {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(tomlString(w))
	}
	b.WriteByte(']')
	return []string{l.ReportFlag, b.String()}
}

// tomlString is s as a TOML basic string: quoted, with the quote, the
// backslash and every control character escaped.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Models says where a program's model names come from. A program with
// neither List nor Fixed starts on its own model: Arbor offers none.
type Models struct {
	// List are the words after the program that print the models the
	// person's own login offers (Kind.ModelsArgs); Kind.CheckModel is the
	// name rule for what it prints.
	List []string
	// Fixed are the names the program takes when it has no list command.
	Fixed []string
	// Default is the model Arbor starts it on when the person picks none;
	// "" leaves the program's own.
	Default string
	Family  []string
}

func ModelOwner(name string) (Kind, bool) {
	name = strings.ToLower(strings.TrimSuffix(name, "[1m]"))
	for _, k := range kinds {
		m := k.launch.Models
		if slices.Contains(m.Fixed, name) || slices.ContainsFunc(m.Family, func(f string) bool { return strings.HasPrefix(name, f) }) {
			return k, true
		}
	}
	return Kind{}, false
}

// Launch is how k is started (a copy). For a program the picker offers as
// limited, the skip and prompt flags are its SkipFlag and PromptFlag.
func (k Kind) Launch() Launch {
	l := k.launch
	if l.SkipFlag == "" {
		l.SkipFlag = k.skipFlag
	}
	if l.PromptFlag == "" {
		l.PromptFlag = k.promptFlag
	}
	l.Fixed = slices.Clone(l.Fixed)
	l.Order = slices.Clone(l.Order)
	l.Permissions = slices.Clone(l.Permissions)
	l.Sandboxes = slices.Clone(l.Sandboxes)
	l.Efforts = slices.Clone(l.Efforts)
	l.HelpEfforts = slices.Clone(l.HelpEfforts)
	l.StripEnv = slices.Clone(l.StripEnv)
	l.Resume = slices.Clone(l.Resume)
	l.Fork = slices.Clone(l.Fork)
	l.NewSession = slices.Clone(l.NewSession)
	l.FirstTurn = slices.Clone(l.FirstTurn)
	l.Helpers.Native = slices.Clone(l.Helpers.Native)
	l.Helpers.Own.Folders = slices.Clone(l.Helpers.Own.Folders)
	l.Helpers.Own.Projects = slices.Clone(l.Helpers.Own.Projects)
	l.Helpers.Own.Keys = slices.Clone(l.Helpers.Own.Keys)
	l.Helpers.Own.DirFiles = slices.Clone(l.Helpers.Own.DirFiles)
	l.Helpers.Own.DirKeys = slices.Clone(l.Helpers.Own.DirKeys)
	l.Models.List = slices.Clone(k.modelsArgs)
	l.Models.Fixed = slices.Clone(l.Models.Fixed)
	return l
}
