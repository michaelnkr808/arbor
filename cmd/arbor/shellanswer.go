package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	shellAnswerFile  = "login-path.json"
	shellAnswerLife  = 10 * time.Minute
	shellSilenceLife = 30 * time.Second
	maxShellAnswer   = 256 << 10
)

type shellAnswer struct {
	Shell    string    `json:"shell"`
	UserHome string    `json:"user_home"`
	Path     string    `json:"path,omitempty"`
	Found    []string  `json:"found,omitempty"`
	Silent   bool      `json:"silent,omitempty"`
	At       time.Time `json:"at"`
}

func (a shellAnswer) usable(shell, userHome string, now time.Time) bool {
	life := shellAnswerLife
	if a.Silent {
		life = shellSilenceLife
	}
	age := now.Sub(a.At)
	return a.Shell == shell && a.UserHome == userHome && age >= 0 && age < life
}

func readShellAnswer(file string) shellAnswer {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return shellAnswer{}
	}
	f, err := os.Open(file)
	if err != nil {
		return shellAnswer{}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxShellAnswer))
	var a shellAnswer
	if err != nil || json.Unmarshal(data, &a) != nil {
		return shellAnswer{}
	}
	a.Path = absoluteFolders(a.Path)
	return a
}

func writeShellAnswer(file string, a shellAnswer) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "login-path-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
