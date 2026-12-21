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
	if len(listRes.Tools) != 22 {
		t.Fatalf("expected 22 MCP tools, got %d", len(listRes.Tools))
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

func TestMCPResourcesUnknownFieldsAndKeyPayloads(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	decodeToolPayload := func(t *testing.T, raw json.RawMessage, label string) map[string]any {
		t.Helper()
		var wrap struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &wrap); err != nil {
			t.Fatalf("%s unmarshal tool result: %v", label, err)
		}
		if wrap.IsError {
			t.Fatalf("%s unexpected isError=true: %s", label, string(raw))
		}
		if len(wrap.Content) == 0 {
			t.Fatalf("%s empty content", label)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(wrap.Content[0].Text), &payload); err != nil {
			t.Fatalf("%s unmarshal payload JSON: %v\n%s", label, err, wrap.Content[0].Text)
		}
		return payload
	}

	resps, stderr := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"t3://context/unknown"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Main task","estimate_minutes":60}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Blocker"}}}`,
	)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if len(resps) != 4 {
		t.Fatalf("expected 4 seed responses, got %d", len(resps))
	}
	t1Code := decodeToolPayload(t, resps[2].Result, "create main")["code"].(string)
	t2Code := decodeToolPayload(t, resps[3].Result, "create blocker")["code"].(string)

	more, stderr := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_relation","arguments":{"action":"add","code":"`+t1Code+`","kind":"blocked_by","target_code":"`+t2Code+`"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_budget","arguments":{"action":"set","project":"INBOX","target_minutes":90}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_get_task","arguments":{"code":"`+t1Code+`"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"t3_agenda","arguments":{"action":"view"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"resources/read","params":{"uri":"t3://context/active"}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"bogus":true}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Bad","bogus":1}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"t3_agenda","arguments":{"action":"view","bogus":"x"}}}`,
	)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if len(more) != 9 {
		t.Fatalf("expected 9 contract responses, got %d", len(more))
	}
	resps = append(resps, more...)

	// resources/list includes t3://context/active.
	var rList struct {
		Resources []struct {
			URI string `json:"uri"`
		} `json:"resources"`
	}
	if err := json.Unmarshal(resps[0].Result, &rList); err != nil {
		t.Fatalf("unmarshal resources/list: %v", err)
	}
	foundCtx := false
	for _, r := range rList.Resources {
		if r.URI == "t3://context/active" {
			foundCtx = true
		}
	}
	if !foundCtx {
		t.Fatalf("expected t3://context/active in resources/list, got %+v", rList.Resources)
	}

	// Unknown resource URI returns -32002.
	if resps[1].Error == nil || resps[1].Error.Code != -32002 {
		t.Fatalf("expected -32002 for unknown resource URI, got %+v", resps[1])
	}

	// Key payloads.
	relPayload := decodeToolPayload(t, resps[4].Result, "t3_relation")
	for _, k := range []string{"source_code", "target_code", "kind"} {
		if _, ok := relPayload[k]; !ok {
			t.Fatalf("t3_relation missing %q: %+v", k, relPayload)
		}
	}
	budgetPayload := decodeToolPayload(t, resps[5].Result, "t3_budget")
	for _, k := range []string{"scope", "has_target", "target_minutes", "tracked_seconds"} {
		if _, ok := budgetPayload[k]; !ok {
			t.Fatalf("t3_budget missing %q: %+v", k, budgetPayload)
		}
	}
	listPayload := decodeToolPayload(t, resps[6].Result, "t3_list_tasks")
	tasks, _ := listPayload["tasks"].([]any)
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %+v", listPayload)
	}
	foundBlocked := false
	for _, raw := range tasks {
		tm, _ := raw.(map[string]any)
		if tm["code"] == t1Code {
			foundBlocked = tm["is_blocked"] == true && tm["blocked_by_count"] == float64(1)
		}
	}
	if !foundBlocked {
		t.Fatalf("expected %s is_blocked=true blocked_by_count=1 in t3_list_tasks, got %+v", t1Code, tasks)
	}

	getPayload := decodeToolPayload(t, resps[7].Result, "t3_get_task")
	for _, k := range []string{"labels", "relations", "checklist_items", "notes"} {
		if _, ok := getPayload[k]; !ok {
			t.Fatalf("t3_get_task missing %q: %+v", k, getPayload)
		}
	}
	agendaPayload := decodeToolPayload(t, resps[8].Result, "t3_agenda")
	if _, ok := agendaPayload["calendar_events"]; !ok {
		t.Fatalf("t3_agenda missing calendar_events: %+v", agendaPayload)
	}

	// resources/read t3://context/active returns snake_case focus_progress.
	var rRead struct {
		Contents []struct {
			URI  string `json:"uri"`
			Text string `json:"text"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(resps[9].Result, &rRead); err != nil || len(rRead.Contents) == 0 {
		t.Fatalf("unmarshal resources/read: %v %+v", err, rRead)
	}
	var ctxObj map[string]any
	if err := json.Unmarshal([]byte(rRead.Contents[0].Text), &ctxObj); err != nil {
		t.Fatalf("unmarshal context JSON: %v", err)
	}
	for _, k := range []string{"active_timer", "in_progress_tasks", "focus_progress", "recent_handoffs"} {
		if _, ok := ctxObj[k]; !ok {
			t.Fatalf("t3://context/active missing %q: %+v", k, ctxObj)
		}
	}
	if fp, ok := ctxObj["focus_progress"].(map[string]any); !ok {
		t.Fatalf("expected focus_progress map, got %T", ctxObj["focus_progress"])
	} else if _, ok := fp["daily_tracked_sec"]; !ok {
		t.Fatalf("expected snake_case daily_tracked_sec in focus_progress, got %+v", fp)
	}

	// Unknown fields rejected cleanly with JSON-RPC -32602.
	for _, tc := range []struct {
		idx   int
		label string
	}{
		{10, "t3_list_tasks unknown field"},
		{11, "t3_create_task unknown field"},
		{12, "t3_agenda unknown field"},
	} {
		if resps[tc.idx].Error == nil || resps[tc.idx].Error.Code != -32602 {
			t.Fatalf("%s expected JSON-RPC -32602, got %+v", tc.label, resps[tc.idx])
		}
	}
}
