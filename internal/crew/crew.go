package crew

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// Limits on what is read, so a strange or huge file can't use up memory.
const (
	// maxMeta is the biggest meta.json that is read. Real ones are under 1 KB.
	maxMeta = 64 << 10
	// maxTail is how much of the end of a worker's transcript is read. Real
	// ones are hundreds of KB (the first lines are bulky); the report is the
	// very last thing in the file.
	maxTail = 512 << 10
	// maxWorkers is how many workers one lead can show (the newest ones).
	maxWorkers = 200
	// maxQuestion is the longest question kept, in characters.
	maxQuestion = 500
	maxHead     = 32 << 10
	// maxLeadScan is how much of the end of the lead's own transcript is read
	// the first time (real ones are several MB after a day). After that only
	// what was added since is read.
	maxLeadScan = 8 << 20
	// longSlug is the folder-name length past which Claude Code adds a hash
	// to the end, so the name can't be worked out and the folder is searched for.
	longSlug = 200
)

// ReportStatus is what a worker's last report said.
type ReportStatus string

// The report statuses.
const (
	ReportNone    ReportStatus = ""         // no report yet (the worker is still going)
	ReportDone    ReportStatus = "DONE"     // the first line was DONE
	ReportBlocked ReportStatus = "BLOCKED"  // the first line was BLOCKED
	ReportOther   ReportStatus = "REPORTED" // a report whose first line was something else
)

// Report is a worker's last report.
type Report struct {
	Status ReportStatus
	// Question is the line that starts "Question:" in a BLOCKED report, with
	// the label removed. It is empty when there is none.
	Question string
	// ID tells one report from another, so a caller can act once per report.
	// It is the id of the hand-back tool call (or, for the older plain-text
	// ending, the id of the record that holds the text). It is empty when
	// Status is ReportNone.
	ID string
	// At is when the worker wrote the report (the record's timestamp). It is
	// zero when the record had none.
	At time.Time
}

// Worker is one subagent of a lead.
type Worker struct {
	ID             string // the agent id (the part of the file name after "agent-")
	Description    string // the short task label the lead gave
	AgentType      string // which agent definition it ran as
	WorktreePath   string // only when it ran in its own worktree (and it still exists)
	WorktreeBranch string
	Finished       bool // meta.json says it has ended, or Stopped
	Stopped        bool
	Unfinished     bool
	Active         time.Time
	// SpawnDepth is 1 for a worker the lead started. A larger number means a
	// worker that another worker started. The files only carry the number:
	// meta.json has no field naming the parent, so a deeper worker cannot be
	// placed under its parent.
	SpawnDepth int
	Report     Report
	Started    time.Time
	Transcript string
	// Handled is true when the report reached the lead and the lead has
	// finished a turn since (it wrote a reply after it). It is only worked out
	// for a BLOCKED report; see leadLog for how.
	Handled bool
}

// Lead is what was found for one session.
type Lead struct {
	// Workers are the session's subagents, in agent id order. Empty with a
	// nil Err means the session has no subagents (it is not a lead).
	Workers []Worker
	// Err is set when the files exist but could not be read or understood.
	// Workers is then empty: nothing is guessed.
	Err error
}

// IsLead reports whether the session has workers, or has a crew folder that
// could not be read.
func (l Lead) IsLead() bool { return len(l.Workers) > 0 || l.Err != nil }

// ---- the reader ----

type fileStamp struct {
	mtime time.Time
	size  int64
}

type metaEntry struct {
	stamp  fileStamp
	worker Worker
}

type tailEntry struct {
	stamp   fileStamp
	report  Report
	start   time.Time
	stopped bool
}

// candidates is a listing of the project folders whose names start with a
// given text, valid while the projects folder's modified time is the same.
type candidates struct {
	stamp time.Time
	names []string
}

// settle is how long a file that fails to parse is given to be finished
// being written before it counts as broken.
const settle = 2 * time.Second

// Reader reads leads and remembers what it read. A file is read again only
// when its modified time or size changed. It is safe to share between
// goroutines.
type Reader struct {
	home string

	mu     sync.Mutex
	metas  map[string]metaEntry  // by path
	tails  map[string]tailEntry  // by path (plus a marker when the worker is finished)
	dirs   map[string]string     // session id -> the session's folder, when it was found by searching
	cand   map[string]candidates // folder-name start -> project folders that start that way
	logs   map[string]*leadLog   // by path: what was learned from a lead's own transcript
	starts map[string]time.Time
	// touched is what the current round of reads used; Sweep drops the rest.
	touched map[string]bool
	reads   int   // how many files were actually opened (for tests)
	bytes   int64 // how many bytes those reads took (for tests)
	scans   int   // how many times the projects folder was listed (for tests)
}

// NewReader makes a Reader. home is the user's home folder; transcripts are
// under <home>/.claude/projects. An empty home reads nothing.
func NewReader(home string) *Reader {
	return &Reader{
		home:    home,
		metas:   map[string]metaEntry{},
		tails:   map[string]tailEntry{},
		dirs:    map[string]string{},
		cand:    map[string]candidates{},
		logs:    map[string]*leadLog{},
		starts:  map[string]time.Time{},
		touched: map[string]bool{},
	}
}

// Reads is how many files were opened so far. A file that was not changed
// since the last look is not opened again.
func (r *Reader) Reads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

// BytesRead is how many bytes the opened files cost so far.
func (r *Reader) BytesRead() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bytes
}

// Sweep forgets what was not used since the last Sweep: call it after reading
// all the live leads, so a lead that is gone does not keep its files cached.
func (r *Reader) Sweep() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.metas {
		if !r.touched[k] {
			delete(r.metas, k)
		}
	}
	for k := range r.tails {
		if !r.touched[k] {
			delete(r.tails, k)
		}
	}
	for k := range r.logs {
		if !r.touched["log:"+k] {
			delete(r.logs, k)
		}
	}
	for k := range r.starts {
		if !r.touched["start:"+k] {
			delete(r.starts, k)
		}
	}
	for k := range r.dirs {
		if !r.touched["dir:"+k] {
			delete(r.dirs, k)
		}
	}
	r.touched = map[string]bool{}
}

// Slug is the folder name Claude Code gives a working folder: every character
// that is not an ASCII letter or digit becomes a dash. The caller resolves
// symlinks first. (A character outside the basic plane counts as two, as in
// Claude Code.) Past 200 characters Claude Code cuts the name and adds a hash
// that is not known here; see Lead for how those are found.
func Slug(cwd string) string {
	var b strings.Builder
	for _, c := range cwd {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case c > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// Lead reads the crew of one session: its id and the folder it runs in.
func (r *Reader) Lead(sessionID, cwd string) Lead {
	if r.home == "" || sessionID == "" || cwd == "" || strings.ContainsAny(sessionID, `/\`) {
		return Lead{}
	}
	dir, ok := r.sessionDir(sessionID, cwd)
	if !ok {
		return Lead{}
	}
	subagents := filepath.Join(dir, "subagents")
	entries, err := os.ReadDir(subagents)
	if errors.Is(err, os.ErrNotExist) {
		return Lead{} // no subagents: not a lead
	}
	if err != nil {
		return Lead{Err: fmt.Errorf("read subagents folder: %w", err)}
	}
	type found struct {
		id    string
		mtime time.Time
	}
	var metas []found
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "agent-") || !strings.HasSuffix(name, ".meta.json") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".meta.json")
		info, err := e.Info()
		if id == "" || strings.ContainsAny(id, `/\`) || err != nil {
			continue // gone between the listing and now
		}
		metas = append(metas, found{id, info.ModTime()})
	}
	// Past the limit keep the newest workers.
	sort.Slice(metas, func(i, j int) bool {
		if !metas[i].mtime.Equal(metas[j].mtime) {
			return metas[i].mtime.After(metas[j].mtime)
		}
		return metas[i].id < metas[j].id
	})
	if len(metas) > maxWorkers {
		metas = metas[:maxWorkers]
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].id < metas[j].id })
	var lead Lead
	blocked := false
	for _, m := range metas {
		w, ok, err := r.worker(subagents, m.id)
		if err != nil {
			return Lead{Err: err} // one bad file: show the note, not partial data
		}
		if ok {
			if m.mtime.After(w.Active) {
				w.Active = m.mtime
			}
			lead.Workers = append(lead.Workers, w)
			blocked = blocked || w.Report.Status == ReportBlocked
		}
	}
	if blocked {
		// The lead's own transcript is only looked at while a report is
		// BLOCKED. When it can't be read nothing counts as handled: the
		// reports stay waiting, as they would without this.
		if log := r.leadLog(dir + ".jsonl"); log != nil {
			for i := range lead.Workers {
				w := &lead.Workers[i]
				w.Handled = w.Report.Status == ReportBlocked && log.handled(w.ID, w.Report.At)
			}
		}
	}
	return lead
}

func (l *Lead) EndUnfinished(cannotRun func(active time.Time) bool) {
	for i := range l.Workers {
		w := &l.Workers[i]
		if w.Finished || w.Report.Status != ReportNone && w.Report.Status != ReportBlocked || !cannotRun(w.Active) {
			continue
		}
		w.Finished, w.Unfinished = true, true
		w.Report, w.Handled = Report{}, false
	}
}

// sessionDir finds <projects>/<slug>/<sessionId>. The slug is worked out from
// the folder; for a very long one (which carries a hash) the project folders
// whose names start the same way are searched for the session's own
// <sessionId>.jsonl instead.
func (r *Reader) sessionDir(sessionID, cwd string) (string, bool) {
	real := cwd
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil {
		real = resolved
	}
	slug := Slug(real)
	projects := ""
	for _, root := range claudecode.ProjectsDirs(r.home) {
		if projects == "" {
			projects = root
		}
		if isDir(filepath.Join(root, slug)) {
			projects = root
			break
		}
	}
	if len(slug) <= longSlug {
		dir := filepath.Join(projects, slug, sessionID)
		if isDir(dir) {
			return dir, true
		}
		return "", false
	}
	r.mu.Lock()
	known, ok := r.dirs[sessionID]
	r.touched["dir:"+sessionID] = true
	r.mu.Unlock()
	if ok {
		return known, true // even when <sessionId>/ is not there yet: no subagents folder, no lead
	}
	for _, name := range r.longFolders(projects, slug[:longSlug]+"-") {
		folder := filepath.Join(projects, name)
		if _, err := os.Stat(filepath.Join(folder, sessionID+".jsonl")); err == nil {
			dir := filepath.Join(folder, sessionID)
			r.mu.Lock()
			r.dirs[sessionID] = dir
			r.mu.Unlock()
			return dir, true
		}
	}
	return "", false
}

// longFolders lists the project folders whose names start with prefix. The
// listing is kept until the projects folder changes (a new project folder
// changes it), so a session that is not found is not searched for again at
// every poll.
func (r *Reader) longFolders(projects, prefix string) []string {
	info, err := os.Stat(projects)
	if err != nil {
		return nil
	}
	r.mu.Lock()
	cached, ok := r.cand[prefix]
	r.mu.Unlock()
	if ok && cached.stamp.Equal(info.ModTime()) {
		return cached.names
	}
	entries, err := os.ReadDir(projects)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	r.mu.Lock()
	r.cand[prefix] = candidates{info.ModTime(), names}
	r.scans++
	r.mu.Unlock()
	return names
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// worker reads one worker's meta.json and the end of its transcript. ok is
// false for a worker to leave out for now (its meta file vanished or is still
// being written).
func (r *Reader) worker(subagents, id string) (w Worker, ok bool, err error) {
	w, ok, err = r.readMeta(filepath.Join(subagents, "agent-"+id+".meta.json"))
	if err != nil || !ok {
		return Worker{}, false, err
	}
	w.ID, w.Transcript = id, filepath.Join(subagents, "agent-"+id+".jsonl")
	report, start, written, stopped, err := r.readReport(w.Transcript, w.Finished)
	if err != nil {
		return Worker{}, false, err
	}
	w.Report, w.Started, w.Active = report, start, written
	if stopped {
		w.Stopped, w.Finished = true, true
	}
	return w, true, nil
}

func (r *Reader) readStart(path string) time.Time {
	r.mu.Lock()
	at, hit := r.starts[path]
	r.touched["start:"+path] = true
	r.mu.Unlock()
	if hit {
		return at
	}
	data, err := readLimited(path, maxHead)
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}
	}
	r.mu.Lock()
	r.reads++
	r.bytes += int64(len(data))
	r.mu.Unlock()
	if err != nil {
		return time.Time{}
	}
	if i := bytes.LastIndexByte(data, '\n'); i >= 0 {
		at = firstStamp(data[:i])
	}
	r.mu.Lock()
	r.starts[path] = at
	r.mu.Unlock()
	return at
}

func firstStamp(data []byte) time.Time {
	for _, line := range bytes.Split(data, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"timestamp"`)) {
			continue
		}
		var rec struct {
			Timestamp string `json:"timestamp"`
		}
		if json.Unmarshal(bytes.TrimSpace(line), &rec) != nil || rec.Timestamp == "" {
			continue
		}
		if when, err := time.Parse(time.RFC3339Nano, rec.Timestamp); err == nil && !when.IsZero() {
			return when
		}
	}
	return time.Time{}
}

// metaFile is the part of meta.json that is used. Other fields are ignored.
type metaFile struct {
	AgentType      string `json:"agentType"`
	Description    string `json:"description"`
	WorktreePath   string `json:"worktreePath"`
	WorktreeBranch string `json:"worktreeBranch"`
	Finished       bool   `json:"finished"`
	SpawnDepth     int    `json:"spawnDepth"`
}

// readMeta reads and parses a meta.json, unless it is unchanged since last
// time. ok is false when the file is gone, or is not valid yet but was only
// just written.
func (r *Reader) readMeta(path string) (w Worker, ok bool, err error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Worker{}, false, nil
	}
	if err != nil {
		return Worker{}, false, fmt.Errorf("meta: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxMeta {
		return Worker{}, false, fmt.Errorf("meta %s: not a small regular file", filepath.Base(path))
	}
	stamp := fileStamp{info.ModTime(), info.Size()}
	r.mu.Lock()
	cached, hit := r.metas[path]
	r.touched[path] = true
	r.mu.Unlock()
	if hit && cached.stamp == stamp {
		return cached.worker, true, nil
	}
	data, err := readLimited(path, maxMeta)
	if errors.Is(err, os.ErrNotExist) {
		return Worker{}, false, nil
	}
	r.mu.Lock()
	r.reads++
	r.bytes += int64(len(data))
	r.mu.Unlock()
	if err != nil {
		return Worker{}, false, fmt.Errorf("meta: %w", err)
	}
	var m metaFile
	if err := json.Unmarshal(data, &m); err != nil {
		if time.Since(info.ModTime()) < settle {
			return Worker{}, false, nil // probably being written right now
		}
		return Worker{}, false, fmt.Errorf("meta %s: %w", filepath.Base(path), err)
	}
	w = Worker{
		Description:    clean(m.Description, 200),
		AgentType:      clean(m.AgentType, 80),
		WorktreePath:   clean(m.WorktreePath, 500),
		WorktreeBranch: clean(m.WorktreeBranch, 200),
		Finished:       m.Finished,
		SpawnDepth:     m.SpawnDepth,
	}
	r.mu.Lock()
	r.metas[path] = metaEntry{stamp, w}
	r.mu.Unlock()
	return w, true, nil
}

// readReport reads the end of a worker's transcript, unless unchanged since
// last time. A missing transcript is no report (it may not exist yet).
func (r *Reader) readReport(path string, finished bool) (report Report, start, written time.Time, stopped bool, err error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Report{}, time.Time{}, time.Time{}, false, nil
	}
	if err != nil {
		return Report{}, time.Time{}, time.Time{}, false, fmt.Errorf("transcript: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Report{}, time.Time{}, time.Time{}, false, fmt.Errorf("transcript %s: not a regular file", filepath.Base(path))
	}
	stamp := fileStamp{info.ModTime(), info.Size()}
	// Whether the worker has finished matters to the plain-text fallback, so
	// the two cases are cached apart.
	key := path
	if finished {
		key += "#finished"
	}
	r.mu.Lock()
	cached, hit := r.tails[key]
	r.touched[key] = true
	r.mu.Unlock()
	r.mu.Lock()
	r.touched["start:"+path] = true
	r.mu.Unlock()
	if hit && cached.stamp == stamp {
		return cached.report, cached.start, info.ModTime(), cached.stopped, nil
	}
	data, partial, err := readTail(path, info.Size(), maxTail)
	if errors.Is(err, os.ErrNotExist) {
		return Report{}, time.Time{}, time.Time{}, false, nil
	}
	r.mu.Lock()
	r.reads++
	r.bytes += int64(len(data))
	r.mu.Unlock()
	if err != nil {
		return Report{}, time.Time{}, time.Time{}, false, fmt.Errorf("transcript: %w", err)
	}
	report, stopped, parsed := parseTail(data, partial, finished, info.Size()-int64(len(data)))
	if len(bytes.TrimSpace(data)) > 0 && !parsed {
		if time.Since(info.ModTime()) < settle {
			return Report{}, time.Time{}, time.Time{}, false, nil // probably the first line is being written
		}
		return Report{}, time.Time{}, time.Time{}, false, fmt.Errorf("transcript %s: no line could be read", filepath.Base(path))
	}
	start = firstStamp(data)
	if partial {
		start = r.readStart(path)
	}
	r.mu.Lock()
	r.tails[key] = tailEntry{stamp, report, start, stopped}
	r.mu.Unlock()
	return report, start, info.ModTime(), stopped, nil
}

// readLimited reads a file that is already known to be small.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// readTail reads the last max bytes of a file. partial is true when the file
// is longer, so the first line of the result is probably cut in half.
func readTail(path string, size, max int64) (data []byte, partial bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	start := int64(0)
	if size > max {
		start, partial = size-max, true
	}
	buf := make([]byte, size-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	return buf[:n], partial, nil
}

// ---- parsing the transcript tail ----

// record is the part of one transcript line that is used.
type record struct {
	Type                string `json:"type"`
	UUID                string `json:"uuid"`
	Timestamp           string `json:"timestamp"`
	InterruptedBySystem bool   `json:"interruptedBySystem"`
	Message             struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// block is one entry of an assistant message's content list.
type block struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Input struct {
		Message string `json:"message"`
	} `json:"input"`
}

// parseTail finds the worker's last report in the end of its transcript.
// partial says the first line is cut and must be skipped; base is the file
// offset of data's first byte (it names a record that has no uuid). A last
// line that does not parse (the file was being written) is skipped too. The
// report is the message of the last SubagentHandback call, unless the worker
// wrote anything after it (then it is running again and has no report);
// failing a handback, for a worker that has finished, the text of its last
// assistant record. stopped is true when the last user or assistant record
// is the harness's own interruption (the lead stopped the worker); a stopped
// worker gets no plain-text report, as its last text was cut off. parsed is
// false when no line was valid JSON at all.
func parseTail(data []byte, partial, finished bool, base int64) (report Report, stopped, parsed bool) {
	var handback, handbackID, lastText, lastTextID string
	var handbackAt, lastTextAt time.Time
	haveHandback, resumed := false, false
	offset := base
	for i, raw := range bytes.Split(data, []byte("\n")) {
		at := offset
		offset += int64(len(raw)) + 1
		if i == 0 && partial {
			continue
		}
		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			continue
		}
		if !parsed && json.Valid(line) {
			parsed = true
		}
		if !bytes.Contains(line, []byte(`"assistant"`)) && !bytes.Contains(line, []byte(`"user"`)) {
			continue
		}
		var rec record
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		if rec.Type == "user" {
			stopped = harnessInterruption(rec)
			continue
		}
		if rec.Type != "assistant" {
			continue
		}
		stopped = false
		recordID := rec.UUID
		if recordID == "" {
			recordID = "@" + strconv.FormatInt(at, 10)
		}
		when, _ := time.Parse(time.RFC3339Nano, rec.Timestamp) // none or odd: zero
		var blocks []block
		_ = json.Unmarshal(rec.Message.Content, &blocks) // a plain string or odd shape: no blocks
		thisHandback, thisText := false, ""
		for _, b := range blocks {
			switch {
			case b.Type == "tool_use" && b.Name == "SubagentHandback":
				id := b.ID
				if id == "" {
					id = recordID
				}
				handback, handbackID, handbackAt, thisHandback = b.Input.Message, id, when, true
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				thisText = b.Text
			}
		}
		switch {
		case thisHandback:
			haveHandback, resumed = true, false
		case haveHandback:
			resumed = true // it went on working after reporting
		}
		lastText, lastTextID, lastTextAt = thisText, recordID, when // only the last record's own text counts
	}
	switch {
	case resumed:
		return Report{}, stopped, parsed
	case haveHandback:
		return reportFrom(handback, handbackID, handbackAt), stopped, parsed
	case finished && !stopped && lastText != "":
		return reportFrom(lastText, "text:"+lastTextID, lastTextAt), stopped, parsed
	}
	return Report{}, stopped, parsed
}

func harnessInterruption(rec record) bool {
	if !rec.InterruptedBySystem {
		return false
	}
	var text string
	var blocks []block
	if json.Unmarshal(rec.Message.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" {
				text = b.Text
			}
		}
	} else {
		_ = json.Unmarshal(rec.Message.Content, &text)
	}
	return strings.HasPrefix(strings.TrimSpace(text), "[Request interrupted")
}

// reportFrom reads a report's words: the first line is DONE or BLOCKED, and a
// line that starts "Question:" is the question.
func reportFrom(message, id string, at time.Time) Report {
	message = strings.TrimSpace(message)
	if message == "" {
		return Report{}
	}
	first, _, _ := strings.Cut(message, "\n")
	r := Report{Status: ReportOther, ID: id, At: at}
	switch strings.ToUpper(firstWord(first)) {
	case "DONE":
		r.Status = ReportDone
	case "BLOCKED":
		r.Status = ReportBlocked
	}
	if r.Status == ReportBlocked {
		r.Question = questionOf(message)
	}
	return r
}

// questionOf is the line of a BLOCKED report that starts "Question:". Workers
// do not always follow that form (one real report began "BLOCKED. The harness
// refused ..."), so when there is no such line the words that follow BLOCKED
// are used: the rest of the first line, else the next line that has text.
func questionOf(message string) string {
	lines := strings.Split(message, "\n")
	for _, line := range lines {
		if q, ok := strings.CutPrefix(strings.TrimSpace(line), "Question:"); ok {
			return clean(q, maxQuestion)
		}
	}
	first := strings.TrimLeft(lines[0], " \t*#_`>-") // starts with the seven letters of BLOCKED
	rest := strings.TrimSpace(strings.TrimLeft(first[len("BLOCKED"):], ".:;,-– *_`"))
	if rest != "" {
		return clean(rest, maxQuestion)
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) != "" {
			return clean(line, maxQuestion)
		}
	}
	return ""
}

// firstWord is the first run of letters in s, so "DONE." and "**BLOCKED**" count.
func firstWord(s string) string {
	s = strings.TrimLeft(s, " \t*#_`>-")
	end := 0
	for end < len(s) && (s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z') {
		end++
	}
	return s[:end]
}

// clean makes text from a file safe to draw: no control characters, one line,
// at most max characters.
func clean(s string, max int) string {
	s = strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return ' '
		case c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0):
			return -1
		}
		return c
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return s
}

// ---- the lead's own transcript: has the lead answered a report? ----

// A worker's report reaches its lead as a record in the lead's transcript
// (<sessionId>.jsonl): a user record whose text holds
// <agent-message from="<agentId>"> (when the lead was idle), or a
// queued_command attachment with the same text (when the lead was busy).
// A <task-notification> naming the agent as <task-id> follows. The lead has
// handled the report once it ends a turn after that record: an assistant
// record with stop_reason "end_turn". The report's tool call id is not in the
// lead's file, so a delivery is matched by agent id and by time: it must be
// no older than the report (the delivery is written within a second of it).
//
// The lead's transcript grows for as long as the lead runs, so it is read
// once from the end (at most maxLeadScan) and after that only what was added.
// Nothing of its text is kept: only record numbers and times.

// maxDeliveries is how many deliveries are remembered per worker (the newest).
const maxDeliveries = 8

// maxLogAgents is how many workers' deliveries one lead log remembers.
const maxLogAgents = 4096

// delivery is one record that brought a worker's message to the lead.
type delivery struct {
	seq int64     // the record's number in the lead's transcript, in file order
	at  time.Time // the record's timestamp
}

// leadLog is what was learned from one lead's transcript so far.
type leadLog struct {
	mu      sync.Mutex
	file    os.FileInfo // to notice the file being replaced
	offset  int64       // read up to here (just after a newline)
	seq     int64       // records seen
	lastEnd int64       // seq of the last end of a lead turn; -1 for none
	// cut is true when the first read started past the beginning of the file;
	// from is then the time of the first record that was read.
	cut        bool
	from       time.Time
	deliveries map[string][]delivery // by agent id
}

func newLeadLog() *leadLog {
	return &leadLog{lastEnd: -1, deliveries: map[string][]delivery{}}
}

// reset forgets everything (the file was replaced or cut short).
func (l *leadLog) reset() {
	l.file, l.offset, l.seq, l.lastEnd = nil, 0, 0, -1
	l.cut, l.from = false, time.Time{}
	l.deliveries = map[string][]delivery{}
}

// handled reports whether a report the agent wrote at the given time reached
// the lead and the lead finished a turn after it. A report with no time is
// never handled. When the first read was cut and the report is older than
// everything read, it was delivered before that point, so any end of a turn
// read since is after it.
func (l *leadLog) handled(agentID string, at time.Time) bool {
	if at.IsZero() {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range l.deliveries[agentID] {
		if !d.at.Before(at) && l.lastEnd > d.seq {
			return true
		}
	}
	return l.cut && !l.from.IsZero() && at.Before(l.from) && l.lastEnd >= 0
}

// leadLog brings the lead transcript at path up to date and returns what is
// known. It is nil when the file can't be read.
func (r *Reader) leadLog(path string) *leadLog {
	r.mu.Lock()
	log := r.logs[path]
	if log == nil {
		log = newLeadLog()
		r.logs[path] = log
	}
	r.touched["log:"+path] = true
	r.mu.Unlock()

	log.mu.Lock()
	defer log.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	if log.file != nil && (!os.SameFile(log.file, info) || info.Size() < log.offset) {
		log.reset() // replaced or cut short: start again
	}
	size := info.Size()
	if size == log.offset || (log.file != nil && size == log.file.Size()) {
		log.file = info
		return log // nothing new, or only the same unfinished line
	}
	start, cut := log.offset, false
	if size-start > maxLeadScan {
		// A first read of a big file, or far more added than one poll could
		// see written: start from the end.
		log.reset()
		start, cut = size-maxLeadScan, true
	}
	data, err := readRange(path, start, size)
	r.mu.Lock()
	r.reads++
	r.bytes += int64(len(data))
	r.mu.Unlock()
	if err != nil {
		return nil
	}
	if cut {
		log.cut = true
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		if int64(len(data)) >= maxLeadScan {
			log.offset = size // one huge line: pass over it
		}
		log.file = info
		return log // a line still being written: wait for its end
	}
	lines := bytes.Split(data[:end], []byte("\n"))
	if cut {
		lines = lines[1:] // the first line is cut in half
	}
	for _, line := range lines {
		log.take(bytes.TrimSpace(line))
	}
	log.offset, log.file = start+int64(end)+1, info
	return log
}

// readRange reads bytes [start, end) of a file.
func readRange(path string, start, end int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, end-start)
	n, err := f.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:n], nil
}

// logRecord is the part of a lead transcript line that is used.
type logRecord struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		StopReason string          `json:"stop_reason"`
		Content    json.RawMessage `json:"content"`
	} `json:"message"`
	Attachment struct {
		Type   string `json:"type"`
		Prompt string `json:"prompt"`
	} `json:"attachment"`
}

// Markers that a record is a message from a worker, as they appear in the
// text. In the raw JSON line the angle brackets may be written as < and
// the quote is escaped, so the cheap filter looks for the middle part only.
const (
	agentMessageMark = `<agent-message from="`
	taskIDMark       = `<task-id>`
)

var (
	rawAgentMessageMark = []byte(`agent-message from=`)
	rawTaskIDMark       = []byte(`task-id`)
	rawEndTurn          = []byte(`"end_turn"`)
)

// take learns from one line of the lead's transcript.
func (l *leadLog) take(line []byte) {
	if len(line) == 0 {
		return
	}
	seq := l.seq
	l.seq++
	isEnd := bytes.Contains(line, rawEndTurn)
	isMsg := bytes.Contains(line, rawAgentMessageMark) || bytes.Contains(line, rawTaskIDMark)
	needFrom := l.cut && l.from.IsZero()
	if !isEnd && !isMsg && !needFrom {
		return // cheap filter: most lines are none of these
	}
	var rec logRecord
	if json.Unmarshal(line, &rec) != nil {
		return // cut or not ours
	}
	at, _ := time.Parse(time.RFC3339Nano, rec.Timestamp)
	if needFrom && !at.IsZero() {
		l.from = at
	}
	if rec.Type == "assistant" && rec.Message.StopReason == "end_turn" {
		l.lastEnd = seq
		return
	}
	if !isMsg || at.IsZero() {
		return
	}
	var text string
	switch rec.Type {
	case "user":
		// Only a plain text message: a tool result (a list) that happens to
		// quote these words is not a delivery.
		if json.Unmarshal(rec.Message.Content, &text) != nil {
			return
		}
	case "attachment":
		if rec.Attachment.Type != "queued_command" {
			return
		}
		text = rec.Attachment.Prompt
	default:
		return // queue-operation lines are the queue, not the delivery
	}
	for _, id := range messageAgents(text) {
		if _, ok := l.deliveries[id]; !ok && len(l.deliveries) >= maxLogAgents {
			continue
		}
		ds := append(l.deliveries[id], delivery{seq, at})
		if len(ds) > maxDeliveries {
			ds = ds[len(ds)-maxDeliveries:]
		}
		l.deliveries[id] = ds
	}
}

// messageAgents is the agent ids a delivered message names, as
// <agent-message from="<id>"> or <task-id><id></task-id>.
func messageAgents(text string) []string {
	var ids []string
	for _, mark := range []struct{ open, close string }{{agentMessageMark, `"`}, {taskIDMark, `</task-id>`}} {
		rest := text
		for {
			i := strings.Index(rest, mark.open)
			if i < 0 {
				break
			}
			rest = rest[i+len(mark.open):]
			j := strings.Index(rest, mark.close)
			if j < 0 {
				break
			}
			if id := rest[:j]; validAgentID(id) {
				ids = append(ids, id)
			}
			rest = rest[j:]
		}
	}
	return ids
}

// validAgentID is true for a short id of letters, digits, - and _.
func validAgentID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
