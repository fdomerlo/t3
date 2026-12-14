package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// DefaultVersion is the fallback semantic version when no ldflags or module
// version metadata is embedded in the binary.
const DefaultVersion = "v0.1.0"

// These variables are populated at link time via -ldflags "-X ...".
var (
	Version = ""
	Commit  = ""
	Date    = ""
)

// Info describes build and runtime version metadata for the t3 binary.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	Date      string `json:"date"`
	GoVersion string `json:"goVersion"`
	Platform  string `json:"platform"`
}

// Current returns the resolved version metadata for the running binary.
func Current() Info {
	return resolve(Version, Commit, Date, debug.ReadBuildInfo)
}

func resolve(ver, commit, date string, readBI func() (*debug.BuildInfo, bool)) Info {
	ver = strings.TrimSpace(ver)
	commit = strings.TrimSpace(commit)
	date = strings.TrimSpace(date)

	var bi *debug.BuildInfo
	if readBI != nil {
		if info, ok := readBI(); ok {
			bi = info
		}
	}

	if ver == "" {
		if bi != nil && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			ver = bi.Main.Version
		} else {
			ver = DefaultVersion
		}
	}

	vcsRev, vcsTime, vcsModified := extractVCS(bi)

	if commit == "" || commit == "unknown" {
		if vcsRev != "" {
			if len(vcsRev) > 7 {
				commit = vcsRev[:7]
			} else {
				commit = vcsRev
			}
			if vcsModified == "true" {
				commit += "-dirty"
			}
		} else {
			commit = "unknown"
		}
	}

	if date == "" || date == "unknown" {
		if vcsTime != "" {
			date = vcsTime
		} else {
			date = "unknown"
		}
	}

	return Info{
		Version:   ver,
		Commit:    commit,
		Date:      date,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
}

func extractVCS(bi *debug.BuildInfo) (revision, timestamp, modified string) {
	if bi == nil {
		return "", "", ""
	}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.time":
			timestamp = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	return revision, timestamp, modified
}

// Short formats a single-line summary suitable for --version output.
func (i Info) Short() string {
	hasCommit := i.Commit != "" && i.Commit != "unknown"
	hasDate := i.Date != "" && i.Date != "unknown"

	switch {
	case hasCommit && hasDate:
		return fmt.Sprintf("%s (commit %s, built %s)", i.Version, i.Commit, i.Date)
	case hasCommit:
		return fmt.Sprintf("%s (commit %s)", i.Version, i.Commit)
	default:
		return i.Version
	}
}

// Full formats detailed multi-line version metadata for the version subcommand.
func (i Info) Full() string {
	return fmt.Sprintf(
		"t3 %s\ncommit:  %s\nbuilt:   %s\ngo:      %s\nos/arch: %s",
		i.Version,
		i.Commit,
		i.Date,
		i.GoVersion,
		i.Platform,
	)
}
