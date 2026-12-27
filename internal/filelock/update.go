package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const UpdateWait = 300 * time.Millisecond

func LockPath(path string) string { return path + ".lock" }

func Unreadable(path string, err error) error {
	return fmt.Errorf("%s can't be read, so it was left as it is: %w", filepath.Base(path), err)
}

func Update(path string, busy error, change func(now []byte) ([]byte, error)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock, err := Take(context.Background(), LockPath(path), UpdateWait, busy)
	if err != nil {
		return err
	}
	defer lock.Close()
	now, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Unreadable(path, err)
	}
	next, err := change(now)
	if err != nil || next == nil {
		return err
	}
	return Replace(path, next)
}

func Replace(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Chmod(0o600), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
