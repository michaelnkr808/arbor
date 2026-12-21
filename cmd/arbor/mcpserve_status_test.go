package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/mcprun"
)

func TestMCPServeWritesAStatusRecordOnAnInitializeAnswer(t *testing.T) {
	e, p := provenEnv(t)
	ops := p.ops(e, "%1")
	in := `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n"
	var out bytes.Buffer
	watched, wait := mcpServeOut(&out, ops)
	if err := arbormcp.Serve(context.Background(), strings.NewReader(in), watched, mcpServeConfig(ops, p.deps())); err != nil {
		t.Fatal(err)
	}
	wait()
	rec, ok := mcprun.Lookup(e.home, mcprun.ServeKey, "boss")
	if !ok || rec.State != mcprun.StateStart || !rec.At.Equal(e.now) {
		t.Fatalf("record %+v, found %v", rec, ok)
	}
	if !strings.Contains(out.String(), "protocolVersion") {
		t.Errorf("the answer did not reach the agent: %q", out.String())
	}
}

func TestMCPServeWritesNoStatusRecordBeforeAnInitializeAnswer(t *testing.T) {
	e, p := provenEnv(t)
	ops := p.ops(e, "%1")
	var out bytes.Buffer
	watched, wait := mcpServeOut(&out, ops)
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"result":{}}`,
		`{"jsonrpc":"2.0","id":2,"error":{"code":-32601,"message":"method not found"}}`,
		`{"jsonrpc":"2.0","id":3,"result":{"protocolVersion":"x","serverInfo":{"name":"other"}}}`,
		"not json",
	} {
		if _, err := watched.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	wait()
	if _, ok := mcprun.Lookup(e.home, mcprun.ServeKey, "boss"); ok {
		t.Error("a record was written without an initialize answer")
	}
}
