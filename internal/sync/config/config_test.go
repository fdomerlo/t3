package config

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestSaveLoadAndResolvePrecedence(t *testing.T) {
	tmp := t.TempDir()
	xdgConfig := filepath.Join(tmp, "xdg-cfg")
	xdgData := filepath.Join(tmp, "xdg-data")
	home := filepath.Join(tmp, "home")

	envMap := map[string]string{
		EnvXDGConfig: xdgConfig,
		EnvXDGData:   xdgData,
	}
	getenv := func(k string) string { return envMap[k] }
	homeFn := func() (string, error) { return home, nil }

	cfgPath, err := defaultConfigPath(getenv, homeFn)
	if err != nil {
		t.Fatalf("defaultConfigPath: %v", err)
	}
	wantCfgPath := filepath.Join(xdgConfig, appDirName, configFileName)
	if cfgPath != wantCfgPath {
		t.Fatalf("got cfgPath=%q want=%q", cfgPath, wantCfgPath)
	}

	// 1. Unconfigured defaults fall back to rclone unless overridden.
	resUnconf, err := resolve("", Overrides{}, getenv, homeFn)
	if err != nil {
		t.Fatalf("resolve unconfigured: %v", err)
	}
	if resUnconf.Configured || resUnconf.Backend != BackendRclone || resUnconf.Remote != DefaultRcloneRemote {
		t.Fatalf("unexpected unconfigured resolution: %+v", resUnconf)
	}

	// 2. Save sync.json and verify atomic load.
	saved := Config{
		Backend:      BackendGit,
		Remote:       "git@github.com:user/t3-data.git",
		Branch:       "main",
		LocalDir:     filepath.Join(tmp, "repo-from-file"),
		DeviceID:     "pc-1234abcd",
		IncludeViews: false,
	}
	if err := Save(cfgPath, saved); err != nil {
		t.Fatalf("save sync.json: %v", err)
	}
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat sync.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	// File values take precedence over defaults.
	resFile, err := resolve("", Overrides{}, getenv, homeFn)
	if err != nil {
		t.Fatalf("resolve from file: %v", err)
	}
	if !resFile.Configured || resFile.Backend != BackendGit || resFile.Remote != saved.Remote || resFile.IncludeViews {
		t.Fatalf("unexpected file resolution: %+v", resFile)
	}

	// 3. Env overrides file.
	envMap[EnvRemote] = "git@github.com:user/env-repo.git"
	envMap[EnvBranch] = "sync"
	envMap[EnvRepoDir] = "~/custom-sync"
	resEnv, err := resolve("", Overrides{}, getenv, homeFn)
	if err != nil {
		t.Fatalf("resolve env override: %v", err)
	}
	if resEnv.Remote != envMap[EnvRemote] || resEnv.Branch != "sync" || resEnv.LocalDir != filepath.Join(home, "custom-sync") {
		t.Fatalf("unexpected env override resolution: %+v", resEnv)
	}

	// 4. Flags override env and file.
	includeTrue := true
	resFlag, err := resolve("", Overrides{
		Backend:      BackendRclone,
		Remote:       "gdrive:custom/data.db",
		Branch:       "trunk",
		LocalDir:     filepath.Join(tmp, "flag-dir"),
		IncludeViews: &includeTrue,
	}, getenv, homeFn)
	if err != nil {
		t.Fatalf("resolve flag override: %v", err)
	}
	if resFlag.Backend != BackendRclone || resFlag.Remote != "gdrive:custom/data.db" || resFlag.Branch != "trunk" || !resFlag.IncludeViews {
		t.Fatalf("unexpected flag resolution: %+v", resFlag)
	}
}

func TestGenerateDeviceID(t *testing.T) {
	re := regexp.MustCompile(`^[a-z0-9-]+-[0-9a-f]{8}$`)
	for _, host := range []string{"My-Laptop.local", "", "   ", "Workstation_01"} {
		id := generateDeviceID(host)
		if !re.MatchString(id) {
			t.Fatalf("invalid device_id %q from host %q", id, host)
		}
	}
}

func TestXDGPathsLegacyFallbackAndPrecedence(t *testing.T) {
	tmp := t.TempDir()
	xdgConfig := filepath.Join(tmp, "cfg")
	xdgData := filepath.Join(tmp, "data")
	envMap := map[string]string{
		EnvXDGConfig: xdgConfig,
		EnvXDGData:   xdgData,
	}
	getenv := func(k string) string { return envMap[k] }
	homeFn := func() (string, error) { return filepath.Join(tmp, "home"), nil }

	// 1. Fresh install -> new t3 paths.
	if got, _ := defaultConfigPath(getenv, homeFn); got != filepath.Join(xdgConfig, "t3", "sync.json") {
		t.Fatalf("fresh config path = %q", got)
	}
	if got, _ := defaultRepoDir(getenv, homeFn); got != filepath.Join(xdgData, "t3", "sync-repo") {
		t.Fatalf("fresh repo dir = %q", got)
	}
	if got, _ := defaultViewsPath(getenv, homeFn); got != filepath.Join(xdgConfig, "t3", "views.json") {
		t.Fatalf("fresh views path = %q", got)
	}

	// 2. Only legacy exists -> fallback cleanly.
	legacyCfg := filepath.Join(xdgConfig, "tui-task-traker", "sync.json")
	legacyViews := filepath.Join(xdgConfig, "tui-task-traker", "views.json")
	legacyRepo := filepath.Join(xdgData, "tui-task-traker", "sync-repo")
	for _, f := range []string{legacyCfg, legacyViews} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := os.MkdirAll(legacyRepo, 0o755); err != nil {
		t.Fatalf("mkdir legacy repo: %v", err)
	}
	if got, _ := defaultConfigPath(getenv, homeFn); got != legacyCfg {
		t.Fatalf("expected legacy config fallback %q, got %q", legacyCfg, got)
	}
	if got, _ := defaultViewsPath(getenv, homeFn); got != legacyViews {
		t.Fatalf("expected legacy views fallback %q, got %q", legacyViews, got)
	}
	if got, _ := defaultRepoDir(getenv, homeFn); got != legacyRepo {
		t.Fatalf("expected legacy repo fallback %q, got %q", legacyRepo, got)
	}

	// 3. New path created -> takes precedence over legacy without deleting legacy.
	newCfg := filepath.Join(xdgConfig, "t3", "sync.json")
	if err := os.MkdirAll(filepath.Dir(newCfg), 0o755); err != nil {
		t.Fatalf("mkdir new: %v", err)
	}
	if err := os.WriteFile(newCfg, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write new: %v", err)
	}
	if got, _ := defaultConfigPath(getenv, homeFn); got != newCfg {
		t.Fatalf("expected new config precedence %q, got %q", newCfg, got)
	}
	if _, err := os.Stat(legacyCfg); err != nil {
		t.Fatalf("legacy config must not be deleted automatically: %v", err)
	}
}
