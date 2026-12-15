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
Type "export T3_DB_PATH=$T3_DEMO_DIR/data.db"
Enter
Type "export PATH=$T3_DEMO_DIR:$PATH"
Enter
Type 'T3_VER=$(git describe --tags --abbrev=0 2>/dev/null || echo dev) && go build -ldflags "-X github.com/fdomerlo/tui-task-traker/internal/version.Version=$T3_VER" -o $T3_DEMO_DIR/t3 ./cmd/t3'
Enter
Type "t3 cycle add 'Sprint 1' --active && t3 goal set --daily 2h --weekly 10h"
Enter
Type "t3 add 'Implement MCP stdio server' -p CORE -e 1h --priority high --due today && t3 add 'Add status --json for Waybar' -p CORE -e 30m --priority urgent --due -1d && t3 add 'Write architecture docs' -p CORE -e 45m --priority low"
Enter
Type "t3 checklist add CORE-2 'Verify header tabs' && t3 checklist add CORE-2 'Test context clicks' && t3 log add CORE-2 --duration 45m -n 'Initial design' && clear"
Enter
Sleep 6s
Show

Type "t3"
Enter
Sleep 1200ms

Enter
Sleep 1000ms
Type "v"
Sleep 800ms
Escape
Sleep 600ms

Type "j"
Sleep 500ms
Type "t"
Sleep 1200ms

Type "n"
Sleep 400ms
Type "Ship release notes !high ~20m +docs due:hoy"
Sleep 400ms
Enter
Sleep 900ms

Type "a"
Sleep 1300ms
Escape
Sleep 500ms

Type "T"
Sleep 1400ms
Escape
Sleep 500ms

Type "q"
Sleep 600ms
Type "t3 status"
Enter
Sleep 2s

Hide
Type "rm -rf $T3_DEMO_DIR"
Enter
Sleep 500ms
