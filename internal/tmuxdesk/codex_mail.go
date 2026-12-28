package tmuxdesk

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	MailDirEnv   = "ARBOR_MAIL_DIR"
	MailAgentEnv = "ARBOR_AGENT"
)

const maxCodexConfig = 1 << 20

var MailRoot string

func mailOn() bool { return MailRoot != "" && filepath.IsAbs(MailRoot) }

func MailDir(root, name string) string { return filepath.Join(root, name) }

func codexMailDir(k programs.Kind, o StartOptions, name string) string {
	dir := o.ExtraEnv[MailDirEnv]
	if !k.IsCodex() || dir == "" || o.ExtraEnv[MailAgentEnv] != name || filepath.Base(dir) != name {
		return ""
	}
	return dir
}

func (d *Desk) withMail(o StartOptions, name string) StartOptions {
	if !mailOn() || !startKind(o.Program).IsCodex() || !ValidName(name) {
		return o
	}
	dir := MailDir(MailRoot, name)
	if err := freshMailDir(dir); err != nil {
		return o
	}
	return o.withVariables(map[string]string{MailDirEnv: dir, MailAgentEnv: name})
}

func (o StartOptions) withVariables(more map[string]string) StartOptions {
	env := make(map[string]string, len(o.ExtraEnv)+len(more))
	maps.Copy(env, o.ExtraEnv)
	maps.Copy(env, more)
	o.ExtraEnv = env
	return o
}

func freshMailDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return errors.New("not a folder")
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.Mkdir(dir, 0o700)
}

func codexSandboxOf(o StartOptions) (roots []string, own bool) {
	user := codexConfigPath(o.ExtraEnv["CODEX_HOME"], os.Getenv)
	if codexOtherLayers(user, o.Dir) {
		return nil, true
	}
	return codexWritableRoots(user)
}

var codexManagedFiles = []string{"/etc/codex/managed_config.toml", "/etc/codex/requirements.toml"}

func codexOtherLayers(user, dir string) bool {
	present := func(p string) bool {
		_, err := os.Lstat(p)
		return err == nil
	}
	if user != "" && present(filepath.Join(filepath.Dir(user), "managed_config.toml")) {
		return true
	}
	for _, p := range codexManagedFiles {
		if present(p) {
			return true
		}
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if p := filepath.Join(d, ".codex", "config.toml"); p != user && present(p) {
			return true
		}
		if d == filepath.Dir(d) {
			return false
		}
	}
}

func codexConfigPath(codexHome string, getenv func(string) string) string {
	home := codexHome
	if home == "" {
		home = getenv("CODEX_HOME")
	}
	if home == "" {
		if h := getenv("HOME"); h != "" {
			home = filepath.Join(h, ".codex")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "config.toml")
}

func codexWritableRoots(path string) (roots []string, own bool) {
	if path == "" {
		return nil, false
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCodexConfig {
		return nil, true
	}
	var cfg struct {
		DefaultPermissions string         `toml:"default_permissions"`
		Profile            string         `toml:"profile"`
		Profiles           map[string]any `toml:"profiles"`
		Workspace          struct {
			WritableRoots       []string `toml:"writable_roots"`
			NetworkAccess       bool     `toml:"network_access"`
			ExcludeTmpdirEnvVar bool     `toml:"exclude_tmpdir_env_var"`
			ExcludeSlashTmp     bool     `toml:"exclude_slash_tmp"`
		} `toml:"sandbox_workspace_write"`
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, true
	}
	if w := cfg.Workspace; cfg.DefaultPermissions != "" || cfg.Profile != "" || len(cfg.Profiles) > 0 || w.NetworkAccess || w.ExcludeTmpdirEnvVar || w.ExcludeSlashTmp {
		return nil, true
	}
	for _, r := range cfg.Workspace.WritableRoots {
		if filepath.IsAbs(r) {
			roots = append(roots, filepath.Clean(r))
		}
	}
	return roots, false
}
