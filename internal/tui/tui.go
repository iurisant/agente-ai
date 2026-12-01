// Package tui implementa a interface de terminal com Bubble Tea.
//
// O Bubble Tea segue a arquitetura Elm:
//   - Model:  o estado da aplicação (uma struct comum).
//   - Update: recebe uma mensagem (tecla, redimensionamento...) e devolve o novo estado.
//   - View:   transforma o estado em texto para desenhar na tela.
package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"agente-ai/internal/agent"
)

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#D97757"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	userStyle   = lipgloss.NewStyle().Bold(true)
	errorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#F7768E"))
	inputBorder = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240"))
)

// replyMsg é a mensagem que chega no Update quando o Claude termina de responder.
type replyMsg struct {
	text string
	err  error
}

// Model guarda todo o estado da interface.
type Model struct {
	agent    *agent.Agent
	input    textarea.Model
	messages []string
	busy     bool // true enquanto espera a resposta do Claude
	width    int
	height   int
}

// New cria o estado inicial.
func New(a *agent.Agent) Model {
	ta := textarea.New()
	ta.Placeholder = "Pergunte algo e aperte Enter…"
	ta.Prompt = "> "
	ta.ShowLineNumbers = false
	ta.SetHeight(2)
	ta.KeyMap.InsertNewline.SetEnabled(false) // Enter envia em vez de quebrar linha
	ta.Focus()

	return Model{agent: a, input: ta}
}

// Init roda uma vez no início. Aqui só ligamos o cursor piscando.
func (m Model) Init() tea.Cmd { return textarea.Blink }

// ask devolve um Cmd: uma função que o Bubble Tea executa em segundo plano.
// Quando ela termina, o valor retornado (replyMsg) é entregue ao Update.
// Assim a chamada à API, que demora segundos, não trava a interface.
func ask(a *agent.Agent, prompt string) tea.Cmd {
	return func() tea.Msg {
		text, err := a.Send(context.Background(), prompt)
		return replyMsg{text: text, err: err}
	}
}

// Update reage a cada mensagem e devolve o novo estado (+ um comando opcional).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(msg.Width - 2)
		return m, nil

	case replyMsg:
		m.busy = false
		if msg.err != nil {
			m.messages = append(m.messages, errorStyle.Render("✗ "+msg.err.Error()), "")
		} else {
			m.messages = append(m.messages, msg.text, "")
		}
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			if text == "" || m.busy {
				return m, nil
			}
			m.input.Reset()
			m.messages = append(m.messages, userStyle.Render("> "+text), "")
			m.busy = true
			return m, ask(m.agent, text)
		}
	}

	// Qualquer outra tecla vai para o campo de texto.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// View desenha a tela a partir do estado. Nunca altera o estado.
func (m Model) View() tea.View {
	header := headerStyle.Render("✻ agente-ai") + dimStyle.Render("  "+m.agent.Model+" · ctrl+c para sair")

	status := ""
	if m.busy {
		status = dimStyle.Render("pensando…")
	}
	input := inputBorder.Render(m.input.View())

	// Quebra as linhas longas na largura da tela.
	wrapped := lipgloss.NewStyle().Width(max(m.width, 10)).Render(strings.Join(m.messages, "\n"))

	// Mostra só as últimas linhas que cabem entre o cabeçalho e o input.
	available := max(m.height-lipgloss.Height(header)-lipgloss.Height(input)-1, 0)
	lines := strings.Split(wrapped, "\n")
	if len(lines) > available {
		lines = lines[len(lines)-available:]
	}
	body := lipgloss.NewStyle().Height(available).Render(strings.Join(lines, "\n"))

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, header, body, status, input))
	v.AltScreen = true // ocupa a tela inteira, como o vim ou o Claude Code
	return v
}
