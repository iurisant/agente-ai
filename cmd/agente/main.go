package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/config"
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
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("lendo %s: %w", path, err)
	}

	// O agente trabalha no diretório onde o programa foi iniciado.
	workdir, err := os.Getwd()
	if err != nil {
		return err
	}

	provider, model := connect(cfg)
	_, err = tea.NewProgram(tui.New(agent.New(provider, model, workdir), cfg)).Run()
	return err
}

// connect decide qual provedor usar ao iniciar. A ordem de prioridade é:
//  1. variáveis AGENTE_PROVIDER / AGENTE_MODEL (úteis em scripts);
//  2. a última escolha feita no /model, salva no arquivo de configuração;
//  3. Anthropic, se houver ANTHROPIC_API_KEY no ambiente (compatibilidade com as versões anteriores).
//
// Se nada disso der certo, devolve nil e a TUI abre direto no seletor de provedores.
func connect(cfg *config.Config) (llm.Provider, string) {
	providerID, model := cfg.Provider, cfg.Model
	if v := os.Getenv("AGENTE_PROVIDER"); v != "" {
		providerID = v
	}
	if v := os.Getenv("AGENTE_MODEL"); v != "" {
		model = v
	}
	if providerID == "" && os.Getenv("ANTHROPIC_API_KEY") != "" {
		providerID = "anthropic"
	}
	if providerID == "anthropic" && model == "" {
		model = "claude-opus-5-5"
	}

	info, ok := llm.Lookup(providerID)
	if !ok || model == "" {
		return nil, ""
	}
	provider, err := llm.Connect(info, cfg.Key(info.ID, info.KeyEnv))
	if err != nil {
		return nil, ""
	}
	return provider, model
}
