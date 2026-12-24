package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	MCPClaude      = "claude"
	MCPCodex       = "codex"
	MCPOpenCode    = "opencode"
	MCPGrok        = "grok"
	MCPMuse        = "muse"
	MCPAntigravity = "antigravity"
)

type MCPSkip struct {
	Name   string
	Reason string
}

type MCPHandoff struct {
	Program    string
	Handed     []string
	Skipped    []MCPSkip
	Dropped    []MCPSkip
	Args       []string
	OpenCode   json.RawMessage
	AddLines   []MCPAddLine
	ClaudeFile string
	ClaudeJSON []byte
}

type MCPAddLine struct {
	Name string
	Line string
}

var mcpFingerprint = regexp.MustCompile(`^[0-9a-f]{16}$`)

var (
	mcpVarRef    = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
	mcpBearerRef = regexp.MustCompile(`^Bearer \$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
	mcpAnyRef    = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-[^}]*)?\}`)
)

func MCPLaunchArgs(arbor, home, fingerprint, name string) []string {
	return []string{arbor, "mcp", "run", "--home", home, fingerprint, name}
}

func MCPLaunchNamedArgs(arbor, home, name string) []string {
	return []string{arbor, "mcp", "run", "--home", home, "--name", name}
}

func MCPHandoffFor(program string, servers []MCPServer, arbor, home, fingerprint string) (MCPHandoff, error) {
	h := MCPHandoff{Program: program}
	label, ok := mcpProgramLabel[program]
	if !ok {
		return h, fmt.Errorf("Arbor can't hand MCP servers to %q: it knows claude, codex, opencode, grok, muse and antigravity", program)
	}
	sorted := append([]MCPServer(nil), servers...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	switch program {
	case MCPClaude:
		name, data, ok := mcpContent(sorted)
		if ok {
			h.ClaudeFile, h.ClaudeJSON = name, data
			for _, s := range sorted {
				h.Handed = append(h.Handed, s.Name)
			}
		}
		return h, nil
	}
	if program == MCPOpenCode {
		h.OpenCode = json.RawMessage("{}")
	}
	if len(sorted) == 0 {
		return h, nil
	}
	if !filepath.IsAbs(arbor) {
		return h, fmt.Errorf("Arbor's own program must be named by its full path to hand MCP servers on, not %q", arbor)
	}
	if !filepath.IsAbs(home) {
		return h, fmt.Errorf("Arbor's home must be named by its full path to hand MCP servers on, not %q", home)
	}
	addLines := program == MCPGrok || program == MCPAntigravity
	if !addLines && !mcpFingerprint.MatchString(fingerprint) {
		return h, fmt.Errorf("%q is not the fingerprint of an MCP list", fingerprint)
	}
	openCode := map[string]any{}
	for _, s := range sorted {
		t := mcpTranslation{program: program, label: label, s: s, arbor: arbor, home: home, fingerprint: fingerprint}
		if why := t.check(); why != "" {
			h.Skipped = append(h.Skipped, MCPSkip{s.Name, why})
			continue
		}
		if addLines {
			h.AddLines = append(h.AddLines, MCPAddLine{s.Name, t.addLine()})
		} else {
			h.Handed = append(h.Handed, s.Name)
		}
		for _, d := range t.dropped() {
			h.Dropped = append(h.Dropped, MCPSkip{s.Name, d})
		}
		var err error
		switch program {
		case MCPCodex:
			var v string
			if v, err = t.codex(); err == nil {
				h.Args = append(h.Args, "-c", "mcp_servers."+s.Name+"="+v)
			}
		case MCPMuse:
			var v []byte
			if v, err = mcpJSON(t.muse()); err == nil {
				h.Args = append(h.Args, "-c", "mcpServers."+s.Name+"="+string(v))
			}
		case MCPOpenCode:
			openCode[s.Name] = t.openCode()
		}
		if err != nil {
			return MCPHandoff{Program: program}, err
		}
	}
	if program == MCPOpenCode {
		data, err := mcpJSON(openCode)
		if err != nil {
			return MCPHandoff{Program: program}, err
		}
		h.OpenCode = data
	}
	return h, nil
}

var mcpProgramLabel = map[string]string{
	MCPClaude: "Claude Code", MCPCodex: "Codex", MCPOpenCode: "OpenCode",
	MCPGrok: "Grok", MCPMuse: "Muse Code", MCPAntigravity: "Antigravity",
}

type mcpTranslation struct {
	program, label           string
	s                        MCPServer
	arbor, home, fingerprint string
}

type mcpHeader struct {
	name, variable string
	bearer         bool
}

func (t mcpTranslation) check() string {
	d := t.s.Def
	if !ValidMCPName(t.s.Name) {
		return "its name is not one Arbor hands on (letters, digits, _ and -, at most 64)"
	}
	if t.program == MCPGrok && t.s.Name[0] >= '0' && t.s.Name[0] <= '9' {
		return "Grok Build takes only a server name that starts with a letter or _: rename it"
	}
	if !d.Remote() {
		return ""
	}
	if d.Type == "sse" && t.program == MCPCodex {
		return "Codex takes only stdio and streamable http servers, and this one is sse"
	}
	if d.Type == "sse" && t.program == MCPAntigravity {
		return "Antigravity takes only stdio and http servers, and this one is sse"
	}
	if d.HeadersHelper != "" {
		switch t.program {
		case MCPCodex:
			return "its headers come from a command (headersHelper); Codex has a headers helper of its own, but Arbor has not checked that it takes Claude Code's form, so the server stays with Claude Code"
		case MCPOpenCode:
			return "its headers come from a command (headersHelper), and OpenCode has no way to run one"
		case MCPMuse:
			return "its headers come from a command (headersHelper), and Arbor knows no way to hand one to Muse Code"
		default:
			return "its headers come from a command (headersHelper), and Arbor won't copy that command into a line for you to run: add the server in " + t.label + " yourself"
		}
	}
	if strings.Contains(d.URL, "${") {
		return "its address holds a ${...} that " + t.label + " won't fill: write the address in full"
	}
	if mcpURLSecret(d.URL) {
		return "its address holds what looks like a secret, and Arbor puts none on a command line or in " + t.label + "'s settings: put the token in a header as ${VAR}"
	}
	if t.program == MCPAntigravity && len(d.Headers) > 0 {
		return "Arbor has not checked that Antigravity fills a ${VAR} in a header, so it gives no line for a server with headers: add it in Antigravity yourself"
	}
	names := make([]string, 0, len(d.Headers))
	for k := range d.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := d.Headers[k]
		switch {
		case mcpVarRef.MatchString(v):
		case mcpBearerRef.MatchString(v):
			if t.program == MCPMuse {
				return "Muse Code fills a header from a variable only when the variable is the whole value: write the header " + k + " as ${VAR}, with VAR holding all of it"
			}
			if t.program == MCPCodex && !strings.EqualFold(k, "Authorization") {
				return "Codex fills \"Bearer ${VAR}\" only in Authorization: write the header " + k + " as ${VAR}"
			}
		default:
			return "its header " + k + " is written out, and Arbor hands " + t.label + " a header only as a variable: write it as ${VAR}"
		}
	}
	return ""
}

func (t mcpTranslation) headers() []mcpHeader {
	names := make([]string, 0, len(t.s.Def.Headers))
	for k := range t.s.Def.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]mcpHeader, 0, len(names))
	for _, k := range names {
		v := t.s.Def.Headers[k]
		if m := mcpVarRef.FindStringSubmatch(v); m != nil {
			out = append(out, mcpHeader{name: k, variable: m[1]})
		} else if m := mcpBearerRef.FindStringSubmatch(v); m != nil {
			out = append(out, mcpHeader{name: k, variable: m[1], bearer: true})
		}
	}
	return out
}

func (t mcpTranslation) dropped() []string {
	d := t.s.Def
	var out []string
	if d.OAuth != nil {
		out = append(out, "its oauth settings are Claude Code's; "+t.label+" signs in its own way")
	}
	if d.AlwaysLoad != nil {
		out = append(out, "alwaysLoad is Claude Code's alone")
	}
	if d.Timeout != nil && t.program == MCPOpenCode {
		out = append(out, "its timeout is not handed on: OpenCode's timeout means something else")
	}
	if d.Timeout != nil && (t.program == MCPGrok || t.program == MCPAntigravity) {
		out = append(out, "its timeout is not in the line: "+t.label+"'s mcp add has no place for it")
	}
	return out
}

func (t mcpTranslation) variables() []string {
	seen := map[string]bool{}
	add := func(s string) {
		for _, m := range mcpAnyRef.FindAllStringSubmatch(s, -1) {
			seen[m[1]] = true
		}
	}
	d := t.s.Def
	add(d.Command)
	for _, a := range d.Args {
		add(a)
	}
	for _, v := range d.Env {
		add(v)
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func (t mcpTranslation) launch() []string {
	return MCPLaunchArgs(t.arbor, t.home, t.fingerprint, t.s.Name)
}

func (t mcpTranslation) codex() (string, error) {
	var f mcpTOMLFields
	d := t.s.Def
	if d.Remote() {
		f.str("url", d.URL)
		env := map[string]string{}
		for _, h := range t.headers() {
			if h.bearer {
				f.str("bearer_token_env_var", h.variable)
			} else {
				env[h.name] = h.variable
			}
		}
		if len(env) > 0 {
			f.table("env_http_headers", env)
		}
	} else {
		launch := t.launch()
		f.str("command", launch[0])
		f.list("args", launch[1:])
		if vars := t.variables(); len(vars) > 0 {
			f.list("env_vars", vars)
		}
	}
	if d.Timeout != nil {
		f.raw("tool_timeout_sec", strconv.FormatFloat(float64(*d.Timeout)/1000, 'f', -1, 64))
	}
	if f.err != nil {
		return "", f.err
	}
	return "{" + strings.Join(f.parts, ",") + "}", nil
}

func (t mcpTranslation) addLine() string {
	d := t.s.Def
	words := []string{"grok", "mcp", "add"}
	if t.program == MCPAntigravity {
		words[0] = "agy"
	}
	if !d.Remote() {
		words = append(words, t.s.Name, "--")
		words = append(words, MCPLaunchNamedArgs(t.arbor, t.home, t.s.Name)...)
	} else {
		if t.program == MCPGrok {
			words = append(words, "--transport", d.Type)
		}
		for _, h := range t.headers() {
			words = append(words, "--header", h.name+": "+mcpRefValue(h, "${", "}"))
		}
		words = append(words, t.s.Name, d.URL)
	}
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = mcpShellWord(w)
	}
	return strings.Join(quoted, " ")
}

func (t mcpTranslation) muse() map[string]any {
	d := t.s.Def
	m := map[string]any{}
	if d.Remote() {
		m["type"] = d.Type
		m["url"] = d.URL
		headers := map[string]string{}
		for _, h := range t.headers() {
			headers[h.name] = mcpRefValue(h, "${", "}")
		}
		if len(headers) > 0 {
			m["headers"] = headers
		}
	} else {
		launch := t.launch()
		m["command"] = launch[0]
		m["args"] = launch[1:]
	}
	if d.Timeout != nil {
		m["timeout"] = *d.Timeout
	}
	return m
}

func (t mcpTranslation) openCode() map[string]any {
	d := t.s.Def
	if !d.Remote() {
		return map[string]any{"type": "local", "command": t.launch(), "enabled": true}
	}
	m := map[string]any{"type": "remote", "url": d.URL, "enabled": true}
	headers := map[string]string{}
	for _, h := range t.headers() {
		headers[h.name] = mcpRefValue(h, "{env:", "}")
	}
	if len(headers) > 0 {
		m["headers"] = headers
	}
	return m
}

func mcpRefValue(h mcpHeader, open, close string) string {
	v := open + h.variable + close
	if h.bearer {
		return "Bearer " + v
	}
	return v
}

func mcpJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

type mcpTOMLFields struct {
	parts []string
	err   error
}

func (f *mcpTOMLFields) raw(key, value string) { f.parts = append(f.parts, key+" = "+value) }

func (f *mcpTOMLFields) str(key, s string) { f.raw(key, mcpTOMLString(s)) }

func (f *mcpTOMLFields) list(key string, items []string) {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = mcpTOMLString(s)
	}
	f.raw(key, "["+strings.Join(q, ", ")+"]")
}

func (f *mcpTOMLFields) table(key string, m map[string]string) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = mcpTOMLString(k) + " = " + mcpTOMLString(m[k])
	}
	if f.err == nil && len(keys) == 0 {
		f.err = errors.New("an empty table is never written")
	}
	f.raw(key, "{"+strings.Join(parts, ", ")+"}")
}

func mcpTOMLString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\u%04X", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func mcpShellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var mcpSecretQuery = regexp.MustCompile(`(?i)key|token|secret|password|passwd|pwd|pass|auth|bearer|sig|cred|session`)

var mcpKeyPrefixes = []string{"sk-", "ghp_", "github_pat_", "xox", "glpat-", "AKIA"}

func mcpURLSecret(raw string) bool {
	i := strings.Index(raw, "://")
	if i < 0 {
		return false
	}
	rest := raw[i+3:]
	if h := strings.IndexByte(rest, '#'); h >= 0 {
		rest = rest[:h]
	}
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	if strings.LastIndex(rest[:end], "@") > 0 {
		return true
	}
	path, query, _ := strings.Cut(rest[end:], "?")
	if strings.HasPrefix(path, "/") {
		for _, seg := range strings.Split(path[1:], "/") {
			if mcpKeyLike(seg) {
				return true
			}
		}
	}
	if query == "" {
		return false
	}
	for _, p := range strings.Split(query, "&") {
		if k, v, ok := strings.Cut(p, "="); ok && v != "" && (mcpSecretQuery.MatchString(k) || mcpKeyLike(v)) {
			return true
		}
	}
	return false
}

func mcpKeyLike(s string) bool {
	for _, p := range mcpKeyPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	if strings.HasPrefix(s, "eyJ") && strings.Count(s, ".") == 2 {
		return true
	}
	if len(s) <= 32 || strings.ContainsAny(s, " /\\:") {
		return false
	}
	var digit, letter bool
	counts := map[rune]int{}
	for _, r := range s {
		counts[r]++
		digit = digit || (r >= '0' && r <= '9')
		letter = letter || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	if !digit || !letter {
		return false
	}
	var h float64
	for _, n := range counts {
		p := float64(n) / float64(len(s))
		h -= p * math.Log2(p)
	}
	return h >= 4.0
}
