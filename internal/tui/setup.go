package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/config"
	"agente-ai/internal/llm"
	"agente-ai/internal/rag"
)

// mode diz o que a tela está fazendo: conversando ou configurando um provedor.
//
// O fluxo de configuração é uma pequena máquina de estados:
//
//	modeProvider ──► (falta chave?) ──► modeKey ──► modeLoading ──► modeModel ──► modeChat
//	      └───────────── (já tem chave) ──────────────┘
//
// O /key usa só o começo: modeProvider ──► modeKey ──► modeChat.
type mode int

const (
	modeChat     mode = iota
	modeProvider      // escolhendo o provedor
	modeKey           // digitando a chave de API
	modeLoading       // buscando a lista de modelos na API
	modeModel         // escolhendo o modelo
)

// purpose diz para que serve o fluxo de configuração aberto.
// O mesmo fluxo atende três comandos; só o começo e o fim mudam.
type purpose int

const (
	purposeChat  purpose = iota // /model: modelo de conversa
	purposeKey                  // /key: só salvar a chave
	purposeEmbed                // /embed: modelo de embedding da base de conhecimento
)

// modelsMsg chega quando a busca da lista de modelos termina.
type modelsMsg struct {
	provider llm.Provider
	models   []string
	err      error
}

// setup guarda o estado do fluxo de configuração em andamento.
type setup struct {
	purpose  purpose
	info     llm.ProviderInfo // provedor sendo configurado
	provider llm.Provider     // conexão criada, aguardando a escolha do modelo
}

func newKeyInput() textinput.Model {
	ti := textinput.New()
	ti.Prompt = "chave: "
	ti.EchoMode = textinput.EchoPassword // mostra •••• em vez da chave
	ti.CharLimit = 0
	return ti
}

// startProviderPicker abre a lista de provedores.
func (m *Model) startProviderPicker(p purpose) {
	var opts []option
	for _, info := range llm.Providers {
		// Para embeddings, só os provedores que têm API de embeddings.
		if p == purposeEmbed && rag.DefaultEmbeddingModels[info.ID] == "" {
			continue
		}
		status := dimStyle.Render("  sem chave")
		switch {
		case !info.NeedsKey():
			status = dimStyle.Render("  não precisa de chave")
		case m.cfg.Key(info.ID, info.KeyEnv) != "":
			status = dimStyle.Render("  ✓ chave configurada")
		}
		opts = append(opts, option{label: info.Name + status, value: info.ID})
	}

	title := "Escolha o provedor"
	switch p {
	case purposeKey:
		title = "Para qual provedor é a chave?"
	case purposeEmbed:
		title = "Provedor de embeddings"
		if _, label, err := m.embedder(); err == nil {
			title += " (atual: " + label + ")"
		}
	}
	m.setup = setup{purpose: p}
	m.picker = newPicker(title, opts, false)
	m.mode = modeProvider
}

// updateSetup trata as teclas enquanto o fluxo de configuração está aberto.
func (m Model) updateSetup(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "esc" {
		m.mode = modeChat
		m.notice("configuração cancelada")
		return m, nil
	}

	switch m.mode {
	case modeProvider:
		var id string
		var chosen bool
		m.picker, id, chosen = m.picker.update(msg)
		if !chosen {
			return m, nil
		}
		info, _ := llm.Lookup(id)
		m.setup.info = info
		keyOnly := m.setup.purpose == purposeKey
		// Pede a chave no /key, ou quando o provedor precisa de uma e ela não existe.
		if keyOnly || (info.NeedsKey() && m.cfg.Key(info.ID, info.KeyEnv) == "") {
			if !info.NeedsKey() {
				m.mode = modeChat
				m.notice(info.Name + " não precisa de chave")
				return m, nil
			}
			m.keyInput.Reset()
			m.mode = modeKey
			return m, m.keyInput.Focus()
		}
		return m, m.loadModels()

	case modeKey:
		if msg.String() == "enter" {
			key := strings.TrimSpace(m.keyInput.Value())
			if key == "" {
				return m, nil
			}
			m.keyInput.Blur()
			m.cfg.Keys[m.setup.info.ID] = key
			if err := m.cfg.Save(); err != nil {
				m.mode = modeChat
				m.fail("não foi possível salvar a configuração: " + err.Error())
				return m, nil
			}
			if m.setup.purpose == purposeKey {
				m.mode = modeChat
				m.notice("chave do " + m.setup.info.Name + " salva em " + m.cfg.Path())
				m.reconnectIfCurrent()
				return m, nil
			}
			return m, m.loadModels()
		}
		var cmd tea.Cmd
		m.keyInput, cmd = m.keyInput.Update(msg)
		return m, cmd

	case modeModel:
		var model string
		var chosen bool
		m.picker, model, chosen = m.picker.update(msg)
		if chosen {
			m.chooseModel(model)
		}
		return m, nil
	}
	return m, nil
}

// pasteSetup trata texto colado enquanto a configuração está aberta.
func (m Model) pasteSetup(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	// Chaves copiadas de sites costumam vir com espaço ou quebra de linha no fim.
	text := strings.TrimSpace(msg.Content)

	switch m.mode {
	case modeKey:
		m.keyInput.SetValue(text)
		m.keyInput.CursorEnd()
	case modeProvider, modeModel:
		// Colar no seletor funciona como digitar no filtro.
		m.picker.filter += text
		m.picker.applyFilter()
	}
	return m, nil
}

// loadModels conecta no provedor e busca a lista de modelos em segundo plano.
func (m *Model) loadModels() tea.Cmd {
	info := m.setup.info
	provider, err := llm.Connect(info, m.cfg.Key(info.ID, info.KeyEnv))
	if err != nil {
		m.mode = modeChat
		m.fail(err.Error())
		return nil
	}
	m.mode = modeLoading
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		// Um prazo para não ficar preso se o provedor (ou o Ollama) não responder.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		models, err := provider.ListModels(ctx)
		return modelsMsg{provider: provider, models: models, err: err}
	})
}

// handleModels abre a lista de modelos quando a busca termina.
func (m *Model) handleModels(msg modelsMsg) {
	if m.mode != modeLoading {
		return // o usuário cancelou com Esc enquanto carregava
	}
	m.setup.provider = msg.provider

	models := msg.models
	title := "Escolha o modelo do " + m.setup.info.Name
	if m.setup.purpose == purposeEmbed {
		models = embeddingModels(models, rag.DefaultEmbeddingModels[m.setup.info.ID])
		title = "Escolha o modelo de embedding do " + m.setup.info.Name
	}
	if msg.err != nil {
		// Sem a lista, ainda dá para digitar o nome do modelo manualmente.
		m.fail("não foi possível listar os modelos: " + msg.err.Error())
		title += " (digite o nome)"
	}

	recommended := ""
	if m.setup.purpose == purposeEmbed {
		recommended = rag.DefaultEmbeddingModels[m.setup.info.ID]
	}
	opts := make([]option, len(models))
	for i, id := range models {
		label := id
		if id == recommended {
			label += dimStyle.Render("  (recomendado)")
		}
		opts[i] = option{label: label, value: id}
	}
	m.picker = newPicker(title, opts, true)
	m.mode = modeModel
}

// embeddingModels separa os modelos de embedding da lista completa do provedor
// (que mistura modelos de conversa, de imagem etc.). O recomendado vai para o topo.
func embeddingModels(all []string, recommended string) []string {
	var out []string
	if recommended != "" {
		out = append(out, recommended)
	}
	for _, id := range all {
		if id != recommended && strings.Contains(strings.ToLower(id), "embed") {
			out = append(out, id)
		}
	}
	// Se o filtro não achou nada (ex.: Ollama com nomes livres), mostra tudo.
	if len(out) <= 1 {
		for _, id := range all {
			if id != recommended {
				out = append(out, id)
			}
		}
	}
	return out
}

// chooseModel aplica a escolha final e salva na configuração.
func (m *Model) chooseModel(model string) {
	m.mode = modeChat
	info := m.setup.info

	if m.setup.purpose == purposeEmbed {
		m.cfg.Embedding = config.Embedding{Provider: info.ID, Model: model}
		if err := m.cfg.Save(); err != nil {
			m.fail("não foi possível salvar a configuração: " + err.Error())
			return
		}
		m.notice(fmt.Sprintf("embeddings: %s · %s. Se a base já tinha documentos, reindexe com /ingest --reset <pasta>", info.Name, model))
		return
	}

	m.agent.SetProvider(m.setup.provider, model)
	m.cfg.Provider, m.cfg.Model = info.ID, model
	if err := m.cfg.Save(); err != nil {
		m.fail("não foi possível salvar a configuração: " + err.Error())
		return
	}
	m.notice(fmt.Sprintf("usando %s · %s", info.Name, model))
}

// reconnectIfCurrent recria a conexão quando a chave trocada é a do provedor em uso.
func (m *Model) reconnectIfCurrent() {
	if m.setup.info.ID != m.cfg.Provider || !m.agent.Ready() {
		return
	}
	if p, err := llm.Connect(m.setup.info, m.cfg.Key(m.setup.info.ID, m.setup.info.KeyEnv)); err == nil {
		m.agent.SetProvider(p, m.agent.Model)
	}
}

// setupView desenha a tela de configuração no lugar do histórico.
func (m Model) setupView(height int) string {
	switch m.mode {
	case modeProvider, modeModel:
		return m.picker.view(height)
	case modeKey:
		info := m.setup.info
		return headerStyle.Render("Chave de API do "+info.Name) + "\n\n" +
			m.keyInput.View() + "\n\n" +
			dimStyle.Render("A chave fica salva em "+m.cfg.Path()+"\n"+
				"(fora do projeto, então não vai para o Git). Enter salva · Esc cancela")
	case modeLoading:
		return m.spinner.View() + " buscando modelos do " + m.setup.info.Name + "…"
	}
	return ""
}
