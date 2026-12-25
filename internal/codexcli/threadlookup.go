package codexcli

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Reported is one conversation id a report named and when it last came.
type Reported struct {
	ID string
	At time.Time
}

// ReportSettle is how long after a report came its id's file is looked for
// again when it was not there: Codex writes a conversation's file when its
// first message is taken, before the turn ends, so an id with no file by
// then is a thread Codex keeps none for (a title, ephemeral).
const ReportSettle = time.Minute

const LookAgain = time.Minute

// maxRemembered bounds what the look-up remembers; past it, it starts over.
const maxRemembered = 4096

// The thread files the look-up found, by Codex folder and id, and when it
// last looked for the ids it found none for after ReportSettle: a found
// file's first line never changes, so it is not read again, only checked to
// still be there; a missing one is looked for again every LookAgain.
var lookups struct {
	mu      sync.Mutex
	found   map[string]Thread
	missing map[string]time.Time
}

// readDir and openThreadFile are how the look-up reads Codex's folders and
// files.
var (
	readDir        = os.ReadDir
	openThreadFile = os.Open
)

func lookupKey(home, id string) string { return home + "\x00" + id }

// AgentConversation is the first of reports (newest first) that Codex keeps
// as a conversation of the person's with the terminal program in dir
// (Thread.AgentIn), "" when none is: what a report that may also name
// Codex's own threads (a title, a sub-agent, a review) means for the agent.
func AgentConversation(home, dir string, reports []Reported) string {
	if home == "" || dir == "" {
		return ""
	}
	now := time.Now()
	for _, r := range reports {
		if t, ok := threadOf(home, r.ID, r.At, now); ok && t.AgentIn(dir) {
			return r.ID
		}
	}
	return ""
}

// threadOf is the first line of Codex's file of thread id in home. A file
// found once is remembered and only checked to be there again; an id with no
// file is looked for by name (fileID) in the day folders from the day it
// was made (a Codex thread id carries its making time, a version 7 UUID),
// else from the day before its report came, else, for a check with no
// report time, in every day folder; after ReportSettle past its report, the
// answer that it has none is remembered for LookAgain, except by a check
// with no report time, which always looks.
func threadOf(home, id string, at, now time.Time) (Thread, bool) {
	if id == "" || strings.ContainsAny(id, "/\\") {
		return Thread{}, false
	}
	key := lookupKey(home, id)
	lookups.mu.Lock()
	t, found := lookups.found[key]
	looked, missing := lookups.missing[key]
	lookups.mu.Unlock()
	if found {
		if info, err := os.Stat(t.Path); err == nil && info.Mode().IsRegular() {
			return t, true
		}
		lookups.mu.Lock()
		delete(lookups.found, key)
		lookups.mu.Unlock()
	}
	if missing && !at.IsZero() && now.Sub(looked) < LookAgain {
		return Thread{}, false
	}
	if p := findThreadFile(home, id, searchFrom(id, at)); p != "" {
		if t := ReadThread(p); t.ID == id {
			remember(key, t, time.Time{})
			return t, true
		}
	}
	if !at.IsZero() && now.Sub(at) > ReportSettle {
		remember(key, Thread{}, now)
	}
	return Thread{}, false
}

func remember(key string, t Thread, missing time.Time) {
	lookups.mu.Lock()
	defer lookups.mu.Unlock()
	if len(lookups.found)+len(lookups.missing) >= maxRemembered {
		lookups.found, lookups.missing = nil, nil
	}
	if !missing.IsZero() {
		if lookups.missing == nil {
			lookups.missing = map[string]time.Time{}
		}
		lookups.missing[key] = missing
		return
	}
	delete(lookups.missing, key)
	if lookups.found == nil {
		lookups.found = map[string]Thread{}
	}
	lookups.found[key] = t
}

// searchFrom is the first day (YYYY-MM-DD) whose folder can hold thread id's
// file: a day before the time the id carries (Codex names day folders by
// local time), else a day before its report came, else "" for every day.
func searchFrom(id string, at time.Time) string {
	if made, ok := idTime(id); ok {
		return made.Add(-26 * time.Hour).UTC().Format("2006-01-02")
	}
	if !at.IsZero() {
		return at.Add(-26 * time.Hour).UTC().Format("2006-01-02")
	}
	return ""
}

// idTime is the time a version 7 UUID was made, from its first 48 bits.
func idTime(id string) (time.Time, bool) {
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[14] != '7' {
		return time.Time{}, false
	}
	b, err := hex.DecodeString(id[:8] + id[9:13])
	if err != nil {
		return time.Time{}, false
	}
	var ms int64
	for _, c := range b {
		ms = ms<<8 | int64(c)
	}
	return time.UnixMilli(ms), true
}

// findThreadFile is the newest file of thread id (by name) in Codex's day
// folders sessions/YYYY/MM/DD from day from on (every one when from is ""),
// "" when there is none. A folder before that day is never listed, and no
// file is opened.
func findThreadFile(home, id, from string) string {
	root := filepath.Join(home, "sessions")
	var best string
	for _, y := range dirsFrom(root, 4, "", from) {
		for _, m := range dirsFrom(filepath.Join(root, y), 2, y+"-", from) {
			for _, d := range dirsFrom(filepath.Join(root, y, m), 2, y+"-"+m+"-", from) {
				day := filepath.Join(root, y, m, d)
				entries, err := readDir(day)
				if err != nil {
					continue
				}
				for _, e := range entries {
					if e.Type().IsRegular() && nameID(e.Name()) == id && newerFile(e.Name(), best) {
						best = filepath.Join(day, e.Name())
					}
				}
			}
		}
	}
	return best
}

func newerFile(name, best string) bool {
	if best == "" {
		return true
	}
	a, b := strings.TrimSuffix(name, ".zst"), strings.TrimSuffix(filepath.Base(best), ".zst")
	return a > b || a == b && compressed(best) && !compressed(name)
}

// dirsFrom lists the folders of dir whose name has width digits and whose
// part of a day, prefix then the name, is not before the same part of from
// (YYYY-MM-DD; every folder when from is "").
func dirsFrom(dir string, width int, prefix, from string) []string {
	entries, err := readDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || len(name) != width {
			continue
		}
		part := prefix + name
		if from != "" && part < from[:min(len(part), len(from))] {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func nameID(name string) string {
	return fileID(strings.TrimSuffix(name, ".zst"))
}

// fileID is the thread id a thread file's name carries, "" when it has none:
// rollout-<time>-<id>.jsonl, or rollout-<time>-<id>_<file id>.jsonl for a
// thread Codex rewound.
func fileID(name string) string {
	rest, ok := strings.CutPrefix(name, "rollout-")
	if !ok || len(rest) <= len(nameLayout)+1 || rest[len(nameLayout)] != '-' {
		return ""
	}
	ids, ok := strings.CutSuffix(rest[len(nameLayout)+1:], ".jsonl")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(ids, "_")
	return id
}
