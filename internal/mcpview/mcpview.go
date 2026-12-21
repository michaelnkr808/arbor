// Package mcpview shows MCP server definitions without their secrets, reads
// a pasted server entry, and reads, never writes, the servers Claude Code
// itself knows (docs/reference/mcp.md).
//
// The idea in plain words: a server's definition often holds a key (an env
// value, an Authorization header, a token in its url or arguments). Arbor
// shows the owner what a server will run, so the command and the address are
// shown, and a value that is plainly a secret is replaced by dots and counted;
// the y/n can show everything (Unmasked).
package mcpview

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Masked is what a hidden value is shown as.
const Masked = "••••"

// Shown is a server's definition as Arbor shows it: nothing in it is a secret.
type Shown struct {
	// Kind is stdio, http or sse.
	Kind string
	// Run is what the server runs: the command and its arguments (stdio) or
	// the address (http, sse), with secrets masked.
	Run string
	// Env and Headers are the names of the environment variables and headers
	// it is given (never their values).
	Env, Headers []string
	// Helper is the headersHelper command, masked, "" for none: a program
	// Claude runs to make the headers.
	Helper string
	// More are the other fields handed to Claude, one line each (oauth,
	// the tool timeout, alwaysLoad).
	More []string
	// LeftOut are the fields given that Arbor does not know: never handed
	// to Claude.
	LeftOut []string
	// Hidden is how many values are not shown (env and header values
	// included): the y/n says so and offers to show them (s).
	Hidden int
	// Odd is how many characters are shown as escapes (visible).
	Odd int
}

// oddRune is a character that is shown as an escape, by Go's Unicode tables:
// control characters, line and paragraph breaks, format characters (a
// zero-width space, a right-to-left override), every space separator but the
// plain space (a no-break space), the characters Unicode marks as ignorable
// by default (the Hangul fillers, the combining grapheme joiner), variation
// selectors, and code points the tables do not assign. The tables miss only
// the blank Braille pattern, named here.
func oddRune(r rune) bool {
	switch {
	case r == ' ':
		return false
	case r == 0x2800:
		return true
	case unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Zs,
		unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector):
		return true
	}
	return !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs)
}

// visible writes what a terminal would act on (control characters, the
// escape that starts its sequences, line breaks, invisible format
// characters such as a zero-width space or a right-to-left override, and
// blanks that look like a space) as a visible escape (\n, \t, \u and four
// hex digits), so a definition can't redraw or hide anything on the screen
// it is shown on, and nothing is replaced silently. odd is how many it wrote
// so.
func visible(s string) (shown string, odd int) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case oddRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
			continue
		}
		odd++
	}
	return b.String(), odd
}

// escaped is visible without the count.
func escaped(v string) string {
	out, _ := visible(v)
	return out
}

func (s *Shown) visible(v string) string {
	out, odd := visible(v)
	s.Odd += odd
	return out
}

func (s *Shown) visibleAll(list []string) []string {
	for i, v := range list {
		list[i] = s.visible(v)
	}
	return list
}

// Describe shows a checked definition (workspace.ParseMCPDef): the same
// values Claude is handed, every field of them. Nothing in it can act on a
// terminal (visible).
func Describe(def workspace.MCPDef) Shown {
	s := describe(def)
	s.Run, s.Helper = s.visible(s.Run), s.visible(s.Helper)
	s.Env, s.Headers = s.visibleAll(s.Env), s.visibleAll(s.Headers)
	s.More, s.LeftOut = s.visibleAll(s.More), s.visibleAll(append([]string(nil), def.LeftOut...))
	return s
}

func describe(def workspace.MCPDef) Shown {
	s := Shown{Kind: def.Type, Env: keysOf(def.Env), Headers: keysOf(def.Headers)}
	var k masker
	k.n = len(def.Env) + len(def.Headers) // their values are never shown
	if def.Remote() {
		s.Run = k.url(def.URL)
		// A program: shown as written, key shapes only (the rule below).
		s.Helper = k.shapes(def.HeadersHelper)
	} else {
		s.Kind = "stdio"
		words := []string{quoteWord(def.Command)} // never masked
		for _, a := range k.args(def.Command, def.Args) {
			words = append(words, quoteWord(a))
		}
		s.Run = strings.Join(words, " ")
	}
	if o := def.OAuth; o != nil {
		var parts []string
		if o.ClientID != "" {
			parts = append(parts, "client id "+k.shapes(o.ClientID))
		}
		if o.CallbackPort != nil {
			parts = append(parts, fmt.Sprintf("callback port %d", *o.CallbackPort))
		}
		if o.AuthServerMetadataURL != "" {
			parts = append(parts, "metadata from "+k.url(o.AuthServerMetadataURL))
		}
		if o.Scopes != "" {
			parts = append(parts, "scopes "+quoteWord(k.shapes(o.Scopes)))
		}
		if len(parts) == 0 {
			parts = append(parts, "on, with Claude's defaults")
		}
		s.More = append(s.More, "oauth: "+strings.Join(parts, ", "))
	}
	if def.Timeout != nil {
		s.More = append(s.More, fmt.Sprintf("tool timeout: %d ms", *def.Timeout))
	}
	if def.AlwaysLoad != nil {
		s.More = append(s.More, fmt.Sprintf("alwaysLoad: %t", *def.AlwaysLoad))
	}
	s.Hidden = k.n
	s.Odd = k.odd
	return s
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Unmasked is the whole definition as Claude gets it, nothing hidden, one
// line per line of its JSON, with what a terminal would act on shown as "?".
// It is for the terminal only, when the owner asks (the y/n's s), never
// for a list or a log.
func Unmasked(def workspace.MCPDef) []string {
	data, err := def.MarshalJSON() // not json.Marshal: that writes < > & as escapes
	var out bytes.Buffer
	if err == nil {
		err = json.Indent(&out, data, "", "  ")
	}
	if err != nil {
		return []string{"(can't be shown: " + err.Error() + ")"}
	}
	lines := strings.Split(out.String(), "\n")
	for i, l := range lines {
		lines[i], _ = visible(l)
	}
	return lines
}

// The masking rule, in plain words. The order of duty: first, never hide
// anything that could be code or that says what runs; second, hide what is
// plainly a secret; when the two pull apart, show. The hiding is a courtesy
// against someone looking over your shoulder, not a safety boundary: the y/n
// can show everything (s).
//   - The command is never masked. A headersHelper is a program: it is shown
//     as written, with only key-shaped strings (logview's shapes) masked.
//   - env and headers show names only; an address hides its user, password,
//     query values and fragment.
//   - Arguments: each element is one word, never split on spaces or line
//     breaks. Key-shaped strings are masked in every element. Besides that,
//     an element is changed only by these, and only where the hidden part is
//     one plain word (plainValue):
//     a. inside one element, a value joined to a secret-sounding name by
//        "=" or ":" (--api-key=abc, API_KEY=abc, X-Api-Key:abc,
//        {"apiKey":"abc"});
//     c. the element right after a flag element whose name sounds secret,
//        when it does not itself start with "-"; an http, https, ws or wss
//        address with a host is shown as its scheme and host only (flagAddress);
//     d. the element right after -H or --header shaped "Name: value": the
//        name stays, everything after the colon is hidden;
//     e. the word after Bearer, Basic or Token inside the same element, on
//        the same line.
//     The element after a flag that takes code (-c, -e, -E, --eval, -p,
//     --print, -r; -e is docker's env flag only for docker and podman) gets
//     none of these: it is a script, and only key shapes are masked in it.

// masker masks and counts what it hides.
type masker struct{ n, odd int }

func (k *masker) dots() string { k.n++; return Masked }

// shapes masks key-shaped strings (logview's shapes).
func (k *masker) shapes(s string) string {
	out := logview.MaskSecrets(s)
	k.n += strings.Count(out, "[hidden]")
	return strings.ReplaceAll(out, "[hidden]", Masked)
}

func (k *masker) url(raw string) string {
	out, n := maskURL(raw)
	k.n += n
	k.odd += percentHost(raw)
	return out
}

// percentHost is 1 when an address's host is written with a percent escape
// (it is shown as written, and counted as one odd character, as a browser
// reads it as another host than the one that is shown), else 0.
func percentHost(raw string) int {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return 0
	}
	if end := strings.IndexAny(rest, "/?#\\"); end >= 0 {
		rest = rest[:end]
	}
	rest = rest[strings.LastIndex(rest, "@")+1:]
	if strings.Contains(rest, "%") {
		return 1
	}
	return 0
}

// flagAddress shows an address that follows a secret-sounding flag, when it
// is one: http, https, ws or wss, with a host, that reads the same to Go and
// to a browser. Only its scheme and host are shown; the user, the path, the
// query and the fragment are hidden and counted (a secret can be in any of
// them, as in a webhook address). ok is false for anything else, which stays
// hidden whole.
func (k *masker) flagAddress(a string) (string, bool) {
	scheme, rest, ok := strings.Cut(a, "://")
	if !ok || strings.ContainsFunc(a, unsafeInURL) {
		return "", false
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "ws", "wss":
	default:
		return "", false
	}
	u, err := url.Parse(a)
	if err != nil || u.Host == "" || !strings.EqualFold(u.Scheme, scheme) {
		return "", false
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	host, tail := rest[:end], rest[end:]
	at := strings.LastIndex(host, "@")
	if (at >= 0) != (u.User != nil) || host[at+1:] == "" {
		return "", false
	}
	out := scheme + "://"
	if at >= 0 {
		out += k.dots() + "@"
	}
	host = host[at+1:]
	out += host
	k.odd += percentHost(scheme + "://" + host)
	if tail != "" && tail != "/" {
		out += "/" + k.dots()
	} else {
		out += tail
	}
	return out, true
}

// codeFlags take a script as their value.
var codeFlags = map[string]bool{"-c": true, "-e": true, "-E": true, "--eval": true, "-p": true, "--print": true, "-r": true}

// headerFlags take a header, "Name: value".
var headerFlags = map[string]bool{"-H": true, "--header": true, "--headers": true}

// args masks an argument list by the rule above; the result has exactly as
// many elements, each changed only by rules a, c, d, e and key shapes.
func (k *masker) args(command string, args []string) []string {
	run := runs(command, args)
	docker, interp := run == "docker" || run == "podman", interpreter.MatchString(run)
	out := make([]string, len(args))
	for i, a := range args {
		prev := ""
		if i > 0 {
			prev = args[i-1]
		}
		switch {
		case codeFlag(prev, docker, interp):
			out[i] = k.shapes(a) // a script
		case strings.HasPrefix(prev, "-") && !strings.Contains(prev, "=") && secretName(strings.TrimLeft(prev, "-")) &&
			!strings.HasPrefix(a, "-") && (plainValue(a) || k.canFlagAddress(a)):
			if addr, ok := k.flagAddress(a); ok {
				out[i] = addr // c, an address
			} else {
				out[i] = k.dots() // c
			}
		case headerFlags[prev] && headerShape.MatchString(a):
			name, _, _ := strings.Cut(a, ":")
			out[i] = strings.TrimSpace(name) + ": " + k.dots() // d
		default:
			out[i] = k.element(a)
		}
	}
	return out
}

// runs is the base name of the program the command runs (behind sudo).
func runs(command string, args []string) string {
	for _, w := range append([]string{command}, args...) {
		if strings.HasPrefix(w, "-") {
			continue
		}
		if b := filepath.Base(w); b != "sudo" {
			return b
		}
	}
	return ""
}

// interpreter is a shell or language that takes a script after -c or -e,
// also in a group of short flags (bash -lc, perl -le, python3 -Ic).
var interpreter = regexp.MustCompile(`^(sh|bash|zsh|perl|ruby|node|python)[0-9.]*$`)

// codeFlag reports whether the argument after flag is a script: -c, -e
// (docker and podman's -e aside), -E, --eval, -p, --print, -r, or for an
// interpreter a group of short flags ending in c or e.
func codeFlag(flag string, docker, interp bool) bool {
	if codeFlags[flag] {
		return !(docker && flag == "-e")
	}
	return interp && shortGroup.MatchString(flag)
}

var shortGroup = regexp.MustCompile(`^-[A-Za-z]+[ce]$`)

// headerShape is "Name: value" (or "Name:value"): a header.
var headerShape = regexp.MustCompile(`(?s)^[A-Za-z0-9_-]+[ \t]*:.*\S`)

// namedValue is a whole element that is a name and its value:
// --api-key=abc, API_KEY=abc, X-Api-Key:abc, X-Api-Key: Bearer abc.
var namedValue = regexp.MustCompile(`^(-{0,2}[A-Za-z_][A-Za-z0-9_.-]*)(=|:[ \t]*)(.*)$`)

// jsonPair is "name": "value" inside an element (JSON given as an argument).
var jsonPair = regexp.MustCompile(`"([A-Za-z_][A-Za-z0-9_.-]*)"([ \t]*:[ \t]*")([^"\\\n]*)"`)

// authValue is Bearer, Basic or Token and the word after it, on one line.
var authValue = regexp.MustCompile(`(?i)\b(bearer|basic|token)([ \t]+)([^\s]+)`)

// element masks one argument that is not a script: rules a and e, an
// address's secrets, key shapes.
func (k *masker) element(a string) string {
	if isAddress(a) {
		return k.url(a)
	}
	if m := namedValue.FindStringSubmatch(a); m != nil {
		name, sep, v := m[1], m[2], m[3]
		if secretName(strings.TrimLeft(name, "-")) {
			if hidden, ok := k.hideValue(v); ok {
				return name + sep + hidden
			}
		}
		if strings.Contains(v, "://") && !strings.ContainsAny(v, " \t\n") && strings.HasPrefix(sep, "=") {
			return name + sep + k.url(v) // NAME=postgres://user:pw@host/db
		}
	}
	a = jsonPair.ReplaceAllStringFunc(a, func(p string) string {
		m := jsonPair.FindStringSubmatch(p)
		if !secretName(m[1]) {
			return p
		}
		if hidden, ok := k.hideValue(m[3]); ok {
			return "\"" + m[1] + "\"" + m[2] + hidden + "\""
		}
		return p
	})
	a = authValue.ReplaceAllStringFunc(a, func(p string) string {
		m := authValue.FindStringSubmatch(p)
		if m[3] == Masked || !plainValue(m[3]) {
			return p
		}
		return m[1] + m[2] + k.dots()
	})
	return k.shapes(a)
}

// canFlagAddress reports whether flagAddress would show a, without counting
// anything.
func (k *masker) canFlagAddress(a string) bool {
	var probe masker
	_, ok := probe.flagAddress(a)
	return ok
}

// isAddress reports whether an argument is one address (scheme://...), not a
// word with an address inside it.
func isAddress(a string) bool {
	i := strings.Index(a, "://")
	return i >= 0 && !strings.ContainsAny(a, " \t\n") && !strings.ContainsAny(a[:i], "=:\"'{")
}

// hideValue hides a value that is one plain word, or Bearer, Basic or Token
// and one plain word (keeping that word); ok is false for anything else.
func (k *masker) hideValue(v string) (string, bool) {
	if m := authValue.FindStringSubmatch(v); m != nil && strings.HasPrefix(v, m[0]) && len(m[0]) == len(v) && plainValue(m[3]) {
		return m[1] + m[2] + k.dots(), true
	}
	if plainValue(v) {
		return k.dots(), true
	}
	return "", false
}

// plainValue reports whether a value is one plain word: no whitespace, no
// quote or backslash, no odd character (visible), and none of the shell's $ ` ( ) ; | & < >. Only such
// a value is ever hidden: anything else could be code.
func plainValue(v string) bool {
	return v != "" && !strings.ContainsAny(v, " \t\n\r$`();|&<>\"'\\") &&
		!strings.ContainsFunc(v, oddRune)
}

// secretName is a name (a flag, a variable, a header, a JSON key) whose
// value is a secret by its last word: token, key, apikey, secret, password,
// passwd, passphrase, pass, pwd, pat, credential(s), bearer, cookie, auth,
// authorization. A trailing version (V2, 2) is not the last word.
func secretName(name string) bool {
	if gitConfigKey.MatchString(name) {
		return false
	}
	var words []string
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
		words = append(words, nameWords.FindAllString(part, -1)...)
	}
	for len(words) > 0 && version.MatchString(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return false
	}
	switch strings.ToLower(words[len(words)-1]) {
	case "token", "key", "apikey", "secret", "password", "passwd", "passphrase", "pass", "pwd", "pat",
		"credential", "credentials", "bearer", "cookie", "auth", "authorization":
		return true
	}
	return false
}

// gitConfigKey is git's GIT_CONFIG_KEY_0, GIT_CONFIG_KEY_1, ...: the name of
// a setting, numbered, and no secret (its trailing number is not a version).
var gitConfigKey = regexp.MustCompile(`^(?i:git_config_key_[0-9]+)$`)

// nameWords splits one part of a name into words where a lower-case letter
// or a digit meets an upper-case one (apiKey, HAuthorization).
var nameWords = regexp.MustCompile(`[A-Z]?[a-z0-9]+|[A-Z]+(?:[^a-z]|$)`)

// version is a trailing version part of a name: V2, 2.
var version = regexp.MustCompile(`^[vV]?[0-9]+$`)

// quoteWord quotes a word for showing when a shell would read it otherwise.
func quoteWord(w string) string {
	if w != "" && plainShell.MatchString(w) {
		return w
	}
	return "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
}

var plainShell = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./•-]+$`)

// refs are Claude Code's ${VAR} and ${VAR:-default} references.
var refs = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*(:-[^}]*)?\}`)

// onlyRefs reports whether a value holds nothing but references to
// variables, no default written in them: no secret is written in it.
func onlyRefs(v string) bool {
	if !refs.MatchString(v) {
		return false
	}
	for _, m := range refs.FindAllStringSubmatch(v, -1) {
		if len(m[1]) > len(":-") {
			return false
		}
	}
	return strings.TrimSpace(refs.ReplaceAllString(v, "")) == ""
}

// MaskURL shows an address exactly as written, byte for byte, with its
// user and password, every query value (a reference to a variable is shown
// as written) and its # part cut out of the written text, and keys in its
// path masked by shape. It is never parsed and printed again, so %3F stays
// %3F and the host is as written. An address that can't be split safely,
// and a file:// address (it names what is read), is shown whole. An address
// with nothing between the scheme's two slashes and the next one
// (postgresql:///db, or https:///x, where a browser reads what follows as the
// host) is shown as written up to its ?: its query values and # part are
// still hidden.
func MaskURL(raw string) string {
	out, _ := maskURL(raw)
	return out
}

// maskURL is MaskURL and how many values it hid.
func maskURL(raw string) (string, int) {
	var k masker
	scheme, rest, ok := strings.Cut(raw, "://")
	u, err := url.Parse(raw)
	if !ok || err != nil || strings.EqualFold(scheme, "file") || strings.ContainsFunc(raw, unsafeInURL) {
		return raw, 0
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	host, tail := rest[:end], rest[end:]
	tail, frag, hasFrag := strings.Cut(tail, "#")
	path, query, hasQuery := strings.Cut(tail, "?")
	at := strings.LastIndex(host, "@")
	// Split as Go's reader splits it, or not at all.
	if (at >= 0) != (u.User != nil) || hasQuery != (u.RawQuery != "" || u.ForceQuery) || u.RawQuery != query ||
		(frag != "") != (u.EscapedFragment() != "") {
		return raw, 0
	}
	out := scheme + "://"
	if host == "" {
		out += path
	} else {
		if at >= 0 {
			out += k.dots() + "@"
			host = host[at+1:]
		}
		out += host + k.shapes(path)
	}
	if hasQuery {
		parts := strings.Split(query, "&")
		for i, kv := range parts {
			key, v, has := strings.Cut(kv, "=")
			switch {
			case kv == "" || has && v == "":
			case !has:
				parts[i] = k.dots() // a bare word is a value too
			default:
				if dec, err := url.QueryUnescape(v); err != nil || !onlyRefs(dec) {
					parts[i] = key + "=" + k.dots()
				}
			}
		}
		out += "?" + strings.Join(parts, "&")
	}
	if hasFrag {
		out += "#"
		if frag != "" {
			out += k.dots()
		}
	}
	return out, k.n
}

// unsafeInURL is a character readers split an address on differently (a
// backslash is a slash to a browser's reader), or one they drop.
func unsafeInURL(r rune) bool {
	return r == '\\' || r == ' ' || oddRune(r)
}

// ErrNoName is what ParseEntry says of a bare definition given with no name.
var ErrNoName = errors.New("the definition has no name: give it one")

// ParseEntry reads a pasted server: a whole {"mcpServers": {...}} block with
// one server, a {"NAME": {...}} object, a bare "NAME": {...} entry, or a bare
// definition (then name must be given). name, when given, must be the
// server's name in the text too. It returns the name and the definition,
// checked as mcp.json's entries are (workspace.ParseMCPDef): what is shown
// for the y/n and what is kept both come from that.
func ParseEntry(text, name string) (string, workspace.MCPDef, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", workspace.MCPDef{}, errors.New("there is no server definition (give it as JSON)")
	}
	if strings.HasPrefix(text, "\"") {
		text = "{" + text + "}"
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil || top == nil {
		why := "it is not one JSON object"
		if err != nil {
			why = err.Error()
		}
		return "", workspace.MCPDef{}, errors.New("the server definition can't be read: " + why)
	}
	if inner, ok := top["mcpServers"]; ok && len(top) == 1 {
		top = nil
		if err := json.Unmarshal(inner, &top); err != nil || top == nil {
			return "", workspace.MCPDef{}, errors.New("\"mcpServers\" is not an object")
		}
	}
	var def json.RawMessage
	switch {
	case isDefinition(top):
		if name == "" {
			return "", workspace.MCPDef{}, ErrNoName
		}
		def = json.RawMessage(text)
		if inner, ok := topText(text); ok {
			def = inner
		}
	case len(top) == 1:
		for k, v := range top {
			if name != "" && k != name {
				return "", workspace.MCPDef{}, fmt.Errorf("the text defines %q, not %q", k, name)
			}
			name, def = k, v
		}
	case len(top) == 0:
		return "", workspace.MCPDef{}, errors.New("there is no server in it")
	default:
		if name == "" {
			return "", workspace.MCPDef{}, fmt.Errorf("it defines %d servers: add them one at a time", len(top))
		}
		v, ok := top[name]
		if !ok {
			return "", workspace.MCPDef{}, fmt.Errorf("it defines %d servers and none called %q", len(top), name)
		}
		def = v
	}
	if !workspace.ValidMCPName(name) {
		return "", workspace.MCPDef{}, fmt.Errorf("%q can't be a server's name (letters, digits, _ and -, at most 64)", name)
	}
	checked, err := workspace.ParseMCPDef(def)
	if err != nil {
		return "", workspace.MCPDef{}, err
	}
	return name, checked, nil
}

// isDefinition reports whether an object is a server's definition itself
// rather than names to definitions.
func isDefinition(m map[string]json.RawMessage) bool {
	for _, k := range []string{"command", "url", "type", "args"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// topText is the text itself as raw JSON (a bare definition).
func topText(text string) (json.RawMessage, bool) {
	if json.Valid([]byte(text)) {
		return json.RawMessage(text), true
	}
	return nil, false
}
