package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMCPRunIsDispatched(t *testing.T) {
	var out, errOut bytes.Buffer
	ops := mcpOps{Home: t.TempDir(), Stdin: strings.NewReader("")}
	if code := runMCP([]string{"run", "0123456789abcdef", "nope"}, &out, &errOut, ops); code != 1 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if !strings.HasPrefix(errOut.String(), "arbor mcp run: ") || out.Len() != 0 {
		t.Fatalf("stdout %q, stderr %q", out.String(), errOut.String())
	}
	errOut.Reset()
	if code := runMCP([]string{"run", "only-one"}, &out, &errOut, ops); code != 2 || !strings.Contains(errOut.String(), "usage: arbor mcp run [--home ABSOLUTE_ARBOR_HOME] (FINGERPRINT NAME | --name NAME)") {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
}
