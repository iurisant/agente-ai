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

type role int

const (
	roleUser role = iota
	roleAssistant
	roleError
)

// entry é um item do histórico exibido na tela.
type entry struct {
	role role
	text string
}

// Mensagens internas que chegam no Update.
type (
	eventMsg   struct{ ev agent.Event } // um evento vindo do agente
	runDoneMsg struct{}                 // o canal do agente foi fechado
)

// Model guarda todo o estado da interface.
type Model struct {
	agent   *agent.Agent
	input   textarea.Model
	entries []entry
	events  <-chan agent.Event // canal do turno em andamento (nil quando ocioso)
	width   int
	height  int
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

func (m Model) busy() bool { return m.events != nil }

// waitEvent devolve um Cmd que espera o PRÓXIMO evento do canal.
// Cada evento recebido no Update agenda outro waitEvent, formando um laço
// que só termina quando o agente fecha o canal.
func waitEvent(ch <-chan agent.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return runDoneMsg{}
		}
		return eventMsg{ev}
	}
}

// Update reage a cada mensagem e devolve o novo estado (+ um comando opcional).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(msg.Width - 2)
		return m, nil

	case eventMsg:
		m.handleEvent(msg.ev)
		return m, waitEvent(m.events) // continua ouvindo o canal

	case runDoneMsg:
		m.events = nil
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			if text == "" || m.busy() {
				return m, nil
			}
			m.input.Reset()
			m.entries = append(m.entries, entry{role: roleUser, text: text})

			// O agente roda numa goroutine separada e fala com a TUI pelo canal.
			// O buffer de 64 deixa o agente adiantar alguns eventos sem esperar a tela.
			ch := make(chan agent.Event, 64)
			m.events = ch
			go m.agent.Run(context.Background(), text, ch)
			return m, waitEvent(ch)
		}
	}

	// Qualquer outra tecla vai para o campo de texto.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// handleEvent aplica um evento do agente ao estado da tela.
func (m *Model) handleEvent(ev agent.Event) {
	switch ev := ev.(type) {
	case agent.TextDelta:
		// Se a última entrada já é a resposta em andamento, emenda o texto nela.
		if n := len(m.entries); n > 0 && m.entries[n-1].role == roleAssistant {
			m.entries[n-1].text += ev.Text
		} else {
			m.entries = append(m.entries, entry{role: roleAssistant, text: ev.Text})
		}
	case agent.Done:
		if ev.Err != nil {
			m.entries = append(m.entries, entry{role: roleError, text: ev.Err.Error()})
		}
	}
}

// View desenha a tela a partir do estado. Nunca altera o estado.
func (m Model) View() tea.View {
	header := headerStyle.Render("✻ agente-ai") + dimStyle.Render("  "+m.agent.Model+" · ctrl+c para sair")

	status := ""
	if m.busy() {
		status = dimStyle.Render("pensando…")
	}
	input := inputBorder.Render(m.input.View())

	var parts []string
	for _, e := range m.entries {
		switch e.role {
		case roleUser:
			parts = append(parts, userStyle.Render("> "+e.text))
		case roleAssistant:
			parts = append(parts, e.text)
		case roleError:
			parts = append(parts, errorStyle.Render("✗ "+e.text))
		}
	}
	// Quebra as linhas longas na largura da tela; linha em branco entre entradas.
	wrapped := lipgloss.NewStyle().Width(max(m.width, 10)).Render(strings.Join(parts, "\n\n"))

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
