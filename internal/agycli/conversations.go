// Package agycli reads, never writes, what Antigravity (agy) keeps of its
// conversations: which conversation it last ran in each folder
// (cache/last_conversations.json) and the file of each conversation
// (conversations/<id>.db), in its own folder under the person's home.
package agycli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
)

// maxIndex is the most of last_conversations.json Arbor reads; a longer
// file is not read at all.
const maxIndex = 1 << 20

// Home is Antigravity's own folder in the person's home folder home.
func Home(home string) string { return filepath.Join(home, ".gemini", "antigravity-cli") }

// idShape is the shape of an Antigravity conversation id (a UUID).
var idShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// IDShaped reports whether id has the shape of an Antigravity conversation id.
func IDShaped(id string) bool { return idShape.MatchString(id) }

// last is the folder-to-conversation list Antigravity keeps in agy (its
// own folder), and when it was last written; ok is false when it can't be
// read whole.
func last(agy string) (byFolder map[string]string, written time.Time, ok bool) {
	f, err := os.Open(filepath.Join(agy, "cache", "last_conversations.json"))
	if err != nil {
		return nil, time.Time{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIndex {
		return nil, time.Time{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxIndex+1))
	if err != nil || len(data) > maxIndex {
		return nil, time.Time{}, false
	}
	if err := json.Unmarshal(data, &byFolder); err != nil {
		return nil, time.Time{}, false
	}
	return byFolder, info.ModTime(), true
}

// lastIn is the conversation the list byFolder names for folder dir: the
// entry written for that very folder, by its path or by the path its links
// resolve to (only dir's own links are resolved, never another entry's). ""
// when there is none, or when the two name different conversations.
func lastIn(byFolder map[string]string, dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	dir = filepath.Clean(dir)
	found := byFolder[dir]
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		if other, ok := byFolder[real]; ok {
			if found != "" && found != other {
				return ""
			}
			found = other
		}
	}
	return found
}

// written is when Antigravity last wrote the file of conversation id in agy
// (its own folder); ok is false when it keeps none.
func written(agy, id string) (time.Time, bool) {
	if !IDShaped(id) {
		return time.Time{}, false
	}
	info, err := os.Stat(filepath.Join(agy, "conversations", id+".db"))
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

// Fresh is the conversation Antigravity's own files in agy (its own folder)
// name for exactly folder dir since since, "" when they name none: the list
// of each folder's last conversation was written at or after since, names
// one conversation for dir, that conversation's own file was written at or
// after since too, and it is none of ended (conversations the agent's record
// already left behind). An entry for dir from before the agent started is
// never fresh. A fresh conversation is the agent's only when Owns says so.
func Fresh(agy, dir string, since time.Time, ended []string) string {
	if since.IsZero() {
		return ""
	}
	byFolder, at, ok := last(agy)
	if !ok || at.Before(since) {
		return ""
	}
	id := lastIn(byFolder, dir)
	if !IDShaped(id) || slices.Contains(ended, id) {
		return ""
	}
	if at, ok := written(agy, id); !ok || at.Before(since) {
		return ""
	}
	return id
}

func Began(agy, dir string, since time.Time, ended []string) ([]string, error) {
	byFolder, _, ok := last(agy)
	if _, err := os.Stat(filepath.Join(agy, "cache", "last_conversations.json")); !ok && !os.IsNotExist(err) {
		return nil, errors.New("its list of each folder's last conversation can't be read")
	}
	folders := []string{filepath.Clean(dir)}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != folders[0] {
		folders = append(folders, real)
	}
	var ids []string
	for _, folder := range folders {
		id := byFolder[folder]
		if at, ok := written(agy, id); ok && !at.Before(since) && !slices.Contains(ended, id) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func Unlisted(agy string, since time.Time, known []string) []string {
	byFolder, _, ok := last(agy)
	files, err := os.ReadDir(filepath.Join(agy, "conversations"))
	if !ok || err != nil {
		return nil
	}
	listed := map[string]bool{}
	for _, id := range byFolder {
		listed[id] = true
	}
	var ids []string
	for _, f := range files {
		id, db := strings.CutSuffix(f.Name(), ".db")
		if !db || listed[id] || slices.Contains(known, id) {
			continue
		}
		if at, ok := written(agy, id); ok && !at.Before(since) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Owns reports whether conversation id in agy (Antigravity's own folder) is
// the agent's in folder dir whose pane's process is pane, by the running
// Antigravity processes procs: the agent's own process holds id's file open
// and no other Antigravity process works in dir. A conversation someone ran
// there by hand is never the agent's.
func Owns(procs []Proc, agy, dir string, pane int, id string) bool {
	open, ok := agentConversations(procs, agy, dir, pane)
	return ok && slices.Contains(open, id)
}

// Learned is Fresh, when Owns proves it the agent's, else "".
func Learned(agy, dir string, since time.Time, ended []string, procs []Proc, pane int) string {
	if id := Fresh(agy, dir, since, ended); id != "" && Owns(procs, agy, dir, pane, id) {
		return id
	}
	return ""
}

// StandingOf says how conversation id stands in folder dir by Antigravity's
// own files in agy (its own folder): Alone when Antigravity keeps id's file
// and its list still names id as dir's last conversation; Missing when it
// keeps no file of id or names no conversation for dir; NotAlone when
// another conversation ran in dir since, so Arbor can no longer tell which
// is the agent's.
func StandingOf(agy, id, dir string) codexcli.Standing {
	if _, ok := written(agy, id); !ok {
		return codexcli.Missing
	}
	byFolder, _, ok := last(agy)
	if !ok {
		return codexcli.Missing
	}
	switch now := lastIn(byFolder, dir); now {
	case "":
		return codexcli.Missing
	case id:
		return codexcli.Alone
	}
	return codexcli.NotAlone
}
