package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	Repository = "https://github.com/michaelnkr808/arbor"
	StateFile  = "update.json"
	Every      = 24 * time.Hour

	userAgent = "arbor"
	lookWait  = 5 * time.Second
	lockWait  = 3 * time.Second
	stateMost = 4096
)

var (
	errNoAnswer = errors.New("GitHub did not name a release")

	ErrNoRelease = fmt.Errorf("%w: none is out", errNoAnswer)
)

type Updater struct {
	Install Install
	Home    string
	Off     string
	From    string
	Client  *http.Client
	Now     func() time.Time
	Allowed func() bool

	stall  time.Duration
	onDisk func(io.Writer) io.Writer
}

type Found struct {
	Version string
	Left    bool
	Told    bool
	Next    time.Time
}

type state struct {
	Looked time.Time `json:"looked"`
	Newest string    `json:"newest,omitempty"`
	Left   string    `json:"left,omitempty"`
	Told   string    `json:"told,omitempty"`
}

func New(in Install, home string) *Updater {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableCompression = true
	return &Updater{Install: in, Home: home, From: Repository, Client: &http.Client{Transport: t}}
}

func (u *Updater) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Updater) Look(ctx context.Context, byHand bool) (Found, error) {
	if u.Off != "" {
		return Found{}, errors.New(u.Off)
	}
	if u.Install.Kind == Source {
		return Found{}, errors.New("this arbor was built from source")
	}
	due := false
	st, err := u.change(func(s *state) {
		now := u.now()
		due = byHand || (s.Looked.After(now) || now.Sub(s.Looked) >= Every) && (u.Allowed == nil || u.Allowed())
		if due {
			s.Looked = now.UTC()
		}
		if byHand {
			s.Left = ""
		}
	})
	if err != nil {
		return Found{}, err
	}
	if !due {
		return u.found(st), nil
	}
	u.clearStages()
	newest, err := u.newest(ctx)
	if err != nil {
		return u.found(st), err
	}
	return u.set(func(s *state) { s.Newest = newest.String() })
}

func (u *Updater) Saved() Found { return u.found(u.read()) }

func (u *Updater) Leave(version string) error {
	_, err := u.set(func(s *state) { s.Left = version })
	return err
}

func (u *Updater) Told(version string) error {
	_, err := u.set(func(s *state) { s.Told = version })
	return err
}

func (u *Updater) set(f func(*state)) (Found, error) {
	st, err := u.change(f)
	return u.found(st), err
}

func (u *Updater) found(s state) Found {
	f := Found{Next: s.Looked.Add(Every)}
	if n, ok := parse(s.Newest); ok && Newer(s.Newest, u.Install.Version) {
		f.Version = n.String()
		f.Left = s.Left == f.Version
		f.Told = s.Told == f.Version
	}
	return f
}

func (u *Updater) newest(ctx context.Context) (number, error) {
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.From+"/releases/latest", nil)
	if err != nil {
		return number{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	c := *u.Client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return number{}, err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode/100 == 3 && resp.Header.Get("Location") == u.From+"/releases" {
		return number{}, ErrNoRelease
	}
	tag, ok := strings.CutPrefix(resp.Header.Get("Location"), u.From+"/releases/tag/v")
	n, plain := parse(tag)
	if resp.StatusCode/100 != 3 || !ok || !plain || n.String() != tag {
		return number{}, errNoAnswer
	}
	return n, nil
}

func (u *Updater) read() state {
	var s state
	data, err := os.ReadFile(filepath.Join(u.Home, StateFile))
	if err != nil || len(data) > stateMost || json.Unmarshal(data, &s) != nil {
		return state{}
	}
	return s
}

func (u *Updater) change(f func(*state)) (state, error) {
	unlock, err := lock(filepath.Join(u.Home, "update.lock"), lockWait)
	if err != nil {
		return state{}, err
	}
	defer unlock()
	s := u.read()
	f(&s)
	data, err := json.Marshal(s)
	if err != nil {
		return state{}, err
	}
	tmp, err := os.CreateTemp(u.Home, "update-*.tmp")
	if err != nil {
		return state{}, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return state{}, err
	}
	return s, os.Rename(tmp.Name(), filepath.Join(u.Home, StateFile))
}

var ErrHeld = errors.New("another Arbor is looking for a new version or updating right now, try again in a moment")

func lock(path string, wait time.Duration) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if !time.Now().Before(end) {
			f.Close()
			return nil, ErrHeld
		}
	}
}
