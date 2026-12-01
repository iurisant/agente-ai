package tui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/llm"
	"agente-ai/internal/rag"
)

// Mensagens da indexação, que roda numa goroutine e conversa com a TUI por um canal,
// do mesmo jeito que o agente.
type (
	ingestProgressMsg struct{ p rag.Progress }
	ingestDoneMsg     struct {
		stats rag.Stats
		err   error
	}
)

func waitIngest(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// embedder monta o gerador de embeddings a partir da configuração.
// Sem nada configurado, usa a NVIDIA se houver chave, senão o Ollama local.
func (m *Model) embedder() (rag.Embedder, string, error) {
	providerID := m.cfg.Embedding.Provider
	if providerID == "" {
		providerID = "ollama"
		if m.cfg.Key("nvidia", "NVIDIA_API_KEY") != "" {
			providerID = "nvidia"
		}
	}
	info, ok := llm.Lookup(providerID)
	if !ok || info.BaseURL == "" {
		return nil, "", fmt.Errorf("%s não oferece API de embeddings compatível; escolha outro com /embed", providerID)
	}

	model := m.cfg.Embedding.Model
	if model == "" {
		model = rag.DefaultEmbeddingModels[providerID]
	}
	if model == "" {
		return nil, "", fmt.Errorf("informe o modelo de embedding: /embed %s <modelo>", providerID)
	}

	key := m.cfg.Key(info.ID, info.KeyEnv)
	if info.NeedsKey() && key == "" {
		return nil, "", fmt.Errorf("falta a chave do %s para os embeddings: use /key", info.Name)
	}
	if key == "" {
		key = "sem-chave"
	}
	return rag.NewOpenAIEmbedder(info.BaseURL, key, model, info.ID == "nvidia"), info.Name + " · " + model, nil
}

// startIngest começa a indexar path em segundo plano.
func (m Model) startIngest(path string, reset bool) (tea.Model, tea.Cmd) {
	emb, label, err := m.embedder()
	if err != nil {
		m.fail(err.Error())
		return m, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 64)
	m.ingest, m.cancel = ch, cancel
	m.entries = append(m.entries, entry{role: roleNotice, text: "indexando " + path + " com " + label + "…"})
	m.progressEntry = len(m.entries) - 1
	m.refresh()

	dbURL := m.cfg.DBURL()
	go func() {
		defer close(ch)
		stats, err := runIngest(ctx, dbURL, emb, path, reset, func(p rag.Progress) {
			ch <- ingestProgressMsg{p}
		})
		ch <- ingestDoneMsg{stats, err}
	}()
	return m, tea.Batch(waitIngest(ch), m.spinner.Tick)
}

// runIngest abre o banco, prepara as tabelas e indexa a pasta.
func runIngest(ctx context.Context, dbURL string, emb rag.Embedder, path string, reset bool, onProgress func(rag.Progress)) (rag.Stats, error) {
	store, err := rag.Open(ctx, dbURL)
	if err != nil {
		return rag.Stats{}, err
	}
	defer store.Close()

	if reset {
		if err := store.Reset(ctx); err != nil {
			return rag.Stats{}, err
		}
	}
	ix := &rag.Indexer{Store: store, Embedder: emb}
	if err := ix.Prepare(ctx); err != nil {
		return rag.Stats{}, err
	}
	return ix.Ingest(ctx, path, onProgress)
}

// handleIngest atualiza a tela com o andamento da indexação.
func (m *Model) handleIngest(msg tea.Msg) {
	switch msg := msg.(type) {
	case ingestProgressMsg:
		p := msg.p
		m.entries[m.progressEntry].text = fmt.Sprintf("indexando %d/%d · %s", p.Done, p.Total, relPath(p.Path))
		if p.Err != nil {
			m.entries = append(m.entries, entry{role: roleError, text: relPath(p.Path) + ": " + p.Err.Error()})
		}

	case ingestDoneMsg:
		m.ingest, m.cancel = nil, nil
		s := msg.stats
		summary := fmt.Sprintf("indexação concluída: %d arquivo(s) indexado(s) (%d trechos), %d sem mudanças, %d com falha",
			s.Indexed, s.Chunks, s.Skipped, s.Failed)
		switch {
		case errors.Is(msg.err, context.Canceled):
			summary = "indexação interrompida"
		case errors.Is(msg.err, rag.ErrDimensionMismatch):
			summary = "o modelo de embedding mudou desde a última indexação: use /ingest --reset <pasta> para recriar a base"
		case msg.err != nil:
			summary = "falha na indexação: " + msg.err.Error()
		}
		m.entries[m.progressEntry].text = summary
		if msg.err != nil && !errors.Is(msg.err, context.Canceled) {
			m.entries[m.progressEntry].role = roleError
		}
	}
	m.refresh()
}

// ingestCommand trata "/ingest [--reset] [pasta]".
func (m Model) ingestCommand(args []string) (tea.Model, tea.Cmd) {
	reset := false
	path := "."
	for _, a := range args {
		if a == "--reset" {
			reset = true
		} else {
			path = a
		}
	}
	if _, err := os.Stat(path); err != nil {
		m.fail("caminho não encontrado: " + path)
		return m, nil
	}
	return m.startIngest(path, reset)
}

// dbCommand trata "/db [url]": sem argumento mostra o banco atual.
func (m Model) dbCommand(args []string) (tea.Model, tea.Cmd) {
	if len(args) == 0 {
		m.notice("banco da base de conhecimento: " + maskURL(m.cfg.DBURL()))
		return m, nil
	}
	m.cfg.DatabaseURL = args[0]
	if err := m.cfg.Save(); err != nil {
		m.fail("não foi possível salvar a configuração: " + err.Error())
		return m, nil
	}
	m.notice("banco configurado: " + maskURL(args[0]))
	return m, nil
}

// embedCommand trata "/embed [provedor] [modelo]": sem argumento mostra o atual.
func (m Model) embedCommand(args []string) (tea.Model, tea.Cmd) {
	if len(args) == 0 {
		if _, label, err := m.embedder(); err != nil {
			m.fail(err.Error())
		} else {
			m.notice("embeddings: " + label + " (troque com /embed <provedor> [modelo])")
		}
		return m, nil
	}
	info, ok := llm.Lookup(args[0])
	if !ok || info.BaseURL == "" {
		m.fail("provedor inválido para embeddings; opções: nvidia, ollama, openai, google, mistral")
		return m, nil
	}
	m.cfg.Embedding.Provider, m.cfg.Embedding.Model = info.ID, ""
	if len(args) > 1 {
		m.cfg.Embedding.Model = args[1]
	}
	if err := m.cfg.Save(); err != nil {
		m.fail("não foi possível salvar a configuração: " + err.Error())
		return m, nil
	}
	if _, label, err := m.embedder(); err != nil {
		m.fail(err.Error())
	} else {
		m.notice("embeddings: " + label + ". Se a base já tinha documentos, reindexe com /ingest --reset <pasta>")
	}
	return m, nil
}

// maskURL esconde a senha de uma connection string antes de exibi-la.
func maskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, has := u.User.Password(); has {
		u.User = url.UserPassword(u.User.Username(), "****")
	}
	return strings.Replace(u.String(), "%2A%2A%2A%2A", "****", 1)
}

// relPath mostra o caminho relativo ao diretório atual, quando possível.
func relPath(p string) string {
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, p); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return p
}
