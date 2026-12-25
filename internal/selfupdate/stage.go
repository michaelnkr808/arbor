package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const stagePrefix = ".arbor-update-"

var errInUse = errors.New("in use")

func makeStage(dir string) (stage string, done func(), err error) {
	for range 10 {
		if stage, err = os.MkdirTemp(dir, stagePrefix); err != nil {
			return "", nil, err
		}
		held, err := holdStage(stage)
		if errors.Is(err, errInUse) || errors.Is(err, os.ErrNotExist) {
			os.RemoveAll(stage)
			continue
		}
		return stage, func() {
			os.RemoveAll(stage)
			if held != nil {
				held.Close()
			}
		}, nil
	}
	return "", nil, errInUse
}

func holdStage(stage string) (*os.File, error) {
	f, err := os.OpenFile(stage, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if errors.Is(err, syscall.EWOULDBLOCK) {
		err = errInUse
	}
	if err == nil {
		var opened, there os.FileInfo
		if opened, err = f.Stat(); err == nil {
			there, err = os.Lstat(stage)
		}
		if err == nil && (!os.SameFile(opened, there) || !mine(opened)) {
			err = os.ErrNotExist
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (u *Updater) clearStages() {
	if u.Install.Kind != Download {
		return
	}
	dir := filepath.Dir(u.Install.Path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		number, ours := strings.CutPrefix(e.Name(), stagePrefix)
		if !ours || number == "" || strings.Trim(number, "0123456789") != "" || !e.IsDir() {
			continue
		}
		stage := filepath.Join(dir, e.Name())
		if held, err := holdStage(stage); err == nil {
			os.RemoveAll(stage)
			held.Close()
		}
	}
}
