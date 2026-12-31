package tmuxdesk

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/sqlread"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var systemRoot = "/"

func settingsSet(k programs.Kind, o StartOptions) string {
	name := k.Launch().ConfigDirEnv
	if name == "" {
		return ""
	}
	if v := o.ExtraEnv[name]; v != "" {
		return v
	}
	return os.Getenv(name)
}

func settingsHomes(k programs.Kind, set string) []string {
	home, _ := os.UserHomeDir()
	return k.SettingsFolders(home, set)
}

func settingsHome(k programs.Kind, set string) string {
	if homes := settingsHomes(k, set); len(homes) > 0 {
		return homes[0]
	}
	return ""
}

var errNotFull = errors.New("it is not a full path")

func (d *Desk) envValue(name string) string {
	if name == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	v, _ := d.serverEnvValue(ctx, name)
	return v
}

func (d *Desk) envFile(name, dir string) (f ownFile, set bool) {
	v := d.envValue(name)
	f = ownFile{path: fullPaths(dir, []string{v})[0], extra: !filepath.IsAbs(v)}
	if !filepath.IsAbs(f.path) {
		f.path, f.err = name+"="+v, errNotFull
	}
	return f, v != ""
}

func (d *Desk) settingsPlaces(k programs.Kind, set, dir string) (homes []string, files []ownFile) {
	s := k.SettingsFiles()
	usual := settingsHomes(k, set)
	if f, ok := d.envFile(s.FolderEnv, dir); ok && f.err == nil {
		set = f.path
	} else if ok {
		files = append(files, f)
	}
	homes = settingsHomes(k, set)
	files = append(files, settingsIn(homes, s.Own, usual)...)
	if at := s.System.On(runtime.GOOS); at != "" {
		at = filepath.Join(systemRoot, at)
		homes = append(homes, at)
		files = append(files, settingsIn([]string{at}, s.Managed, []string{at})...)
		files = append(files, settingsIn([]string{at}, s.Own, usual)...)
	}
	if s.Preferences.Domain != "" {
		for _, p := range preferencePaths(s.Preferences.Domain) {
			files = append(files, preferenceFile(p, s.Preferences.Base64Key, settingsHome(k, set)))
		}
	}
	return homes, files
}

func settingsIn(homes, names, usual []string) []ownFile {
	var files []ownFile
	for _, home := range homes {
		for _, n := range names {
			files = append(files, ownFile{path: filepath.Join(home, n), extra: !slices.Contains(usual, home)})
		}
	}
	return files
}

func overlaysIn(k programs.Kind, homes []string) (more []string, files []ownFile) {
	s := k.SettingsFiles()
	if s.Overlays == "" {
		return nil, nil
	}
	for _, home := range homes {
		at := filepath.Join(home, s.Overlays)
		entries, err := os.ReadDir(at)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			files = append(files, ownFile{path: at, err: err})
		}
		for _, e := range entries {
			more = append(more, filepath.Join(at, e.Name()))
		}
	}
	return more, append(files, settingsIn(more, s.Own, nil)...)
}

func deliveredSettings(k programs.Kind, homes []string) []ownFile {
	var files []ownFile
	s := k.SettingsFiles().Delivered
	for _, home := range homes {
		for _, name := range s.Files {
			found, _ := filepath.Glob(filepath.Join(home, name))
			for _, p := range found {
				files = append(files, deliveredIn(p, s)...)
			}
		}
	}
	if s.Stored != "" {
		files = append(files, storedSettings(s)...)
	}
	return files
}

func deliveredIn(path string, s programs.Delivered) []ownFile {
	data, err := ownFile{path: path}.text()
	var doc any
	if err == nil && len(data) > 0 {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		return []ownFile{{path: path, err: err}}
	}
	var files []ownFile
	parts, _ := valueAt(doc, s.At).([]any)
	for _, part := range parts {
		if text, ok := valueAt(part, []string{s.Text}).(string); ok {
			files = append(files, ownFile{path: path, inline: []byte(text)})
		}
	}
	return files
}

func storedSettings(s programs.Delivered) []ownFile {
	home, _ := os.UserHomeDir()
	path := tokens.OpenCodeDB(home)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var files []ownFile
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		files = nil
		table, err := db.Table("kv")
		if errors.Is(err, sqlread.ErrNoTable) {
			return nil
		}
		if err != nil {
			return err
		}
		key, value := table.Col("key"), table.Col("value")
		var bad error
		err = table.Rows(false, func(r *sqlread.Row) bool {
			name, ok := r.Text(key)
			if !ok || !strings.HasPrefix(name, s.Stored) {
				return true
			}
			text, _ := r.Text(value)
			var doc any
			if bad = json.Unmarshal([]byte(text), &doc); bad != nil {
				return false
			}
			docs, list := doc.([]any)
			if !list {
				docs = []any{valueAt(doc, []string{s.StoredKey})}
			}
			for _, one := range docs {
				if settings, ok := one.(map[string]any); ok {
					again, _ := json.Marshal(settings)
					files = append(files, ownFile{path: path, inline: again})
				}
			}
			return true
		})
		return errors.Join(err, bad)
	})
	if err != nil {
		return []ownFile{{path: path, err: err}}
	}
	return files
}

func valueAt(doc any, keys []string) any {
	for _, key := range keys {
		table, _ := doc.(map[string]any)
		doc = table[key]
	}
	return doc
}

func (d *Desk) projectFolders(k programs.Kind, above programs.Above, o StartOptions) []string {
	key := k.SettingsFiles().RootKey
	if key == "" {
		return foldersUp(o.Dir, above)
	}
	homes, files := d.settingsPlaces(k, settingsSet(k, o), o.Dir)
	var marked []string
	set, all := false, foldersUp(o.Dir, programs.AboveToRoot)
	for _, f := range append(files, deliveredSettings(k, homes)...) {
		data, err := f.text()
		if err != nil {
			continue
		}
		doc, err := settingsDoc(data)
		markers, ok := doc[key].([]any)
		if err != nil || !ok {
			continue
		}
		set = true
		top := slices.IndexFunc(all, func(at string) bool {
			return slices.ContainsFunc(markers, func(m any) bool {
				name, _ := m.(string)
				_, err := os.Lstat(filepath.Join(at, name))
				return name != "" && err == nil
			})
		})
		if up := all[:min(max(top, 0)+1, len(all))]; len(up) > len(marked) {
			marked = up
		}
	}
	if set {
		return marked
	}
	return foldersUp(o.Dir, above)
}

func (d *Desk) projectSettings(k programs.Kind, o StartOptions) []ownFile {
	s := k.SettingsFiles()
	return settingsIn(d.projectFolders(k, s.Above, o), s.Project, foldersUp(o.Dir, programs.AboveToRepo))
}

func (d *Desk) envSettings(k programs.Kind, dir string) []ownFile {
	var files []ownFile
	l := k.Launch()
	if f, ok := d.envFile(l.ModelConfigEnv, dir); ok {
		files = append(files, f)
	}
	if inline := d.envValue(l.ConfigContentEnv); strings.TrimSpace(inline) != "" {
		files = append(files, ownFile{path: l.ConfigContentEnv + " in tmux's environment", inline: []byte(inline)})
	}
	return files
}

func settingsDoc(data []byte) (map[string]any, error) {
	var doc map[string]any
	if len(data) == 0 {
		return nil, nil
	}
	if jsonErr := json.Unmarshal(plainJSONC(data), &doc); jsonErr != nil {
		doc = nil
		if _, err := toml.Decode(string(data), &doc); err != nil {
			if strings.HasPrefix(strings.TrimSpace(string(plainJSONC(data))), "{") {
				return nil, jsonErr
			}
			return nil, err
		}
	}
	return doc, nil
}

func agentsUnder(data []byte, keys []string) (map[string]any, error) {
	doc, err := settingsDoc(data)
	if err != nil || doc == nil {
		return nil, err
	}
	agents := map[string]any{}
	for _, key := range keys {
		under, ok := doc[key].(map[string]any)
		if !ok && doc[key] != nil {
			return nil, fmt.Errorf("its %s is not a list of names", key)
		}
		maps.Copy(agents, under)
	}
	return agents, nil
}

func agentsOwnFile(settings ownFile, agent any, key string) string {
	table, _ := agent.(map[string]any)
	path, _ := table[key].(string)
	path = underHome(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(cmp.Or(settings.base, filepath.Dir(settings.path)), path)
}

const mostOwnAgents = 2000

func cantTell(path string, err error) error {
	return fmt.Errorf("Arbor can't read %s to see whether you have your own: %w", path, err)
}

func agentFiles(dir string) (names []string, err error) {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		return nil, nil
	}
	seen := map[string]bool{}
	var walk func(rel string) error
	walk = func(rel string) error {
		at := filepath.Join(dir, rel)
		real, err := filepath.EvalSymlinks(at)
		if err != nil {
			return cantTell(at, err)
		}
		if seen[real] {
			return nil
		}
		if seen[real] = true; len(seen) > mostOwnAgents {
			return cantTell(dir, fmt.Errorf("it holds more than %d folders", mostOwnAgents))
		}
		entries, err := os.ReadDir(real)
		if err != nil {
			return cantTell(at, err)
		}
		for _, e := range entries {
			name, folder := filepath.Join(rel, e.Name()), e.IsDir()
			if e.Type()&fs.ModeSymlink != 0 {
				info, err := os.Stat(filepath.Join(dir, name))
				if err != nil {
					return cantTell(filepath.Join(dir, name), err)
				}
				folder = info.IsDir()
			}
			if folder {
				if err := walk(name); err != nil {
					return err
				}
				continue
			}
			if ext := filepath.Ext(name); ext != ".md" && ext != ".toml" {
				continue
			}
			if len(names) == mostOwnAgents {
				return cantTell(dir, fmt.Errorf("it holds more than %d agents", mostOwnAgents))
			}
			names = append(names, name)
		}
		return nil
	}
	return names, walk("")
}

func agentName(path string) (string, error) {
	data, err := ownFile{path: path}.text()
	if err != nil {
		return "", err
	}
	if filepath.Ext(path) != ".md" {
		var doc struct {
			Name string `toml:"name"`
		}
		_, err := toml.Decode(string(data), &doc)
		return doc.Name, err
	}
	return claudeagents.DeclaredName(string(data))
}

type ownHelpers struct {
	names map[string]string
	roles []ownRole
}

type ownRole struct{ path, model, effort string }

func roleAt(def programs.HelperDefaults, path string) (ownRole, error) {
	r := ownRole{path: path}
	data, err := ownFile{path: path}.text()
	if err != nil {
		return r, err
	}
	doc, err := settingsDoc(data)
	r.model, _ = doc[def.RunsModel].(string)
	r.effort, _ = doc[def.RunsEffort].(string)
	return r, err
}

func ownAgents(k programs.Kind, settings []ownFile, folders []string) (ownHelpers, error) {
	from, seen, def := k.Launch().Helpers, map[string]bool{}, k.HelperDefaults()
	own := ownHelpers{names: map[string]string{}}
	take := func(path string, names ...string) {
		for _, n := range names {
			if slices.Contains(from.Native, n) && own.names[n] == "" {
				own.names[n] = path
			}
		}
	}
	takeRole := func(path string) error {
		if !def.Set() || filepath.Ext(path) == ".md" {
			return nil
		}
		r, err := roleAt(def, path)
		own.roles = append(own.roles, r)
		return err
	}
	for _, f := range settings {
		data, err := f.text()
		if err != nil {
			return own, cantTell(f.path, err)
		}
		agents, err := agentsUnder(data, from.Own.Keys)
		if err != nil {
			return own, cantTell(f.path, err)
		}
		names := sortedKeys(agents)
		take(f.path, names...)
		if from.Own.FileKey == "" {
			continue
		}
		for _, n := range names {
			path := agentsOwnFile(f, agents[n], from.Own.FileKey)
			if path == "" {
				continue
			}
			_, err := os.Stat(path)
			name := ""
			if err == nil {
				name, err = agentName(path)
			}
			if err == nil {
				err = takeRole(path)
			}
			if err != nil {
				return own, cantTell(path, err)
			}
			take(path, name)
		}
	}
	for _, dir := range folders {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		files, err := agentFiles(dir)
		if err != nil {
			return own, err
		}
		for _, f := range files {
			path := filepath.Join(dir, f)
			name, err := agentName(path)
			if err == nil {
				err = takeRole(path)
			}
			if err != nil {
				return own, cantTell(path, err)
			}
			if name == "" && from.Own.FileNames {
				name = filepath.ToSlash(strings.TrimSuffix(f, filepath.Ext(f)))
			}
			take(path, name)
		}
	}
	return own, nil
}

func (d *Desk) settingsAtHome(k programs.Kind, set, dir string) (homes []string, settings []ownFile) {
	homes, settings = d.settingsPlaces(k, set, dir)
	overlays, more := overlaysIn(k, homes)
	homes, settings = append(homes, overlays...), append(settings, more...)
	if len(k.Launch().Helpers.Own.Keys) > 0 {
		settings = slices.Concat(settings, d.envSettings(k, dir), deliveredSettings(k, homes))
	}
	return homes, settings
}

func (d *Desk) ownAtHome(k programs.Kind, o StartOptions) (ownHelpers, error) {
	own, name, set := k.Launch().Helpers.Own, k.Launch().ConfigDirEnv, settingsSet(k, o)
	home, _ := os.UserHomeDir()
	at := k.SettingsFolderNamed(home, set)
	env, flags := SplitEnvWords(o.ExtraFlags)
	for _, w := range env {
		if n, v, _ := strings.Cut(w, "="); n == name {
			set, at = v, v
		}
	}
	if set != "" && !filepath.IsAbs(at) {
		return ownHelpers{}, cantTell(name+"="+set, errNotFull)
	}
	if len(settingsHomes(k, set)) == 0 {
		return ownHelpers{}, cantTell(k.Name+"'s settings folder", errors.New("your home folder is not known"))
	}
	homes, settings := d.settingsAtHome(k, set, o.Dir)
	folders := eachIn(homes, own.Folders)
	if own.Managed != "" {
		for _, p := range workspace.ManagedMCPPaths {
			folders = append(folders, filepath.Join(filepath.Dir(p), own.Managed))
		}
	}
	added := valuesOf(own.DirFlag, slices.Concat(o.Args, flags))
	return ownAgents(k, settings, append(folders, eachIn(fullPaths(o.Dir, added), own.Projects)...))
}

func fullPaths(from string, paths []string) []string {
	out := slices.Clone(paths)
	for i, p := range out {
		if !filepath.IsAbs(p) {
			out[i] = filepath.Join(from, p)
		}
	}
	return out
}

func (d *Desk) ownInProject(k programs.Kind, o StartOptions) (ownHelpers, error) {
	own := k.Launch().Helpers.Own
	var settings []ownFile
	if len(own.Keys) > 0 {
		settings = d.projectSettings(k, o)
	}
	up := d.projectFolders(k, own.Above, o)
	folders, lists := eachIn(up, own.Projects), eachIn(up, own.DirFiles)
	if own.Checkout && len(up) > 0 {
		root := up[len(up)-1]
		main, err := mainCheckout(root)
		if err != nil {
			return ownHelpers{}, err
		}
		if main != "" {
			lists = append(lists, eachIn([]string{main}, own.DirFiles)...)
			for _, p := range own.Projects {
				if info, err := os.Stat(filepath.Join(root, p)); err != nil || !info.IsDir() {
					folders = append(folders, filepath.Join(main, p))
				}
			}
		}
	}
	for _, list := range lists {
		added, err := foldersListed(list, own.DirKeys)
		if err != nil {
			return ownHelpers{}, cantTell(list, err)
		}
		folders = append(folders, eachIn(fullPaths(o.Dir, added), own.Projects)...)
	}
	return ownAgents(k, settings, folders)
}

func mainCheckout(root string) (string, error) {
	at := filepath.Join(root, ".git")
	if info, err := os.Stat(at); err != nil || info.IsDir() {
		return "", nil
	}
	data, err := ownFile{path: at}.text()
	if err != nil {
		return "", cantTell(at, err)
	}
	named, _ := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if filepath.Base(filepath.Dir(strings.TrimSpace(named))) != "worktrees" {
		return "", nil
	}
	_, common := worktreeGitDirs(root)
	if common == "" {
		return "", cantTell(at, errors.New("git does not find the checkout it belongs to"))
	}
	if filepath.Base(common) != ".git" {
		return "", nil
	}
	return filepath.Dir(common), nil
}

func foldersListed(path string, keys []string) ([]string, error) {
	data, err := ownFile{path: path}.text()
	if err != nil || len(data) == 0 {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var out []string
	listed, _ := valueAt(doc, keys).([]any)
	for _, one := range listed {
		if dir, _ := one.(string); dir != "" {
			out = append(out, underHome(dir))
		}
	}
	return out, nil
}

func underHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

func valuesOf(flag string, words []string) []string {
	var out []string
	if flag == "" {
		return nil
	}
	for i, w := range words {
		if v, ok := strings.CutPrefix(w, flag+"="); ok {
			out = append(out, v)
		}
		if w == flag {
			for j := i + 1; isValue(words, j); j++ {
				out = append(out, words[j])
			}
		}
	}
	return out
}

func (d *Desk) withoutOwn(k programs.Kind, o StartOptions, workers []workspace.HelperWorker) (use []workspace.HelperWorker, left []workspace.HelperLeft) {
	for _, h := range workers {
		if len(h.Native) == 0 {
			use = append(use, h)
			continue
		}
		own, err := d.ownAtHome(k, o)
		var here ownHelpers
		if err == nil {
			here, err = d.ownInProject(k, o)
		}
		if err != nil {
			left = append(left, keptFor(h, err.Error()))
			continue
		}
		var free []string
		by := map[string][]string{}
		var paths []string
		for _, n := range h.Native {
			path := own.names[n]
			if path == "" {
				path = here.names[n]
			}
			if path == "" {
				free = append(free, n)
				continue
			}
			if by[path] == nil {
				paths = append(paths, path)
			}
			by[path] = append(by[path], n)
		}
		for _, path := range paths {
			l := keptFor(h.Under(by[path]), "")
			l.Own = path
			left = append(left, l)
		}
		if len(free) > 0 {
			use = append(use, h.Under(free))
		}
	}
	return use, left
}

func keptFor(h workspace.HelperWorker, why string) workspace.HelperLeft {
	return workspace.HelperLeft{File: h.File, Worker: h.Worker, Why: why, Native: h.Native}
}

func (d *Desk) keptInProjects(k programs.Kind, h workspace.HelperWorker, workers []workspace.HelperWorker, programPath string, dirs []string) []workspace.HelperLeft {
	if len(dirs) == 0 {
		return nil
	}
	_, _, everywhere, _ := d.helperDefaults(k, workers, StartOptions{Program: k.Program}, programPath)
	var left []workspace.HelperLeft
	said := map[string]bool{}
	for _, dir := range dirs {
		own, err := d.ownInProject(k, StartOptions{Program: k.Program, Dir: dir})
		if err != nil {
			l := keptFor(h, err.Error())
			l.In = dir
			left = append(left, l)
			continue
		}
		for _, n := range h.Native {
			path := own.names[n]
			if path == "" || said[n+"\n"+path] {
				continue
			}
			said[n+"\n"+path] = true
			l := keptFor(h.Under([]string{n}), "")
			l.Own, l.In = path, dir
			left = append(left, l)
		}
		_, _, here, _ := d.helperDefaults(k, workers, StartOptions{Program: k.Program, Dir: dir}, programPath)
		for _, l := range here {
			if !slices.ContainsFunc(everywhere, func(e workspace.HelperLeft) bool { return sameLeft(e, l) }) {
				l.In = dir
				left = append(left, l)
			}
		}
	}
	return left
}
