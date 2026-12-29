package tmuxdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

func settingsHome(k programs.Kind) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	return k.SettingsFolder(home)
}

func (d *Desk) ownSettings(k programs.Kind, dir string, names func([]byte) ([]string, error)) []ownFile {
	return slices.Concat(homeSettings(k, settingsHome(k), names), projectSettings(k, dir, names), d.envSettings(k, names))
}

func homeSettings(k programs.Kind, home string, names func([]byte) ([]string, error)) []ownFile {
	var files []ownFile
	s := k.SettingsFiles()
	if home != "" {
		for _, n := range s.Own {
			files = append(files, ownFile{path: filepath.Join(home, n), names: names})
		}
	}
	for _, p := range s.Managed {
		files = append(files, ownFile{path: p, names: names})
	}
	return files
}

func projectSettings(k programs.Kind, dir string, names func([]byte) ([]string, error)) []ownFile {
	var files []ownFile
	if s := k.SettingsFiles(); len(s.Project) > 0 {
		for _, p := range upToRepo(dir, s.Project...) {
			files = append(files, ownFile{path: p, names: names})
		}
	}
	return files
}

func (d *Desk) envSettings(k programs.Kind, names func([]byte) ([]string, error)) []ownFile {
	var files []ownFile
	l := k.Launch()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if l.ModelConfigEnv != "" {
		if p, err := d.serverEnvValue(ctx, l.ModelConfigEnv); err == nil && filepath.IsAbs(p) {
			files = append(files, ownFile{path: p, names: names})
		}
	}
	if l.ConfigContentEnv != "" {
		if inline, err := d.serverEnvValue(ctx, l.ConfigContentEnv); err == nil && strings.TrimSpace(inline) != "" {
			files = append(files, ownFile{path: l.ConfigContentEnv + " in tmux's environment", inline: []byte(inline), names: names})
		}
	}
	return files
}

func keysUnder(keys []string) func([]byte) ([]string, error) {
	return func(data []byte) ([]string, error) {
		var doc map[string]json.RawMessage
		var names []string
		jsonErr := json.Unmarshal(plainJSONC(data), &doc)
		if jsonErr == nil {
			for _, key := range keys {
				var under map[string]json.RawMessage
				if raw, ok := doc[key]; ok && json.Unmarshal(raw, &under) != nil {
					return nil, fmt.Errorf("its %s is not a list of names", key)
				}
				names = append(names, sortedKeys(under)...)
			}
			return names, nil
		}
		var table map[string]any
		if _, err := toml.Decode(string(data), &table); err != nil {
			if strings.HasPrefix(strings.TrimSpace(string(plainJSONC(data))), "{") {
				return nil, jsonErr
			}
			return nil, err
		}
		for _, key := range keys {
			under, _ := table[key].(map[string]any)
			names = append(names, sortedKeys(under)...)
		}
		return names, nil
	}
}

const mostOwnAgents = 2000

func agentFiles(dir string) ([]ownFile, error) {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []ownFile
	err = filepath.WalkDir(real, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		ext := filepath.Ext(path)
		if e.IsDir() || ext != ".md" && ext != ".toml" {
			return nil
		}
		if len(files) == mostOwnAgents {
			return fmt.Errorf("it holds more than %d agents", mostOwnAgents)
		}
		rel, err := filepath.Rel(real, path)
		if err != nil {
			return err
		}
		files = append(files, ownFile{path: filepath.Join(dir, rel), names: agentNamed(filepath.ToSlash(strings.TrimSuffix(rel, ext)), ext)})
		return nil
	})
	return files, err
}

func agentNamed(file, ext string) func([]byte) ([]string, error) {
	return func(data []byte) ([]string, error) {
		name := ""
		if ext == ".toml" {
			var doc struct {
				Name string `toml:"name"`
			}
			if _, err := toml.Decode(string(data), &doc); err == nil {
				name = doc.Name
			}
		} else if fields, _, err := claudeagents.ParseFrontmatter(string(data)); err == nil {
			for _, f := range fields {
				if f.Key == "name" {
					name = f.Value
				}
			}
		}
		if name == "" {
			name = file
		}
		return []string{name}, nil
	}
}

func ownAgents(k programs.Kind, settings []ownFile, folders []string) (map[string]string, error) {
	own, seen := map[string]string{}, map[string]bool{}
	native := k.Launch().Helpers.Native
	take := func(f ownFile, names []string) {
		for _, n := range names {
			if slices.Contains(native, n) && own[n] == "" {
				own[n] = f.path
			}
		}
	}
	cant := func(path string, err error) error {
		return fmt.Errorf("Arbor can't read %s to see whether you have your own: %w", path, err)
	}
	for _, f := range settings {
		names, err := f.read()
		if err != nil {
			return nil, cant(f.path, err)
		}
		take(f, names)
	}
	for _, dir := range folders {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		files, err := agentFiles(dir)
		if err != nil {
			return nil, cant(dir, err)
		}
		for _, f := range files {
			names, err := f.read()
			if err != nil {
				names = []string{strings.TrimSuffix(filepath.Base(f.path), filepath.Ext(f.path))}
			}
			take(f, names)
		}
	}
	return own, nil
}

func (d *Desk) ownAtHome(k programs.Kind, o StartOptions) (map[string]string, error) {
	own := k.Launch().Helpers.Own
	home := settingsHome(k)
	env, flags := SplitEnvWords(o.ExtraFlags)
	for _, w := range env {
		if name, v, _ := strings.Cut(w, "="); name == k.Launch().ConfigDirEnv && filepath.IsAbs(v) {
			home = v
		}
	}
	var settings []ownFile
	if len(own.Keys) > 0 {
		settings = append(homeSettings(k, home, keysUnder(own.Keys)), d.envSettings(k, keysUnder(own.Keys))...)
	}
	var folders []string
	if home != "" && own.Folder != "" {
		folders = append(folders, filepath.Join(home, own.Folder))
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
		folders = append(folders, filepath.Join(dir, own.Project))
	}
	return ownAgents(k, settings, folders)
}

func ownInProject(k programs.Kind, dir string) (map[string]string, error) {
	own := k.Launch().Helpers.Own
	var settings []ownFile
	if len(own.Keys) > 0 {
		settings = projectSettings(k, dir, keysUnder(own.Keys))
	}
	var folders []string
	if own.Project != "" {
		folders = upFrom(dir, own.Above, own.Project)
	}
	return ownAgents(k, settings, folders)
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
