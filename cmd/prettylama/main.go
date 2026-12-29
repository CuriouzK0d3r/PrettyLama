package main

import (
	"fmt"
	"os"

	"github.com/CuriouzK0d3r/PrettyLama/ui"
	"github.com/CuriouzK0d3r/PrettyLama/version"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	app := ui.NewApp()
	p := tea.NewProgram(app, tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "PrettyLama %s crashed: %v\n", version.Version, err)
		os.Exit(1)
	}
}
