package keys

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/filelock"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// The defaults of the settings that are not about a provider.
const (
	// DefaultPollSeconds is how often the Agents list is refreshed.
	DefaultPollSeconds = 3
	// MinPollSeconds and MaxPollSeconds bound the poll interval.
	MinPollSeconds = 2
	MaxPollSeconds = 10
	// DefaultQuietMinutes is how long a working agent's screen may stay the
	// same before its row says "quiet". 0 turns the check off.
	DefaultQuietMinutes = 20
	// DefaultContextWrap and DefaultContextClose are the context sizes (in
	// tokens) where an agent's figure turns amber ("wrap up") and orange
	// ("close").
	DefaultContextWrap  = 150_000
	DefaultContextClose = 250_000
	// DefaultLeadPromptFile is the file the built-in Lead role points at.
	DefaultLeadPromptFile = "~/.claude/lead-prompt.md"
)

// Settings is the non-secret configuration saved between runs. It never
// contains a key.
type Settings struct {
	// Provider is the subscription Arbor's own jobs run on: Claude Code or
	// Codex.
	Provider string            `json:"provider"`
	Models   map[string]string `json:"models"` // model name per provider ID
	// Efforts is the reasoning effort per provider ID; an empty or missing
	// entry means "the provider's own default".
	Efforts map[string]string `json:"efforts,omitempty"`

	// Vim turns the vim-style keys on. A new file starts with it on, and a
	// file written before the setting existed loads as on (see LoadSettings).
	Vim bool `json:"vim"`
	// PollSeconds is the pause between refreshes of the Agents list.
	PollSeconds int `json:"poll_seconds"`
	// QuietMinutes is how many minutes a working agent's screen may stay the
	// same before it is marked quiet (stuck, perhaps). 0 turns it off. A file
	// that leaves it out gets DefaultQuietMinutes (see LoadSettings).
	QuietMinutes int `json:"quiet_minutes"`
	// ContextWrap and ContextClose are the context sizes, in tokens, where an
	// agent's figure on its row turns amber and then orange. A file that leaves
	// them out (or says 0) gets the defaults (see ContextWrapAt).
	ContextWrap  int `json:"context_wrap"`
	ContextClose int `json:"context_close"`
	// Editor is the command that opens a role file. Empty means $EDITOR,
	// and then vi.
	Editor string `json:"editor,omitempty"`
	// LeadPromptFile is the lead prompt (the "Lead prompt" row): the file
	// whose text Arbor adds to every project lead's prompt (unless the lead's
	// identity already loads it), and the prompt file the built-in Lead role
	// names. Arbor only reads it. It may start with "~/".
	LeadPromptFile string `json:"lead_prompt_file"`

	// SummaryModel is the smaller model that the fold, finish
	// and ship summaries use, so a note of a few sentences does
	// not cost what the main model does. It is a Claude Code model name
	// ("haiku", "sonnet"); "off" keeps the user's own model. Leads and the
	// agents themselves never use it. A file that leaves it out gets
	// DefaultSummaryModel, because LoadSettings starts from the defaults.
	SummaryModel string `json:"summary_model"`
	// AgentModel is the model a new Claude Code agent starts on from the c
	// picker (the picker's Model line starts from it): "sonnet" by default,
	// "opus", "fable" or "haiku", any full model name that ValidAgentModelName
	// accepts, or "default", which passes no --model so the user's own Claude
	// Code setting applies. A role that names a model keeps it unless
	// the picker's Model line was changed for that start.
	AgentModel string `json:"agent_model"`
	// AgentEffort is the --effort level a new Claude Code agent starts with from
	// the c picker (its Effort line starts from it): "" (the default, no flag),
	// or one of AgentEffortLevels. A file written before the setting existed
	// loads as "". A role that names its own effort keeps it unless the
	// picker's Effort line was changed for that start.
	AgentEffort string `json:"agent_effort,omitempty"`
	// DefaultPermissions is "skip" only when the owner deliberately set it:
	// the c picker then starts with its Permissions line on skip, so new agents
	// start with --dangerously-skip-permissions. Anything else (empty, "ask",
	// a typo) means ask. Without this line the picker starts on ask every time
	// Arbor starts.
	DefaultPermissions string `json:"default_permissions,omitempty"`

	// ListWidth is the one screen's list as a percent of the window's width.
	// 0 means DefaultListWidth. "<" and ">" change it.
	ListWidth int `json:"list_width,omitempty"`

	// HideSummaries hides every dim line under an agent on the list (recap,
	// handoff, the selected row's last-said line), so each agent is one line.
	// The default is shown. The "s" key on the list and a Settings row change it.
	HideSummaries bool `json:"hide_summaries,omitempty"`

	// NextAfterAnswer makes Arbor jump to the next agent that needs you (what
	// W does) right after a reply or a numbered answer was sent. Off by
	// default.
	NextAfterAnswer bool `json:"next_after_answer,omitempty"`

	// Theme is "kitty" (shown as "terminal"; a file that says "terminal" means
	// the same) to take Arbor's colours from the terminal: the user's kitty
	// theme file when there is one, else the colours the
	// terminal says it has. Anything else, including "", is Arbor's own
	// palette.
	Theme string `json:"theme,omitempty"`

	// Accent is Arbor's accent colour: "" for the palette's own, a preset
	// name (AccentPresetNames) or a hex colour "#rrggbb" of the owner's own.
	// It wins over the accent of whichever palette is in use.
	Accent string `json:"accent,omitempty"`

	ProgramMarks string `json:"program_marks,omitempty"`

	StillLights bool `json:"still_lights,omitempty"`

	// HardCeiling is the weekly usage percentage at or above which the
	// autopilot's agent is paused (the usage hard stop). A file that leaves it
	// out, or says 0, gets the default (see HardStop), or the queue_hard_ceiling
	// an older Arbor saved when the file has one (see LoadSettings).
	HardCeiling int `json:"hard_ceiling,omitempty"`

	OpenCodeCapDollars int `json:"opencode_cap,omitempty"`

	UsageAutoOff bool `json:"usage_auto_off,omitempty"`

	// TeamOff turns off the team file (on by default): no projects/<id>/team.md
	// updates, no small-model line per agent, and no team lines in the
	// agents' prompts. See TeamFile.
	TeamOff bool `json:"team_off,omitempty"`

	// SweepOff turns off the automatic tmux sweep (on by default): Arbor no
	// longer closes empty sessions of known agents by itself; :sweep still
	// lists and closes on y. See AutoSweep.
	SweepOff bool `json:"sweep_off,omitempty"`

	UpdateLookOff bool `json:"update_look_off,omitempty"`

	ArborToolsOff bool `json:"arbor_tools_off,omitempty"`

	LeadsStartWorkers bool `json:"leads_start_workers,omitempty"`

	// RetireIdleDays is how many days a specialist may do nothing before the
	// inbox offers to pause it (Settings row "Offer to retire idle
	// specialists after"). 0, or leaving it out, is DefaultRetireIdleDays;
	// a negative number turns the offer off. See RetireIdleAfter.
	RetireIdleDays int `json:"retire_idle_days,omitempty"`

	// LeadBriefStaleDays is how many days a lead's brief may go unchanged
	// while the lead works before Arbor types it a nudge to update it
	// (Settings row "Nudge a lead whose brief is stale after"). 0, or leaving
	// it out, is DefaultLeadBriefStaleDays; a negative number turns the nudge
	// off. See LeadBriefStaleAfter.
	LeadBriefStaleDays int `json:"lead_brief_stale_days,omitempty"`

	// CodexChecks is the most Codex checks Arbor runs per day, shared by the
	// auto review and the decisions-log read (Settings row "Codex checks per
	// day"). 0, or leaving it out, is DefaultCodexChecks; a negative number is
	// off. See CodexChecksPerDay.
	CodexChecks int `json:"codex_checks_per_day,omitempty"`
	// CodexAutoReviewOff turns off the automatic review of the pull requests
	// the autopilot opens.
	CodexAutoReviewOff bool `json:"codex_auto_review_off,omitempty"`
	// CodexReadOff turns off the once-a-day Codex read of each lead's
	// decisions log (on by default).
	CodexReadOff bool `json:"codex_read_off,omitempty"`
	// OutsideChecker is who runs the outside check (arbor check, and the
	// automatic review of the pull requests the autopilot
	// opens): "" or CheckerCodex is Codex (the default), CheckerCustom is
	// OutsideCommand, CheckerOff is none. See Checker.
	OutsideChecker string `json:"outside_checker,omitempty"`
	// OutsideCommand is the custom checker's command line as its words
	// (argv): a program that reads a prompt on standard input and prints a
	// review. It is run without a shell.
	OutsideCommand []string `json:"outside_checker_command,omitempty"`
	// OutsideCheckerEnv are the secret-looking variables the custom checker
	// may still read (Settings row "Checker may read"), such as
	// GEMINI_API_KEY; every other one is removed (CheckerEnviron).
	OutsideCheckerEnv []string `json:"outside_checker_env,omitempty"`
	UsagePins         []string `json:"usage_pins,omitempty"`

	// FromFile is true when these settings were read from an existing file
	// (not the defaults of a first run). It is not saved.
	FromFile bool `json:"-"`
}

// DefaultSettings is what a first run starts with.
func DefaultSettings() Settings {
	return Settings{
		Provider: ClaudeCode, Models: map[string]string{}, Efforts: map[string]string{},
		SummaryModel: DefaultSummaryModel,
		AgentModel:   DefaultAgentModel,
		ContextWrap:  DefaultContextWrap, ContextClose: DefaultContextClose,
		Vim: true, PollSeconds: DefaultPollSeconds, QuietMinutes: DefaultQuietMinutes, LeadPromptFile: DefaultLeadPromptFile,
		CodexAutoReviewOff: true,
	}
}

// Clone returns a copy that shares no maps with s, so a change can be tried
// and thrown away if saving it fails.
func (s Settings) Clone() Settings {
	s.Models = maps.Clone(s.Models)
	s.Efforts = maps.Clone(s.Efforts)
	s.OutsideCommand = slices.Clone(s.OutsideCommand)
	s.OutsideCheckerEnv = slices.Clone(s.OutsideCheckerEnv)
	s.UsagePins = slices.Clone(s.UsagePins)
	// maps.Clone of a nil map is nil, and writing to a nil map panics.
	if s.Models == nil {
		s.Models = map[string]string{}
	}
	if s.Efforts == nil {
		s.Efforts = map[string]string{}
	}
	return s
}

// PollEvery is the pause between Agents refreshes. A missing or out of range
// value (a hand-edited file, or a Settings built by hand) gives the default
// or the nearest limit.
func (s Settings) PollEvery() time.Duration {
	secs := s.PollSeconds
	if secs == 0 {
		secs = DefaultPollSeconds
	}
	secs = min(max(secs, MinPollSeconds), MaxPollSeconds)
	return time.Duration(secs) * time.Second
}

// QuietAfter is how long a working agent's screen may stay the same before it
// is marked quiet. Zero (or a negative value from a hand-edited file) means
// the check is off.
func (s Settings) QuietAfter() time.Duration {
	if s.QuietMinutes <= 0 {
		return 0
	}
	return time.Duration(s.QuietMinutes) * time.Minute
}

// ContextWrapAt is the context size where a figure turns amber: the setting,
// or the default when it is missing or not positive.
func (s Settings) ContextWrapAt() int {
	if s.ContextWrap <= 0 {
		return DefaultContextWrap
	}
	return s.ContextWrap
}

// ContextCloseAt is the context size where a figure turns orange.
func (s Settings) ContextCloseAt() int {
	if s.ContextClose <= 0 {
		return DefaultContextClose
	}
	return s.ContextClose
}

// The values of the Theme setting. ThemeKitty is what is saved for the
// terminal's colours (older files say it, so it stays); ThemeTerminal is the
// word the Settings page shows for it, and a file that says it is read the
// same way.
const (
	ThemeArbor    = "Arbor"
	ThemeKitty    = "kitty"
	ThemeTerminal = "terminal"
)

// UsesKittyTheme reports whether the colours come from the terminal (kitty's
// theme file, else the terminal's own answer): when the setting says "kitty"
// or "terminal".
func (s Settings) UsesKittyTheme() bool { return s.Theme == ThemeKitty || s.Theme == ThemeTerminal }

const (
	ProgramMarksSymbols = "symbols"
	ProgramMarksLetters = "letters"
	ProgramMarksLogos   = "logos"
)

func (s Settings) ProgramLetters() bool { return s.ProgramMarks == ProgramMarksLetters }

func (s Settings) MovingLights() bool { return !s.StillLights }

func (s Settings) ProgramLogos() bool {
	return s.ProgramMarks == "" || s.ProgramMarks == ProgramMarksLogos
}

// AccentPresets are the accent colours the Settings page offers, by name.
// Each is a mid tone, so it reads on Arbor's dark background and on the light
// kitty palettes.
var AccentPresets = map[string]string{
	"green":  "#3fa564",
	"blue":   "#4a8fe0",
	"purple": "#9a74d6",
	"pink":   "#d6628f",
	"red":    "#cf3d66", // rose red: apart from the killed red
	"teal":   "#2fa7a0",
}

// AccentPresetNames is the order the presets are offered in.
var AccentPresetNames = []string{"green", "blue", "purple", "pink", "red", "teal"}

// ValidAccentHex reports whether s is a colour written #rrggbb.
func ValidAccentHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// NormalizeAccentHex gives text as #rrggbb when it is six hex digits with or
// without the "#", and false otherwise.
func NormalizeAccentHex(text string) (string, bool) {
	if ValidAccentHex(text) {
		return text, true
	}
	if ValidAccentHex("#" + text) {
		return "#" + text, true
	}
	return "", false
}

// AccentColour is the accent as a hex colour, or "" for the palette's own: a
// preset name gives its colour, a valid hex colour is used as written, and
// anything else (a hand-edited file) means the palette's own.
func (s Settings) AccentColour() string {
	if hex, ok := AccentPresets[s.Accent]; ok {
		return hex
	}
	if ValidAccentHex(s.Accent) {
		return strings.ToLower(s.Accent)
	}
	return ""
}

// DefaultSummaryModel is the smaller model of summaries.
const DefaultSummaryModel = "haiku"

// DefaultAgentModel is the model a new agent starts on unless the setting or
// the picker says another.
const DefaultAgentModel = "sonnet"

// AgentModelDefault passes no --model, so Claude Code's own setting applies.
const AgentModelDefault = "default"

// NewAgentModel is the --model value for a new Claude agent, "" for none.
func (s Settings) NewAgentModel() string {
	switch s.AgentModel {
	case "":
		return DefaultAgentModel
	case AgentModelDefault:
		return ""
	}
	return s.AgentModel
}

// ClaudeModels are the model names Claude Code takes as a short name, in the
// order every list of them shows, from Claude Code's row in the programs
// table: the c picker's Model pop-up, the Identities editor and the Settings
// Agent model row each add their own extras ("default", "(none)",
// "other...") around it.
var ClaudeModels = programs.ByID(programs.IDClaudeCode).Launch().Models.Fixed

// AgentEffortLevels are the values `claude --effort` takes, from Claude
// Code's row in the programs table. "" is not in the list: it means no flag.
var AgentEffortLevels = programs.ByID(programs.IDClaudeCode).Launch().Efforts

// NewAgentEffort is the --effort level for a new Claude agent, "" for none. A
// word that is not a level (a hand-edited file) gives "" instead of a flag
// Claude Code would refuse.
func (s Settings) NewAgentEffort() string {
	if slices.Contains(AgentEffortLevels, s.AgentEffort) {
		return s.AgentEffort
	}
	return ""
}

// agentModelName is the shape of a model typed in by hand: letters, digits and
// the few marks that full model names use (dot, dash, underscore, colon, at),
// starting with a letter, digit or underscore so it can never look like a flag.
// No spaces, quotes, brackets, slashes or other characters a shell would read.
var agentModelName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._:@-]*$`)

// ValidAgentModelName reports whether text (already trimmed) may be used as a
// full model name for a new agent, at most programs.MaxModelName long. Empty
// is not valid: "default" is the way to pass no --model.
func ValidAgentModelName(text string) bool {
	return len(text) <= programs.MaxModelName && agentModelName.MatchString(text)
}

// PermissionsSkip is the one value of DefaultPermissions that skips prompts.
const PermissionsSkip = "skip"

// SkipByDefault reports whether the picker starts on "skip permissions": only
// when the setting says exactly "skip".
func (s Settings) SkipByDefault() bool { return s.DefaultPermissions == PermissionsSkip }

// The list's width on the one screen, in percent of the window: the default
// (board A's proportions) and the limits "<" and ">" stop at.
const (
	DefaultListWidth = 35
	MinListWidth     = 20
	MaxListWidth     = 60
)

// ListWidthPercent is ListWidth kept inside its limits (0 is the default).
func (s Settings) ListWidthPercent() int {
	if s.ListWidth <= 0 {
		return DefaultListWidth
	}
	return min(max(s.ListWidth, MinListWidth), MaxListWidth)
}

// SummaryModelOff keeps the user's own model for summaries.
const SummaryModelOff = "off"

// SmallModel is the model a summary should use on the provider, or "" to
// keep the provider's own model. Only Claude Code takes a model name like
// "haiku"; Codex keeps the model chosen for it, because a name that is right
// for one provider is wrong for the other.
func (s Settings) SmallModel(provider string) string {
	if provider != ClaudeCode || s.SummaryModel == SummaryModelOff {
		return ""
	}
	if s.SummaryModel == "" {
		return DefaultSummaryModel
	}
	return s.SummaryModel
}

// LeadPrompt is the lead prompt file, or the default when none is set.
func (s Settings) LeadPrompt() string {
	if s.LeadPromptFile == "" {
		return DefaultLeadPromptFile
	}
	return s.LeadPromptFile
}

// Model returns the model chosen for a provider, falling back to its default.
func (s Settings) Model(provider string) string {
	if m := s.Models[provider]; m != "" {
		return m
	}
	return DefaultModel(provider)
}

// Effort returns the effort chosen for a provider ("" means its default).
func (s Settings) Effort(provider string) string { return s.Efforts[provider] }

func homeInUse(path string) bool {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != ".DS_Store" && e.Name() != filepath.Base(filelock.LockPath(path)) {
			return true
		}
	}
	return false
}

func SeedSettings(path string) error {
	if _, err := os.Stat(path); err == nil || !errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return filelock.Update(path, ErrSettingsBusy, func(now []byte) ([]byte, error) {
		if now != nil {
			return nil, nil
		}
		return settingsFile(DefaultSettings(), nil)
	})
}

var ErrSettingsBusy = errors.New("another Arbor window is saving the settings, try again")

func UpdateSettings(path string, missing Settings, change func(*Settings)) (Settings, error) {
	var next Settings
	err := filelock.Update(path, ErrSettingsBusy, func(now []byte) ([]byte, error) {
		next = missing.Clone()
		var others map[string]json.RawMessage
		if now != nil {
			var err error
			if next, others, err = parseSettings(now); err != nil {
				return nil, filelock.Unreadable(path, err)
			}
		}
		change(&next)
		return settingsFile(next, others)
	})
	if err != nil {
		return Settings{}, err
	}
	return next.usable(), nil
}

// LoadSettings reads the settings file. A missing file gives the defaults.
func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		s := DefaultSettings()
		if homeInUse(path) {
			s.CodexAutoReviewOff = false
		}
		return s, nil
	}
	if err != nil {
		return Settings{}, err
	}
	s, _, err := parseSettings(data)
	if err != nil {
		return Settings{}, err
	}
	return s.usable(), nil
}

func parseSettings(data []byte) (Settings, map[string]json.RawMessage, error) {
	// Start from the defaults: json.Unmarshal leaves a field alone when the
	// file does not mention it, so an old file keeps the new settings' defaults.
	s := DefaultSettings()
	if err := json.Unmarshal(data, &s); err != nil {
		return Settings{}, nil, err
	}
	s.FromFile = true
	var seen map[string]json.RawMessage
	if err := json.Unmarshal(data, &seen); err != nil {
		return Settings{}, nil, err
	}
	if _, ok := seen["codex_auto_review_off"]; !ok {
		s.CodexAutoReviewOff = false
	}
	// The one queue setting the autopilot still uses: an older Arbor saved
	// the weekly hard stop as queue_hard_ceiling. It is the hard stop until
	// the file has a hard_ceiling of its own; the other queue_ keys are ignored.
	if s.HardCeiling <= 0 {
		var old struct {
			QueueHardCeiling int `json:"queue_hard_ceiling"`
		}
		if json.Unmarshal(data, &old) == nil && old.QueueHardCeiling > 0 {
			s.HardCeiling = old.QueueHardCeiling
		}
	}
	if s.Models == nil {
		s.Models = map[string]string{}
	}
	if s.Efforts == nil {
		s.Efforts = map[string]string{}
	}
	if s.Provider == "" {
		s.Provider = ClaudeCode
	}
	maps.DeleteFunc(seen, func(key string, _ json.RawMessage) bool { return ownKey(key) })
	return s, seen, nil
}

var droppedKeys = []string{"ui", "chosen", "last_api", "queue_hard_ceiling"}

func ownKey(key string) bool {
	same := func(name string) bool { return strings.EqualFold(name, key) }
	if slices.ContainsFunc(droppedKeys, same) {
		return true
	}
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Settings]()) {
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); same(name) {
			return true
		}
	}
	return false
}

func (s Settings) usable() Settings {
	s = s.Clone()
	if !Known(s.Provider) {
		s.Provider = ClaudeCode // a provider Arbor does not have (a typo): use Claude Code
	}
	maps.DeleteFunc(s.Models, func(id, _ string) bool { return !Known(id) })
	maps.DeleteFunc(s.Efforts, func(id, _ string) bool { return !Known(id) })
	return s
}

func (s Settings) withUnknownOf(now Settings) Settings {
	s = s.Clone()
	if !Known(now.Provider) && s.Provider == now.usable().Provider {
		s.Provider = now.Provider
	}
	for _, m := range []struct{ to, from map[string]string }{{s.Models, now.Models}, {s.Efforts, now.Efforts}} {
		for id, v := range m.from {
			if _, has := m.to[id]; !has && !Known(id) {
				m.to[id] = v
			}
		}
	}
	return s
}

func settingsFile(s Settings, others map[string]json.RawMessage) ([]byte, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	if len(others) > 0 {
		more, err := json.Marshal(others)
		if err != nil {
			return nil, err
		}
		data = append(append(data[:len(data)-1], ','), more[1:]...)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, data, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// SaveSettings writes the file atomically: it writes a temporary file next to
// it and renames it into place, so a crash never leaves half a file.
func SaveSettings(path string, s Settings) error {
	var others map[string]json.RawMessage
	switch now, err := os.ReadFile(path); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return filelock.Unreadable(path, err)
	default:
		was, rest, err := parseSettings(now)
		if err != nil {
			return filelock.Unreadable(path, err)
		}
		s, others = s.withUnknownOf(was), rest
	}
	data, err := settingsFile(s, others)
	if err != nil {
		return err
	}
	return filelock.Replace(path, data)
}

// DefaultHardCeiling is the weekly usage hard stop in percent when the file
// says nothing (internal/autopilot has the same number; a test keeps them
// equal).
const DefaultHardCeiling = 90

// DefaultCodexChecks is the Codex checks per day when the file says nothing.
const DefaultCodexChecks = 6

// CodexChecksPerDay is the most Codex checks per day; 0 means Codex is not
// used for the outside checks at all.
func (s Settings) CodexChecksPerDay() int {
	switch {
	case s.CodexChecks < 0:
		return 0
	case s.CodexChecks == 0:
		return DefaultCodexChecks
	}
	return min(s.CodexChecks, 1000)
}

// CodexAutoReview reports whether the pull requests the autopilot opens are
// reviewed automatically.
func (s Settings) CodexAutoReview() bool { return !s.CodexAutoReviewOff }

// CodexRead reports whether Codex reads each lead's decisions log once a day.
func (s Settings) CodexRead() bool { return !s.CodexReadOff }

// The outside checker choices (Settings, Autopilot tab, "Outside checker").
const (
	CheckerCodex  = "codex"
	CheckerCustom = "custom"
	CheckerOff    = "off"
)

// Checker is the outside checker: CheckerCodex (the default, and what an
// unknown value in a hand-edited file means), CheckerCustom or CheckerOff.
func (s Settings) Checker() string {
	switch s.OutsideChecker {
	case CheckerCustom, CheckerOff:
		return s.OutsideChecker
	}
	return CheckerCodex
}

// TeamFile reports whether Arbor keeps each project's team file and tells
// the agents about it.
func (s Settings) TeamFile() bool { return !s.TeamOff }

// DefaultRetireIdleDays is the idle days after which the inbox offers to
// pause a specialist, when the file says nothing.
const DefaultRetireIdleDays = 3

// RetireIdleAfter is the days a specialist may be idle before the inbox
// offers to pause it; 0 means the offer is off.
func (s Settings) RetireIdleAfter() int {
	switch {
	case s.RetireIdleDays < 0:
		return 0
	case s.RetireIdleDays == 0:
		return DefaultRetireIdleDays
	}
	return min(s.RetireIdleDays, 365)
}

// DefaultLeadBriefStaleDays is the days a lead's brief may go unchanged
// while it works before the nudge, when the file says nothing.
const DefaultLeadBriefStaleDays = 2

// LeadBriefStaleAfter is the days a lead's brief may go unchanged while the
// lead works before Arbor nudges it; 0 means the nudge is off.
func (s Settings) LeadBriefStaleAfter() int {
	switch {
	case s.LeadBriefStaleDays < 0:
		return 0
	case s.LeadBriefStaleDays == 0:
		return DefaultLeadBriefStaleDays
	}
	return min(s.LeadBriefStaleDays, 365)
}

// AutoSweep reports whether the automatic tmux sweep is on (the default).
func (s Settings) AutoSweep() bool { return !s.SweepOff }

func (s Settings) UpdateLook() bool { return !s.UpdateLookOff }

func (s Settings) AutoUsage() bool { return !s.UsageAutoOff }

func (s Settings) ArborTools() bool { return !s.ArborToolsOff }

func (s Settings) WorkersStartAlone() bool { return s.LeadsStartWorkers }

// HardStop is the weekly usage hard stop in percent: the setting (1 to 100) or
// the default.
func (s Settings) HardStop() int { return ceiling(s.HardCeiling, DefaultHardCeiling) }

const DefaultOpenCodeCap = 2

func (s Settings) OpenCodeCap() float64 {
	if s.OpenCodeCapDollars <= 0 {
		return DefaultOpenCodeCap
	}
	return float64(s.OpenCodeCapDollars)
}

func ceiling(v, def int) int {
	if v <= 0 {
		return def
	}
	return min(v, 100)
}
