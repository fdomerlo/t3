package calendar

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sampleICS1 = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:ev-1\r\nSUMMARY:Daily\\, standup\r\nDTSTART:20261221T130000Z\r\nDTEND:20261221T133000Z\r\nLOCATION:Meet\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
const sampleICS2 = "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:ev-2\r\nSUMMARY:Planning with a very long\r\n  folded title\r\nDTSTART;TZID=America/Argentina/Buenos_Aires:20261221T140000\r\nDURATION:PT1H30M\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nUID:ev-3\r\nSUMMARY:Holiday\r\nDTSTART;VALUE=DATE:20261221\r\nDTEND;VALUE=DATE:20261222\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nUID:ev-4\r\nSUMMARY:Cancelled\r\nSTATUS:CANCELLED\r\nDTSTART:20261221T150000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"

func TestParseICS(t *testing.T) {
	evs, err := ParseICS(sampleICS1 + sampleICS2)
	if err != nil {
		t.Fatalf("ParseICS: %v", err)
	}
	if len(evs) != 3 {
		t.Fatalf("expected 3 events (cancelled skipped), got %d: %+v", len(evs), evs)
	}
	if evs[0].Summary != "Daily, standup" || evs[0].End.Sub(evs[0].Start) != 30*time.Minute || evs[0].Location != "Meet" {
		t.Fatalf("unexpected event 0: %+v", evs[0])
	}
	if !strings.Contains(evs[1].Summary, "folded title") || evs[1].End.Sub(evs[1].Start) != 90*time.Minute {
		t.Fatalf("unexpected folded/duration event: %+v", evs[1])
	}
	if !evs[2].AllDay || evs[2].End.Sub(evs[2].Start) != 24*time.Hour {
		t.Fatalf("unexpected all-day event: %+v", evs[2])
	}
}

func TestClientEventsAgainstMockServer(t *testing.T) {
	var gotMethod, gotDepth, gotUser, gotPass, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotDepth = r.Method, r.Header.Get("Depth")
		gotUser, gotPass, _ = r.BasicAuth()
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprintf(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
<D:response><D:propstat><D:prop><C:calendar-data><![CDATA[%s]]></C:calendar-data></D:prop></D:propstat></D:response>
<D:response><D:propstat><D:prop><C:calendar-data><![CDATA[%s]]></C:calendar-data></D:prop></D:propstat></D:response>
</D:multistatus>`, sampleICS1, `BEGIN:VCALENDAR
BEGIN:VEVENT
UID:out-of-range
SUMMARY:Next week
DTSTART:20270101T100000Z
DTEND:20270101T110000Z
END:VEVENT
END:VCALENDAR`)
	}))
	defer srv.Close()

	t.Setenv(EnvPassword, "s3cret")
	c := NewClient(Config{URL: srv.URL, Username: "me", Password: "file-pass"}, nil)
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	evs, err := c.Events(context.Background(), from, from.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(evs) != 1 || evs[0].UID != "ev-1" {
		t.Fatalf("expected only in-range event, got %+v", evs)
	}
	if gotMethod != "REPORT" || gotDepth != "1" || gotUser != "me" || gotPass != "s3cret" {
		t.Fatalf("unexpected request: method=%s depth=%s user=%s pass=%s", gotMethod, gotDepth, gotUser, gotPass)
	}
	if !strings.Contains(gotBody, `start="20261221T000000Z"`) || !strings.Contains(gotBody, `end="20261222T000000Z"`) {
		t.Fatalf("expected time-range in body, got %s", gotBody)
	}
}

func TestClientEventsServerErrorAndConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL}, nil)
	if _, err := c.Events(context.Background(), time.Now(), time.Now().Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}

	if _, err := LoadConfig(t.TempDir() + "/missing.json"); err != ErrNotConfigured {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
	cfg := Config{URL: "https://user:pw@cal.example.com/dav"}
	if strings.Contains(cfg.RedactedURL(), "pw") {
		t.Fatalf("URL credentials leaked: %s", cfg.RedactedURL())
	}
}
