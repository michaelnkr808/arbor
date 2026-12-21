package mcpview

import (
	"strings"

	"github.com/BurntSushi/toml"
)

func (c *importScan) codex(place ImportPlace, grok bool) {
	data, err := readText(place.Path)
	if err != nil {
		c.problem(place.Path, err)
		return
	}
	if len(data) == 0 {
		return
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		c.problem(place.Path, err)
		return
	}
	servers, _ := doc["mcp_servers"].(map[string]any)
	for _, name := range sortedKeys(servers) {
		table, ok := servers[name].(map[string]any)
		if !ok {
			continue
		}
		def, notes := tomlServer(table, grok)
		c.add(place, name, def, notes)
	}
}

func tomlServer(t map[string]any, grok bool) (map[string]any, []string) {
	def := map[string]any{}
	env := map[string]any{}
	headers := map[string]any{}
	carried := []string{"tool_timeout_sec", "command", "args", "env", "env_vars", "url", "bearer_token_env_var", "http_headers", "env_http_headers"}
	if grok {
		carried = append(carried, "headers", "headers_helper")
	}
	var notes []string
	if cmd, ok := t["command"].(string); ok {
		def["command"] = cmd
	}
	if args, ok := textList(t["args"]); ok {
		def["args"] = args
	}
	if m, ok := textMap(t["env"]); ok {
		for k, v := range m {
			env[k] = keepRef(v)
		}
	}
	if list, ok := t["env_vars"].([]any); ok {
		for _, e := range list {
			name, _ := e.(string)
			if m, ok := e.(map[string]any); ok {
				name, _ = m["name"].(string)
			}
			if varName.MatchString(name) {
				env[name] = "${" + name + "}"
			} else {
				notes = append(notes, "an env_vars entry is not a plain variable name and was not carried")
			}
		}
	}
	if url, ok := t["url"].(string); ok {
		def["type"] = "http"
		def["url"] = url
	}
	if v, ok := t["bearer_token_env_var"].(string); ok && varName.MatchString(v) {
		headers["Authorization"] = "Bearer ${" + v + "}"
	}
	for _, key := range []string{"http_headers", "headers"} {
		if m, ok := textMap(t[key]); ok && (key == "http_headers" || grok) {
			for k, v := range m {
				headers[k] = keepRef(v)
			}
		}
	}
	if m, ok := textMap(t["env_http_headers"]); ok {
		for h, v := range m {
			if varName.MatchString(v) {
				headers[h] = "${" + v + "}"
			}
		}
	}
	if grok {
		if v, ok := t["headers_helper"].(string); ok && strings.TrimSpace(v) != "" {
			def["headersHelper"] = v
		}
	}
	if sec, ok := tomlSeconds(t["tool_timeout_sec"]); ok {
		def["timeout"] = sec * 1000
	}
	if len(env) > 0 {
		def["env"] = env
	}
	if len(headers) > 0 {
		def["headers"] = headers
	}
	if _, ok := def["command"]; !ok {
		if _, ok := def["url"]; !ok {
			notes = append(notes, "it has neither a command nor a url")
		}
	}
	return def, append(notes, notCarried(t, carried...)...)
}

func tomlSeconds(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, n >= 0 && n < 1<<31/1000
	case float64:
		return int64(n), n >= 0 && n < 1<<31/1000
	}
	return 0, false
}
