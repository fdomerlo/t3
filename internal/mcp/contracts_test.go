package mcp_test

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMCPToolSchemaAndErrorContracts(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, stderr := runMCPBatch(t, deps,
		`{invalid-json`,
		`{"jsonrpc":"1.0","id":1,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":2,"method":"does/not_exist"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_nonexistent","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{}}`,
	)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if len(resps) != 6 {
		t.Fatalf("expected 6 responses, got %d", len(resps))
	}

	// JSON-RPC error code contracts.
	wantCodes := []struct {
		idx  int
		code int
		desc string
	}{
		{0, -32700, "parse error"},
		{1, -32600, "invalid request"},
		{2, -32601, "method not found"},
		{3, -32602, "unknown tool"},
		{5, -32602, "missing resource uri"},
	}
	for _, tc := range wantCodes {
		r := resps[tc.idx]
		if r.Error == nil || r.Error.Code != tc.code {
			t.Fatalf("%s: expected error code %d, got %+v", tc.desc, tc.code, r)
		}
	}

	// Schema contract: every registered tool declares valid object inputSchema with additionalProperties:false.
	var listRes struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resps[4].Result, &listRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listRes.Tools) != 21 {
		t.Fatalf("expected 21 MCP tools, got %d", len(listRes.Tools))
	}
	seen := make(map[string]bool, len(listRes.Tools))
	for _, tool := range listRes.Tools {
		if tool.Name == "" || tool.Description == "" {
			t.Fatalf("tool missing name or description: %+v", tool)
		}
		if seen[tool.Name] {
			t.Fatalf("duplicate tool name %q", tool.Name)
		}
		seen[tool.Name] = true
		if typ, _ := tool.InputSchema["type"].(string); typ != "object" {
			t.Fatalf("tool %s schema type = %v, want object", tool.Name, tool.InputSchema["type"])
		}
		if _, ok := tool.InputSchema["properties"].(map[string]any); !ok {
			t.Fatalf("tool %s missing properties object", tool.Name)
		}
		if ap, ok := tool.InputSchema["additionalProperties"].(bool); !ok || ap {
			t.Fatalf("tool %s must set additionalProperties: false, got %v", tool.Name, tool.InputSchema["additionalProperties"])
		}
	}
}
