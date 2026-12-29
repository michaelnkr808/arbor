package tmuxdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/michaelnkr808/arbor/internal/claudeagents"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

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

func homeSettings(k programs.Kind, homes []string) []ownFile {
	var files []ownFile
	s := k.SettingsFiles()
	for _, home := range homes {
		for _, n := range s.Own {
			files = append(files, ownFile{path: filepath.Join(home, n)})
		}
	}
	for _, p := range s.Managed {
		files = append(files, ownFile{path: p})
	}
	return files
}

func projectSettings(k programs.Kind, dir string) []ownFile {
	var files []ownFile
	s := k.SettingsFiles()
	for _, p := range upFrom(dir, s.Above, s.Project...) {
		files = append(files, ownFile{path: p})
	}
	return files
}

func (d *Desk) envSettings(k programs.Kind) []ownFile {
	var files []ownFile
	l := k.Launch()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if l.ModelConfigEnv != "" {
		if p, err := d.serverEnvValue(ctx, l.ModelConfigEnv); err == nil && filepath.IsAbs(p) {
			files = append(files, ownFile{path: p})
		}
	}
	if l.ConfigContentEnv != "" {
		if inline, err := d.serverEnvValue(ctx, l.ConfigContentEnv); err == nil && strings.TrimSpace(inline) != "" {
			files = append(files, ownFile{path: l.ConfigContentEnv + " in tmux's environment", inline: []byte(inline)})
		}
	}
	return files
}

func agentsUnder(data []byte, keys []string) (map[string]any, error) {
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

func agentsOwnFile(settings string, agent any, key string) string {
	table, _ := agent.(map[string]any)
	path, _ := table[key].(string)
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(filepath.Dir(settings), path)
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

func ownAgents(k programs.Kind, settings []ownFile, folders []string) (map[string]string, error) {
	from, seen := k.Launch().Helpers, map[string]bool{}
	own := map[string]string{}
	take := func(path string, names ...string) {
		for _, n := range names {
			if slices.Contains(from.Native, n) && own[n] == "" {
				own[n] = path
			}
		}
	}
	for _, f := range settings {
		data, err := f.text()
		if err != nil {
			return nil, cantTell(f.path, err)
		}
		agents, err := agentsUnder(data, from.Own.Keys)
		if err != nil {
			return nil, cantTell(f.path, err)
		}
		names := sortedKeys(agents)
		take(f.path, names...)
		if from.Own.FileKey == "" {
			continue
		}
		for _, n := range names {
			path := agentsOwnFile(f.path, agents[n], from.Own.FileKey)
			if path == "" {
				continue
			}
			_, err := os.Stat(path)
			name := ""
			if err == nil {
				name, err = agentName(path)
			}
			if err != nil {
				return nil, cantTell(path, err)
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
			return nil, err
		}
		for _, f := range files {
			path := filepath.Join(dir, f)
			name, err := agentName(path)
			if err != nil {
				return nil, cantTell(path, err)
			}
			if name == "" && from.Own.FileNames {
				name = filepath.ToSlash(strings.TrimSuffix(f, filepath.Ext(f)))
			}
			take(path, name)
		}
	}
	return own, nil
}

func (d *Desk) ownAtHome(k programs.Kind, o StartOptions) (map[string]string, error) {
	own, set := k.Launch().Helpers.Own, settingsSet(k, o)
	env, flags := SplitEnvWords(o.ExtraFlags)
	for _, w := range env {
		if name, v, _ := strings.Cut(w, "="); name == k.Launch().ConfigDirEnv {
			set = v
		}
	}
	home, _ := os.UserHomeDir()
	if set != "" && !filepath.IsAbs(k.SettingsFolderNamed(home, set)) {
		return nil, cantTell(k.Launch().ConfigDirEnv+"="+set, errors.New("it is not a full path"))
	}
	homes := k.SettingsFolders(home, set)
	if len(homes) == 0 {
		return nil, cantTell(k.Name+"'s settings folder", errors.New("your home folder is not known"))
	}
	var settings []ownFile
	if len(own.Keys) > 0 {
		settings = append(homeSettings(k, homes), d.envSettings(k)...)
	}
	var folders []string
	for _, at := range homes {
		for _, f := range own.Folders {
			folders = append(folders, filepath.Join(at, f))
		}
	}
	if own.Managed != "" {
		for _, p := range workspace.ManagedMCPPaths {
			folders = append(folders, filepath.Join(filepath.Dir(p), own.Managed))
		}
	}
	for _, dir := range valuesOf(own.DirFlag, slices.Concat(o.Args, flags)) {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(o.Dir, dir)
		}
		folders = append(folders, upFrom(dir, programs.AboveNone, own.Projects...)...)
	}
	return ownAgents(k, settings, folders)
}

func ownInProject(k programs.Kind, dir string) (map[string]string, error) {
	own := k.Launch().Helpers.Own
	var settings []ownFile
	if len(own.Keys) > 0 {
		settings = projectSettings(k, dir)
	}
	return ownAgents(k, settings, upFrom(dir, own.Above, own.Projects...))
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
		var here map[string]string
		if err == nil {
			here, err = ownInProject(k, o.Dir)
		}
		if err != nil {
			left = append(left, keptFor(h, err.Error()))
			continue
		}
		var free []string
		by := map[string][]string{}
		var paths []string
		for _, n := range h.Native {
			path := own[n]
			if path == "" {
				path = here[n]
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

func keptInProjects(k programs.Kind, h workspace.HelperWorker, dirs []string) []workspace.HelperLeft {
	var left []workspace.HelperLeft
	said := map[string]bool{}
	for _, dir := range dirs {
		own, err := ownInProject(k, dir)
		if err != nil {
			l := keptFor(h, err.Error())
			l.In = dir
			left = append(left, l)
			continue
		}
		for _, n := range h.Native {
			if own[n] == "" || said[n+"\n"+own[n]] {
				continue
			}
			said[n+"\n"+own[n]] = true
			l := keptFor(h.Under([]string{n}), "")
			l.Own, l.In = own[n], dir
			left = append(left, l)
		}
	}
	return left
}
