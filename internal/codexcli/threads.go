package codexcli

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Home is where Codex keeps its threads: $CODEX_HOME, else <home>/.codex.
func Home(home string) string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// maxNewest is how many of the newest thread files Newest reads.
const maxNewest = 60

// Thread is the part of a thread file's first line (its session_meta) that
// tells whose thread it is, and the file it was read from.
type Thread struct {
	ID           string          `json:"id"`
	Cwd          string          `json:"cwd"`
	Originator   string          `json:"originator"`
	Source       json.RawMessage `json:"source"`
	ForkedFromID string          `json:"forked_from_id"`
	ParentThread string          `json:"parent_thread_id"`
	Attached     bool            `json:"attached_thread"`
	ThreadSource json.RawMessage `json:"thread_source"`
	Timestamp    string          `json:"timestamp"`
	Path         string          `json:"-"`
}

// Interactive reports whether the thread is an interactive agent's own:
// started by the Codex terminal program (not codex exec, not the desktop
// app), with a plain source (a sub-agent's is an object), and neither a fork
// nor a child.
func (t Thread) Interactive() bool {
	return t.Terminal() && t.ForkedFromID == "" && t.ParentThread == ""
}

// Terminal reports whether the thread was started by the Codex terminal
// program with a plain source, forks and all.
func (t Thread) Terminal() bool {
	var plainSource string
	return t.ID != "" && t.Originator == "codex-tui" && json.Unmarshal(t.Source, &plainSource) == nil
}

// AgentIn reports whether the thread is a conversation the person had with
// the Codex terminal program in dir, the kind an agent's pane shows: a
// terminal thread (Terminal) with no parent thread (a sub-agent's has one),
// not attached to another (a side chat), and started by the person (no
// thread_source, or "user"; a feature's or a review's names it). A fork the
// person made counts. Threads Codex starts for itself without a file (a
// title, ephemeral) have no first line to pass.
func (t Thread) AgentIn(dir string) bool {
	if !t.In(dir) || t.ParentThread != "" || t.Attached {
		return false
	}
	if len(t.ThreadSource) == 0 || string(t.ThreadSource) == "null" {
		return true
	}
	var source string
	return json.Unmarshal(t.ThreadSource, &source) == nil && source == "user"
}

// Started is when the thread began, as its first line says.
func (t Thread) Started() (time.Time, bool) {
	at, err := time.Parse(time.RFC3339Nano, t.Timestamp)
	return at, err == nil
}

// In reports whether the thread is a terminal thread that ran in dir.
func (t Thread) In(dir string) bool {
	return t.Terminal() && dir != "" && t.Cwd != "" && filepath.Clean(t.Cwd) == filepath.Clean(dir)
}

// ReadThread reads the first line of a thread file.
func ReadThread(path string) Thread {
	f, err := openThreadFile(path)
	if err != nil {
		return Thread{}
	}
	defer f.Close()
	var src io.Reader = f
	if compressed(path) {
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxZstdWindow), zstd.WithDecoderMaxMemory(maxZstdMemory))
		if err != nil {
			return Thread{}
		}
		defer dec.Close()
		src = dec
	}
	line, err := bufio.NewReaderSize(io.LimitReader(src, 256<<10), 64<<10).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return Thread{}
	}
	var rec struct {
		Type    string `json:"type"`
		Payload Thread `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "session_meta" {
		return Thread{}
	}
	rec.Payload.Path = path
	return rec.Payload
}

// Newest reads the newest few thread files, newest first.
func Newest(home string) []Thread {
	var files []string
	for _, p := range threadFiles(home, "") {
		if !compressed(p) {
			files = append(files, p)
		}
	}
	if len(files) > maxNewest {
		files = files[:maxNewest]
	}
	out := make([]Thread, 0, len(files))
	for _, p := range files {
		out = append(out, ReadThread(p))
	}
	return out
}

// Began reads the terminal threads (forks too) that began at or after since,
// newest first, in one walk of Codex's thread folder. A file whose name says
// it began more than a day before since is not read (the name's time may be
// local).
func Began(home string, since time.Time) []Thread {
	if home == "" || since.IsZero() {
		return nil
	}
	var out []Thread
	for _, p := range threadFiles(home, nameTime(since.Add(-26*time.Hour))) {
		t := ReadThread(p)
		if at, ok := t.Started(); ok && t.Terminal() && !at.Before(since) {
			out = append(out, t)
		}
	}
	return out
}

func BeganChecked(home string, since time.Time) ([]Thread, error) {
	if home == "" {
		return nil, errors.New("Arbor doesn't know Codex's folder")
	}
	files, err := walkThreadFiles(home, nameTime(since.Add(-26*time.Hour)), true)
	if err != nil {
		return nil, err
	}
	var out []Thread
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		f.Close()
		t := ReadThread(p)
		if at, ok := t.Started(); !ok || t.Terminal() && !at.Before(since) {
			out = append(out, t)
		}
	}
	return out, nil
}

var firstLines = struct {
	sync.Mutex
	byPath map[string]Thread
}{byPath: map[string]Thread{}}

func readThreadKept(path string) Thread {
	firstLines.Lock()
	t, ok := firstLines.byPath[path]
	firstLines.Unlock()
	if ok {
		return t
	}
	if t = ReadThread(path); t.ID == "" {
		return t
	}
	firstLines.Lock()
	defer firstLines.Unlock()
	if len(firstLines.byPath) >= maxRemembered {
		firstLines.byPath = map[string]Thread{}
	}
	firstLines.byPath[path] = t
	return t
}

func BeganKept(home string, since time.Time) []Thread {
	if home == "" || since.IsZero() {
		return nil
	}
	var out []Thread
	for _, p := range threadFiles(home, nameTime(since.Add(-26*time.Hour))) {
		t := readThreadKept(p)
		if at, ok := t.Started(); ok && t.Terminal() && !at.Before(since) {
			out = append(out, t)
		}
	}
	return out
}

// In lists the ids of the threads that ran in dir and began at or after
// since, in the order given, each once.
func In(threads []Thread, dir string, since time.Time) []string {
	var out []string
	for _, t := range threads {
		if at, ok := t.Started(); ok && t.In(dir) && !at.Before(since) && !slices.Contains(out, t.ID) {
			out = append(out, t.ID)
		}
	}
	return out
}

// Standing says how thread id stands among the threads of a folder.
type Standing int

const (
	// Alone: id is the one terminal thread that began in the folder since the
	// time asked about.
	Alone Standing = iota
	// Missing: Codex keeps no terminal thread id of the folder.
	Missing
	// NotAlone: the terminal threads that began in the folder since the time
	// asked about are not id alone.
	NotAlone
)

// Refusal is why a later start of the agent whose record names thread id
// does not continue it, "" when it is Alone. name is the program's name.
func (s Standing) Refusal(name, id string) string {
	switch s {
	case Alone:
		return ""
	case NotAlone:
		return "Arbor can no longer tell which " + name + " conversation is this agent's: its worktree no longer holds that one alone since the agent started, so it resumes none"
	case Missing:
	}
	return "Arbor can't find " + name + "'s conversation " + id + " in this agent's folder, so it will not resume it"
}

// StandingOf says how thread id stands among the terminal threads of dir that
// began at or after since (every one of dir's when since is zero): Alone only
// when that set is id and nothing else, whichever order they began in. A
// thread whose first line has no start time counts as begun since. Codex
// keeps no thread id of dir at all: Missing. Thread id's own file is found by
// the id at the end of its name, or among the newest few by its first line.
// The threads in ended (conversations the agent's earlier :close ended in
// the same folder) are left out of that set.
func StandingOf(home, id, dir string, since time.Time, ended ...string) Standing {
	if home == "" || id == "" || dir == "" || strings.ContainsAny(id, "/\\") {
		return Missing
	}
	if !kept(home, id, dir) {
		return Missing
	}
	from := ""
	if !since.IsZero() {
		from = nameTime(since.Add(-26 * time.Hour))
	}
	var set []string
	for _, p := range threadFiles(home, from) {
		t := ReadThread(p)
		if !t.In(dir) || slices.Contains(set, t.ID) || t.ID != id && slices.Contains(ended, t.ID) {
			continue
		}
		if at, ok := t.Started(); ok && !since.IsZero() && at.Before(since) {
			continue
		}
		set = append(set, t.ID)
	}
	if len(set) == 1 && set[0] == id {
		return Alone
	}
	return NotAlone
}

// kept reports whether Codex keeps thread id as a terminal thread of dir.
func kept(home, id, dir string) bool {
	for _, p := range threadFiles(home, "") {
		if base := filepath.Base(p); strings.HasSuffix(base, "-"+id+".jsonl") || strings.HasSuffix(base, "-"+id+".jsonl.zst") {
			if t := ReadThread(p); t.ID == id && t.In(dir) {
				return true
			}
		}
	}
	for _, t := range Newest(home) {
		if t.ID == id && t.In(dir) {
			return true
		}
	}
	return false
}

const (
	maxZstdWindow = 32 << 20
	maxZstdMemory = 64 << 20
)

const compressedSuffix = ".jsonl.zst"

func compressed(path string) bool { return strings.HasSuffix(path, compressedSuffix) }

const nameLayout = "2006-01-02T15-04-05"

func nameTime(t time.Time) string { return t.UTC().Format(nameLayout) }

// fileTime is the time part of a thread file's name, "" when it has none.
func fileTime(name string) string {
	rest, ok := strings.CutPrefix(name, "rollout-")
	if !ok || len(rest) < len(nameLayout) {
		return ""
	}
	return rest[:len(nameLayout)]
}

// threadFiles are Codex's thread files, newest first. With from set, only
// those whose name says they began at or after it, and day folders before its
// day are not walked.
func threadFiles(home, from string) []string {
	files, _ := walkThreadFiles(home, from, false)
	return files
}

func walkThreadFiles(home, from string, strict bool) ([]string, error) {
	if home == "" {
		return nil, nil
	}
	root := filepath.Join(home, "sessions")
	day := ""
	if len(from) >= len("2006-01-02") {
		day = from[:len("2006-01-02")]
	}
	var files []string
	walked := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if strict && !(p == root && errors.Is(err, fs.ErrNotExist)) {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if rel, err := filepath.Rel(root, p); err == nil && day != "" && rel != "." && before(rel, day) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, "rollout-") && (strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, compressedSuffix)) && (from == "" || fileTime(name) >= from) {
			files = append(files, p)
		}
		return nil
	})
	if walked != nil {
		return nil, walked
	}
	sort.Slice(files, func(i, j int) bool { return filepath.Base(files[i]) > filepath.Base(files[j]) })
	return files, nil
}

// before reports whether the folder rel (YYYY, YYYY/MM or YYYY/MM/DD under
// sessions) holds only days before day (YYYY-MM-DD).
func before(rel, day string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) > 3 {
		return false
	}
	want := strings.Split(day, "-")
	for i, p := range parts {
		if len(p) != len(want[i]) {
			return false
		}
		if p != want[i] {
			return p < want[i]
		}
	}
	return false
}
