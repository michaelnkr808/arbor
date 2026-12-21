package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const MailDropDir = "mail-drop"

const maxMailDropFile = 256 << 10

type MailDrop struct {
	ID      string    `json:"id"`
	Project string    `json:"project"`
	To      string    `json:"to"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
}

func (w *Workspace) MailDropRoot() string { return filepath.Join(w.home, MailDropDir) }

var dropNameForm = regexp.MustCompile(`^([0-9a-f]{16})-([A-Za-z0-9][A-Za-z0-9_-]{0,40})\.json$`)

func dropName(d MailDrop) string { return d.ID + "-" + d.To + ".json" }

func WriteMailDrop(dir string, d MailDrop) error {
	if !heldIDForm.MatchString(d.ID) {
		return errors.New("not a message id Arbor writes")
	}
	if !dropNameForm.MatchString(dropName(d)) {
		return errors.New("not an agent name Arbor writes")
	}
	data, err := marshalHeld(d)
	if err != nil {
		return err
	}
	if len(data) > maxMailDropFile {
		return fmt.Errorf("the message is larger than %d KiB", maxMailDropFile>>10)
	}
	tmp := filepath.Join(dir, "."+d.ID+".tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return werr
	}
	final := filepath.Join(dir, dropName(d))
	if _, err := os.Lstat(final); err == nil {
		_ = os.Remove(tmp)
		return fs.ErrExist
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func nextDropID(dir string) string {
	n := uint64(time.Now().UnixNano())
	if entries, err := readSomeOf(dir, maxDropNames); err == nil {
		for _, e := range entries {
			name := strings.TrimPrefix(e.Name(), ".")
			if len(name) < 16 {
				continue
			}
			if v, err := strconv.ParseUint(name[:16], 16, 64); err == nil && v >= n {
				n = v + 1
			}
		}
	}
	return fmt.Sprintf("%016x", n)
}

func LeaveMailDrop(dir string, d MailDrop) (MailDrop, error) {
	var err error
	for range 8 {
		d.ID = nextDropID(dir)
		if err = WriteMailDrop(dir, d); !errors.Is(err, fs.ErrExist) {
			return d, err
		}
	}
	return d, err
}

type MailDropFile struct {
	Agent string
	To    string
	Path  string
}

func (w *Workspace) MailDrops(agents, skipTo map[string]bool, most int) ([]MailDropFile, map[string][]string, error) {
	root := w.MailDropRoot()
	names := make([]string, 0, len(agents))
	for name := range agents {
		names = append(names, name)
	}
	sort.Strings(names)
	per := map[string][]MailDropFile{}
	waiting := map[string][]string{}
	var firstErr error
	for _, name := range names {
		dir := filepath.Join(root, name)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !info.IsDir() {
			continue
		}
		entries, err := readSomeOf(dir, maxDropNames)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		var files []MailDropFile
		for _, e := range entries {
			n := e.Name()
			sub := dropNameForm.FindStringSubmatch(n)
			if sub == nil {
				if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > mailDropGrace {
					_ = os.RemoveAll(filepath.Join(dir, n))
				}
				continue
			}
			if skipTo[sub[2]] {
				if !slices.Contains(waiting[name], sub[2]) {
					waiting[name] = append(waiting[name], sub[2])
				}
				continue
			}
			files = append(files, MailDropFile{Agent: name, To: sub[2], Path: filepath.Join(dir, n)})
		}
		sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
		per[name] = files
	}
	var out []MailDropFile
	for round := 0; len(out) < most; round++ {
		took := false
		for _, name := range names {
			if round < len(per[name]) && len(out) < most {
				out = append(out, per[name][round])
				took = true
			}
		}
		if !took {
			break
		}
	}
	return out, waiting, firstErr
}

func (w *Workspace) FullMailboxes() (all bool, to map[string]bool) {
	_, mail, problem := w.LoadHeldMail()
	if problem != "" {
		return false, nil
	}
	if len(mail) >= maxMail {
		return true, nil
	}
	n := map[string]int{}
	for _, m := range mail {
		n[m.To]++
	}
	to = map[string]bool{}
	for name, c := range n {
		if c >= MaxMailPerAgent {
			to[name] = true
		}
	}
	return false, to
}

const (
	maxDropNames  = 1024
	mailDropGrace = 10 * time.Minute
)

func readSomeOf(dir string, n int) ([]os.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(n)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return entries, err
}

func (w *Workspace) DropStaleMail(keep map[string]bool) error {
	root := w.MailDropRoot()
	entries, err := readSomeOf(root, maxDropNames)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || keep[e.Name()] || time.Since(info.ModTime()) <= mailDropGrace {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, e.Name()))
	}
	return nil
}

func TakeMailDrop(path string) (MailDrop, error) {
	taken := path + ".taken"
	if err := os.Rename(path, taken); err != nil {
		return MailDrop{}, err
	}
	defer os.Remove(taken)
	f, err := os.OpenFile(taken, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return MailDrop{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return MailDrop{}, err
	case !fi.Mode().IsRegular():
		return MailDrop{}, errors.New("not a plain file")
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return MailDrop{}, errors.New("not your own file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxMailDropFile+1))
	if err != nil {
		return MailDrop{}, err
	}
	if len(data) > maxMailDropFile {
		return MailDrop{}, fmt.Errorf("larger than %d KiB", maxMailDropFile>>10)
	}
	var d MailDrop
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&d); err != nil {
		return MailDrop{}, errors.New("not a message Arbor can read")
	}
	if !heldIDForm.MatchString(d.ID) || filepath.Base(path) != dropName(d) || d.At.IsZero() {
		return MailDrop{}, errors.New("not a message Arbor wrote")
	}
	return d, nil
}
