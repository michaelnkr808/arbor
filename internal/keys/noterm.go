package keys

import "syscall"

// NoTerminal is the process attributes for a program Arbor starts that must
// not touch Arbor's screen: a session and process group of its own, so it has
// no controlling terminal. git, ssh or sudo asking for a password then can't
// draw a prompt over Arbor and wait for an answer; opening /dev/tty fails and
// they give up. The group's id is the program's pid, so ending the whole group
// is syscall.Kill(-pid, ...).
func NoTerminal() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
