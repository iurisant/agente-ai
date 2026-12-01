package main

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/config"
	"agente-ai/internal/kb"
	"agente-ai/internal/llm"
	"agente-ai/internal/tools"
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

	// A ferramenta search_docs lê a configuração a cada busca, então trocar o banco
	// (/db) ou o modelo de embedding (/embed) vale na hora, sem reiniciar o app.
	searchDocs := tools.SearchDocs(func(ctx context.Context, query string) (string, error) {
		return kb.Search(ctx, cfg, query, 5)
	})

	provider, model := connect(cfg)
	a := agent.New(provider, model, workdir, searchDocs)
	_, err = tea.NewProgram(tui.New(a, cfg)).Run()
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
