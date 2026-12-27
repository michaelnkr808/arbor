package machines

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/filelock"
)

// This file is the saved machines: machines.json in Arbor's home.
//
// The idea in plain words: the owner tells Arbor once which other computers
// to watch (":machine add studio studio.local"), and Arbor keeps that list in a
// small file only the owner can read. Each entry is a short name for the list,
// the ssh destination Arbor connects to, and, when arbor is not in one of the
// usual places there, the path of arbor on that machine.

// FileName is the name of the saved list in Arbor's home.
const FileName = "machines.json"

// MaxName is the longest a machine's name may be.
const MaxName = 24

// maxDest and maxArborPath bound the other two fields.
const (
	maxDest      = 255
	maxArborPath = 1024
)

// Machine is one saved machine.
type Machine struct {
	// Name is the short name the list shows: lower-case letters, digits and
	// dashes, 1 to MaxName long, unique.
	Name string `json:"name"`
	// Dest is the ssh destination: a host name, user@host, or an alias from
	// the owner's ssh config.
	Dest string `json:"dest"`
	// Arbor is the path of arbor on that machine; "" tries the usual places
	// (see RemoteCommand).
	Arbor string `json:"arbor,omitempty"`
}

// savedFile is the file's shape.
type savedFile struct {
	Machines []Machine `json:"machines"`
}

// CheckName says why a name can't be a machine's name, or nil.
func CheckName(name string) error {
	if name == "" || len(name) > MaxName {
		return fmt.Errorf("a machine's name is 1 to %d characters", MaxName)
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return errors.New("a machine's name is lower-case letters, digits and dashes")
		}
	}
	return nil
}

// CheckDest says why a text can't be an ssh destination, or nil. A leading
// "-" is refused because ssh would read it as an option, and spaces and
// control characters because no host name or alias has them.
func CheckDest(dest string) error {
	switch {
	case dest == "":
		return errors.New("the ssh destination is empty")
	case len(dest) > maxDest:
		return fmt.Errorf("the ssh destination is longer than %d characters", maxDest)
	case !utf8.ValidString(dest):
		return errors.New("the ssh destination is not text")
	case strings.HasPrefix(dest, "-"):
		return errors.New("the ssh destination can't start with -")
	case strings.IndexFunc(dest, func(r rune) bool { return r == ' ' || !unicode.IsPrint(r) }) >= 0:
		return errors.New("the ssh destination can't hold spaces or control characters")
	}
	return nil
}

// CheckArborPath says why a text can't be the path of arbor on the other
// machine, or nil. "" is fine (the usual places are tried). It must be an
// absolute path, since nothing expands ~ or $HOME in it.
func CheckArborPath(p string) error {
	switch {
	case p == "":
		return nil
	case len(p) > maxArborPath:
		return fmt.Errorf("the path of arbor is longer than %d characters", maxArborPath)
	case !utf8.ValidString(p):
		return errors.New("the path of arbor is not text")
	case !strings.HasPrefix(p, "/"):
		return errors.New("the path of arbor must start with / (a full path on that machine)")
	case strings.IndexFunc(p, func(r rune) bool { return r != ' ' && !unicode.IsPrint(r) }) >= 0:
		return errors.New("the path of arbor can't hold control characters")
	}
	return nil
}

// Check says why a machine can't be saved, or nil.
func (m Machine) Check() error {
	if err := CheckName(m.Name); err != nil {
		return err
	}
	if err := CheckDest(m.Dest); err != nil {
		return err
	}
	return CheckArborPath(m.Arbor)
}

// Load reads the saved list. A missing file is an empty list. A file that
// can't be read, or holds a machine that does not pass Check or a name twice,
// is an error (and no list).
func Load(path string) ([]Machine, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseList(data)
}

func parseList(data []byte) ([]Machine, error) {
	var f savedFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s is not readable: %w", FileName, err)
	}
	seen := map[string]bool{}
	for _, m := range f.Machines {
		if err := m.Check(); err != nil {
			return nil, fmt.Errorf("%s: %q: %w", FileName, m.Name, err)
		}
		if seen[m.Name] {
			return nil, fmt.Errorf("%s: the name %q is there twice", FileName, m.Name)
		}
		seen[m.Name] = true
	}
	return f.Machines, nil
}

var ErrBusy = errors.New("another Arbor window is saving the machines, try again")

func Change(path string, change func([]Machine) ([]Machine, error)) ([]Machine, error) {
	var next []Machine
	err := filelock.Update(path, ErrBusy, func(now []byte) ([]byte, error) {
		var list []Machine
		if now != nil {
			var err error
			if list, err = parseList(now); err != nil {
				return nil, filelock.Unreadable(path, err)
			}
		}
		var err error
		if next, err = change(list); err != nil {
			return nil, err
		}
		return listFile(next)
	})
	if err != nil {
		return nil, err
	}
	return next, nil
}

// Save writes the list, readable by the owner only (0600). It writes a temp
// file next to it and renames it over, so a crash never leaves half a file.
func Save(path string, list []Machine) error {
	data, err := listFile(list)
	if err != nil {
		return err
	}
	return filelock.Replace(path, data)
}

func listFile(list []Machine) ([]byte, error) {
	if list == nil {
		list = []Machine{}
	}
	data, err := json.MarshalIndent(savedFile{Machines: list}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Added is the list with m added at the end, or why it can't be.
func Added(list []Machine, m Machine) ([]Machine, error) {
	if err := m.Check(); err != nil {
		return nil, err
	}
	for _, have := range list {
		if have.Name == m.Name {
			return nil, fmt.Errorf("there is already a machine called %s (:machine remove %s first)", m.Name, m.Name)
		}
	}
	return append(append([]Machine{}, list...), m), nil
}

// Removed is the list without the machine called name; false when there is
// none.
func Removed(list []Machine, name string) ([]Machine, bool) {
	out := make([]Machine, 0, len(list))
	found := false
	for _, m := range list {
		if m.Name == name {
			found = true
			continue
		}
		out = append(out, m)
	}
	return out, found
}
