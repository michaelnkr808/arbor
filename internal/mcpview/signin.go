package mcpview

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
)

var signInMu sync.Mutex

// This file keeps what Arbor has said about signing in to a remote MCP
// server: which servers the person turned the notice off for, and which
// server and program pairs it was said for already. It is a small file in
// Arbor's home; no token or value of a server is ever in it.

const (
	signInFile    = "mcp-signin.json"
	maxSignInRead = 1 << 20
	maxSignInKeys = 2000
)

// SignIn is the saved state of the sign-in notice.
type SignIn struct {
	Off  []string `json:"off,omitempty"`
	Told []string `json:"told,omitempty"`
}

// SignInKey names a server for a program, as the saved state does.
func SignInKey(program, name string) string { return program + "\x00" + name }

// LoadSignIn reads the saved state; a missing or unreadable file is empty.
func LoadSignIn(home string) SignIn {
	f, err := os.Open(filepath.Join(home, signInFile))
	if err != nil {
		return SignIn{}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSignInRead+1))
	if err != nil || len(data) > maxSignInRead {
		return SignIn{}
	}
	var s SignIn
	if json.Unmarshal(data, &s) != nil {
		return SignIn{}
	}
	return s
}

// NoticeOff reports whether the notice is turned off for the server.
func (s SignIn) NoticeOff(name string) bool { return slices.Contains(s.Off, name) }

// WasTold reports whether the notice was already said for the server and
// program.
func (s SignIn) WasTold(program, name string) bool {
	return slices.Contains(s.Told, SignInKey(program, name))
}

func saveSignIn(home string, s SignIn) error {
	sort.Strings(s.Off)
	sort.Strings(s.Told)
	if len(s.Told) > maxSignInKeys {
		s.Told = s.Told[len(s.Told)-maxSignInKeys:]
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, signInFile+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(home, signInFile)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// SetSignInOff turns the notice off (or on again) for a server, for every
// program, and saves it.
func SetSignInOff(home, name string, off bool) error {
	signInMu.Lock()
	defer signInMu.Unlock()
	s := LoadSignIn(home)
	s.Off = slices.DeleteFunc(s.Off, func(n string) bool { return n == name })
	if off {
		s.Off = append(s.Off, name)
	}
	return saveSignIn(home, s)
}

// MarkSignInTold saves that the notice was said for these servers and
// program.
func MarkSignInTold(home, program string, names ...string) error {
	signInMu.Lock()
	defer signInMu.Unlock()
	s := LoadSignIn(home)
	for _, n := range names {
		if k := SignInKey(program, n); !slices.Contains(s.Told, k) {
			s.Told = append(s.Told, k)
		}
	}
	return saveSignIn(home, s)
}
