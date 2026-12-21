package mcpview

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

func (c *importScan) openCode(place ImportPlace) {
	data, err := readText(place.Path)
	if err != nil {
		c.problem(place.Path, err)
		return
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return
	}
	var doc struct {
		MCP map[string]json.RawMessage `json:"mcp"`
	}
	if err := json.Unmarshal(StripJSONC(data), &doc); err != nil {
		c.problem(place.Path, err)
		return
	}
	for _, name := range sortedKeys(doc.MCP) {
		var t map[string]any
		if json.Unmarshal(doc.MCP[name], &t) != nil || t == nil {
			continue
		}
		def, notes := openCodeServer(t)
		c.add(place, name, def, notes)
	}
}

var openCodeEnv = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)

func openCodeText(s string) string { return openCodeEnv.ReplaceAllString(s, "$${$1}") }

func openCodeValue(s string) string {
	if strings.Contains(s, "{file:") {
		return ""
	}
	return keepRef(openCodeText(s))
}

func openCodeServer(t map[string]any) (map[string]any, []string) {
	def := map[string]any{}
	carried := []string{"type", "command", "environment", "url", "headers"}
	var notes []string
	if cmd, ok := textList(t["command"]); ok && len(cmd) > 0 {
		def["command"] = openCodeText(cmd[0])
		if len(cmd) > 1 {
			args := make([]string, 0, len(cmd)-1)
			for _, a := range cmd[1:] {
				args = append(args, openCodeText(a))
			}
			def["args"] = args
		}
	}
	if m, ok := textMap(t["environment"]); ok {
		env := map[string]any{}
		for k, v := range m {
			env[k] = openCodeValue(v)
		}
		if len(env) > 0 {
			def["env"] = env
		}
	}
	if url, ok := t["url"].(string); ok {
		def["type"] = "http"
		def["url"] = openCodeText(url)
		if m, ok := textMap(t["headers"]); ok {
			headers := map[string]any{}
			for k, v := range m {
				headers[k] = openCodeValue(v)
			}
			if len(headers) > 0 {
				def["headers"] = headers
			}
		}
	}
	if _, ok := def["command"]; !ok {
		if _, ok := def["url"]; !ok {
			notes = append(notes, "it has neither a command nor a url")
		}
	}
	return def, append(notes, notCarried(t, carried...)...)
}

func StripJSONC(in []byte) []byte {
	in = bytes.TrimPrefix(in, []byte("\xef\xbb\xbf"))
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		ch := in[i]
		switch {
		case ch == '"':
			j := i + 1
			for j < len(in) && in[j] != '"' {
				if in[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j, len(in)-1)
			out = append(out, in[i:j+1]...)
			i = j
		case ch == '/' && i+1 < len(in) && in[i+1] == '/':
			for i < len(in) && in[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case ch == '/' && i+1 < len(in) && in[i+1] == '*':
			end := bytes.Index(in[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 3
			out = append(out, ' ')
		default:
			out = append(out, ch)
		}
	}
	return dropTrailingCommas(out)
}

func dropTrailingCommas(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); i++ {
		ch := in[i]
		switch ch {
		case '"':
			j := i + 1
			for j < len(in) && in[j] != '"' {
				if in[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j, len(in)-1)
			out = append(out, in[i:j+1]...)
			i = j
		case ',':
			j := i + 1
			for j < len(in) && (in[j] == ' ' || in[j] == '\t' || in[j] == '\n' || in[j] == '\r') {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
			out = append(out, ch)
		default:
			out = append(out, ch)
		}
	}
	return out
}
