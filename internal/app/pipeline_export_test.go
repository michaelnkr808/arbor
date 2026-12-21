package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestPipelineEWritesThePictureWithoutCallingGitHub(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	if real, err := workspace.DefaultHome(); err == nil && filepath.Clean(m.ws.Home()) == filepath.Clean(real) {
		t.Fatal("the scene uses the real Arbor home")
	}
	var mu sync.Mutex
	calls := 0
	m.inboxPoller = &inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf:   func(context.Context, string) string { return "o/web" },
		FolderIn: func(context.Context, string) (string, bool) { return ".", true },
		Run: func(context.Context, string, string, ...string) ([]byte, error) {
			mu.Lock()
			calls++
			mu.Unlock()
			return []byte("[]"), nil
		},
	}
	cmd := pressCmd(m, "e")
	feed(m, cmd)
	m.View()
	mu.Lock()
	n := calls
	mu.Unlock()
	if n != 0 {
		t.Errorf("e made %d gh calls", n)
	}
	if m.one.overlay != ovPipeline {
		t.Errorf("e closed the page (overlay %q)", m.one.overlay.name())
	}
	entries, err := os.ReadDir(m.ws.ExportsDir())
	if err != nil {
		t.Fatalf("no exports folder: %v (notice %q)", err, m.notice)
	}
	var svg, txt string
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Name(), "pipeline-") && strings.HasSuffix(e.Name(), ".svg"):
			svg = filepath.Join(m.ws.ExportsDir(), e.Name())
		case strings.HasPrefix(e.Name(), "pipeline-") && strings.HasSuffix(e.Name(), ".txt"):
			txt = filepath.Join(m.ws.ExportsDir(), e.Name())
		}
	}
	if svg == "" || txt == "" || len(entries) != 2 {
		t.Fatalf("exports folder holds %v", entries)
	}
	if info, _ := os.Stat(m.ws.ExportsDir()); info.Mode().Perm() != 0o700 {
		t.Errorf("exports folder mode %v", info.Mode().Perm())
	}
	for _, p := range []string{svg, txt} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v %v", p, info.Mode(), err)
		}
		b, _ := os.ReadFile(p)
		if !strings.Contains(string(b), "#7 first things") || !strings.Contains(string(b), "#9 the inbox") {
			t.Errorf("%s does not draw the page's work:\n%s", p, b)
		}
		if strings.Contains(string(b), m.ws.Home()) || strings.Contains(string(b), "github.com/o/web") {
			t.Errorf("%s holds a path or a link:\n%s", p, b)
		}
	}
	if !strings.Contains(m.notice, filepath.Base(svg)) || !strings.Contains(m.notice, "PR titles") {
		t.Errorf("the bottom line says %q", m.notice)
	}
}
