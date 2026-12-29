package programs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	WordName = "{name}"
	WordRef  = "{ref}"
)

type CopyWorktree struct {
	Start  []string
	Remove []string
	Folder string
}

func (k Kind) MakesCopyWorktree() bool { return k.Known() && len(k.copyWorktree.Start) > 0 }

func (k Kind) CopyWords(name, ref, id string) []string {
	return filledIn(k.copyWorktree.Start, name, ref, id)
}

func (k Kind) RemoveWords(name string) []string {
	return filledIn(k.copyWorktree.Remove, name, "", "")
}

func (k Kind) CopyRoot(home string) string {
	if !k.MakesCopyWorktree() {
		return ""
	}
	return filepath.Join(k.SettingsFolder(home), k.copyWorktree.Folder)
}

func CopyMakers() []Kind {
	return slices.DeleteFunc(All(), func(k Kind) bool { return !k.MakesCopyWorktree() })
}

func filledIn(words []string, name, ref, id string) []string {
	out := make([]string, len(words))
	fill := strings.NewReplacer(WordName, name, WordRef, ref, WordID, id)
	for i, w := range words {
		out[i] = fill.Replace(w)
	}
	return out
}

func (k Kind) SettingsFolder(home string) string {
	if dirs := k.SettingsFolders(home, k.settingsSet()); len(dirs) > 0 {
		return dirs[0]
	}
	return k.settingsFolder
}

func (k Kind) SettingsFolders(home, set string) []string {
	dir := k.SettingsFolderNamed(home, set)
	if rest, ok := strings.CutPrefix(k.settingsFolder, ".config/"); ok && dir == "" {
		if config := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(config) {
			dir = filepath.Join(config, rest)
		}
	}
	plain := filepath.Join(home, k.settingsFolder)
	switch {
	case home == "" && dir == "":
		return nil
	case dir == "":
		return []string{plain}
	case k.settingsPlain && home != "" && dir != plain:
		return []string{dir, plain}
	}
	return []string{dir}
}

func (k Kind) SettingsFolderSet(home string) string {
	return k.SettingsFolderNamed(home, k.settingsSet())
}

func (k Kind) settingsSet() string {
	if k.launch.ConfigDirEnv == "" {
		return ""
	}
	return os.Getenv(k.launch.ConfigDirEnv)
}

func (k Kind) SettingsFolderNamed(home, dir string) string {
	if k.settingsAsSet {
		return dir
	}
	switch {
	case dir == "~":
		dir = home
	case strings.HasPrefix(dir, "~/"):
		dir = filepath.Join(home, dir[2:])
	}
	if !filepath.IsAbs(dir) {
		return ""
	}
	return dir
}

func (k Kind) StartsACopy(words []string) bool {
	return slices.ContainsFunc(k.wordsAfter(words), func(w string) bool {
		name, _, _ := strings.Cut(w, "=")
		return contains(k.invocation.forkFlags, name)
	})
}
