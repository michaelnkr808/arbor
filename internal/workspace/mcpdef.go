package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"sort"
	"strings"
)

// This file reads one MCP server's definition strictly, field by field, the
// way Claude Code's documentation describes it
// (https://code.claude.com/docs/en/mcp.md), and writes it back from what was
// checked.
//
// The idea in plain words: what the owner confirms must be exactly what
// Claude gets, and a definition Claude would reject must never reach it
// (Claude Code exits at startup on an --mcp-config file it can't take, and
// :restart has already ended the old process by then). Go's JSON reader
// matches a key without regard to case and lets the last of two win, so
// {"command": "a", "Command": "b"} would read as "b" here while Claude runs
// "a". So every key must be exact and known, given once, with the type the
// docs give it; anything else refuses the server with the field named. The
// file Claude is handed is then written by Arbor from the checked values,
// never copied from the owner's text.
//
// The fields Arbor knows, from that page:
//   - every type: "timeout" (a number of milliseconds) and "alwaysLoad"
//     (true or false, "available on all server types");
//   - stdio (no "type", "an entry with no type is a stdio server"; "stdio"
//     is taken too and left out when written): "command" (text), "args" (a
//     list of text), "env" (an object of text);
//   - "http" and "sse": "url" (an http or https address), "headers" (an
//     object of text), "headersHelper" (a command, text), "oauth" (an object
//     of "clientId" text, "callbackPort" a port number, "authServerMetadataUrl"
//     an https address, as the page asks, "scopes" one space-separated text).
// Other types ("ws", "sdk", "streamable-http") are refused for now.
//
// A field Arbor does not know at all (a README's "cwd", Cline's "disabled"
// and "autoApprove") is left out: named to the owner, never handed to Claude.
// A known field of the wrong type, a key given twice, a key that differs
// from a known one only by case, and a field of another type of server
// still refuse the server.

// MCPDef is one server's definition, as checked.
type MCPDef struct {
	// Type is "" (stdio), "http" or "sse".
	Type          string
	Command       string
	Args          []string
	Env           map[string]string
	URL           string
	Headers       map[string]string
	HeadersHelper string
	OAuth         *MCPOAuth
	// Timeout is the tool timeout in milliseconds, nil when not given.
	Timeout *int64
	// AlwaysLoad is nil when not given.
	AlwaysLoad *bool
	// LeftOut are the fields given that Arbor does not know, by name
	// ("oauth.x" inside oauth): never handed to Claude, named to the owner.
	LeftOut []string
	// Given is the definition as it was given (MCPDoc.Put keeps its
	// left-out fields next to the checked values; Claude never gets them).
	Given json.RawMessage
}

// MCPOAuth is a remote server's "oauth" object.
type MCPOAuth struct {
	ClientID              string
	CallbackPort          *int64
	AuthServerMetadataURL string
	Scopes                string
}

// Remote reports whether it is an http or sse server.
func (d MCPDef) Remote() bool { return d.Type == "http" || d.Type == "sse" }

// MarshalJSON writes the definition from the checked values only, with
// Claude Code's exact keys, in a fixed order (so the same definition is
// always the same bytes).
func (d MCPDef) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	field := func(key string, v any) error {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false) // < > & as written: shown on the y/n's s
		if err := enc.Encode(v); err != nil {
			return err
		}
		data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		if !first {
			b.WriteByte(',')
		}
		first = false
		k, _ := json.Marshal(key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(data)
		return nil
	}
	var err error
	add := func(key string, v any) {
		if err == nil {
			err = field(key, v)
		}
	}
	if d.Remote() {
		add("type", d.Type)
		add("url", d.URL)
		if d.Headers != nil {
			add("headers", d.Headers)
		}
		if d.HeadersHelper != "" {
			add("headersHelper", d.HeadersHelper)
		}
		if o := d.OAuth; o != nil {
			m := map[string]any{}
			if o.ClientID != "" {
				m["clientId"] = o.ClientID
			}
			if o.CallbackPort != nil {
				m["callbackPort"] = *o.CallbackPort
			}
			if o.AuthServerMetadataURL != "" {
				m["authServerMetadataUrl"] = o.AuthServerMetadataURL
			}
			if o.Scopes != "" {
				m["scopes"] = o.Scopes
			}
			add("oauth", m)
		}
	} else {
		add("command", d.Command)
		if d.Args != nil {
			add("args", d.Args)
		}
		if d.Env != nil {
			add("env", d.Env)
		}
	}
	if d.Timeout != nil {
		add("timeout", *d.Timeout)
	}
	if d.AlwaysLoad != nil {
		add("alwaysLoad", *d.AlwaysLoad)
	}
	b.WriteByte('}')
	return b.Bytes(), err
}

// ParseMCPDef reads a definition strictly (see the top of this file). The
// error names the field and why, in plain words.
func ParseMCPDef(raw json.RawMessage) (MCPDef, error) {
	d := MCPDef{Given: raw}
	fields, err := strictObject(raw)
	if err != nil {
		return d, fmt.Errorf("its definition %v", err)
	}
	if v, ok := fields["type"]; ok {
		if d.Type, err = strictText(v); err != nil {
			return d, fieldError("type", err)
		}
	}
	allowed := map[string]bool{"type": true, "timeout": true, "alwaysLoad": true}
	switch d.Type {
	case "", "stdio":
		d.Type = ""
		for _, k := range []string{"command", "args", "env"} {
			allowed[k] = true
		}
	case "http", "sse":
		for _, k := range []string{"url", "headers", "headersHelper", "oauth"} {
			allowed[k] = true
		}
	default:
		return d, fmt.Errorf("\"type\" %q isn't one Arbor passes on (no type for stdio, or http or sse)", d.Type)
	}
	unknown, err := sortFields(fields, allowed, mcpKnownFields)
	if err != nil {
		return d, err
	}
	d.LeftOut = unknown
	for key, v := range fields {
		switch key {
		case "type":
		case "command":
			d.Command, err = strictText(v)
			if err == nil && strings.TrimSpace(d.Command) == "" {
				err = errors.New("is empty")
			}
		case "args":
			d.Args, err = strictTextList(v)
		case "env":
			d.Env, err = strictTextMap(v)
		case "url":
			d.URL, err = strictAddress(v)
		case "headers":
			d.Headers, err = strictTextMap(v)
		case "headersHelper":
			d.HeadersHelper, err = strictText(v)
			if err == nil && strings.TrimSpace(d.HeadersHelper) == "" {
				err = errors.New("is empty")
			}
		case "oauth":
			var left []string
			d.OAuth, left, err = strictOAuth(v)
			d.LeftOut = append(d.LeftOut, left...)
		case "timeout":
			var n int64
			n, err = strictCount(v, 1<<31)
			d.Timeout = &n
		case "alwaysLoad":
			var on bool
			on, err = strictBool(v)
			d.AlwaysLoad = &on
		}
		if err != nil {
			return d, fieldError(key, err)
		}
	}
	sort.Strings(d.LeftOut)
	d.LeftOut = slices.Compact(d.LeftOut) // a top-level "oauth.x" and an "x" inside oauth are one name
	switch {
	case !d.Remote() && d.Command == "":
		return d, errors.New("a stdio server needs a \"command\" (an http or sse server needs a \"type\")")
	case d.Remote() && d.URL == "":
		return d, fmt.Errorf("an %s server needs a \"url\"", d.Type)
	}
	return d, nil
}

func fieldError(key string, err error) error { return fmt.Errorf("%q %v", key, err) }

// mcpKnownFields are every field of a server Arbor knows, of any type.
var mcpKnownFields = map[string]bool{
	"type": true, "command": true, "args": true, "env": true, "url": true, "headers": true,
	"headersHelper": true, "oauth": true, "timeout": true, "alwaysLoad": true,
}

// sortFields checks an object's keys: each allowed one is fine; one known but
// not allowed here (a field of another type of server), or one that differs
// from a known one only by case, refuses it; any other is unknown, returned
// sorted to be left out.
func sortFields(fields map[string]json.RawMessage, allowed, known map[string]bool) (unknown []string, err error) {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if allowed[k] {
			continue
		}
		if known[k] {
			return nil, fmt.Errorf("%q is not a field of this type of server", k)
		}
		for a := range known {
			if strings.EqualFold(a, k) {
				return nil, fmt.Errorf("%q is not a field Arbor knows: fields are exact-case (did you mean %q?)", k, a)
			}
		}
		unknown = append(unknown, k)
	}
	return unknown, nil
}

// onlyKnown refuses a key that is not one of allowed, exactly; one that
// differs only by case is named as such.
func onlyKnown(fields map[string]json.RawMessage, allowed map[string]bool, where string) error {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if allowed[k] {
			continue
		}
		for a := range allowed {
			if strings.EqualFold(a, k) {
				return fmt.Errorf("%q is not a field Arbor knows: fields are exact-case (did you mean %q?)", k, a)
			}
		}
		known := make([]string, 0, len(allowed))
		for a := range allowed {
			known = append(known, a)
		}
		sort.Strings(known)
		return fmt.Errorf("%q is not a field Arbor knows for %s (it knows %s); Arbor refuses a field it doesn't know yet", k, where, strings.Join(known, ", "))
	}
	return nil
}

// strictObject reads a JSON object, refusing a key given twice and anything
// after the object.
func strictObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New("is not a JSON object")
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, errors.New("is not a JSON object")
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("is not a JSON object")
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("gives %q twice", key)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, errors.New("is not a JSON object")
		}
		out[key] = v
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("is not a JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("has more after the object")
	}
	return out, nil
}

func firstByte(v json.RawMessage) byte {
	t := bytes.TrimSpace(v)
	if len(t) == 0 {
		return 0
	}
	return t[0]
}

// strictText is a JSON string (never null, a number or anything else), with
// no NUL or line break.
func strictText(v json.RawMessage) (string, error) {
	var s string
	if firstByte(v) != '"' || json.Unmarshal(v, &s) != nil {
		return "", errors.New("must be text")
	}
	if strings.ContainsAny(s, "\x00\n\r") {
		return "", errors.New("can't hold a line break")
	}
	return s, nil
}

func strictTextList(v json.RawMessage) ([]string, error) {
	var items []json.RawMessage
	if firstByte(v) != '[' || json.Unmarshal(v, &items) != nil {
		return nil, errors.New("must be a list of text")
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		var s string
		if firstByte(it) != '"' || json.Unmarshal(it, &s) != nil {
			return nil, errors.New("must be a list of text")
		}
		if strings.ContainsRune(s, 0) {
			return nil, errors.New("can't hold a NUL")
		}
		out = append(out, s) // an argument may hold a line break
	}
	return out, nil
}

func strictTextMap(v json.RawMessage) (map[string]string, error) {
	fields, err := strictObject(v)
	if err != nil {
		return nil, errors.New("must be an object of text values")
	}
	out := map[string]string{}
	for k, raw := range fields {
		if k == "" || strings.ContainsAny(k, "\x00\n\r") {
			return nil, errors.New("can't hold an empty name or a line break")
		}
		s, err := strictText(raw)
		if err != nil {
			return nil, fmt.Errorf("must be an object of text values (%q is not text)", k)
		}
		out[k] = s
	}
	return out, nil
}

func strictAddress(v json.RawMessage) (string, error) {
	s, err := strictText(v)
	if err != nil {
		return "", err
	}
	p, err := url.Parse(s)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
		return "", errors.New("must be an http:// or https:// address")
	}
	return s, nil
}

func strictCount(v json.RawMessage, max int64) (int64, error) {
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	c := firstByte(v)
	if c < '0' || c > '9' || dec.Decode(&n) != nil {
		return 0, errors.New("must be a whole number")
	}
	i, err := n.Int64()
	if err != nil || i < 0 || i > max {
		return 0, errors.New("must be a whole number")
	}
	return i, nil
}

func strictBool(v json.RawMessage) (bool, error) {
	switch string(bytes.TrimSpace(v)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, errors.New("must be true or false")
}

func strictOAuth(v json.RawMessage) (*MCPOAuth, []string, error) {
	fields, err := strictObject(v)
	if err != nil {
		return nil, nil, err
	}
	known := map[string]bool{"clientId": true, "callbackPort": true, "authServerMetadataUrl": true, "scopes": true}
	unknown, err := sortFields(fields, known, known)
	if err != nil {
		return nil, nil, err
	}
	for i, k := range unknown {
		unknown[i] = "oauth." + k
	}
	o := &MCPOAuth{}
	for k, raw := range fields {
		switch k {
		case "clientId":
			o.ClientID, err = strictText(raw)
		case "callbackPort":
			var n int64
			n, err = strictCount(raw, 65535)
			if err == nil && n == 0 {
				err = errors.New("must be a port number")
			}
			o.CallbackPort = &n
		case "authServerMetadataUrl":
			// Claude's page: it "must use https://".
			o.AuthServerMetadataURL, err = strictAddress(raw)
			if err == nil && !strings.HasPrefix(o.AuthServerMetadataURL, "https://") {
				err = errors.New("must be an https:// address")
			}
		case "scopes":
			o.Scopes, err = strictText(raw)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%q %v", k, err)
		}
	}
	return o, unknown, nil
}
