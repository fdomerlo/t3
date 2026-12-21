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

func TestClientEventsRedactsCredentialsOnRequestError(t *testing.T) {
	// Start and immediately close a server to obtain an unreachable local port deterministically.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	addr := srv.Listener.Addr().String()
	srv.Close()

	secret := "s3cret_caldav_pw"
	c := NewClient(Config{URL: "http://user:" + secret + "@" + addr + "/dav"}, nil)
	_, err := c.Events(context.Background(), time.Now(), time.Now().Add(time.Hour))
	if err == nil {
		t.Fatalf("expected request error against closed port")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("caldav error leaked credentials: %v", err)
	}
}

func TestParseICSVALARMQuotedParamsDurationAndExpand(t *testing.T) {
	ics := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"BEGIN:VEVENT",
		"UID:alarm-test",
		`SUMMARY;ALTREP="https://example.com/a;b:c":Team Sync`,
		"DTSTART:20261221T140000Z",
		"DURATION:PT1H",
		"BEGIN:VALARM",
		"ACTION:DISPLAY",
		"SUMMARY:Alarm override MUST be ignored",
		"DURATION:PT15M",
		"END:VALARM",
		"END:VEVENT",
		"END:VCALENDAR",
	}, "\r\n")
	evs, err := ParseICS(ics)
	if err != nil {
		t.Fatalf("ParseICS: %v", err)
	}
	if len(evs) != 1 || evs[0].Summary != "Team Sync" || evs[0].End.Sub(evs[0].Start) != time.Hour {
		t.Fatalf("VALARM or quoted param corrupted event: %+v", evs)
	}
	for _, bad := range []string{"P", "PT", "PT15", "P1H", "P1M", "P1S", "PT1D"} {
		if _, ok := parseICSDuration(bad); ok {
			t.Fatalf("expected parseICSDuration(%q) to fail", bad)
		}
	}
	if d, ok := parseICSDuration("PT1H30M"); !ok || d != 90*time.Minute {
		t.Fatalf("expected 90m for PT1H30M, got %v ok=%v", d, ok)
	}

	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 4096)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"/>`)
	}))
	defer srv.Close()
	c := NewClient(Config{URL: srv.URL}, nil)
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	if _, err := c.Events(context.Background(), from, from.Add(24*time.Hour)); err != nil {
		t.Fatalf("Events: %v", err)
	}
	if !strings.Contains(gotBody, `<C:expand start="20261221T000000Z" end="20261222T000000Z"/>`) {
		t.Fatalf("expected <C:expand> in REPORT body, got:\n%s", gotBody)
	}
}
