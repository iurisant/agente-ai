package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/llm"
)

// mode diz o que a tela está fazendo: conversando ou configurando o provedor.
//
// O fluxo do /model é uma pequena máquina de estados:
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

// modelsMsg chega quando a busca da lista de modelos termina.
type modelsMsg struct {
	provider llm.Provider
	models   []string
	err      error
}

// setup guarda o estado do fluxo de configuração em andamento.
type setup struct {
	keyOnly  bool             // true no /key: depois de salvar a chave, volta para o chat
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
func (m *Model) startProviderPicker(keyOnly bool) {
	var opts []option
	for _, p := range llm.Providers {
		status := dimStyle.Render("  sem chave")
		switch {
		case !p.NeedsKey():
			status = dimStyle.Render("  não precisa de chave")
		case m.cfg.Key(p.ID, p.KeyEnv) != "":
			status = dimStyle.Render("  ✓ chave configurada")
		}
		opts = append(opts, option{label: p.Name + status, value: p.ID})
	}

	title := "Escolha o provedor"
	if keyOnly {
		title = "Para qual provedor é a chave?"
	}
	m.setup = setup{keyOnly: keyOnly}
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
		// Pede a chave no /key, ou quando o provedor precisa de uma e ela não existe.
		if m.setup.keyOnly || (info.NeedsKey() && m.cfg.Key(info.ID, info.KeyEnv) == "") {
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
			if m.setup.keyOnly {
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

	title := "Escolha o modelo do " + m.setup.info.Name
	if msg.err != nil {
		// Sem a lista, ainda dá para digitar o nome do modelo manualmente.
		m.fail("não foi possível listar os modelos: " + msg.err.Error())
		title += " (digite o nome)"
	}
	opts := make([]option, len(msg.models))
	for i, id := range msg.models {
		opts[i] = option{label: id, value: id}
	}
	m.picker = newPicker(title, opts, true)
	m.mode = modeModel
}

// chooseModel aplica a escolha final e salva na configuração.
func (m *Model) chooseModel(model string) {
	m.agent.SetProvider(m.setup.provider, model)
	m.cfg.Provider, m.cfg.Model = m.setup.info.ID, model
	m.mode = modeChat
	if err := m.cfg.Save(); err != nil {
		m.fail("não foi possível salvar a configuração: " + err.Error())
		return
	}
	m.notice(fmt.Sprintf("usando %s · %s", m.setup.info.Name, model))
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
