package tmuxdesk

import (
	"encoding/binary"
	"errors"

	"golang.org/x/sys/unix"
)

func readArgv(pid int) ([]string, error) {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil, err
	}
	if len(raw) < 4 {
		return nil, errors.New("short answer")
	}
	argc := int(binary.LittleEndian.Uint32(raw[:4]))
	rest := raw[4:]
	i := 0
	for i < len(rest) && rest[i] != 0 {
		i++
	}
	for i < len(rest) && rest[i] == 0 {
		i++
	}
	var argv []string
	start := i
	for ; i < len(rest) && len(argv) < argc; i++ {
		if rest[i] == 0 {
			argv = append(argv, string(rest[start:i]))
			start = i + 1
		}
	}
	if len(argv) != argc {
		return nil, errors.New("the argument list was cut off")
	}
	return argv, nil
}
