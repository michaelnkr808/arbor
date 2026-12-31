package tmuxdesk

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var HelpersFor func(program string) (use []workspace.HelperWorker, left []workspace.HelperLeft)

var HelpersDir string

const maxStartBytes = MaxSendBytes

const maxHelperDescription = 4096

type helpersGiven struct {
	workers  []workspace.HelperWorker
	claude   string
	native   []string
	args     []string
	openCode map[string]any
}

var helperNotes struct {
	sync.Mutex
	list []string
}

func noteHelpers(text string) {
	n := &helperNotes
	n.Lock()
	defer n.Unlock()
	if slices.Contains(n.list, text) || len(n.list) >= 20 {
		return
	}
	n.list = append(n.list, text)
}

func noteHelpersFirst(text string) {
	n := &helperNotes
	n.Lock()
	defer n.Unlock()
	n.list = slices.Insert(slices.DeleteFunc(n.list, func(s string) bool { return s == text }), 0, text)
}

func TakeHelperNotes() []string {
	n := &helperNotes
	n.Lock()
	defer n.Unlock()
	out := n.list
	n.list = nil
	return out
}

func ResetHelperNotes() {
	n := &helperNotes
	n.Lock()
	defer n.Unlock()
	n.list = nil
}

func (d *Desk) prepareHelpers(o *StartOptions, programPath string) {
	o.giveHelpers(nil)
	k := startKind(o.Program)
	if HelpersFor == nil || !k.Has(programs.WorkerHelpers) {
		return
	}
	rememberFlags(k, *o)
	d.loadHelperModels(k, programPath)
	given, left, err := d.helpersOf(*o, programPath, writeHelperFiles)
	saidLeft(k, left)
	if err == nil {
		rememberLeft(k, left)
	}
	if err != nil {
		noteHelpers(k.Name + " starts without your workers as its own subagents: " + err.Error())
		return
	}
	if len(given.workers) > 0 {
		o.giveHelpers(&given)
	}
}

func saidLeft(k programs.Kind, left []workspace.HelperLeft) {
	for _, l := range left {
		if l.Other == "" {
			noteHelpers(l.Line(k.ID))
		}
	}
}

type placeFiles func(files map[string][]byte) (string, error)

func (d *Desk) helpersOf(o StartOptions, programPath string, place placeFiles) (helpersGiven, []workspace.HelperLeft, error) {
	k := startKind(o.Program)
	workers, left := HelpersFor(k.ID)
	given, more, err := d.handWorkers(k, workers, o, programPath, place)
	taker := slices.IndexFunc(workers, inPlace)
	spare := slices.IndexFunc(left, func(l workspace.HelperLeft) bool { return l.Spare != nil })
	if err != nil || taker < 0 || spare < 0 || slices.ContainsFunc(given.workers, inPlace) {
		return given, filled(given, append(left, more...)), err
	}
	missed := slices.DeleteFunc(more, func(l workspace.HelperLeft) bool { return l.File != workers[taker].File })
	workers = slices.Clone(workers)
	workers[taker] = *left[spare].Spare
	given, more, err = d.handWorkers(k, workers, o, programPath, place)
	return given, filled(given, slices.Concat(slices.Delete(left, spare, spare+1), missed, more)), err
}

func filled(given helpersGiven, left []workspace.HelperLeft) []workspace.HelperLeft {
	by := map[string][]string{}
	for _, h := range given.workers {
		for _, n := range h.Native {
			by[n] = append(by[n], h.File)
		}
	}
	for _, l := range left {
		if l.Own != "" {
			for _, n := range l.Native {
				by[n] = append(by[n], l.File)
			}
		}
	}
	for i, l := range left {
		left[i].Filled = l.Own == "" && l.Other == "" && slices.ContainsFunc(l.Native, func(n string) bool {
			return slices.ContainsFunc(by[n], func(file string) bool { return file != l.File })
		})
	}
	return left
}

func (d *Desk) handWorkers(k programs.Kind, workers []workspace.HelperWorker, o StartOptions, programPath string, place placeFiles) (helpersGiven, []workspace.HelperLeft, error) {
	workers, left := d.withoutOwn(k, o, workers)
	if len(workers) == 0 {
		return helpersGiven{}, left, nil
	}
	native := slices.ContainsFunc(workers, inPlace)
	if k.Launch().Helpers.NativeFlag == "" || !native {
		given, more, err := d.handOver(k, workers, o, programPath, place)
		if err != nil && native {
			return helpersGiven{}, append(left, noneFor(workers, err)...), nil
		}
		return given, append(left, more...), err
	}
	var given helpersGiven
	if others := slices.DeleteFunc(slices.Clone(workers), inPlace); len(others) > 0 {
		var more []workspace.HelperLeft
		var err error
		if given, more, err = d.handOver(k, others, o, programPath, place); err != nil {
			given, more = helpersGiven{}, noneFor(others, err)
		}
		left = append(left, more...)
	}
	mine := slices.DeleteFunc(slices.Clone(workers), func(h workspace.HelperWorker) bool { return !inPlace(h) })
	with, more, err := d.nativeHelpers(k, mine, o, programPath, given)
	if err != nil {
		return given, append(left, noneFor(mine, err)...), nil
	}
	return with, append(left, more...), nil
}

func inPlace(h workspace.HelperWorker) bool { return len(h.Native) > 0 }

func noneFor(workers []workspace.HelperWorker, err error) []workspace.HelperLeft {
	var left []workspace.HelperLeft
	for _, h := range workers {
		left = append(left, keptFor(h, err.Error()))
	}
	return left
}

func (d *Desk) nativeHelpers(k programs.Kind, workers []workspace.HelperWorker, o StartOptions, programPath string, base helpersGiven) (helpersGiven, []workspace.HelperLeft, error) {
	flag := k.Launch().Helpers.NativeFlag
	if slices.ContainsFunc(o.ExtraFlags, func(w string) bool { return w == flag || strings.HasPrefix(w, flag+"=") }) {
		var left []workspace.HelperLeft
		for _, h := range workers {
			left = append(left, leftOut(h, "your own start flags already have "+flag))
		}
		return base, left, nil
	}
	if err := d.sideloadProblem(flag); err != nil {
		return base, nil, err
	}
	return jsonHelpers(k, workers, o, programPath, base, func(given *helpersGiven, text string) { given.native = []string{flag, text} })
}

func (d *Desk) sideloadProblem(flag string) error {
	switch {
	case !d.knowsFlag(context.Background(), flag):
		return errors.New("Arbor could not find " + flag + " in this Claude Code's help, and a newer one has it")
	case claudeSideloadOff():
		return errors.New("your organization's Claude Code settings turn " + flag + " off (disableSideloadFlags)")
	case refusedLately(HelpersDir, time.Now()):
		return errors.New(strings.ReplaceAll(refusedWhy, "--plugin-dir", flag))
	}
	return nil
}

func (d *Desk) handOver(k programs.Kind, workers []workspace.HelperWorker, o StartOptions, programPath string, place placeFiles) (helpersGiven, []workspace.HelperLeft, error) {
	given, more, err := helpersGiven{}, []workspace.HelperLeft(nil), errors.New("Arbor knows no way to hand them over")
	switch give := k.Launch().Helpers; give.Way {
	case programs.HelpersPlugin:
		given, err = d.pluginHelpers(give, workers, place)
	case programs.HelpersFiles:
		files, set, left, why := d.helperDefaults(k, workers, o, programPath)
		if why != nil {
			return given, nil, why
		}
		if given, err = fileHelpers(give, files, place); err != nil {
			break
		}
		given.workers = workers
		given, more = giveDefaults(k, set, o, programPath, given)
		more = append(left, more...)
	case programs.HelpersSettings:
		given = settingsHelpers(give, workers)
		err = nil
		if !filepath.IsAbs(d.OpenCodeConfigDir) {
			err = errors.New("Arbor's folder for OpenCode settings is not known")
		}
	case programs.HelpersJSON:
		given, more, err = jsonHelpers(k, workers, o, programPath, helpersGiven{}, func(given *helpersGiven, text string) { given.args = []string{give.Flag, text} })
	}
	if err != nil {
		return helpersGiven{}, nil, err
	}
	return given, more, nil
}

func told(give programs.HelperGive, h workspace.HelperWorker) string {
	if !inPlace(h) || give.Advice == "" {
		return h.When
	}
	return strings.TrimRight(h.When, ".") + ". " + give.Advice
}

func (o *StartOptions) giveHelpers(h *helpersGiven) {
	if o.mcp == nil && h == nil {
		return
	}
	var given mcpGiven
	if o.mcp != nil {
		given = *o.mcp
	}
	given.helpers = h
	o.mcp = &given
}

func (o StartOptions) helpersHeld() helpersGiven {
	if o.mcp == nil || o.mcp.helpers == nil {
		return helpersGiven{}
	}
	return *o.mcp.helpers
}

func (d *Desk) pluginHelpers(give programs.HelperGive, workers []workspace.HelperWorker, place placeFiles) (helpersGiven, error) {
	if err := d.sideloadProblem(give.Flag); err != nil {
		return helpersGiven{}, err
	}
	plugin := strings.TrimSuffix(give.Prefix, ":")
	if claudeOwnPlugin(plugin) {
		return helpersGiven{}, errors.New("you have a Claude Code plugin called " + plugin + " of your own, which Arbor's would hide")
	}
	manifest, err := json.Marshal(map[string]string{"name": plugin, "description": "Your workers, from Arbor's Identities page"})
	if err != nil {
		return helpersGiven{}, err
	}
	files := map[string][]byte{filepath.Join(".claude-plugin", "plugin.json"): manifest}
	for _, h := range workers {
		var b strings.Builder
		b.WriteString("---\nname: " + jsonText(h.Slug) + "\ndescription: " + jsonText(h.When) + "\n")
		if h.Model != "" {
			b.WriteString("model: " + jsonText(h.Model) + "\n")
		}
		if h.Effort != "" {
			b.WriteString("effort: " + jsonText(h.Effort) + "\n")
		}
		b.WriteString("---\n" + h.Prompt + "\n")
		files[filepath.Join("agents", h.Slug+".md")] = []byte(b.String())
	}
	dir, err := place(files)
	if err != nil {
		return helpersGiven{}, err
	}
	return helpersGiven{workers: workers, claude: dir}, nil
}

func fileHelpers(give programs.HelperGive, workers []workspace.HelperWorker, place placeFiles) (helpersGiven, error) {
	files := map[string][]byte{}
	for _, h := range workers {
		text := "description = " + tomlText(told(give, h)) + "\n"
		if h.Model != "" {
			text += "model = " + tomlText(h.Model) + "\n"
		}
		if h.Effort != "" {
			text += "model_reasoning_effort = " + tomlText(h.Effort) + "\n"
		}
		for _, name := range h.Called() {
			files[name+".toml"] = []byte("name = " + tomlText(name) + "\n" + text + "developer_instructions = " + tomlText(h.Prompt) + "\n")
		}
	}
	dir, err := place(files)
	if err != nil {
		return helpersGiven{}, err
	}
	given := helpersGiven{workers: workers}
	for _, h := range workers {
		for _, name := range h.Called() {
			given.args = append(given.args, give.Flag, give.Key+"."+name+".config_file="+tomlText(filepath.Join(dir, name+".toml")))
		}
	}
	return given, nil
}

func settingsHelpers(give programs.HelperGive, workers []workspace.HelperWorker) helpersGiven {
	given := helpersGiven{workers: workers, openCode: map[string]any{}}
	for _, h := range workers {
		agent := map[string]any{"description": told(give, h), "mode": "subagent", "system": h.Prompt}
		if provider, model, ok := strings.Cut(h.Model, "/"); ok {
			agent["model"] = map[string]string{"providerID": provider, "model": model}
		}
		for _, name := range h.Called() {
			given.openCode[name] = agent
		}
	}
	return given
}

const (
	noRoomForIt  = "its prompt does not fit on the start's command line"
	mostAskWords = 5000
)

func lineFits(o StartOptions, programPath string) bool {
	return len(tmuxCommand(startArgs(strings.Repeat("n", 41), programPath, o))) <= maxStartBytes
}

func leftOut(h workspace.HelperWorker, why string) workspace.HelperLeft {
	return workspace.HelperLeft{File: h.File, Worker: h.Worker, Why: why, Print: helperPrint(h), Native: h.Native}
}

func jsonHelpers(k programs.Kind, workers []workspace.HelperWorker, o StartOptions, programPath string, given helpersGiven, put func(given *helpersGiven, text string)) (helpersGiven, []workspace.HelperLeft, error) {
	var left []workspace.HelperLeft
	agents := map[string]any{}
	for _, h := range workers {
		description := told(k.Launch().Helpers, h)
		if len(description) > maxHelperDescription || !utf8.ValidString(description) {
			left = append(left, leftOut(h, "its when line is too long"+workspace.AskingWorks))
			continue
		}
		agent := map[string]string{"description": description, "prompt": h.Prompt}
		if h.Model != "" {
			agent["model"] = h.Model
		}
		if h.Effort != "" {
			agent["effort"] = h.Effort
		}
		var fit, missed []string
		before := given.workers
		for _, name := range h.Called() {
			agents[name] = agent
			text, err := plainJSON(agents)
			if err != nil {
				return helpersGiven{}, nil, err
			}
			next := given
			put(&next, string(text))
			if o.giveHelpers(&next); !lineFits(o, programPath) {
				delete(agents, name)
				missed = append(missed, name)
				continue
			}
			fit = append(fit, name)
			next.workers = append(slices.Clone(before), partOf(h, fit))
			given = next
		}
		if len(missed) == 0 {
			continue
		}
		why := noRoomForIt + workspace.AskingWorks
		if len(h.Prompt) > maxStartBytes-mostAskWords {
			why = noRoomForIt + fmt.Sprintf("; asking Arbor for it there cuts what it is told at %d characters, so make the prompt shorter", maxStartBytes)
		}
		left = append(left, leftOut(partOf(h, missed), why))
	}
	return given, left, nil
}

func partOf(h workspace.HelperWorker, names []string) workspace.HelperWorker {
	if !inPlace(h) {
		return h
	}
	return h.Under(names)
}

func fitOpenCode(o StartOptions, programPath string, data []byte) (StartOptions, []workspace.HelperLeft, error) {
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return o, nil, fmt.Errorf("the OpenCode settings file Arbor wrote can't be read: %w", err)
	}
	key, held := startKind(o.Program).Launch().Helpers.Key, o.helpersHeld()
	delete(settings, key)
	bare, err := plainJSON(settings)
	if err != nil {
		return o, nil, err
	}
	o.openCodeConfig = string(bare)
	given := helpersGiven{openCode: map[string]any{}}
	var left []workspace.HelperLeft
	for _, h := range held.workers {
		for _, name := range h.Called() {
			given.openCode[name] = held.openCode[name]
		}
		settings[key] = given.openCode
		text, err := plainJSON(settings)
		if err != nil {
			return o, nil, err
		}
		next := o
		next.openCodeConfig = string(text)
		if !lineFits(next, programPath) {
			for _, name := range h.Called() {
				delete(given.openCode, name)
			}
			left = append(left, leftOut(h, noRoomForIt+", where Arbor has to put OpenCode's settings because your tmux environment sets OPENCODE_CONFIG"+workspace.AskingWorks))
			continue
		}
		o, given.workers = next, append(given.workers, h)
	}
	if len(given.workers) == 0 {
		o.giveHelpers(nil)
	} else {
		o.giveHelpers(&given)
	}
	return o, left, nil
}

func plainJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

func jsonText(s string) string {
	b, err := plainJSON(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

func tomlText(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

var helperDirName = regexp.MustCompile(`^[0-9a-f]{16}$`)

func helperFolder(files map[string][]byte) (dir string, names []string, err error) {
	if !filepath.IsAbs(HelpersDir) || strings.ContainsAny(HelpersDir, "\n\r\x00") {
		return "", nil, errors.New("Arbor's folder for them is not known")
	}
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	sum := sha256.New()
	for _, name := range names {
		fmt.Fprintf(sum, "%d %s %d ", len(name), name, len(files[name]))
		sum.Write(files[name])
	}
	return filepath.Join(HelpersDir, hex.EncodeToString(sum.Sum(nil)[:8])), names, nil
}

func nameHelperFiles(files map[string][]byte) (string, error) {
	dir, _, err := helperFolder(files)
	return dir, err
}

func writeHelperFiles(files map[string][]byte) (string, error) {
	dir, names, err := helperFolder(files)
	if err != nil {
		return "", err
	}
	if helperFilesThere(dir, files) {
		now := time.Now()
		_ = os.Chtimes(dir, now, now)
		return dir, nil
	}
	if err := os.MkdirAll(HelpersDir, 0o700); err != nil {
		return "", fmt.Errorf("their folder can't be made: %w", err)
	}
	tmp, err := os.MkdirTemp(HelpersDir, ".new-*")
	if err != nil {
		return "", fmt.Errorf("their folder can't be made: %w", err)
	}
	defer os.RemoveAll(tmp)
	for _, name := range names {
		path := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", fmt.Errorf("their folder can't be made: %w", err)
		}
		if err := os.WriteFile(path, files[name], 0o600); err != nil {
			return "", fmt.Errorf("their files can't be written: %w", err)
		}
	}
	if err := os.Rename(tmp, dir); err == nil {
		return dir, nil
	}
	if helperFilesThere(dir, files) {
		return dir, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("their files can't be replaced: %w", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", fmt.Errorf("their files can't be written: %w", err)
	}
	return dir, nil
}

func helperFilesThere(dir string, files map[string][]byte) bool {
	seen := 0
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || !e.Type().IsRegular() {
			return errors.New("not a file of Arbor's")
		}
		want, ok := files[rel]
		got, err := os.ReadFile(path)
		if !ok || err != nil || !bytes.Equal(got, want) {
			return errors.New("not as Arbor writes it")
		}
		seen++
		return nil
	})
	return err == nil && seen == len(files)
}

const helperFilesKept = 24 * time.Hour

func PruneHelpers(folder string, commands []string, now time.Time) {
	entries, err := os.ReadDir(folder)
	if err != nil || folder == "" || len(commands) == 0 {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() || now.Sub(info.ModTime()) < helperFilesKept {
			continue
		}
		if !helperDirName.MatchString(e.Name()) && !strings.HasPrefix(e.Name(), ".new-") {
			continue
		}
		if slices.ContainsFunc(commands, func(c string) bool { return strings.Contains(c, e.Name()) }) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(folder, e.Name()))
	}
}

func IsArborHelperDir(path string) bool {
	if HelpersDir == "" || !helperDirName.MatchString(filepath.Base(path)) {
		return false
	}
	dir, own := filepath.Dir(filepath.Clean(path)), filepath.Clean(HelpersDir)
	if dir == own {
		return true
	}
	real, err := filepath.EvalSymlinks(own)
	return err == nil && dir == real
}

func arborsNative(give programs.HelperGive, text string) bool {
	var agents map[string]struct {
		Description string `json:"description"`
	}
	if json.Unmarshal([]byte(text), &agents) != nil || len(agents) == 0 {
		return false
	}
	for name, a := range agents {
		if !slices.Contains(give.Native, name) || !strings.HasSuffix(a.Description, give.Advice) {
			return false
		}
	}
	return true
}

func WithoutArborHelpers(args []string) []string {
	var out []string
	give := startKind(ProgramClaude).Launch().Helpers
	for i := 0; i < len(args); i++ {
		if args[i] == give.NativeFlag && i+1 < len(args) && arborsNative(give, args[i+1]) {
			i++
			continue
		}
		if v, ok := strings.CutPrefix(args[i], give.NativeFlag+"="); ok && arborsNative(give, v) {
			continue
		}
		if args[i] == "--plugin-dir" && i+1 < len(args) && IsArborHelperDir(args[i+1]) {
			i++
			continue
		}
		if v, ok := strings.CutPrefix(args[i], "--plugin-dir="); ok && IsArborHelperDir(v) {
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func helperFlags(o StartOptions) []string {
	held := o.helpersHeld()
	if held.claude == "" {
		return held.native
	}
	return append([]string{startKind(o.Program).Launch().Helpers.Flag, tmuxSafe(held.claude)}, held.native...)
}

func (h helpersGiven) sideloaded() bool { return h.claude != "" || len(h.native) > 0 }

func (o StartOptions) helperArgs() []string { return o.helpersHeld().args }

func (o StartOptions) helperOpenCode() map[string]any { return o.helpersHeld().openCode }

func claudeConfigHome() string {
	k := startKind(ProgramClaude)
	return settingsHome(k, settingsSet(k, StartOptions{}))
}

func claudeOwnPlugin(name string) bool {
	data, err := os.ReadFile(filepath.Join(claudeConfigHome(), "plugins", "installed_plugins.json"))
	if err != nil {
		return false
	}
	var file struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(data, &file) != nil {
		return false
	}
	for id := range file.Plugins {
		if own, _, _ := strings.Cut(id, "@"); own == name {
			return true
		}
	}
	return false
}
