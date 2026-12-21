package tmuxdesk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
)

const AttemptVariable = "ARBOR_START_ATTEMPT"

type Attempt struct {
	token string
	begin func(session string) error
	mu    sync.Mutex
	used  bool
	begun bool
	err   error
}

func NewAttempt(token string, begin func(session string) error) *Attempt {
	return &Attempt{token: token, begin: begin}
}

func NewAttemptToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type attemptKey struct{}

func WithAttempt(ctx context.Context, a *Attempt) context.Context {
	return context.WithValue(ctx, attemptKey{}, a)
}

func WithoutAttempt(ctx context.Context) context.Context {
	return context.WithValue(ctx, attemptKey{}, (*Attempt)(nil))
}

func AttemptIn(ctx context.Context) *Attempt {
	a, _ := ctx.Value(attemptKey{}).(*Attempt)
	return a
}

func (a *Attempt) Take(session string) (string, bool) {
	if a == nil || a.token == "" {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.used {
		return "", false
	}
	a.used = true
	if a.begin != nil {
		if a.err = a.begin(session); a.err != nil {
			return "", false
		}
	}
	a.begun = true
	return a.token, true
}

func (a *Attempt) Token() string {
	if a == nil {
		return ""
	}
	return a.token
}

func (a *Attempt) Begun() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.begun
}

func (a *Attempt) Err() error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.err
}

func withAttemptEnv(ctx context.Context, o StartOptions, session string) StartOptions {
	token, ok := AttemptIn(ctx).Take(session)
	if !ok {
		return o
	}
	env := make(map[string]string, len(o.ExtraEnv)+1)
	for k, v := range o.ExtraEnv {
		env[k] = v
	}
	env[AttemptVariable] = token
	o.ExtraEnv = env
	return o
}
