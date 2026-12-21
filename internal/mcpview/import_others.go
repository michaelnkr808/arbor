package mcpview

import (
	"bytes"
	"encoding/json"
	"strings"
)

func (c *importScan) claudeForm(place ImportPlace, key string) {
	data, err := readText(place.Path)
	if err != nil {
		c.problem(place.Path, err)
		return
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(StripJSONC(data), &doc); err != nil {
		c.problem(place.Path, err)
		return
	}
	var servers map[string]json.RawMessage
	if raw, ok := doc[key]; ok && json.Unmarshal(raw, &servers) != nil {
		c.problem(place.Path, errNotObject(key))
		return
	}
	for _, name := range sortedKeys(servers) {
		var t map[string]any
		if json.Unmarshal(servers[name], &t) != nil || t == nil {
			continue
		}
		def, notes := claudeFormServer(t)
		c.add(place, name, def, notes)
	}
}

type errNotObject string

func (e errNotObject) Error() string { return "\"" + string(e) + "\" is not an object" }

func claudeFormServer(t map[string]any) (map[string]any, []string) {
	def := map[string]any{}
	carried := []string{"type", "command", "args", "env", "url", "serverUrl", "httpUrl", "headers", "headersHelper", "timeout"}
	if cmd, ok := t["command"].(string); ok {
		def["command"] = cmd
	}
	if args, ok := textList(t["args"]); ok {
		def["args"] = args
	}
	if m, ok := textMap(t["env"]); ok {
		env := map[string]any{}
		for k, v := range m {
			env[k] = keepRef(v)
		}
		def["env"] = env
	}
	for _, k := range []string{"url", "serverUrl", "httpUrl"} {
		if url, ok := t[k].(string); ok {
			def["url"] = url
			def["type"] = "http"
			if typ, _ := t["type"].(string); typ == "sse" {
				def["type"] = "sse"
			}
			break
		}
	}
	if m, ok := textMap(t["headers"]); ok {
		headers := map[string]any{}
		for k, v := range m {
			headers[k] = keepRef(v)
		}
		def["headers"] = headers
	}
	if v, ok := t["headersHelper"].(string); ok && strings.TrimSpace(v) != "" {
		def["headersHelper"] = v
	}
	if n, ok := t["timeout"].(float64); ok && n >= 0 && n < 1<<31 {
		def["timeout"] = int64(n)
	}
	var notes []string
	if _, ok := def["command"]; !ok {
		if _, ok := def["url"]; !ok {
			notes = append(notes, "it has neither a command nor a url")
		}
	}
	return def, append(notes, notCarried(t, carried...)...)
}
