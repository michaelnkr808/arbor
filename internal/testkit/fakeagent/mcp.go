package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// mcpConfig takes the --mcp-config flags out of args, as Claude Code reads
// them (the flag takes one or more files, up to the next flag; or
// --mcp-config=FILE), and appends the names of the servers in those files
// to $HOME/.fakeclaude/mcp.log, one line per start: "<pid> name,name" (an
// empty list when there was no flag). It returns the other words, so a file
// is never taken for the agent's first message.
func mcpConfig(state string, args []string) []string {
	out := []string{}
	var files []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if v, ok := strings.CutPrefix(a, "--mcp-config="); ok && i > 0 {
			files = append(files, v)
			continue
		}
		if a == "--mcp-config" && i > 0 {
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				files = append(files, args[i])
			}
			continue
		}
		out = append(out, a)
	}
	if len(files) == 0 {
		return out
	}
	var names []string
	for _, f := range files {
		var doc struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		data, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(data, &doc) != nil {
			names = append(names, "!unreadable:"+filepath.Base(f))
			continue
		}
		for n := range doc.MCPServers {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if log, err := os.OpenFile(filepath.Join(state, "mcp.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(log, "%d %s\n", os.Getpid(), strings.Join(names, ","))
		log.Close()
	}
	return out
}
