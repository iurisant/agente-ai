package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/tui"
)

func main() {
	p := tea.NewProgram(tui.New())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
