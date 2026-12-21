package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "single url with user and password",
			in:   "https://alice:s3cret@github.com/org/repo.git",
			want: "https://***@github.com/org/repo.git",
		},
		{
			name: "clean url followed by secret url",
			in:   "mirror https://ok.example.com/info then https://bob:top_secret@git.example.com/r.git",
			want: "mirror https://ok.example.com/info then https://***@git.example.com/r.git",
		},
		{
			name: "two secret urls in same string",
			in:   "a=https://u1:pw1@host1/x b=https://u2:pw2@host2/y",
			want: "a=https://***@host1/x b=https://***@host2/y",
		},
		{
			name: "already redacted followed by secret url",
			in:   "https://***@host1/x and https://u2:pw2@host2/y",
			want: "https://***@host1/x and https://***@host2/y",
		},
		{
			name: "password containing at sign",
			in:   "https://user:p@ss@host.example.com/repo.git",
			want: "https://***@host.example.com/repo.git",
		},
		{
			name: "whitespace and quote delimiters",
			in:   "url=\"https://user:tok1@a.test\"\nurl2='https://u:tok2@b.test'\t<https://u:tok3@c.test>",
			want: "url=\"https://***@a.test\"\nurl2='https://***@b.test'\t<https://***@c.test>",
		},
		{
			name: "at sign in path does not truncate host",
			in:   "https://example.com/@user/repo.git",
			want: "https://example.com/@user/repo.git",
		},
		{
			name: "no urls",
			in:   "plain error without credentials",
			want: "plain error without credentials",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactSecrets(tc.in)
			if got != tc.want {
				t.Fatalf("RedactSecrets(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
			for _, secret := range []string{"s3cret", "top_secret", "pw1", "pw2", "p@ss", "tok1", "tok2", "tok3"} {
				if strings.Contains(got, secret) {
					t.Fatalf("secret %q leaked in %q", secret, got)
				}
			}
		})
	}
}

func TestCheckCalDAVConfig(t *testing.T) {
	dir := t.TempDir()

	// Missing config is OK (optional).
	if c := checkCalDAVConfig(filepath.Join(dir, "missing.json")); c.Status != StatusOK {
		t.Fatalf("expected OK for missing caldav config, got %+v", c)
	}

	// Valid 0600 config redacts URL credentials.
	secret := "caldav_pw_123"
	okPath := filepath.Join(dir, "ok.json")
	if err := os.WriteFile(okPath, []byte(`{"url":"https://u:`+secret+`@cal.example.com/dav"}`), 0o600); err != nil {
		t.Fatalf("write ok config: %v", err)
	}
	c := checkCalDAVConfig(okPath)
	if c.Status != StatusOK || strings.Contains(c.Detail, secret) {
		t.Fatalf("expected OK and redacted URL, got %+v", c)
	}

	// Permissive mode with plaintext password emits warning.
	warnPath := filepath.Join(dir, "warn.json")
	if err := os.WriteFile(warnPath, []byte(`{"url":"https://cal.example.com/dav","password":"plain"}`), 0o644); err != nil {
		t.Fatalf("write warn config: %v", err)
	}
	if err := os.Chmod(warnPath, 0o644); err != nil {
		t.Fatalf("chmod warn config: %v", err)
	}
	if c := checkCalDAVConfig(warnPath); c.Status != StatusWarn {
		t.Fatalf("expected Warn for permissive plaintext password, got %+v", c)
	}

	// Invalid JSON fails.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{invalid`), 0o600); err != nil {
		t.Fatalf("write bad config: %v", err)
	}
	if c := checkCalDAVConfig(badPath); c.Status != StatusFail {
		t.Fatalf("expected Fail for invalid caldav JSON, got %+v", c)
	}
}
