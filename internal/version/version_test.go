package version

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

func TestResolvePrefersExplicitLDFlags(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v9.9.9"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "1234567890abcdef"},
			{Key: "vcs.time", Value: "2026-01-01T00:00:00Z"},
			{Key: "vcs.modified", Value: "true"},
		},
	}

	got := resolve("v0.2.0", "deadbee", "2026-12-14T18:00:00Z", func() (*debug.BuildInfo, bool) {
		return bi, true
	})

	if got.Version != "v0.2.0" {
		t.Fatalf("Version = %q, want %q", got.Version, "v0.2.0")
	}
	if got.Commit != "deadbee" {
		t.Fatalf("Commit = %q, want %q", got.Commit, "deadbee")
	}
	if got.Date != "2026-12-14T18:00:00Z" {
		t.Fatalf("Date = %q, want %q", got.Date, "2026-12-14T18:00:00Z")
	}
	if got.GoVersion != runtime.Version() {
		t.Fatalf("GoVersion = %q, want %q", got.GoVersion, runtime.Version())
	}
	if got.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		t.Fatalf("Platform = %q, want %q", got.Platform, runtime.GOOS+"/"+runtime.GOARCH)
	}
}

func TestResolveFallsBackToBuildInfoAndDefault(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "891bbaf123456789"},
			{Key: "vcs.time", Value: "2026-12-14T16:15:00Z"},
			{Key: "vcs.modified", Value: "true"},
		},
	}

	got := resolve("", "", "", func() (*debug.BuildInfo, bool) {
		return bi, true
	})

	if got.Version != DefaultVersion {
		t.Fatalf("Version = %q, want %q", got.Version, DefaultVersion)
	}
	if got.Commit != "891bbaf-dirty" {
		t.Fatalf("Commit = %q, want %q", got.Commit, "891bbaf-dirty")
	}
	if got.Date != "2026-12-14T16:15:00Z" {
		t.Fatalf("Date = %q, want %q", got.Date, "2026-12-14T16:15:00Z")
	}

	// Module version from go install overrides DefaultVersion when ldflags are absent.
	biModule := &debug.BuildInfo{Main: debug.Module{Version: "v0.3.1"}}
	gotModule := resolve("", "", "", func() (*debug.BuildInfo, bool) {
		return biModule, true
	})
	if gotModule.Version != "v0.3.1" {
		t.Fatalf("Version = %q, want %q", gotModule.Version, "v0.3.1")
	}
	if gotModule.Commit != "unknown" || gotModule.Date != "unknown" {
		t.Fatalf("expected unknown commit/date, got %+v", gotModule)
	}
}

func TestInfoFormatting(t *testing.T) {
	fullInfo := Info{
		Version:   "v0.1.0",
		Commit:    "891bbaf",
		Date:      "2026-12-14T16:25:00Z",
		GoVersion: "go1.26.0",
		Platform:  "linux/amd64",
	}
	if short := fullInfo.Short(); short != "v0.1.0 (commit 891bbaf, built 2026-12-14T16:25:00Z)" {
		t.Fatalf("Short() = %q", short)
	}
	full := fullInfo.Full()
	for _, want := range []string{"t3 v0.1.0", "commit:  891bbaf", "built:   2026-12-14T16:25:00Z", "go:      go1.26.0", "os/arch: linux/amd64"} {
		if !strings.Contains(full, want) {
			t.Fatalf("Full() missing %q in:\n%s", want, full)
		}
	}

	minimal := Info{Version: "v0.1.0", Commit: "unknown", Date: "unknown"}
	if short := minimal.Short(); short != "v0.1.0" {
		t.Fatalf("Short() minimal = %q, want %q", short, "v0.1.0")
	}
}
