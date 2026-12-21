package mcprun

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const maxServerFile = 256 << 10

var (
	printPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)
	varPattern   = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
)

type Options struct {
	Home              string
	Fingerprint, Name string
	Current           bool
	Stdin             io.Reader
	Stdout, Stderr    io.Writer
	Dir               string
	Env               []string
	Signals           <-chan os.Signal
	Now               func() time.Time
}

func Run(o Options) int {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	if len(o.Fingerprint) > maxKeyLen || len(o.Name) > maxKeyLen {
		fmt.Fprintln(o.Stderr, "arbor mcp run: the fingerprint or name is too long")
		return 1
	}
	rec := func(r Record) {
		r.Fingerprint, r.Name, r.At = o.Fingerprint, o.Name, now()
		_ = writeRecord(o.Home, r)
	}
	fail := func(state, why string) int {
		rec(Record{State: state, Detail: why})
		fmt.Fprintln(o.Stderr, "arbor mcp run: "+why)
		return 1
	}
	if o.Current {
		o.Fingerprint = CurrentKey
	} else if !printPattern.MatchString(o.Fingerprint) {
		return fail(StateRefused, fmt.Sprintf("%q is not a fingerprint of a file Arbor handed out", o.Fingerprint))
	}
	if !workspace.ValidMCPName(o.Name) {
		return fail(StateRefused, fmt.Sprintf("%q can't be a server's name", o.Name))
	}
	var def workspace.MCPDef
	var err error
	if o.Current {
		def, err = currentServer(o.Home, o.Name, o.Dir)
	} else {
		var raw json.RawMessage
		if raw, err = readServer(o.Home, o.Fingerprint, o.Name); err == nil {
			if def, err = workspace.ParseMCPDef(raw); err != nil {
				err = fmt.Errorf("the server %s: %v", o.Name, err)
			}
		}
	}
	switch {
	case errors.Is(err, errNotFound):
		return fail(StateNotFound, err.Error())
	case err != nil:
		return fail(StateRefused, err.Error())
	}
	if def.Remote() {
		return fail(StateRefused, fmt.Sprintf("the server %s is a %s server: only stdio servers go through this launcher", o.Name, def.Type))
	}
	env := environ(o.Env)
	missing := map[string]bool{}
	fill := func(s string) string {
		return varPattern.ReplaceAllStringFunc(s, func(m string) string {
			name := m[2 : len(m)-1]
			v, ok := env[name]
			if !ok {
				missing[name] = true
			}
			return v
		})
	}
	command := fill(def.Command)
	args := make([]string, len(def.Args))
	for i, a := range def.Args {
		args[i] = fill(a)
	}
	childEnv := map[string]string{}
	for k, v := range env {
		childEnv[k] = v
	}
	for k, v := range def.Env {
		childEnv[k] = fill(v)
	}
	if len(missing) > 0 {
		var names []string
		for n := range missing {
			names = append(names, n)
		}
		sort.Strings(names)
		why := fmt.Sprintf("the server %s needs %s, which is not set in the environment of the program that started it", o.Name, names[0])
		if len(names) > 1 {
			why = fmt.Sprintf("the server %s needs %s, which are not set in the environment of the program that started it", o.Name, strings.Join(names[:len(names)-1], ", ")+" and "+names[len(names)-1])
		}
		return fail(StateRefused, why)
	}
	cmd := exec.Command(command, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Stdin, o.Stdout, o.Stderr
	cmd.Env = flatten(childEnv)
	defer dieWithLauncher(cmd)()
	sigs := o.Signals
	if sigs == nil {
		c := make(chan os.Signal, 8)
		signal.Notify(c, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
		defer signal.Stop(c)
		sigs = c
	}
	if err := cmd.Start(); err != nil {
		rec(Record{State: StateFailed, Detail: cleanDetail("could not start: " + err.Error())})
		fmt.Fprintln(o.Stderr, "arbor mcp run: the server "+o.Name+" could not be started: "+err.Error())
		return 127
	}
	rec(Record{State: StateStart, PID: cmd.Process.Pid})
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	err = cmd.Wait()
	close(done)
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				code = 128 + int(ws.Signal())
			}
		} else {
			code = 1
		}
	}
	rec(Record{State: StateExit, Code: code})
	return code
}

var errNotFound = errors.New("not found")

const CurrentKey = "current"

func currentServer(home, name, dir string) (workspace.MCPDef, error) {
	ws := workspace.Open(home)
	cfg := ws.ReadMCP()
	if cfg.Refused != "" {
		return workspace.MCPDef{}, fmt.Errorf("Arbor's mcp.json is refused: %s", cfg.Refused)
	}
	for _, s := range cfg.Servers {
		if s.Name != name {
			continue
		}
		if s.Off {
			return workspace.MCPDef{}, fmt.Errorf("the server %s is turned off in Arbor's list", name)
		}
		projectID := ""
		if dir != "" {
			if p, ok, err := ws.ProjectFor(dir); err == nil && ok {
				projectID = p.ID
			}
		}
		if !s.OnFor(projectID) {
			if projectID == "" {
				return workspace.MCPDef{}, fmt.Errorf("the server %s is not on for every project, and this is not run from inside a project it is on for", name)
			}
			return workspace.MCPDef{}, fmt.Errorf("the server %s is not on for the project of this folder", name)
		}
		return s.Def, nil
	}
	return workspace.MCPDef{}, fmt.Errorf("%w: there is no server called %s in Arbor's mcp.json", errNotFound, name)
}

func readServer(home, fingerprint, name string) (json.RawMessage, error) {
	path := filepath.Join(workspace.Open(home).MCPDir(), fingerprint+".json")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: Arbor has no handed-out file %s (the agent may have been started by an older Arbor; restart it)", errNotFound, fingerprint)
		}
		return nil, fmt.Errorf("can't open the file Arbor handed out: %v", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("the file Arbor handed out is not a plain file")
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("the file Arbor handed out is not private to you (mode 0600, your own)")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxServerFile+1))
	if err != nil || len(data) > maxServerFile {
		return nil, errors.New("the file Arbor handed out can't be read")
	}
	var doc struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("the file Arbor handed out is not valid")
	}
	raw, ok := doc.Servers[name]
	if !ok {
		return nil, fmt.Errorf("%w: there is no server called %s in the file %s", errNotFound, name, fingerprint)
	}
	return raw, nil
}

func environ(list []string) map[string]string {
	m := map[string]string{}
	for _, kv := range list {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			m[k] = v
		}
	}
	return m
}

func flatten(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
