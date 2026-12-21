package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/cli"
)

func TestCLIAgendaWithMockCalDAVServer(t *testing.T) {
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:cal-1\r\nSUMMARY:Design Review\r\nDTSTART:20261221T150000Z\r\nDTEND:20261221T160000Z\r\nLOCATION:Meet\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "REPORT" {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
<D:response><D:propstat><D:prop><C:calendar-data><![CDATA[%s]]></C:calendar-data></D:prop></D:propstat></D:response>
</D:multistatus>`, ics)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "agenda.db")
	calCfg := filepath.Join(dir, "caldav.json")
	if err := os.WriteFile(calCfg, []byte(`{"url":"`+srv.URL+`"}`), 0o600); err != nil {
		t.Fatalf("write caldav.json: %v", err)
	}

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:            func() time.Time { return now },
		Location:         time.UTC,
		CalDAVConfigPath: calCfg,
	}

	out, err := execCLI(t, opts, "--db", dbPath, "agenda", "--json")
	if err != nil {
		t.Fatalf("agenda --json failed: %v\n%s", err, out)
	}
	var payload struct {
		CalendarEvents []struct {
			UID      string `json:"uid"`
			Summary  string `json:"summary"`
			Location string `json:"location"`
		} `json:"calendar_events"`
		CalendarError string `json:"calendar_error"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode agenda json: %v\n%s", err, out)
	}
	if payload.CalendarError != "" || len(payload.CalendarEvents) != 1 || payload.CalendarEvents[0].Summary != "Design Review" {
		t.Fatalf("unexpected agenda calendar payload: %s", out)
	}

	// Table output also displays Calendar section.
	tbl, err := execCLI(t, opts, "--db", dbPath, "agenda")
	if err != nil || !strings.Contains(tbl, "Calendar (1):") || !strings.Contains(tbl, "Design Review") {
		t.Fatalf("expected calendar section in table output, err=%v out=\n%s", err, tbl)
	}
}
