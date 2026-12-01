// Package tui implementa a interface de terminal com Bubble Tea.
//
// O Bubble Tea segue a arquitetura Elm:
//   - Model:  o estado da aplicação (uma struct comum).
//   - Update: recebe uma mensagem (tecla, redimensionamento...) e devolve o novo estado.
//   - View:   transforma o estado em texto para desenhar na tela.
package tui

import (
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#D97757"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	userStyle   = lipgloss.NewStyle().Bold(true)
	inputBorder = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240"))
)

// Model guarda todo o estado da interface.
type Model struct {
	input    textarea.Model
	messages []string
	width    int
	height   int
}

// New cria o estado inicial.
func New() Model {
	ta := textarea.New()
	ta.Placeholder = "Digite algo e aperte Enter…"
	ta.Prompt = "> "
	ta.ShowLineNumbers = false
	ta.SetHeight(2)
	ta.KeyMap.InsertNewline.SetEnabled(false) // Enter envia em vez de quebrar linha
	ta.Focus()

	return Model{input: ta}
}

// Init roda uma vez no início. Aqui só ligamos o cursor piscando.
func (m Model) Init() tea.Cmd { return textarea.Blink }

// Update reage a cada mensagem e devolve o novo estado (+ um comando opcional).
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(msg.Width - 2)
		return m, nil

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			if text == "" {
				return m, nil
			}
			m.input.Reset()
			// Por enquanto o "agente" só repete o que você digitou.
			// No próximo passo esta linha vira uma chamada ao Claude.
			m.messages = append(m.messages, userStyle.Render("> "+text), "eco: "+text, "")
			return m, nil
		}
	}

	// Qualquer outra tecla vai para o campo de texto.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// View desenha a tela a partir do estado. Nunca altera o estado.
func (m Model) View() tea.View {
	header := headerStyle.Render("✻ agente-ai") + dimStyle.Render("  ctrl+c para sair")
	input := inputBorder.Render(m.input.View())

	// Mostra só as últimas mensagens que cabem entre o cabeçalho e o input.
	available := max(m.height-lipgloss.Height(header)-lipgloss.Height(input), 0)
	lines := strings.Split(strings.Join(m.messages, "\n"), "\n")
	if len(lines) > available {
		lines = lines[len(lines)-available:]
	}
	body := lipgloss.NewStyle().Height(available).Render(strings.Join(lines, "\n"))

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, header, body, input))
	v.AltScreen = true // ocupa a tela inteira, como o vim ou o Claude Code
	return v
}
