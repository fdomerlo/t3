// Package calendar provides a minimal, read-only CalDAV client (standard library
// only) used to import events into the t3 daily agenda.
package calendar

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	EnvXDGConfig     = "XDG_CONFIG_HOME"
	EnvPassword      = "T3_CALDAV_PASSWORD"
	configFileName   = "caldav.json"
	appDirName       = "t3"
	defaultTimeout   = 15 * time.Second
	maxResponseBytes = 8 << 20
)

var ErrNotConfigured = errors.New("caldav is not configured")

// Config is persisted in $XDG_CONFIG_HOME/t3/caldav.json (mode 0600), outside the repo.
// The password can come from T3_CALDAV_PASSWORD (preferred), the env var named by
// password_env, or the 0600 file itself.
type Config struct {
	URL            string `json:"url"`
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	PasswordEnv    string `json:"password_env,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// Event is a calendar event normalized for agenda rendering.
type Event struct {
	UID      string    `json:"uid"`
	Summary  string    `json:"summary"`
	Location string    `json:"location,omitempty"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	AllDay   bool      `json:"all_day"`
}

// Provider returns events overlapping [from, to).
type Provider interface {
	Events(ctx context.Context, from, to time.Time) ([]Event, error)
}

// DefaultConfigPath returns $XDG_CONFIG_HOME/t3/caldav.json.
func DefaultConfigPath() (string, error) {
	base := strings.TrimSpace(os.Getenv(EnvXDGConfig))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, appDirName, configFileName), nil
}

// LoadConfig reads the CalDAV config; returns ErrNotConfigured when absent.
func LoadConfig(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		p, err := DefaultConfigPath()
		if err != nil {
			return Config{}, err
		}
		path = p
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, ErrNotConfigured
		}
		return Config{}, fmt.Errorf("read caldav config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse caldav config %q: %w", path, err)
	}
	cfg.URL = strings.TrimSpace(cfg.URL)
	if cfg.URL == "" {
		return Config{}, ErrNotConfigured
	}
	if _, err := url.ParseRequestURI(cfg.URL); err != nil {
		return Config{}, fmt.Errorf("invalid caldav url")
	}
	return cfg, nil
}

// RedactedURL hides credentials embedded in the URL.
func (c Config) RedactedURL() string {
	u, err := url.Parse(c.URL)
	if err != nil {
		return "(invalid)"
	}
	u.User = nil
	return u.String()
}

func (c Config) password() string {
	if p := os.Getenv(EnvPassword); p != "" {
		return p
	}
	if name := strings.TrimSpace(c.PasswordEnv); name != "" {
		if p := os.Getenv(name); p != "" {
			return p
		}
	}
	return c.Password
}

// ParseClock parses HH:MM into minutes since midnight.
func ParseClock(raw string, fallback string) int {
	for _, v := range []string{strings.TrimSpace(raw), fallback} {
		t, err := time.Parse("15:04", v)
		if err == nil {
			return t.Hour()*60 + t.Minute()
		}
	}
	return 9 * 60
}

// Client implements Provider over CalDAV REPORT calendar-query.
type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		timeout := defaultTimeout
		if cfg.TimeoutSeconds > 0 {
			timeout = time.Duration(cfg.TimeoutSeconds) * time.Second
		}
		httpClient = &http.Client{Timeout: timeout}
	}
	return &Client{cfg: cfg, http: httpClient}
}

// NewClientFromConfigFile loads config from path (or default) and builds a client.
func NewClientFromConfigFile(path string) (*Client, Config, error) {
	cfg, err := LoadConfig(path)
	if err != nil {
		return nil, Config{}, err
	}
	return NewClient(cfg, nil), cfg, nil
}

const calendarQueryTmpl = `<?xml version="1.0" encoding="utf-8" ?>
<C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">
  <D:prop>
    <C:calendar-data>
      <C:expand start="%s" end="%s"/>
    </C:calendar-data>
  </D:prop>
  <C:filter>
    <C:comp-filter name="VCALENDAR">
      <C:comp-filter name="VEVENT">
        <C:time-range start="%s" end="%s"/>
      </C:comp-filter>
    </C:comp-filter>
  </C:filter>
</C:calendar-query>`

type multistatus struct {
	Responses []struct {
		Propstats []struct {
			Prop struct {
				CalendarData string `xml:"calendar-data"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

func sanitizeURLError(err error, redacted string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ueCopy := *ue
		ueCopy.URL = redacted
		return &ueCopy
	}
	return err
}

// Events fetches and parses VEVENTs overlapping [from, to). Read-only.
func (c *Client) Events(ctx context.Context, from, to time.Time) ([]Event, error) {
	startUTC := from.UTC().Format("20060102T150405Z")
	endUTC := to.UTC().Format("20060102T150405Z")
	body := fmt.Sprintf(calendarQueryTmpl, startUTC, endUTC, startUTC, endUTC)
	req, err := http.NewRequestWithContext(ctx, "REPORT", c.cfg.URL, bytes.NewBufferString(body))
	if err != nil {
		return nil, fmt.Errorf("build caldav request: %w", sanitizeURLError(err, c.cfg.RedactedURL()))
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", "1")
	if c.cfg.Username != "" {
		req.SetBasicAuth(c.cfg.Username, c.cfg.password())
	}
	resp, err := c.http.Do(req)
	if err != nil {
		redacted := c.cfg.RedactedURL()
		return nil, fmt.Errorf("caldav request to %s failed: %w", redacted, sanitizeURLError(err, redacted))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read caldav response: %w", err)
	}
	if resp.StatusCode != http.StatusMultiStatus && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("caldav server returned %s", resp.Status)
	}
	var ms multistatus
	if err := xml.Unmarshal(data, &ms); err != nil {
		return nil, fmt.Errorf("parse caldav multistatus: %w", err)
	}

	var events []Event
	for _, r := range ms.Responses {
		for _, ps := range r.Propstats {
			if strings.TrimSpace(ps.Prop.CalendarData) == "" {
				continue
			}
			evs, err := ParseICS(ps.Prop.CalendarData)
			if err != nil {
				continue
			}
			events = append(events, evs...)
		}
	}
	var out []Event
	for _, e := range events {
		if e.End.After(from) && e.Start.Before(to) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].UID < out[j].UID
	})
	return out, nil
}

// ParseICS extracts VEVENTs from an iCalendar document, ignoring nested
// subcomponents such as VALARM.
func ParseICS(data string) ([]Event, error) {
	lines := unfoldICS(data)
	var (
		events   []Event
		cur      *Event
		props    map[string]icsProp
		subDepth int
	)
	for _, line := range lines {
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case upper == "BEGIN:VEVENT":
			cur = &Event{}
			props = map[string]icsProp{}
			subDepth = 0
			continue
		case upper == "END:VEVENT":
			if cur != nil {
				if ev, ok := buildEvent(cur, props); ok {
					events = append(events, ev)
				}
			}
			cur, props, subDepth = nil, nil, 0
			continue
		case cur != nil && strings.HasPrefix(upper, "BEGIN:"):
			subDepth++
			continue
		case cur != nil && strings.HasPrefix(upper, "END:"):
			if subDepth > 0 {
				subDepth--
			}
			continue
		}
		if cur == nil || subDepth > 0 {
			continue
		}
		name, p, ok := parseICSLine(line)
		if ok {
			props[name] = p
		}
	}
	return events, nil
}

type icsProp struct {
	params map[string]string
	value  string
}

func unfoldICS(data string) []string {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	raw := strings.Split(data, "\n")
	var out []string
	for _, l := range raw {
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

func parseICSLine(line string) (string, icsProp, bool) {
	inQuotes := false
	colonIdx := -1
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"':
			inQuotes = !inQuotes
		case ':':
			if !inQuotes {
				colonIdx = i
			}
		}
		if colonIdx >= 0 {
			break
		}
	}
	if colonIdx <= 0 {
		return "", icsProp{}, false
	}
	head, value := line[:colonIdx], line[colonIdx+1:]
	var parts []string
	start := 0
	inQuotes = false
	for i := 0; i < len(head); i++ {
		switch head[i] {
		case '"':
			inQuotes = !inQuotes
		case ';':
			if !inQuotes {
				parts = append(parts, head[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, head[start:])
	name := strings.ToUpper(parts[0])
	params := map[string]string{}
	for _, p := range parts[1:] {
		if k, v, ok := strings.Cut(p, "="); ok {
			params[strings.ToUpper(k)] = strings.Trim(v, `"`)
		}
	}
	return name, icsProp{params: params, value: value}, true
}

func unescapeICS(s string) string {
	r := strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\\`, `\`)
	return r.Replace(s)
}

func parseICSTime(p icsProp) (time.Time, bool, error) {
	v := strings.TrimSpace(p.value)
	if p.params["VALUE"] == "DATE" || (len(v) == 8 && !strings.Contains(v, "T")) {
		t, err := time.Parse("20060102", v)
		return t, true, err
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err
	}
	loc := time.Local
	if tz := p.params["TZID"]; tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err
}

func buildEvent(cur *Event, props map[string]icsProp) (Event, bool) {
	if st, ok := props["STATUS"]; ok && strings.EqualFold(strings.TrimSpace(st.value), "CANCELLED") {
		return Event{}, false
	}
	ds, ok := props["DTSTART"]
	if !ok {
		return Event{}, false
	}
	start, allDay, err := parseICSTime(ds)
	if err != nil {
		return Event{}, false
	}
	end := start.Add(time.Hour)
	if allDay {
		end = start.AddDate(0, 0, 1)
	}
	if de, ok := props["DTEND"]; ok {
		if t, _, err := parseICSTime(de); err == nil {
			end = t
		}
	} else if du, ok := props["DURATION"]; ok {
		if d, ok := parseICSDuration(du.value); ok {
			end = start.Add(d)
		}
	}
	cur.UID = props["UID"].value
	cur.Summary = unescapeICS(props["SUMMARY"].value)
	if strings.TrimSpace(cur.Summary) == "" {
		cur.Summary = "(sin título)"
	}
	cur.Location = unescapeICS(props["LOCATION"].value)
	cur.Start, cur.End, cur.AllDay = start, end, allDay
	return *cur, true
}

// parseICSDuration handles the common PnDTnHnMnS / PTnHnM forms.
func parseICSDuration(v string) (time.Duration, bool) {
	v = strings.TrimSpace(strings.ToUpper(v))
	if !strings.HasPrefix(v, "P") || len(v) == 1 {
		return 0, false
	}
	v = v[1:]
	var total time.Duration
	inTime := false
	num := 0
	haveDigit := false
	parsedUnit := false
	for _, r := range v {
		switch {
		case r == 'T':
			if inTime || haveDigit {
				return 0, false
			}
			inTime = true
		case r >= '0' && r <= '9':
			num = num*10 + int(r-'0')
			haveDigit = true
		default:
			if !haveDigit {
				return 0, false
			}
			switch r {
			case 'W':
				if inTime {
					return 0, false
				}
				total += time.Duration(num) * 7 * 24 * time.Hour
			case 'D':
				if inTime {
					return 0, false
				}
				total += time.Duration(num) * 24 * time.Hour
			case 'H':
				if !inTime {
					return 0, false
				}
				total += time.Duration(num) * time.Hour
			case 'M':
				if !inTime {
					return 0, false
				}
				total += time.Duration(num) * time.Minute
			case 'S':
				if !inTime {
					return 0, false
				}
				total += time.Duration(num) * time.Second
			default:
				return 0, false
			}
			num, haveDigit = 0, false
			parsedUnit = true
		}
	}
	if haveDigit || !parsedUnit {
		return 0, false
	}
	return total, true
}
