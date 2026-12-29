# Records the README demo GIF with VHS: https://github.com/charmbracelet/vhs
#
#   brew install vhs        # or: go install github.com/charmbracelet/vhs@latest
#   DEMO_MODEL=llama3.2 vhs docs/assets/demo.tape
#
# Needs a running Ollama with DEMO_MODEL available. Output: docs/assets/demo.gif

Output docs/assets/demo.gif

Require prettylama

Set Shell "bash"
Set FontSize 16
Set Width 1200
Set Height 720
Set Padding 16
Set TypingSpeed 40ms
Set Theme "Catppuccin Mocha"

Hide
Type 'prettylama -m "${DEMO_MODEL:-llama3.2}"'
Enter
Sleep 2s
Show

# A streamed markdown answer with a code block
Type "Write a tiny Go function that reverses a string, then explain it in two bullets."
Sleep 500ms
Enter
Sleep 12s

# Switch theme to show off the styling
Type "/theme"
Sleep 400ms
Enter
Sleep 1.5s
Down
Sleep 400ms
Enter
Sleep 2s

# Agent mode reads the project it was launched in
Ctrl+A
Sleep 800ms
Type "List the Go packages in this repo with one line on what each does."
Sleep 500ms
Enter
Sleep 15s

Type "/quit"
Enter
Sleep 500ms
