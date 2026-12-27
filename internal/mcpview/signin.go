package mcpview

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/michaelnkr808/arbor/internal/filelock"
)

// This file keeps what Arbor has said about signing in to a remote MCP
// server: which servers the person turned the notice off for, and which
// server and program pairs it was said for already. It is a small file in
// Arbor's home; no token or value of a server is ever in it.

const (
	signInFile    = "mcp-signin.json"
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
	data, err := io.ReadAll(io.LimitReader(f, filelock.MaxMemory+1))
	if err != nil || len(data) > filelock.MaxMemory {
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

var errSignInBusy = errors.New("another Arbor window is saving " + signInFile + ", try again")

func changeSignIn(home string, change func(*SignIn)) error {
	return filelock.UpdateMemory(filepath.Join(home, signInFile), errSignInBusy, func(s *SignIn) {
		change(s)
		sort.Strings(s.Off)
		sort.Strings(s.Told)
		if len(s.Told) > maxSignInKeys {
			s.Told = s.Told[len(s.Told)-maxSignInKeys:]
		}
	})
}

func TakeSignInSetAside(home string) string {
	return filelock.TakeSetAside(filepath.Join(home, signInFile))
}

// SetSignInOff turns the notice off (or on again) for a server, for every
// program, and saves it.
func SetSignInOff(home, name string, off bool) error {
	return changeSignIn(home, func(s *SignIn) {
		s.Off = slices.DeleteFunc(s.Off, func(n string) bool { return n == name })
		if off {
			s.Off = append(s.Off, name)
		}
	})
}

// MarkSignInTold saves that the notice was said for these servers and
// program.
func MarkSignInTold(home, program string, names ...string) error {
	return changeSignIn(home, func(s *SignIn) {
		for _, n := range names {
			if k := SignInKey(program, n); !slices.Contains(s.Told, k) {
				s.Told = append(s.Told, k)
			}
		}
	})
}
