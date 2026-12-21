package mcpview

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

var secretFlag = regexp.MustCompile(`(?i)key|token|secret|password|passwd|auth|bearer`)

var secretQuery = regexp.MustCompile(`(?i)key|token|secret|password|passwd|pwd|pass|auth|bearer|sig|cred|session`)

var keyPrefixes = []string{"sk-", "ghp_", "github_pat_", "xox", "glpat-", "AKIA"}

func knownKey(s string) bool {
	for _, p := range keyPrefixes {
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

func writtenSecret(v string) bool { return v != "" && !onlyRefs(v) }

func plainHeaderValue(v string) bool {
	return v == "" || onlyRefs(strings.TrimPrefix(v, "Bearer "))
}

func scrubDef(def map[string]any) []string {
	var slots []string
	for _, g := range []struct{ field, word string }{{"env", "env "}, {"headers", "header "}} {
		if m, ok := def[g.field].(map[string]any); ok {
			for k, v := range m {
				if s, _ := v.(string); s == "" {
					slots = append(slots, g.word+k)
				}
			}
		}
	}
	if u, ok := def["url"].(string); ok {
		clean, more := scrubURL(u)
		def["url"] = clean
		slots = append(slots, more...)
	}
	if args, ok := def["args"].([]string); ok {
		clean, more := scrubArgs(args)
		def["args"] = clean
		slots = append(slots, more...)
	}
	sortSlots(slots)
	return slots
}

func sortSlots(slots []string) {
	sort.Slice(slots, func(i, j int) bool { return slotLess(slots[i], slots[j]) })
}

func slotLess(a, b string) bool {
	ka, na := slotParts(a)
	kb, nb := slotParts(b)
	if ka != kb {
		return ka < kb
	}
	if na != nb {
		ia, ea := strconv.Atoi(na)
		ib, eb := strconv.Atoi(nb)
		if ea == nil && eb == nil {
			return ia < ib
		}
		return na < nb
	}
	return false
}

func slotParts(slot string) (kind, name string) {
	for _, k := range []string{"env ", "header ", "url query ", "url path ", "arg "} {
		if n, ok := strings.CutPrefix(slot, k); ok {
			return k, n
		}
	}
	return slot, ""
}

type urlParts struct {
	head   string
	login  string
	hasAt  bool
	host   string
	path   []string
	hasP   bool
	query  []string
	hasQ   bool
	suffix string
}

func parseURL(raw string) (urlParts, bool) {
	i := strings.Index(raw, "://")
	if i < 0 {
		return urlParts{}, false
	}
	u := urlParts{head: raw[:i+3]}
	rest := raw[i+3:]
	if h := strings.IndexByte(rest, '#'); h >= 0 {
		u.suffix, rest = rest[h:], rest[:h]
	}
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	auth, tail := rest[:end], rest[end:]
	if at := strings.LastIndex(auth, "@"); at >= 0 {
		u.login, u.hasAt, auth = auth[:at], true, auth[at+1:]
	}
	u.host = auth
	if q := strings.IndexByte(tail, '?'); q >= 0 {
		u.query, u.hasQ, tail = strings.Split(tail[q+1:], "&"), true, tail[:q]
	}
	if strings.HasPrefix(tail, "/") {
		u.path, u.hasP = strings.Split(tail[1:], "/"), true
	}
	return u, true
}

func (u urlParts) String() string {
	var b strings.Builder
	b.WriteString(u.head)
	if u.hasAt {
		b.WriteString(u.login + "@")
	}
	b.WriteString(u.host)
	if u.hasP {
		b.WriteString("/" + strings.Join(u.path, "/"))
	}
	if u.hasQ {
		b.WriteString("?" + strings.Join(u.query, "&"))
	}
	return b.String() + u.suffix
}

func (u *urlParts) slot(slot string) (get func() string, set func(string), ok bool) {
	if slot == "url login" {
		return func() string { return u.login }, func(v string) { u.login = v }, u.hasAt
	}
	if n, found := strings.CutPrefix(slot, "url path "); found {
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > len(u.path) {
			return nil, nil, false
		}
		return func() string { return u.path[i-1] }, func(v string) { u.path[i-1] = v }, true
	}
	if n, found := strings.CutPrefix(slot, "url query "); found {
		i, err := strconv.Atoi(n)
		if err != nil || i < 1 || i > len(u.query) || !strings.Contains(u.query[i-1], "=") {
			return nil, nil, false
		}
		key, _, _ := strings.Cut(u.query[i-1], "=")
		return func() string { _, v, _ := strings.Cut(u.query[i-1], "="); return v }, func(v string) { u.query[i-1] = key + "=" + v }, true
	}
	return nil, nil, false
}

func scrubURL(raw string) (string, []string) {
	u, ok := parseURL(raw)
	if !ok {
		return raw, nil
	}
	var slots []string
	if u.hasAt && u.login != "" && !onlyRefs(strings.ReplaceAll(u.login, ":", "")) {
		u.login = ""
		slots = append(slots, "url login")
	}
	for i, seg := range u.path {
		if knownKey(seg) {
			u.path[i] = ""
			slots = append(slots, "url path "+strconv.Itoa(i+1))
		}
	}
	for i, p := range u.query {
		if k, v, ok := strings.Cut(p, "="); ok && writtenSecret(v) && (secretQuery.MatchString(k) || knownKey(v)) {
			u.query[i] = k + "="
			slots = append(slots, "url query "+strconv.Itoa(i+1))
		}
	}
	return u.String(), slots
}

func headerFlag(flag string) bool { return flag == "--header" || flag == "-H" }

func envFlag(flag string) bool { return flag == "--env" || flag == "-e" }

func emptyHeaderArg(v string) (string, bool) {
	name, val, ok := strings.Cut(v, ":")
	if !ok || plainHeaderValue(strings.TrimSpace(val)) {
		return v, false
	}
	return name + ": ", true
}

func emptyEnvArg(v string) (string, bool) {
	name, val, ok := strings.Cut(v, "=")
	if !ok || !varName.MatchString(name) || !writtenSecret(val) {
		return v, false
	}
	return name + "=", true
}

func emptyArg(prev, a string) (string, bool) {
	if a == "" || onlyRefs(a) {
		return a, false
	}
	if strings.HasPrefix(a, "-") && strings.Contains(a, "=") {
		flag, val, _ := strings.Cut(a, "=")
		switch {
		case headerFlag(flag):
			if v, ok := emptyHeaderArg(val); ok {
				return flag + "=" + v, true
			}
		case envFlag(flag):
			if v, ok := emptyEnvArg(val); ok {
				return flag + "=" + v, true
			}
		case writtenSecret(val) && (secretFlag.MatchString(flag) || knownKey(val)):
			return flag + "=", true
		}
		return a, false
	}
	afterFlag := strings.HasPrefix(prev, "-") && !strings.Contains(prev, "=") && !strings.HasPrefix(a, "-")
	switch {
	case afterFlag && headerFlag(prev):
		return emptyHeaderArg(a)
	case afterFlag && envFlag(prev):
		return emptyEnvArg(a)
	case afterFlag && secretFlag.MatchString(prev):
		return "", true
	case !strings.HasPrefix(a, "-") && knownKey(a):
		return "", true
	}
	return a, false
}

func scrubArgs(args []string) ([]string, []string) {
	out := append([]string(nil), args...)
	var slots []string
	for i, a := range args {
		prev := ""
		if i > 0 {
			prev = args[i-1]
		}
		if v, ok := emptyArg(prev, a); ok {
			out[i] = v
			slots = append(slots, "arg "+strconv.Itoa(i+1))
		}
	}
	return out, slots
}

func argEmpty(a string) bool {
	return a == "" || strings.HasSuffix(a, "=") || strings.HasSuffix(strings.TrimRight(a, " "), ":")
}

func slotEmpty(def workspace.MCPDef, slot string) bool {
	if name, ok := strings.CutPrefix(slot, "env "); ok {
		v, ok := def.Env[name]
		return ok && v == ""
	}
	if name, ok := strings.CutPrefix(slot, "header "); ok {
		v, ok := def.Headers[name]
		return ok && v == ""
	}
	if n, ok := strings.CutPrefix(slot, "arg "); ok {
		i, err := strconv.Atoi(n)
		return err == nil && i >= 1 && i <= len(def.Args) && argEmpty(def.Args[i-1])
	}
	u, ok := parseURL(def.URL)
	if !ok {
		return false
	}
	get, _, ok := u.slot(slot)
	return ok && get() == ""
}

func ValuesToEnter(def workspace.MCPDef, pending []string) []string {
	var out []string
	for _, slot := range pending {
		if slotEmpty(def, slot) {
			out = append(out, slot)
		}
	}
	return out
}

func FillValues(def workspace.MCPDef, values map[string]string) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(def.Given, &fields); err != nil {
		return nil, err
	}
	put := func(key string, v any) error {
		data, err := json.Marshal(v)
		fields[key] = data
		return err
	}
	for _, g := range []struct {
		word, field string
		have        map[string]string
	}{{"env ", "env", def.Env}, {"header ", "headers", def.Headers}} {
		if g.have == nil {
			continue
		}
		m := map[string]string{}
		for k, v := range g.have {
			m[k] = v
			if typed, ok := values[g.word+k]; ok && v == "" {
				m[k] = typed
			}
		}
		if err := put(g.field, m); err != nil {
			return nil, err
		}
	}
	if u, ok := parseURL(def.URL); ok {
		for slot, typed := range values {
			get, set, found := u.slot(slot)
			if !found || get() != "" {
				continue
			}
			switch {
			case slot == "url login":
				user := url.User(typed)
				if name, pass, has := strings.Cut(typed, ":"); has {
					user = url.UserPassword(name, pass)
				}
				set(user.String())
			case strings.HasPrefix(slot, "url path "):
				set(url.PathEscape(typed))
			default:
				set(url.QueryEscape(typed))
			}
		}
		if err := put("url", u.String()); err != nil {
			return nil, err
		}
	}
	if def.Args != nil {
		args := append([]string(nil), def.Args...)
		for i, a := range args {
			slot := "arg " + strconv.Itoa(i+1)
			if typed, ok := values[slot]; ok && argEmpty(a) {
				args[i] = a + typed
			}
		}
		if err := put("args", args); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	if _, err := workspace.ParseMCPDef(data); err != nil {
		return nil, err
	}
	return data, nil
}

func blankSlots(def workspace.MCPDef, forms map[string]string) workspace.MCPDef {
	out := def
	out.Env = map[string]string{}
	for k, v := range def.Env {
		out.Env[k] = v
	}
	out.Headers = map[string]string{}
	for k, v := range def.Headers {
		out.Headers[k] = v
	}
	if def.Env == nil {
		out.Env = nil
	}
	if def.Headers == nil {
		out.Headers = nil
	}
	out.Args = append([]string(nil), def.Args...)
	if def.Args == nil {
		out.Args = nil
	}
	u, isURL := parseURL(def.URL)
	for slot, form := range forms {
		switch {
		case strings.HasPrefix(slot, "env "):
			if _, ok := out.Env[strings.TrimPrefix(slot, "env ")]; ok {
				out.Env[strings.TrimPrefix(slot, "env ")] = ""
			}
		case strings.HasPrefix(slot, "header "):
			if _, ok := out.Headers[strings.TrimPrefix(slot, "header ")]; ok {
				out.Headers[strings.TrimPrefix(slot, "header ")] = ""
			}
		case strings.HasPrefix(slot, "arg "):
			if i, err := strconv.Atoi(strings.TrimPrefix(slot, "arg ")); err == nil && i >= 1 && i <= len(out.Args) {
				out.Args[i-1] = form
			}
		case isURL:
			if _, set, ok := u.slot(slot); ok {
				set("")
			}
		}
	}
	if isURL {
		out.URL = u.String()
	}
	return out
}
