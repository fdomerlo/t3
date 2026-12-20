# Charmbracelet VHS tape for t3 — Time & Task Tracker
# Run with: vhs demo.tape

Output assets/demo.gif

Require go

Set Shell "bash"
Set FontFamily "JetBrainsMono Nerd Font"
Set FontSize 16
Set Width 1200
Set Height 720
Set Padding 20
Set TypingSpeed 45ms
Set Theme "Catppuccin Mocha"

# Prepare isolated demo database and build binary
Hide
Type "export T3_DB=$(mktemp -u /tmp/t3-demo-XXXX.db)"
Enter
Type "export T3_DB_PATH=$T3_DB"
Enter
Type "go build -o /tmp/t3-demo ./cmd/t3"
Enter
Type "clear"
Enter
Show

# Seed sample tasks via CLI
Type "/tmp/t3-demo add 'Design OAuth PKCE flow' -e 45m"
Enter
Sleep 400ms

Type "/tmp/t3-demo add 'Write SQLite VACUUM snapshot tests' -e 30m"
Enter
Sleep 400ms

Type "/tmp/t3-demo add 'Configure Waybar custom/t3 module' -e 20m"
Enter
Sleep 600ms

# Launch interactive TUI
Type "/tmp/t3-demo"
Enter
Sleep 1s

# Navigate down, start timer on task, and cycle status
Type "j"
Sleep 400ms
Type "t"
Sleep 1.5s
Type "s"
Sleep 800ms

# Create a new task inline from the TUI
Type "n"
Sleep 400ms
Type "Ship v0.2 release notes"
Enter
Sleep 800ms

# Open task detail / split view and return
Enter
Sleep 1.2s
Escape
Sleep 500ms

# Quit TUI (active timer persists in SQLite)
Type "q"
Sleep 600ms

# Check live status from shell and clean up temp files
Type "/tmp/t3-demo status"
Enter
Sleep 1.2s

Hide
Type "rm -f /tmp/t3-demo ${T3_DB}*"
Enter
