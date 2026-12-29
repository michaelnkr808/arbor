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
	if dir := k.SettingsFolderSet(home); dir != "" {
		return dir
	}
	if rest, ok := strings.CutPrefix(k.settingsFolder, ".config/"); ok {
		if config := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(config) {
			return filepath.Join(config, rest)
		}
	}
	return filepath.Join(home, k.settingsFolder)
}

func (k Kind) SettingsFolderSet(home string) string {
	if k.launch.ConfigDirEnv == "" {
		return ""
	}
	dir := os.Getenv(k.launch.ConfigDirEnv)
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
