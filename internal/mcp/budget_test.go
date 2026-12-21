package mcp_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMCPBudgetAndReportBurnDown(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, stderr := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_project","arguments":{"action":"create","key":"OPS","name":"Operations"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"create","name":"Sprint 2","start_date":"2026-12-01","end_date":"2026-12-05","active":true}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Deploy","project":"OPS","estimate_minutes":120,"cycle":"active"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_log","arguments":{"action":"add","code":"OPS-1","duration":"60m"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_budget","arguments":{"action":"set","cycle":"active","target_minutes":180}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_budget","arguments":{"action":"list"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_report","arguments":{"period":"week","cycle":"active"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"t3_budget","arguments":{"action":"set","cycle":"active"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"t3_budget","arguments":{"action":"delete","cycle":"active"}}}`,
	)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if len(resps) != 10 {
		t.Fatalf("expected 10 responses, got %d", len(resps))
	}

	// tools/list includes t3_budget.
	if !strings.Contains(string(resps[0].Result), `"t3_budget"`) {
		t.Fatalf("expected t3_budget in tools/list: %s", resps[0].Result)
	}

	// Helper to decode tool text payload.
	decodeText := func(idx int) string {
		t.Helper()
		var call struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resps[idx].Result, &call); err != nil {
			t.Fatalf("resp %d unmarshal: %v", idx, err)
		}
		if call.IsError || len(call.Content) == 0 {
			t.Fatalf("resp %d unexpected error/empty: %+v", idx, call)
		}
		return call.Content[0].Text
	}

	// Set budget returns burn-down.
	setText := decodeText(5)
	if !strings.Contains(setText, `"target_minutes":180`) || !strings.Contains(setText, `"burndown"`) {
		t.Fatalf("unexpected set response: %s", setText)
	}

	// List returns 1 budget.
	listText := decodeText(6)
	var listPayload struct {
		Budgets []map[string]any `json:"budgets"`
	}
	if err := json.Unmarshal([]byte(listText), &listPayload); err != nil || len(listPayload.Budgets) != 1 {
		t.Fatalf("unexpected list response: %s (err=%v)", listText, err)
	}

	// Report with cycle filter includes budget + burndown.
	repText := decodeText(7)
	var repPayload struct {
		Budget *struct {
			TargetMinutes  int   `json:"target_minutes"`
			TrackedSeconds int64 `json:"tracked_seconds"`
			BurnDown       []any `json:"burndown"`
		} `json:"budget"`
	}
	if err := json.Unmarshal([]byte(repText), &repPayload); err != nil {
		t.Fatalf("decode report payload: %v", err)
	}
	if repPayload.Budget == nil || repPayload.Budget.TargetMinutes != 180 || repPayload.Budget.TrackedSeconds != 3600 || len(repPayload.Budget.BurnDown) != 5 {
		t.Fatalf("unexpected report budget: %+v", repPayload.Budget)
	}

	// Missing target_minutes on set returns tool error (isError: true).
	var missingRes struct {
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[8].Result, &missingRes); err != nil || !missingRes.IsError {
		t.Fatalf("expected isError=true for missing target_minutes, got %+v (err=%v)", resps[8], err)
	}

	// Delete succeeds.
	delText := decodeText(9)
	if !strings.Contains(delText, `"deleted":true`) {
		t.Fatalf("unexpected delete response: %s", delText)
	}
}
