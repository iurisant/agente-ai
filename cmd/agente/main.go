package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/llm"
	"agente-ai/internal/tui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

// run concentra a lógica do main e devolve erro, em vez de chamar os.Exit em
// vários pontos. É um padrão comum em Go para manter o main curto.
func run() error {
	// Provedor e modelo vêm de variáveis de ambiente (na próxima etapa, do /model).
	providerID := os.Getenv("AGENTE_PROVIDER")
	if providerID == "" {
		providerID = "anthropic"
	}
	info, ok := llm.Lookup(providerID)
	if !ok {
		return fmt.Errorf("provedor desconhecido %q (opções: %s)", providerID, llm.IDs())
	}

	model := os.Getenv("AGENTE_MODEL")
	if model == "" {
		if info.ID != "anthropic" {
			return fmt.Errorf("defina AGENTE_MODEL com o modelo do %s que deseja usar", info.Name)
		}
		model = "claude-opus-5-5"
	}

	provider, err := llm.Connect(info)
	if err != nil {
		return err
	}

	// O agente trabalha no diretório onde o programa foi iniciado.
	workdir, err := os.Getwd()
	if err != nil {
		return err
	}

	_, err = tea.NewProgram(tui.New(agent.New(provider, model, workdir))).Run()
	return err
}
