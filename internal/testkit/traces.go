package testkit

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

const privateVar = "TESTKIT_PRIVATE_DIR"

func keepTracesOut() func() {
	if held := os.Getenv(privateVar); held != "" && os.Getenv("TMUX_TMPDIR") != "" {
		if _, err := os.Stat(held); err == nil {
			return func() {}
		}
	}
	dir, err := os.MkdirTemp("/tmp", "art")
	if err != nil {
		panic(err)
	}
	if err := writeZshFiles(dir); err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	tmux, _ := exec.LookPath("tmux")
	set := map[string]string{"HISTFILE": "", "SHELL_SESSIONS_DISABLE": "1", "ZDOTDIR": dir, privateVar: dir}
	if os.Getenv("TMUX_TMPDIR") == "" {
		set["TMUX_TMPDIR"] = dir
	}
	var restore []func()
	for name, value := range set {
		old, was := os.LookupEnv(name)
		restore = append(restore, func() {
			if was {
				os.Setenv(name, old)
			} else {
				os.Unsetenv(name)
			}
		})
		os.Setenv(name, value)
	}
	return func() {
		stopServers(tmux, dir)
		os.RemoveAll(dir)
		for _, r := range restore {
			r()
		}
	}
}

func writeZshFiles(dir string) error {
	for name, after := range map[string]string{".zshenv": "", ".zprofile": "", ".zshrc": "HISTFILE=\n", ".zlogin": "HISTFILE=\n"} {
		body := "[ ! -f \"$HOME/" + name + "\" ] || . \"$HOME/" + name + "\"\n" + after
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func stopServers(tmux, dir string) {
	if tmux == "" {
		return
	}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&fs.ModeSocket != 0 {
			_ = exec.Command(tmux, "-S", path, "kill-server").Run()
		}
		return nil
	})
}
