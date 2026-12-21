Output assets/demo.gif

Set Shell "bash"
Set FontSize 14
Set Width 1200
Set Height 720
Set Padding 16
Set TypingSpeed 40ms

Hide
Type "export T3_DEMO_DIR=$(mktemp -d /tmp/t3-demo.XXXXXX)"
Enter
Type "export T3_DB_PATH=$T3_DEMO_DIR/data.db XDG_CONFIG_HOME=$T3_DEMO_DIR/cfg XDG_DATA_HOME=$T3_DEMO_DIR/share"
Enter
Type "export GIT_AUTHOR_NAME='t3 demo' GIT_AUTHOR_EMAIL='demo@t3.local' GIT_COMMITTER_NAME='t3 demo' GIT_COMMITTER_EMAIL='demo@t3.local'"
Enter
Type "export PATH=$T3_DEMO_DIR:$PATH"
Enter
Type 'T3_VER=$(git describe --tags --abbrev=0 2>/dev/null || echo dev) && go build -ldflags "-X github.com/fdomerlo/t3/internal/version.Version=$T3_VER" -o $T3_DEMO_DIR/t3 ./cmd/t3'
Enter
Type "git init --bare -b main $T3_DEMO_DIR/remote.git"
Enter
Type "t3 project add OPS 'Operations' && t3 cycle add 'Sprint 1' --active && t3 goal set --daily 2h --weekly 10h && t3 budget set 2h --cycle active"
Enter
Type "t3 add 'Implement MCP stdio server' -p INBOX -e 1h --priority high --due today --label backend && t3 add 'Add status --json for Waybar' -p INBOX -e 30m --priority urgent --due -1d --label cli"
Enter
Type "t3 add 'Write user manual' -p INBOX -e 45m --priority high --status todo --label docs && t3 add 'Triage flaky CI warning' -p INBOX -e 20m --priority low --due today --label ci && t3 add 'Verify backup restore' -p OPS -e 30m --status todo --label ops"
Enter
Type "t3 relation add INBOX-1 blocked_by INBOX-2 && t3 checklist add INBOX-2 'Verify header tabs' && t3 checklist add INBOX-2 'Test Sync menu' && t3 note add INBOX-2 'Sync schema v3 verified' --kind decision --author demo && t3 log add INBOX-2 --duration 45m -n 'Initial design'"
Enter
Type "t3 sync init $T3_DEMO_DIR/remote.git --branch main && clear"
Enter
Sleep 8s
Show

Type "t3"
Enter
Sleep 1400ms

# Quick-capture with tokens (@PROJ, !prio, ~est, +label, due:)
Type "n"
Sleep 350ms
Type "Ship release notes @OPS !high ~20m +docs due:hoy"
Sleep 350ms
Enter
Sleep 900ms

# Start timer on focused task
Type "t"
Sleep 1000ms

# Eisenhower Matrix (2x2)
Type "E"
Sleep 1300ms
Tab
Sleep 800ms
Escape
Sleep 500ms

# Daily Agenda
Type "a"
Sleep 1100ms
Escape
Sleep 450ms

# Reports & budget burn-down
Type "T"
Sleep 1200ms
Escape
Sleep 450ms

# Command palette preview (doctor / snapshot / relations)
Ctrl+k
Sleep 700ms
Type "diag"
Sleep 700ms
Escape
Sleep 450ms

# Git Sync submenu
Type "S"
Sleep 1100ms
Enter
Sleep 1400ms

# Exit TUI and inspect CLI parity
Type "q"
Sleep 500ms
Type "t3 status --json && t3 relation list INBOX-1 && t3 doctor"
Enter
Sleep 2600ms

Hide
Type "rm -rf $T3_DEMO_DIR"
Enter
Sleep 500ms
