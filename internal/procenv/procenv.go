package procenv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
)

var ErrCannotTell = errors.New("the process's arguments and environment can't be read")

type Process struct {
	Argv []string
	Env  []string
}

type Presence int

const (
	Absent Presence = iota
	Present
	Unclear
)

func (p Process) Lookup(name string) (string, Presence) {
	value, seen := "", 0
	for _, kv := range p.Env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k != name {
			continue
		}
		value, seen = v, seen+1
	}
	switch seen {
	case 0:
		return "", Absent
	case 1:
		return value, Present
	}
	return "", Unclear
}

func Read(pid int) (Process, error) {
	if pid <= 1 {
		return Process{}, ErrCannotTell
	}
	return read(pid)
}

func parseProcargs2(raw []byte) (Process, error) {
	if len(raw) < 4 {
		return Process{}, ErrCannotTell
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 || argc < 1 {
		return Process{}, ErrCannotTell
	}
	for i < len(rest) && rest[i] == 0 {
		i++
	}
	var p Process
	for len(p.Argv) < argc {
		end := bytes.IndexByte(rest[i:], 0)
		if end < 0 {
			return Process{}, ErrCannotTell
		}
		p.Argv = append(p.Argv, string(rest[i:i+end]))
		i += end + 1
	}
	for {
		if i >= len(rest) {
			return Process{}, ErrCannotTell
		}
		end := bytes.IndexByte(rest[i:], 0)
		if end < 0 {
			return Process{}, ErrCannotTell
		}
		if end == 0 {
			return p, nil
		}
		p.Env = append(p.Env, string(rest[i:i+end]))
		i += end + 1
	}
}

func parseProc(cmdline, environ []byte) (Process, error) {
	if len(cmdline) == 0 || cmdline[len(cmdline)-1] != 0 {
		return Process{}, ErrCannotTell
	}
	if len(environ) > 0 && environ[len(environ)-1] != 0 {
		return Process{}, ErrCannotTell
	}
	p := Process{Argv: strings.Split(string(cmdline[:len(cmdline)-1]), "\x00")}
	if len(environ) > 0 {
		p.Env = strings.Split(string(environ[:len(environ)-1]), "\x00")
	}
	return p, nil
}
