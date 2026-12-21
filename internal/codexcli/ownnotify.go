package codexcli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

// The bounds of a notify command of the person's own that Arbor runs after
// its report (OwnNotify): a real one is a program and a few words.
const (
	maxOwnWords     = 32
	maxOwnWord      = 4096
	maxOwnWordsSize = 8192
)

// OwnNotify is the person's own value of the setting named key that a start
// of Codex in dir would use, with ok true only when Arbor can tell it for
// certain: the setting is at the top of config.toml in Codex's folder home,
// an array of strings within the bounds above whose first word is not
// empty, and no other file SettingOf reads has it (no [profiles] table of
// config.toml, no managed or system file, no .codex/config.toml of dir or a
// folder above it), and every one of those files was read for certain.
// Codex gives a setting on its command line (-c) precedence over all of
// them but the managed ones, which then win over Arbor's as they win over
// the person's own.
func OwnNotify(home, dir, key string) (words []string, ok bool) {
	if home == "" {
		return nil, false
	}
	user := filepath.Join(home, "config.toml")
	for _, f := range settingFiles(home, dir) {
		if f == user {
			continue
		}
		if settingIn(f, key) != SettingNone {
			return nil, false
		}
	}
	if settingIn(user, key) != SettingOwn {
		return nil, false
	}
	return topLevelWords(user, key)
}

// topLevelWords is the value of key at the top of the TOML file at path, as
// OwnNotify takes it; ok false for a file that can't be read or decoded
// within the bounds of SettingOf, or that has key in a table of [profiles].
func topLevelWords(path, key string) ([]string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxConfigFile+1))
	if err != nil || len(data) > maxConfigFile {
		return nil, false
	}
	text := strings.TrimPrefix(string(data), "\xef\xbb\xbf")
	if !tomlShapeOK(text) {
		return nil, false
	}
	var doc map[string]any
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, false
	}
	if raw, has := doc["profiles"]; has {
		profiles, isTable := raw.(map[string]any)
		if !isTable {
			return nil, false
		}
		for _, p := range profiles {
			profile, isTable := p.(map[string]any)
			if !isTable {
				return nil, false
			}
			if _, has := profile[key]; has {
				return nil, false
			}
		}
	}
	list, isList := doc[key].([]any)
	if !isList || len(list) == 0 || len(list) > maxOwnWords {
		return nil, false
	}
	words, size := make([]string, 0, len(list)), 0
	for _, v := range list {
		w, isString := v.(string)
		if !isString || len(w) > maxOwnWord || !utf8.ValidString(w) || strings.ContainsRune(w, 0) {
			return nil, false
		}
		size += len(w)
		words = append(words, w)
	}
	if words[0] == "" || size > maxOwnWordsSize {
		return nil, false
	}
	return words, true
}
