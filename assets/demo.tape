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
Type "go build -o $T3_DEMO_DIR/t3 ./cmd/t3 && t3 add 'Implement MCP stdio server' -p CORE -e 1h --priority high && t3 add 'Add status --json for Waybar' -p CORE -e 30m --priority medium && t3 add 'Write architecture docs' -p CORE -e 45m --priority low && clear"
Enter
Sleep 5s
Show

Type "t3"
Enter
Sleep 1s

Type "j"
Sleep 600ms
Type "s"
Sleep 700ms
Type "t"
Sleep 1500ms

Type "n"
Sleep 500ms
Type "Review release checklist"
Sleep 400ms
Enter
Sleep 800ms

Enter
Sleep 1200ms
Escape
Sleep 700ms

Type "q"
Sleep 700ms
Type "t3 status"
Enter
Sleep 2s

Hide
Type "rm -rf $T3_DEMO_DIR"
Enter
Sleep 500ms
