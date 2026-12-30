# Records the README demo GIF with VHS: https://github.com/charmbracelet/vhs
#
#   brew install vhs        # or: go install github.com/charmbracelet/vhs@latest
#   DEMO_MODEL=llama3.2 vhs docs/assets/demo.tape
#
# Needs a running Ollama with DEMO_MODEL available. Run it from the repo root
# (agent mode reads the project). PrettyLama runs with a throwaway HOME, so
# recording never touches your own settings or history.
# Output: docs/assets/demo.gif

Output docs/assets/demo.gif

Require prettylama

Set Shell "bash"
Set FontSize 16
Set Width 1200
Set Height 720
Set Padding 16
Set TypingSpeed 40ms
Set Theme "Catppuccin Mocha"
Set WaitTimeout 120s

Hide
# throwaway HOME, with thinking turned off so replies start right away
Type `export HOME="$(mktemp -d)" && mkdir -p "$HOME/.prettylama" && echo '{"no_think":true}' > "$HOME/.prettylama/config.json" && clear && prettylama -m "${DEMO_MODEL:-llama3.2}"`
Enter
Sleep 4s
Show

# A streamed markdown answer with a code block
Sleep 500ms
Type "Write a tiny Go function that reverses a string, then explain it in two bullets."
Sleep 500ms
Enter
Sleep 2s
Wait+Screen /enter send/
Sleep 3s

# Cycle the theme to show off the styling
Type "/theme"
Sleep 400ms
Enter
Sleep 2.5s

# Agent mode reads the project it was launched in
Ctrl+A
Sleep 1s
Type "Read go.mod and tell me in three bullets what the main dependencies are for."
Sleep 500ms
Enter
Sleep 2s
Wait+Screen /enter send/
Sleep 4s

Hide
Type "/quit"
Enter
