package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/tui"
)

const defaultModel = "claude-opus-5-5"

func main() {
	model := os.Getenv("AGENTE_MODEL")
	if model == "" {
		model = defaultModel
	}

	// O agente trabalha no diretório onde o programa foi iniciado.
	workdir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}

	p := tea.NewProgram(tui.New(agent.New(model, workdir)))
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}
