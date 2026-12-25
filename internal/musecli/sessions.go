package musecli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	maxLock = 256
	maxFile = 64 << 20
	maxRow  = 16 << 20
)

var idShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func IDShaped(id string) bool { return idShape.MatchString(id) }

func DataDir(home string) string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "muse")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "muse")
}

func Host() string {
	h, _ := os.Hostname()
	return h
}

type lock struct {
	pid  int
	host string
	at   time.Time
}

func readLock(dir string) (lock, bool) {
	f, err := os.Open(filepath.Join(dir, ".session.lock"))
	if err != nil {
		return lock{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return lock{}, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLock+1))
	if err != nil || len(data) > maxLock {
		return lock{}, false
	}
	l := lock{at: info.ModTime()}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		switch {
		case !ok:
		case k == "pid":
			l.pid, _ = strconv.Atoi(v)
		case k == "host":
			l.host = v
		}
	}
	return l, true
}

var metadataMark = []byte(`"kind":"metadata"`)

func workspaceOf(dir string) string {
	w, _ := workspaceRead(dir)
	return w
}

func workspaceRead(dir string) (string, error) {
	f, err := os.Open(filepath.Join(dir, "session.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxFile))
	sc.Buffer(make([]byte, 0, 64<<10), maxRow)
	last := ""
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), metadataMark) {
			continue
		}
		var rec struct {
			Payload struct {
				Kind   string `json:"kind"`
				Record struct {
					WorkspaceRoot string `json:"workspace_root"`
				} `json:"record"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &rec) == nil && rec.Payload.Kind == "metadata" && rec.Payload.Record.WorkspaceRoot != "" {
			last = rec.Payload.Record.WorkspaceRoot
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return last, nil
}

func sameFolder(a, b string) bool {
	if a == "" || b == "" || !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

func dayDirs(data string, since time.Time) []string {
	out, _ := dayDirsRead(data, since, false)
	return out
}

func dayDirsRead(data string, since time.Time, strict bool) ([]string, error) {
	var out []string
	from := since.Add(-48 * time.Hour)
	var failed error
	readDir := func(p string) []os.DirEntry {
		es, err := os.ReadDir(p)
		if err != nil && strict && failed == nil && !(p == filepath.Join(data, "sessions") && errors.Is(err, fs.ErrNotExist)) {
			failed = err
		}
		return es
	}
	years := readDir(filepath.Join(data, "sessions"))
	for _, y := range years {
		yn, err := strconv.Atoi(y.Name())
		if err != nil || !y.IsDir() || yn < from.Year() {
			continue
		}
		months := readDir(filepath.Join(data, "sessions", y.Name()))
		for _, mo := range months {
			mn, err := strconv.Atoi(mo.Name())
			if err != nil || !mo.IsDir() {
				continue
			}
			days := readDir(filepath.Join(data, "sessions", y.Name(), mo.Name()))
			for _, d := range days {
				dn, err := strconv.Atoi(d.Name())
				if err != nil || !d.IsDir() {
					continue
				}
				if time.Date(yn, time.Month(mn), dn, 23, 59, 59, 0, time.Local).Before(from) {
					continue
				}
				out = append(out, filepath.Join(data, "sessions", y.Name(), mo.Name(), d.Name()))
			}
		}
	}
	if failed != nil {
		return nil, failed
	}
	return out, nil
}

func sessionDir(data, id string) string {
	if data == "" || !IDShaped(id) {
		return ""
	}
	found, _ := filepath.Glob(filepath.Join(data, "sessions", "[0-9]*", "[0-9]*", "[0-9]*", id))
	if len(found) != 1 {
		return ""
	}
	if info, err := os.Stat(found[0]); err != nil || !info.IsDir() {
		return ""
	}
	return found[0]
}

func Learned(data, dir string, since time.Time, ended []string, pane int, host string) string {
	if data == "" || pane <= 1 || host == "" || since.IsZero() {
		return ""
	}
	var ids []string
	for _, day := range dayDirs(data, since) {
		entries, _ := os.ReadDir(day)
		for _, e := range entries {
			if !e.IsDir() || !IDShaped(e.Name()) || slices.Contains(ended, e.Name()) {
				continue
			}
			l, ok := readLock(filepath.Join(day, e.Name()))
			if !ok || l.pid != pane || l.host != host && !holds(l) {
				continue
			}
			if sameFolder(workspaceOf(filepath.Join(day, e.Name())), dir) {
				ids = append(ids, e.Name())
			}
		}
	}
	if len(ids) != 1 {
		return ""
	}
	return ids[0]
}

type heldLock struct {
	dir string
	at  time.Time
}

func (k heldLock) before(start time.Time) bool { return start.After(k.at.Add(time.Second)) }

type Locks struct {
	byPID  map[int][]heldLock
	unread []heldLock
	procs  map[int]proc
	err    error
}

func ReadLocks(data string, pids ...int) Locks {
	procs, since := map[int]proc{}, time.Time{}
	for _, pid := range pids {
		if pid <= 1 || !alive(pid) {
			continue
		}
		if p, ok := procOf(pid); ok && p.isMuse() {
			procs[pid] = p
			if len(procs) == 1 || p.start.Before(since) {
				since = p.start
			}
		}
	}
	if len(procs) == 0 {
		return Locks{}
	}
	l := ReadLocksSince(data, since)
	l.procs = procs
	return l
}

func ReadLocksSince(data string, since time.Time) Locks {
	l := Locks{byPID: map[int][]heldLock{}}
	if data == "" {
		l.err = errors.New("Arbor doesn't know Muse Code's folder")
		return l
	}
	var days []string
	if days, l.err = dayDirsRead(data, time.Time{}, true); l.err != nil {
		return l
	}
	for _, day := range days {
		entries, err := os.ReadDir(day)
		if err != nil {
			l.err = err
			return l
		}
		for _, e := range entries {
			if !e.IsDir() || !IDShaped(e.Name()) {
				continue
			}
			held := heldLock{dir: filepath.Join(day, e.Name())}
			info, err := os.Lstat(filepath.Join(held.dir, ".session.lock"))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			held.at = time.Now()
			if err == nil && info.Mode().IsRegular() {
				held.at = info.ModTime()
			}
			if held.before(since) {
				continue
			}
			k, ok := readLock(held.dir)
			if !ok {
				if _, err := os.Lstat(filepath.Join(held.dir, ".session.lock")); !errors.Is(err, fs.ErrNotExist) {
					l.unread = append(l.unread, held)
				}
				continue
			}
			if held.at = k.at; k.pid > 1 {
				l.byPID[k.pid] = append(l.byPID[k.pid], held)
			}
		}
	}
	return l
}

func (l Locks) Held(dir string, pid int, ended []string) (id, why string) {
	if pid <= 1 || !alive(pid) {
		return "", "its process is not running"
	}
	p, ok := l.procs[pid]
	if !ok {
		return "", "Arbor can't confirm that its process is Muse Code"
	}
	open, err := l.since(pid, p.start)
	switch {
	case err != nil:
		return "", "it couldn't read Muse Code's session locks (" + err.Error() + ")"
	case len(open) == 0:
		return "", "no session lock of Muse Code's names its process"
	case len(open) > 1:
		return "", "more than one session lock of Muse Code's names its process"
	case !sameFolder(workspaceOf(open[0].dir), dir):
		return "", "the session its process has open is not one of this agent's folder"
	}
	id = filepath.Base(open[0].dir)
	if slices.Contains(ended, id) {
		return "", "its process has a session open that :close ended"
	}
	return id, ""
}

func (l Locks) OpenBy(pid int) int {
	p, ok := l.procs[pid]
	if !ok {
		return 0
	}
	open, err := l.since(pid, p.start)
	if err != nil {
		return 0
	}
	return len(open)
}

func (l Locks) Left(pid int, since time.Time) ([]string, error) {
	left, err := l.since(pid, since)
	var ids []string
	for _, k := range left {
		ids = append(ids, filepath.Base(k.dir))
	}
	return ids, err
}

func (l Locks) since(pid int, start time.Time) ([]heldLock, error) {
	if l.err != nil {
		return nil, l.err
	}
	for _, k := range l.unread {
		if !k.before(start) {
			return nil, errors.New("the lock of Muse Code's session " + filepath.Base(k.dir) + " can't be read")
		}
	}
	return slices.DeleteFunc(slices.Clone(l.byPID[pid]), func(k heldLock) bool { return k.before(start) }), nil
}

func Names(data, id string, pid int) bool {
	s := sessionDir(data, id)
	if s == "" || pid <= 1 {
		return false
	}
	l, ok := readLock(s)
	return ok && l.pid == pid
}

func Began(data, dir string, since time.Time, ended []string) ([]string, error) {
	if data == "" {
		return nil, errors.New("Arbor doesn't know Muse Code's folder")
	}
	days, err := dayDirsRead(data, since, true)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, day := range days {
		entries, err := os.ReadDir(day)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() || !IDShaped(e.Name()) || slices.Contains(ended, e.Name()) {
				continue
			}
			w, err := workspaceRead(filepath.Join(day, e.Name()))
			if err != nil {
				return nil, err
			}
			if !sameFolder(w, dir) {
				continue
			}
			info, err := os.Stat(filepath.Join(day, e.Name(), "session.jsonl"))
			if err != nil {
				return nil, err
			}
			if !info.ModTime().Before(since) {
				ids = append(ids, e.Name())
			}
		}
	}
	return ids, nil
}

func Refusal(data, id, dir string, own int, host string) string {
	s := sessionDir(data, id)
	if s == "" || !sameFolder(workspaceOf(s), dir) {
		return "Arbor can't find Muse Code's session " + id + " in this agent's folder, so it will not resume it"
	}
	l, ok := readLock(s)
	switch {
	case !ok || l.pid <= 1 || l.pid == own:
		return ""
	case holds(l):
		return "Muse Code's session " + id + " is open in another Muse Code right now (process " + strconv.Itoa(l.pid) + "), so Arbor will not open it a second time"
	case l.host != host && onSharedDisk(s):
		return "Muse Code's session " + id + " may be open on another computer: its lock names " + strconv.Quote(l.host) + ", and Muse Code's folder is on a disk other computers can use, so Arbor leaves it as it is. If it is not open anywhere, open it once yourself (muse resume " + id + ") and quit, then try again"
	}
	return ""
}

func SessionFile(data, id string) string {
	if s := sessionDir(data, id); s != "" {
		return filepath.Join(s, "session.jsonl")
	}
	return ""
}

func holds(l lock) bool {
	if !alive(l.pid) {
		return false
	}
	p, ok := procOf(l.pid)
	if !ok {
		return true
	}
	return p.isMuse() && !p.start.After(l.at.Add(time.Second))
}

var alive = func(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

type proc struct {
	name  string
	start time.Time
}

func (p proc) isMuse() bool { return filepath.Base(p.name) == "muse" }

var procOf = func(pid int) (proc, bool) {
	cmd := exec.Command("ps", "-o", "lstart=,comm=", "-p", strconv.Itoa(pid))
	cmd.Env = []string{"TZ=UTC", "LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	if err != nil {
		return proc{}, false
	}
	return readProc(string(out))
}

func readProc(line string) (proc, bool) {
	f := strings.Fields(line)
	if len(f) < 6 {
		return proc{}, false
	}
	start, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[:5], " "), time.UTC)
	if err != nil {
		return proc{}, false
	}
	return proc{name: strings.Join(f[5:], " "), start: start}, true
}
