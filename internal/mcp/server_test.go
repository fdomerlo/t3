package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/mcp"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

type rpcWireResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newTestMCPServices(t *testing.T, now *time.Time) mcp.Dependencies {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("sqlite.Open(:memory:): %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	clock := func() time.Time { return *now }
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(time.UTC))
	snapStore := service.NewSyncSnapshotStore(store, store, store, store, store, store, clock,
		service.WithSyncSnapshotChecklists(store),
		service.WithSyncSnapshotNotes(store),
		service.WithSyncSnapshotGoals(store),
	)
	syncCfgPath := filepath.Join(t.TempDir(), "sync.json")
	return mcp.Dependencies{
		Projects:   service.NewProjectService(store, service.WithProjectClock(clock)),
		Cycles:     service.NewCycleService(store, store, service.WithCycleClock(clock)),
		Tasks:      service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store), service.WithLabelRepository(store), service.WithTaskChecklistRepository(store), service.WithTaskLocation(time.UTC)),
		Timers:     service.NewTimerService(store, store, service.WithTimerClock(clock)),
		Labels:     service.NewLabelService(store),
		Checklists: service.NewChecklistService(store, store, service.WithChecklistClock(clock)),
		Notes:      service.NewNoteService(store, store, service.WithNoteClock(clock)),
		Agenda:     service.NewAgendaService(store, store, store, store, service.WithAgendaClock(clock), service.WithAgendaLocation(time.UTC)),
		Goals:      service.NewGoalService(store, reportSvc, service.WithGoalClock(clock), service.WithGoalLocation(time.UTC)),
		Budgets:    service.NewBudgetService(store, store, store, store, store, service.WithBudgetClock(clock), service.WithBudgetLocation(time.UTC)),
		Relations:  service.NewRelationService(store, store, service.WithRelationClock(clock)),
		Reports:    reportSvc,
		Reviews:    service.NewReviewService(reportSvc, store, store, store, service.WithReviewClock(clock), service.WithReviewLocation(time.UTC)),
		Sync:       service.NewSyncService(snapStore, service.WithSyncClock(clock), service.WithSyncConfigPath(syncCfgPath)),
		Version:    "v0.1.0",
		Clock:      clock,
		Location:   time.UTC,
	}
}

func runMCPBatch(t *testing.T, deps mcp.Dependencies, requests ...string) ([]rpcWireResponse, string) {
	t.Helper()
	var inBuf, outBuf, errBuf bytes.Buffer
	for _, r := range requests {
		inBuf.WriteString(r)
		inBuf.WriteByte('\n')
	}
	deps.In = &inBuf
	deps.Out = &outBuf
	deps.Err = &errBuf

	srv, err := mcp.NewServer(deps)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Serve(context.Background()); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	rawLines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	var responses []rpcWireResponse
	if strings.TrimSpace(outBuf.String()) == "" {
		return nil, errBuf.String()
	}
	for _, line := range rawLines {
		var resp rpcWireResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("invalid response JSON line %q: %v", line, err)
		}
		responses = append(responses, resp)
	}
	return responses, errBuf.String()
}

func TestMCPLifecycleToolsAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	ctx := context.Background()

	// Seed an extra project and an active cycle.
	if _, err := deps.Projects.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS project: %v", err)
	}
	cy, err := deps.Cycles.Create(ctx, service.CreateCycleInput{Name: "Sprint 1", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_list_projects","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Write MCP server","project":"OPS","description":"stdio JSON-RPC","priority":"high","estimate_minutes":45,"status":"todo"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Backlog item","status":"backlog"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"project":"OPS","cycle":"active"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"cycle":"none"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"start","code":"OPS-1"}}}`,
	)
	if errOut != "" {
		t.Fatalf("unexpected stderr output: %q", errOut)
	}
	// notifications/initialized must not produce a response, so 8 requests -> 8 responses (ids 1..8).
	if len(resps) != 8 {
		t.Fatalf("got %d responses, want 8", len(resps))
	}

	// 1. initialize
	var initRes struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if err := json.Unmarshal(resps[0].Result, &initRes); err != nil {
		t.Fatalf("unmarshal initialize: %v", err)
	}
	if initRes.ProtocolVersion != "2024-11-05" || initRes.ServerInfo.Name != "t3" || initRes.ServerInfo.Version != "v0.1.0" {
		t.Fatalf("unexpected initialize result: %+v", initRes)
	}

	// 2. tools/list
	var listToolsRes struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resps[1].Result, &listToolsRes); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	if len(listToolsRes.Tools) != 22 {
		t.Fatalf("got %d tools, want 22", len(listToolsRes.Tools))
	}

	// Helper to unwrap tools/call text content.
	unwrapToolText := func(resp rpcWireResponse) (string, bool) {
		t.Helper()
		if resp.Error != nil {
			t.Fatalf("unexpected rpc error for id=%s: %+v", string(resp.ID), resp.Error)
		}
		var callRes struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resp.Result, &callRes); err != nil {
			t.Fatalf("unmarshal tools/call: %v", err)
		}
		if len(callRes.Content) != 1 || callRes.Content[0].Type != "text" {
			t.Fatalf("unexpected content: %+v", callRes.Content)
		}
		return callRes.Content[0].Text, callRes.IsError
	}

	// 3. t3_list_projects
	projText, isErr := unwrapToolText(resps[2])
	if isErr || !strings.Contains(projText, `"INBOX"`) || !strings.Contains(projText, `"OPS"`) {
		t.Fatalf("t3_list_projects unexpected: isErr=%v text=%s", isErr, projText)
	}

	// 4. t3_create_task OPS-1
	createText, isErr := unwrapToolText(resps[3])
	if isErr || !strings.Contains(createText, `"code":"OPS-1"`) || !strings.Contains(createText, `"priority":"high"`) {
		t.Fatalf("t3_create_task unexpected: isErr=%v text=%s", isErr, createText)
	}

	// 5. t3_create_task backlog default INBOX-1
	backlogText, isErr := unwrapToolText(resps[4])
	if isErr || !strings.Contains(backlogText, `"code":"INBOX-1"`) || !strings.Contains(backlogText, `"status":"backlog"`) {
		t.Fatalf("t3_create_task backlog unexpected: isErr=%v text=%s", isErr, backlogText)
	}

	// 6. t3_list_tasks project=OPS cycle=active
	listActiveText, isErr := unwrapToolText(resps[5])
	if isErr || !strings.Contains(listActiveText, `"code":"OPS-1"`) || strings.Contains(listActiveText, `"INBOX-1"`) {
		t.Fatalf("t3_list_tasks active unexpected: isErr=%v text=%s", isErr, listActiveText)
	}
	if !strings.Contains(listActiveText, `"cycle_id":`+jsonNumber(cy.ID)) {
		t.Fatalf("expected cycle_id %d in %s", cy.ID, listActiveText)
	}

	// 7. t3_list_tasks cycle=none
	listNoneText, isErr := unwrapToolText(resps[6])
	if isErr || !strings.Contains(listNoneText, `"INBOX-1"`) || strings.Contains(listNoneText, `"OPS-1"`) {
		t.Fatalf("t3_list_tasks none unexpected: isErr=%v text=%s", isErr, listNoneText)
	}

	// 8. t3_timer start OPS-1
	startText, isErr := unwrapToolText(resps[7])
	if isErr || !strings.Contains(startText, `"active":true`) || !strings.Contains(startText, `"task_code":"OPS-1"`) {
		t.Fatalf("t3_timer start unexpected: isErr=%v text=%s", isErr, startText)
	}

	// Advance clock 15m30s and query status, stop, update status, and error cases.
	now = now.Add(15*time.Minute + 30*time.Second)
	resps2, _ := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"status"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"stop"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"t3_update_task_status","arguments":{"code":"OPS-1","status":"done"}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"start"}}}`,
		`{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Invalid status","status":"done"}}}`,
		`{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"unknown_tool","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":16,"method":"unknown/method"}`,
		`{not-valid-json`,
	)
	if len(resps2) != 8 {
		t.Fatalf("got %d responses, want 8", len(resps2))
	}

	statusText, isErr := unwrapToolText(resps2[0])
	if isErr || !strings.Contains(statusText, `"elapsed_seconds":930`) || !strings.Contains(statusText, `"elapsed_formatted":"00:15:30"`) {
		t.Fatalf("t3_timer status unexpected: isErr=%v text=%s", isErr, statusText)
	}

	stopText, isErr := unwrapToolText(resps2[1])
	if isErr || !strings.Contains(stopText, `"active":false`) || !strings.Contains(stopText, `"elapsed_seconds":930`) {
		t.Fatalf("t3_timer stop unexpected: isErr=%v text=%s", isErr, stopText)
	}

	updateText, isErr := unwrapToolText(resps2[2])
	if isErr || !strings.Contains(updateText, `"status":"done"`) || !strings.Contains(updateText, `"tracked_seconds":930`) {
		t.Fatalf("t3_update_task_status unexpected: isErr=%v text=%s", isErr, updateText)
	}

	// Tool validation errors return isError=true.
	_, isErr = unwrapToolText(resps2[3])
	if !isErr {
		t.Fatalf("expected isError=true for t3_timer start without code")
	}
	_, isErr = unwrapToolText(resps2[4])
	if !isErr {
		t.Fatalf("expected isError=true for t3_create_task with status=done")
	}

	// JSON-RPC protocol errors.
	if resps2[5].Error == nil || resps2[5].Error.Code != -32602 {
		t.Fatalf("expected -32602 for unknown tool, got %+v", resps2[5].Error)
	}
	if resps2[6].Error == nil || resps2[6].Error.Code != -32601 {
		t.Fatalf("expected -32601 for unknown method, got %+v", resps2[6].Error)
	}
	if resps2[7].Error == nil || resps2[7].Error.Code != -32700 {
		t.Fatalf("expected -32700 for parse error, got %+v", resps2[7].Error)
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestMCPDueDatesLabelsAndTimerResume(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Due soon","due":"tomorrow","labels":["Backend","bug"]}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"due":"upcoming","label":"backend"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_list_labels","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"start","code":"INBOX-1"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"resume"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Bad date","due":"nope"}}}`,
	)
	if errOut != "" {
		t.Fatalf("unexpected stderr: %s", errOut)
	}
	if len(resps) != 6 {
		t.Fatalf("got %d responses, want 6", len(resps))
	}

	text := func(i int) string {
		t.Helper()
		if resps[i].Error != nil {
			t.Fatalf("response %d error: %+v", i, resps[i].Error)
		}
		var callRes struct {
			Content []struct {
				Text    string `json:"text"`
				IsError bool   `json:"isError"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resps[i].Result, &callRes); err != nil {
			t.Fatalf("unmarshal response %d: %v", i, err)
		}
		if callRes.IsError && i != 5 {
			t.Fatalf("tool %d returned isError: %s", i, callRes.Content[0].Text)
		}
		return callRes.Content[0].Text
	}

	createText := text(0)
	if !strings.Contains(createText, `"due_date":"2026-12-15"`) || !strings.Contains(createText, `"labels":["backend","bug"]`) {
		t.Fatalf("unexpected create output: %s", createText)
	}

	listText := text(1)
	if !strings.Contains(listText, `"code":"INBOX-1"`) || !strings.Contains(listText, `"labels":["backend","bug"]`) {
		t.Fatalf("unexpected list output: %s", listText)
	}

	labelsText := text(2)
	if !strings.Contains(labelsText, `"backend"`) || !strings.Contains(labelsText, `"bug"`) {
		t.Fatalf("unexpected labels output: %s", labelsText)
	}

	startText := text(3)
	if !strings.Contains(startText, `"task_code":"INBOX-1"`) {
		t.Fatalf("unexpected start output: %s", startText)
	}

	resumeText := text(4)
	if !strings.Contains(resumeText, `"action":"resume"`) || !strings.Contains(resumeText, `"task_code":"INBOX-1"`) || !strings.Contains(resumeText, `"entry_id":1`) || strings.Contains(resumeText, `"previous_timer_closed":true`) {
		t.Fatalf("unexpected resume output: %s", resumeText)
	}

	_ = text(5)
	var badRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[5].Result, &badRes); err != nil {
		t.Fatalf("unmarshal bad-date response: %v", err)
	}
	if !badRes.IsError {
		t.Fatalf("expected isError for invalid due date, got %s", badRes.Content[0].Text)
	}
}

func TestMCPOverdueFilterSkipsTerminalTasks(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Late open","due":"2026-12-10"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Late done","due":"2026-12-10","status":"done"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"due":"overdue"}}}`,
	)
	if errOut != "" {
		t.Fatalf("unexpected stderr: %s", errOut)
	}
	if len(resps) != 3 {
		t.Fatalf("got %d responses, want 3", len(resps))
	}
	for i := 0; i < 2; i++ {
		if resps[i].Error != nil {
			t.Fatalf("create %d error: %+v", i, resps[i].Error)
		}
	}

	var callRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[2].Result, &callRes); err != nil {
		t.Fatalf("unmarshal list response: %v", err)
	}
	if callRes.IsError {
		t.Fatalf("list returned isError: %s", callRes.Content[0].Text)
	}
	text := callRes.Content[0].Text
	if !strings.Contains(text, "Late open") {
		t.Fatalf("expected open overdue task, got %s", text)
	}
	if strings.Contains(text, "Late done") {
		t.Fatalf("expected done task excluded from overdue, got %s", text)
	}
}

func TestMCPChecklistToolAndListRollup(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Deploy release"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_checklist","arguments":{"action":"add","code":"INBOX-1","title":"Tag v0.7.0"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_checklist","arguments":{"action":"add","code":"INBOX-1","title":"Verify CI"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_checklist","arguments":{"action":"toggle","item_id":1}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_checklist","arguments":{"action":"list","code":"INBOX-1"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_checklist","arguments":{"action":"delete","item_id":2}}}`,
	)
	if errOut != "" {
		t.Fatalf("unexpected stderr: %s", errOut)
	}
	if len(resps) != 7 {
		t.Fatalf("got %d responses, want 7", len(resps))
	}

	unwrap := func(idx int) string {
		t.Helper()
		if resps[idx].Error != nil {
			t.Fatalf("resp %d rpc error: %+v", idx, resps[idx].Error)
		}
		var callRes struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resps[idx].Result, &callRes); err != nil {
			t.Fatalf("unmarshal resp %d: %v", idx, err)
		}
		if callRes.IsError {
			t.Fatalf("resp %d returned isError: %s", idx, callRes.Content[0].Text)
		}
		return callRes.Content[0].Text
	}

	if !strings.Contains(unwrap(1), `"title":"Tag v0.7.0"`) {
		t.Fatalf("unexpected add checklist response: %s", unwrap(1))
	}
	if !strings.Contains(unwrap(3), `"done":true`) {
		t.Fatalf("unexpected toggle response: %s", unwrap(3))
	}
	listChecklist := unwrap(4)
	if !strings.Contains(listChecklist, `"total":2`) || !strings.Contains(listChecklist, `"done":1`) {
		t.Fatalf("unexpected checklist list response: %s", listChecklist)
	}
	listTasks := unwrap(5)
	if !strings.Contains(listTasks, `"checklist":{"total":2,"done":1}`) {
		t.Fatalf("expected checklist rollup in t3_list_tasks, got: %s", listTasks)
	}
	if !strings.Contains(unwrap(6), `"deleted":true`) {
		t.Fatalf("unexpected delete response: %s", unwrap(6))
	}
}

func TestMCPRecurrenceAndAgendaTool(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Weekly review","recurrence":"weekly","due":"today","estimate_minutes":30}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Ad-hoc task"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_agenda","arguments":{"action":"plan","code":"INBOX-2","target":"tomorrow"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_agenda","arguments":{"action":"view","date":"today"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_update_task_status","arguments":{"code":"INBOX-1","status":"done"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"status":"todo"}}}`,
	)
	if errOut != "" {
		t.Fatalf("unexpected stderr: %s", errOut)
	}
	if len(resps) != 6 {
		t.Fatalf("got %d responses, want 6", len(resps))
	}

	unwrap := func(idx int) string {
		t.Helper()
		if resps[idx].Error != nil {
			t.Fatalf("resp %d rpc error: %+v", idx, resps[idx].Error)
		}
		var callRes struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(resps[idx].Result, &callRes); err != nil {
			t.Fatalf("unmarshal resp %d: %v", idx, err)
		}
		if callRes.IsError {
			t.Fatalf("resp %d isError: %s", idx, callRes.Content[0].Text)
		}
		return callRes.Content[0].Text
	}

	if !strings.Contains(unwrap(0), `"recurrence":"weekly"`) {
		t.Fatalf("expected recurrence in create output: %s", unwrap(0))
	}
	if !strings.Contains(unwrap(2), `"due_date":"2026-12-16"`) {
		t.Fatalf("expected INBOX-2 planned for tomorrow: %s", unwrap(2))
	}
	if !strings.Contains(unwrap(3), `"planned_minutes":30`) || !strings.Contains(unwrap(3), `"INBOX-1"`) {
		t.Fatalf("unexpected agenda view: %s", unwrap(3))
	}
	todoTasks := unwrap(5)
	if !strings.Contains(todoTasks, `"code":"INBOX-3"`) || !strings.Contains(todoTasks, `"due_date":"2026-12-22"`) || !strings.Contains(todoTasks, `"recurrence":"weekly"`) {
		t.Fatalf("expected spawned INBOX-3 due 2026-12-22 in todo tasks, got: %s", todoTasks)
	}
}

func TestMCPMoveTaskBetweenProjects(t *testing.T) {
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	ctx := context.Background()
	if _, err := deps.Projects.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"First quick task"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Second quick task"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_move_task","arguments":{"codes":["INBOX-1","INBOX-2"],"project":"OPS","priority":"high"}}}`,
	)
	if errOut != "" || len(resps) != 3 || resps[2].Error != nil {
		t.Fatalf("unexpected batch move MCP outcome: errOut=%q resps=%+v", errOut, resps)
	}
	var callRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[2].Result, &callRes); err != nil || callRes.IsError {
		t.Fatalf("unexpected move response: %s err=%v", callRes.Content[0].Text, err)
	}
	txt := callRes.Content[0].Text
	if !strings.Contains(txt, `"code":"OPS-1"`) || !strings.Contains(txt, `"code":"OPS-2"`) || !strings.Contains(txt, `"project_key":"OPS"`) {
		t.Fatalf("expected tasks moved to OPS-1 and OPS-2, got: %s", txt)
	}
}

func TestMCPGoalToolSetAndStatus(t *testing.T) {
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_goal","arguments":{"action":"set","daily_minutes":120,"weekly_minutes":600,"break_every_minutes":45}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_goal","arguments":{"action":"status"}}}`,
	)
	if errOut != "" || len(resps) != 2 || resps[0].Error != nil || resps[1].Error != nil {
		t.Fatalf("unexpected goal MCP outcome: errOut=%q resps=%+v", errOut, resps)
	}
	var callRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[1].Result, &callRes); err != nil || callRes.IsError {
		t.Fatalf("goal status error: %v", err)
	}
	txt := callRes.Content[0].Text
	if !strings.Contains(txt, `"daily_goal_minutes":120`) || !strings.Contains(txt, `"weekly_goal_minutes":600`) || !strings.Contains(txt, `"break_every_minutes":45`) {
		t.Fatalf("unexpected goal MCP status: %s", txt)
	}
}

func TestMCPFullCRUDProjectCycleTaskUpdateGetDeleteAndLog(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)

	unwrap := func(r rpcWireResponse) (string, bool) {
		t.Helper()
		if r.Error != nil {
			t.Fatalf("unexpected rpc error for id=%s: %+v", string(r.ID), r.Error)
		}
		var callRes struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(r.Result, &callRes); err != nil {
			t.Fatalf("unmarshal tool result: %v", err)
		}
		return callRes.Content[0].Text, callRes.IsError
	}

	resps, errOut := runMCPBatch(t, deps,
		// 1-3: t3_project create, rename, delete empty temp project
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_project","arguments":{"action":"create","key":"DOTS","name":"Dotfiles"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_project","arguments":{"action":"rename","key":"DOTS","name":"Dotfiles Repo"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_project","arguments":{"action":"create","key":"TMP","name":"Temp"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_project","arguments":{"action":"delete","key":"TMP"}}}`,
		// 5-9: t3_cycle create, update, activate, create next, active
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"create","name":"Sprint A","start_date":"2026-12-16","end_date":"2026-12-30"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"update","id":1,"name":"Sprint Alpha"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"activate","id":1}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"create","name":"Sprint Beta","start_date":"2026-12-31","end_date":"2027-01-14"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"active"}}}`,
		// 10-11: create task with checklist + cycle, and second task for search/delete
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Hyprland config","project":"DOTS","description":"Initial setup","cycle":"active","checklist":["Symlink kitty","Test binds"]}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"t3_create_task","arguments":{"title":"Disposable task","project":"DOTS"}}}`,
		// 12: t3_update_task with append_description, priority, estimate, due, recurrence, labels
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"t3_update_task","arguments":{"code":"DOTS-1","description":"Added monitor rule","append_description":true,"priority":"high","estimate_minutes":90,"due":"2026-12-20","recurrence":"weekly","labels":["wm","wayland"]}}}`,
		// 13-15: t3_timer start with note, t3_log add/edit/list
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"t3_timer","arguments":{"action":"start","code":"DOTS-1","note":"Wiring monitors"}}}`,
		`{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"t3_log","arguments":{"action":"add","code":"DOTS-1","minutes":30,"note":"Docs review"}}}`,
		`{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"t3_log","arguments":{"action":"edit","entry_id":2,"duration":"45m","note":"Docs + tests review"}}}`,
		// 16-17: t3_get_task full payload + t3_list_tasks search & limit
		`{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"t3_get_task","arguments":{"code":"DOTS-1"}}}`,
		`{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"search":"hyprland","limit":1}}}`,
		// 18-19: t3_delete_task + t3_cycle close migrating DOTS-1 to cycle 2
		`{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"t3_delete_task","arguments":{"code":"DOTS-2"}}}`,
		`{"jsonrpc":"2.0","id":19,"method":"tools/call","params":{"name":"t3_cycle","arguments":{"action":"close","id":1,"next_cycle_id":2}}}`,
	)
	if errOut != "" || len(resps) != 19 {
		t.Fatalf("unexpected batch result: len=%d errOut=%q", len(resps), errOut)
	}

	for i, r := range resps {
		txt, isErr := unwrap(r)
		if isErr {
			t.Fatalf("call %d returned error: %s", i+1, txt)
		}
	}

	if txt, _ := unwrap(resps[1]); !strings.Contains(txt, `"key":"DOTS"`) || !strings.Contains(txt, `"name":"Dotfiles Repo"`) {
		t.Fatalf("unexpected project rename output: %s", txt)
	}
	if txt, _ := unwrap(resps[8]); !strings.Contains(txt, `"name":"Sprint Alpha"`) || !strings.Contains(txt, `"status":"active"`) {
		t.Fatalf("unexpected active cycle output: %s", txt)
	}
	if txt, _ := unwrap(resps[9]); !strings.Contains(txt, `"code":"DOTS-1"`) || !strings.Contains(txt, `"total":2`) {
		t.Fatalf("expected DOTS-1 with checklist total=2, got: %s", txt)
	}
	if txt, _ := unwrap(resps[11]); !strings.Contains(txt, `Initial setup\n\nAdded monitor rule`) || !strings.Contains(txt, `"recurrence":"weekly"`) || !strings.Contains(txt, `"wayland"`) {
		t.Fatalf("unexpected t3_update_task output: %s", txt)
	}
	if txt, _ := unwrap(resps[15]); !strings.Contains(txt, `"Symlink kitty"`) || !strings.Contains(txt, `"Docs + tests review"`) || !strings.Contains(txt, `"duration_seconds":2700`) {
		t.Fatalf("unexpected t3_get_task full context: %s", txt)
	}
	if txt, _ := unwrap(resps[16]); !strings.Contains(txt, `"DOTS-1"`) || strings.Contains(txt, `"DOTS-2"`) {
		t.Fatalf("unexpected search+limit list result: %s", txt)
	}
	if txt, _ := unwrap(resps[17]); !strings.Contains(txt, `"deleted":["DOTS-2"]`) {
		t.Fatalf("unexpected t3_delete_task output: %s", txt)
	}
	if txt, _ := unwrap(resps[18]); !strings.Contains(txt, `"migrated_tasks":1`) {
		t.Fatalf("expected 1 task migrated on cycle close, got: %s", txt)
	}
}

func TestMCPNoteToolAndGetTaskNotes(t *testing.T) {
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	ctx := context.Background()

	task, err := deps.Tasks.CreateTask(ctx, service.CreateTaskInput{Title: "Agent handoff task"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"add","code":"`+task.Code+`","kind":"decision","author":"antigravity","body":"Pick SQLite task_notes table"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"add","code":"`+task.Code+`","kind":"handoff","author":"opencode","body":"Ready for TUI review"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"list","code":"`+task.Code+`"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_get_task","arguments":{"code":"`+task.Code+`"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"delete","note_id":1}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"list","code":"`+task.Code+`"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_note","arguments":{"action":"add","code":"`+task.Code+`","body":"   "}}}`,
	)
	if errOut != "" || len(resps) != 8 {
		t.Fatalf("unexpected batch result: len=%d errOut=%q", len(resps), errOut)
	}

	unwrap := func(r rpcWireResponse) (string, bool) {
		var out struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(r.Result, &out); err != nil {
			t.Fatalf("unmarshal tool result: %v (%s)", err, string(r.Result))
		}
		if len(out.Content) == 0 {
			return "", out.IsError
		}
		return out.Content[0].Text, out.IsError
	}

	for i := 1; i <= 6; i++ {
		if txt, isErr := unwrap(resps[i]); isErr {
			t.Fatalf("call %d returned error: %s", i+1, txt)
		}
	}

	if txt, _ := unwrap(resps[1]); !strings.Contains(txt, `"kind":"decision"`) || !strings.Contains(txt, `"author":"antigravity"`) || !strings.Contains(txt, `"body":"Pick SQLite task_notes table"`) {
		t.Fatalf("unexpected t3_note add output: %s", txt)
	}
	if txt, _ := unwrap(resps[4]); !strings.Contains(txt, `"notes":[`) || !strings.Contains(txt, `"Pick SQLite task_notes table"`) || !strings.Contains(txt, `"Ready for TUI review"`) {
		t.Fatalf("expected notes in t3_get_task payload: %s", txt)
	}
	if txt, _ := unwrap(resps[6]); strings.Contains(txt, `"Pick SQLite task_notes table"`) || !strings.Contains(txt, `"Ready for TUI review"`) {
		t.Fatalf("expected first note deleted from list: %s", txt)
	}
	if _, isErr := unwrap(resps[7]); !isErr {
		t.Fatal("expected blank note body error")
	}
}

func TestMCPReportReviewSyncAndResources(t *testing.T) {
	now := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	ctx := context.Background()

	if _, err := deps.Cycles.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 26",
		StartDate: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		Active:    true,
	}); err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	t1, err := deps.Tasks.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Sprint work",
		Status:          domain.StatusInProgress,
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 60,
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	if _, err := deps.Timers.CreateManualTimeEntry(ctx, t1.Code, 30*time.Minute, "deep work"); err != nil {
		t.Fatalf("log manual entry: %v", err)
	}
	if _, err := deps.Timers.StartTimer(ctx, t1.Code, "active session"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	if _, err := deps.Notes.Add(ctx, t1.Code, domain.NoteKindHandoff, "antigravity", "Fase 3 MCP ready"); err != nil {
		t.Fatalf("add handoff note: %v", err)
	}

	t2, err := deps.Tasks.CreateTask(ctx, service.CreateTaskInput{
		Title:  "Pending task",
		Status: domain.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"t3://context/active"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"t3://context/unknown"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_report","arguments":{"period":"today"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"t3_review","arguments":{"action":"status"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"t3_review","arguments":{"action":"close","stop_active_timer":true,"decisions":[{"code":"`+t2.Code+`","action":"carry_over"}]}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"t3_sync","arguments":{"action":"status"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"t3_sync","arguments":{"action":"pull"}}}`,
	)
	if errOut != "" || len(resps) != 9 {
		t.Fatalf("unexpected batch result: len=%d errOut=%q", len(resps), errOut)
	}

	// 1. initialize advertises tools and resources.
	if !strings.Contains(string(resps[0].Result), `"resources":{"subscribe":false,"listChanged":false}`) {
		t.Fatalf("expected resources capability in initialize: %s", string(resps[0].Result))
	}

	// 2. resources/list includes t3://context/active.
	if !strings.Contains(string(resps[1].Result), `"uri":"t3://context/active"`) {
		t.Fatalf("expected t3://context/active in resources/list: %s", string(resps[1].Result))
	}

	// 3. resources/read returns active cycle, active timer, in-progress tasks, focus progress, and recent handoffs.
	var readRes struct {
		Contents []struct {
			URI      string `json:"uri"`
			MimeType string `json:"mimeType"`
			Text     string `json:"text"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(resps[2].Result, &readRes); err != nil || len(readRes.Contents) != 1 {
		t.Fatalf("unmarshal resources/read: %v (%s)", err, string(resps[2].Result))
	}
	ctxText := readRes.Contents[0].Text
	for _, want := range []string{`"Sprint 26"`, `"active":true`, `"Sprint work"`, `"Fase 3 MCP ready"`, `"daily_tracked_sec"`, `"daily_goal_minutes"`} {
		if !strings.Contains(ctxText, want) {
			t.Fatalf("expected %s in active context resource:\n%s", want, ctxText)
		}
	}
	if strings.Contains(ctxText, "TodayTracked") {
		t.Fatalf("expected snake_case focus_progress in active context resource, got:\n%s", ctxText)
	}

	// 4. resources/read unknown URI returns -32002 (resource not found).
	if resps[3].Error == nil || resps[3].Error.Code != -32002 {
		t.Fatalf("expected -32002 error for unknown resource URI, got %+v", resps[3])
	}

	unwrap := func(r rpcWireResponse) (string, bool) {
		var out struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(r.Result, &out); err != nil {
			t.Fatalf("unmarshal tool result: %v (%s)", err, string(r.Result))
		}
		if len(out.Content) == 0 {
			return "", out.IsError
		}
		return out.Content[0].Text, out.IsError
	}

	// 5. t3_report
	if txt, isErr := unwrap(resps[4]); isErr || !strings.Contains(txt, `"total_seconds":1800`) || !strings.Contains(txt, `"Sprint work"`) {
		t.Fatalf("unexpected t3_report output (isErr=%v): %s", isErr, txt)
	}

	// 6. t3_review status
	if txt, isErr := unwrap(resps[5]); isErr || !strings.Contains(txt, `"pending_tasks":[`) || !strings.Contains(txt, `"Pending task"`) {
		t.Fatalf("unexpected t3_review status output (isErr=%v): %s", isErr, txt)
	}

	// 7. t3_review close
	if txt, isErr := unwrap(resps[6]); isErr || !strings.Contains(txt, `"carried_over":[`) || !strings.Contains(txt, t2.Code) {
		t.Fatalf("unexpected t3_review close output (isErr=%v): %s", isErr, txt)
	}

	// 8. t3_sync status returns configured=false cleanly when no remote exists.
	if txt, isErr := unwrap(resps[7]); isErr || !strings.Contains(txt, `"configured":false`) {
		t.Fatalf("unexpected t3_sync status output (isErr=%v): %s", isErr, txt)
	}

	// 9. t3_sync pull fails cleanly with isError=true when sync is not configured.
	if txt, isErr := unwrap(resps[8]); !isErr || !strings.Contains(strings.ToLower(txt), "not configured") {
		t.Fatalf("expected not-configured error on t3_sync pull, isErr=%v txt=%s", isErr, txt)
	}
}

func TestMCPSyncStatusRedactsCredentials(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	dir := t.TempDir()
	syncCfgPath := filepath.Join(dir, "sync.json")
	secret := "ghp_mcp_sync_secret_54321"
	cfgJSON := `{"backend":"git","remote":"https://alice:` + secret + `@github.com/example/t3-sync.git","branch":"main","local_dir":"` + filepath.Join(dir, "repo") + `"}`
	if err := os.WriteFile(syncCfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatalf("write sync.json: %v", err)
	}
	store, err := sqlite.Open(context.Background(), filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	clock := func() time.Time { return now }
	snapStore := service.NewSyncSnapshotStore(store, store, store, store, store, store, clock,
		service.WithSyncSnapshotChecklists(store),
		service.WithSyncSnapshotNotes(store),
		service.WithSyncSnapshotGoals(store),
	)
	deps.Sync = service.NewSyncService(
		snapStore,
		service.WithSyncConfigPath(syncCfgPath),
	)

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_sync","arguments":{"action":"status"}}}`,
	)
	if errOut != "" || len(resps) != 2 {
		t.Fatalf("unexpected batch result: len=%d errOut=%q", len(resps), errOut)
	}
	out := string(resps[1].Result)
	if strings.Contains(out, secret) {
		t.Fatalf("t3_sync status leaked secret: %s", out)
	}
	if !strings.Contains(out, "***@github.com") {
		t.Fatalf("expected redacted remote in t3_sync status: %s", out)
	}
}

func TestMCPAuditFixesUnknownFieldsAgendaAndResolvedCodes(t *testing.T) {
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	deps := newTestMCPServices(t, &now)
	ctx := context.Background()

	task, err := deps.Tasks.CreateTask(ctx, service.CreateTaskInput{Title: "Audit task"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := deps.Timers.CreateManualTimeEntry(ctx, task.Code, 15*time.Minute, "log"); err != nil {
		t.Fatalf("create entry: %v", err)
	}

	resps, errOut := runMCPBatch(t, deps,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{"bogus_field":true}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_agenda","arguments":{"action":"view","cycle":"none"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"t3_get_task","arguments":{"code":"`+task.Code+`"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_log","arguments":{"action":"list","code":"1"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"t3_relation","arguments":{"action":"list","code":"1"}}}`,
	)
	if errOut != "" || len(resps) != 5 {
		t.Fatalf("unexpected batch result: len=%d errOut=%q", len(resps), errOut)
	}

	// 1. Unknown field rejected with -32602.
	if resps[0].Error == nil || resps[0].Error.Code != -32602 {
		t.Fatalf("expected -32602 for unknown tool argument, got %+v", resps[0])
	}
	// 2. t3_agenda rejects cycle:"none" with isError=true.
	var agRes struct {
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[1].Result, &agRes); err != nil || !agRes.IsError {
		t.Fatalf("expected isError=true for t3_agenda cycle=none, got %+v err=%v", resps[1], err)
	}
	// 3. t3_get_task emits "labels":[] instead of null.
	if !strings.Contains(string(resps[2].Result), `\"labels\":[]`) {
		t.Fatalf("expected empty labels array in t3_get_task, got %s", string(resps[2].Result))
	}
	// 4. t3_log list and t3_relation list emit resolved task.Code when queried by numeric ID.
	if !strings.Contains(string(resps[3].Result), `\"task_code\":\"`+task.Code+`\"`) {
		t.Fatalf("expected resolved task_code %s in t3_log list, got %s", task.Code, string(resps[3].Result))
	}
	if !strings.Contains(string(resps[4].Result), `\"code\":\"`+task.Code+`\"`) {
		t.Fatalf("expected resolved code %s in t3_relation list, got %s", task.Code, string(resps[4].Result))
	}
}
