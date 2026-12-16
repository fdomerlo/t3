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
Type 'T3_VER=$(git describe --tags --abbrev=0 2>/dev/null || echo dev) && go build -ldflags "-X github.com/fdomerlo/tui-task-traker/internal/version.Version=$T3_VER" -o $T3_DEMO_DIR/t3 ./cmd/t3'
Enter
Type "git init --bare -b main $T3_DEMO_DIR/remote.git"
Enter
Type "t3 cycle add 'Sprint 1' --active && t3 goal set --daily 2h --weekly 10h"
Enter
Type "t3 add 'Implement MCP stdio server' -p INBOX -e 1h --priority high --due today && t3 add 'Add status --json for Waybar' -p INBOX -e 30m --priority urgent --due -1d && t3 add 'Write architecture docs' -p INBOX -e 45m --priority low"
Enter
Type "t3 checklist add INBOX-2 'Verify header tabs' && t3 checklist add INBOX-2 'Test Sync menu' && t3 log add INBOX-2 --duration 45m -n 'Initial design'"
Enter
Type "t3 sync init $T3_DEMO_DIR/remote.git --branch main && clear"
Enter
Sleep 7s
Show

Type "t3"
Enter
Sleep 1300ms

Enter
Sleep 900ms
Type "v"
Sleep 700ms
Escape
Sleep 500ms

Type "j"
Sleep 400ms
Type "t"
Sleep 1100ms

Type "n"
Sleep 350ms
Type "Ship release notes !high ~20m +docs due:hoy"
Sleep 350ms
Enter
Sleep 900ms

Type "a"
Sleep 1200ms
Escape
Sleep 450ms

Type "T"
Sleep 1200ms
Escape
Sleep 450ms

Type "S"
Sleep 1300ms
Enter
Sleep 1500ms

Type "q"
Sleep 500ms
Type "t3 status && t3 sync status"
Enter
Sleep 2200ms

Hide
Type "rm -rf $T3_DEMO_DIR"
Enter
Sleep 500ms
