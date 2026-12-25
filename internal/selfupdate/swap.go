package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/procgroup"
)

const (
	sumsMost    = 64 << 10
	archiveMost = 200 << 20
	programMost = 400 << 20
	stallWait   = 30 * time.Second
	sayWait     = time.Minute
)

var (
	ErrStopped  = errors.New("stopped")
	ErrBusy     = errors.New("another Arbor window is updating it right now")
	errStalled  = errors.New("stalled")
	errDownload = errors.New("the download failed, check your connection and try again")
	errMoved    = errors.New("the arbor file changed since this window opened, so quit Arbor and open it again")
	errUnpack   = errors.New("the download could not be unpacked")
)

func (u *Updater) Update(ctx context.Context, want string) error {
	err := u.update(ctx, want)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ErrStopped
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return errors.New("the disk is full")
	}
	return err
}

func (u *Updater) update(ctx context.Context, want string) error {
	if u.Off != "" {
		return errors.New(u.Off)
	}
	if u.Install.Kind != Download || !Newer(want, u.Install.Version) {
		return errors.New("this arbor can't replace itself")
	}
	unlock, err := lock(filepath.Join(u.Home, "update-run.lock"), 0)
	if errors.Is(err, errLocked) {
		return ErrBusy
	}
	if err != nil {
		return err
	}
	defer unlock()
	if err := u.same(); err != nil {
		return err
	}
	newest, err := u.newest(ctx)
	if errors.Is(err, errNoAnswer) {
		return errors.New("GitHub offers no newer version right now")
	}
	if err != nil {
		return errDownload
	}
	if newest.String() != want {
		if _, err := u.set(func(s *state) { s.Newest = newest.String() }); err != nil {
			return err
		}
		return fmt.Errorf("the newest version is %s now", newest)
	}

	dir := filepath.Dir(u.Install.Path)
	stage, done, err := makeStage(dir)
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return fmt.Errorf("you can't write to %s", dir)
	}
	if err != nil {
		return err
	}
	defer done()

	next := filepath.Join(stage, "arbor")
	if err := u.fetch(ctx, want, stage, next); err != nil {
		return err
	}
	if said, err := says(ctx, next, stage); err != nil || said != "arbor "+want {
		return errors.New("the downloaded arbor does not run on this computer")
	}
	if err := u.same(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(next, u.Install.Path); err != nil {
		return fmt.Errorf("could not write %s", u.Install.Path)
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

func (u *Updater) Replaced() error { return u.same() }

func (u *Updater) same() error {
	if now, err := os.Lstat(u.Install.Path); err != nil || !unchanged(u.Install.file, now) {
		return errMoved
	}
	return nil
}

func (u *Updater) fetch(ctx context.Context, want, stage, next string) error {
	archive := "arbor-" + system + "-" + processor() + ".tar.gz"
	from := u.From + "/releases/download/v" + want + "/"
	var sums strings.Builder
	if err := u.get(ctx, from+"SHA256SUMS", &sums, sumsMost); err != nil {
		return err
	}
	sum := sumOf(sums.String(), archive)
	if sum == "" {
		return fmt.Errorf("the release lists no checksum for %s", archive)
	}
	packed, err := os.OpenFile(filepath.Join(stage, archive), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer packed.Close()
	h := sha256.New()
	if err := u.get(ctx, from+archive, io.MultiWriter(u.disk(packed), h), archiveMost); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("the download does not match its checksum, so it was thrown away")
	}
	if _, err := packed.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return u.unpack(ctx, packed, next)
}

func sumOf(sums, archive string) string {
	for line := range strings.Lines(sums) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == archive {
			if b, err := hex.DecodeString(f[0]); err == nil && len(b) == sha256.Size {
				return strings.ToLower(f[0])
			}
			return ""
		}
	}
	return ""
}

func (u *Updater) unpack(ctx context.Context, packed io.Reader, to string) error {
	zr, err := gzip.NewReader(packed)
	if err != nil {
		return errUnpack
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return errUnpack
		}
		if h.Name != "arbor" {
			continue
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Size > programMost {
			return errors.New("the download holds no arbor program")
		}
		break
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := copyTo(u.disk(f), tr, programMost, ctx.Err, errUnpack); err != nil {
		return err
	}
	return errors.Join(f.Chmod(0o755), f.Sync(), f.Close())
}

func copyTo(w io.Writer, r io.Reader, most int64, step func() error, unread error) error {
	buf := make([]byte, 64<<10)
	for {
		if err := step(); err != nil {
			return err
		}
		n, err := r.Read(buf)
		if most -= int64(n); most < 0 {
			return unread
		}
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return unread
		}
	}
}

func (u *Updater) get(ctx context.Context, url string, w io.Writer, most int64) error {
	stall := u.stall
	if stall == 0 {
		stall = stallWait
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	watch := time.AfterFunc(stall, func() { cancel(errStalled) })
	defer watch.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	c := *u.Client
	c.CheckRedirect = func(to *http.Request, via []*http.Request) error {
		if to.URL.Scheme != "https" || len(via) >= 10 {
			return errDownload
		}
		to.Header.Del("Referer")
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		return errDownload
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("the release has no %s", url[strings.LastIndex(url, "/")+1:])
	}
	if resp.StatusCode != http.StatusOK {
		return errDownload
	}
	if err := copyTo(w, resp.Body, most, func() error { watch.Reset(stall); return nil }, errDownload); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errDownload
	}
	return nil
}

func (u *Updater) disk(w io.Writer) io.Writer {
	if u.onDisk == nil {
		return w
	}
	return u.onDisk(w)
}

func says(ctx context.Context, program, home string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, sayWait)
	defer cancel()
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == "HOME" || name == "TMUX" || name == "TMUX_PANE"
	})
	for try := 0; ; try++ {
		cmd := exec.CommandContext(ctx, program, "--version")
		cmd.Env, cmd.Dir, cmd.WaitDelay = append(env, "HOME="+home), home, 2*time.Second
		procgroup.Own(cmd)
		cmd.Cancel = func() error { procgroup.Kill(cmd); return nil }
		out, err := cmd.Output()
		if errors.Is(err, syscall.ETXTBSY) && try < 40 {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return strings.TrimSpace(string(out)), err
	}
}
