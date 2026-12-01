// Package tui implementa a interface de terminal com Bubble Tea.
//
// O Bubble Tea segue a arquitetura Elm:
//   - Model:  o estado da aplicação (uma struct comum).
//   - Update: recebe uma mensagem (tecla, redimensionamento...) e devolve o novo estado.
//   - View:   transforma o estado em texto para desenhar na tela.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
	"charm.land/lipgloss/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/config"
)

var (
	accent      = lipgloss.Color("#D97757")
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(accent)
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	userStyle   = lipgloss.NewStyle().Bold(true)
	errorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#F7768E"))
	toolStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#7AA2F7"))
	permStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#E0AF68")).Bold(true)
	inputBorder = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240"))
)

type role int

const (
	roleUser role = iota
	roleAssistant
	roleTool   // chamada de ferramenta: "⏺ read_file(main.go)"
	roleResult // resultado da ferramenta, resumido
	roleNotice // aviso discreto, ex.: "interrompido"
	roleError
)

const helpText = `**Comandos**

- ` + "`/model`" + ` escolhe o provedor e o modelo de IA
- ` + "`/key`" + ` salva a chave de API de um provedor
- ` + "`/ingest [pasta]`" + ` indexa os arquivos de uma pasta na base de conhecimento
- ` + "`/ingest --reset [pasta]`" + ` apaga a base e indexa de novo
- ` + "`/embed`" + ` escolhe o modelo de embedding (ou ` + "`/embed <provedor> <modelo>`" + `)
- ` + "`/db [url]`" + ` mostra ou troca o banco PostgreSQL
- ` + "`/clear`" + ` começa uma conversa nova
- ` + "`/help`" + ` mostra esta ajuda
- ` + "`/exit`" + ` sai

**Atalhos:** Enter envia · Esc interrompe a resposta · PgUp/PgDn rolam · Ctrl+C sai`

// entry é um item do histórico exibido na tela.
type entry struct {
	role     role
	text     string
	isError  bool   // para roleResult: a ferramenta falhou?
	done     bool   // a resposta terminou de chegar?
	rendered string // cache do markdown já renderizado (só quando done)
}

// Mensagens internas que chegam no Update.
type (
	eventMsg   struct{ ev agent.Event } // um evento vindo do agente
	runDoneMsg struct{}                 // o canal do agente foi fechado
)

// Model guarda todo o estado da interface.
type Model struct {
	agent    *agent.Agent
	input    textarea.Model
	viewport viewport.Model        // área rolável com o histórico
	spinner  spinner.Model         // animação enquanto o Claude responde
	renderer *glamour.TermRenderer // converte markdown em texto colorido

	entries []entry
	events  <-chan agent.Event       // canal do turno em andamento (nil quando ocioso)
	cancel  context.CancelFunc       // interrompe o turno em andamento (nil quando ocioso)
	pending *agent.PermissionRequest // pedido de permissão aguardando resposta (ou nil)
	width   int
	ready   bool // já recebemos o tamanho da janela?

	// Indexação da base de conhecimento (ver ingest.go).
	ingest        <-chan tea.Msg // canal da indexação em andamento (nil quando ociosa)
	progressEntry int            // entrada do histórico que mostra o andamento

	// Configuração de provedor/modelo (ver setup.go).
	cfg      *config.Config
	mode     mode
	picker   picker
	keyInput textinput.Model
	setup    setup
}

// New cria o estado inicial. Se ainda não há provedor configurado,
// a tela já abre no seletor de provedores.
func New(a *agent.Agent, cfg *config.Config) Model {
	ta := textarea.New()
	ta.Placeholder = "Pergunte algo e aperte Enter…"
	ta.Prompt = "> "
	ta.ShowLineNumbers = false
	ta.SetHeight(2)
	ta.KeyMap.InsertNewline.SetEnabled(false) // Enter envia em vez de quebrar linha
	ta.Focus()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(accent)

	m := Model{agent: a, input: ta, spinner: sp, cfg: cfg, keyInput: newKeyInput()}
	if !a.Ready() {
		m.startProviderPicker(purposeChat)
	}
	return m
}

// notice adiciona um aviso discreto ao histórico.
func (m *Model) notice(text string) {
	m.entries = append(m.entries, entry{role: roleNotice, text: text})
	m.refresh()
}

// fail adiciona uma mensagem de erro ao histórico.
func (m *Model) fail(text string) {
	m.entries = append(m.entries, entry{role: roleError, text: text})
	m.refresh()
}

// Init roda uma vez no início. Aqui só ligamos o cursor piscando.
func (m Model) Init() tea.Cmd { return textarea.Blink }

// busy diz se há algo em andamento: uma resposta do agente ou uma indexação.
func (m Model) busy() bool { return m.events != nil || m.ingest != nil }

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
		m.resize(msg.Width, msg.Height)
		return m, nil

	case eventMsg:
		m.handleEvent(msg.ev)
		m.refresh()
		return m, waitEvent(m.events) // continua ouvindo o canal

	case runDoneMsg:
		m.events, m.cancel = nil, nil
		m.refresh()
		return m, nil

	case modelsMsg:
		m.handleModels(msg)
		return m, nil

	case ingestProgressMsg:
		m.handleIngest(msg)
		return m, waitIngest(m.ingest) // continua ouvindo o canal da indexação

	case ingestDoneMsg:
		m.handleIngest(msg)
		return m, nil

	case tea.PasteMsg:
		// Colar (Ctrl+V ou botão direito) não gera teclas: o terminal entrega o texto
		// inteiro numa única PasteMsg. Ela precisa ir para quem está ativo na tela,
		// senão cairia no campo do chat mesmo com a configuração aberta.
		if m.mode != modeChat {
			return m.pasteSetup(msg)
		}
		if m.pending != nil {
			return m, nil // durante um pedido de permissão, colar não faz nada
		}

	case spinner.TickMsg:
		// O spinner só anima enquanto há algo em andamento.
		if !m.busy() && m.mode != modeLoading {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.KeyPressMsg:
		// Enquanto houver um pedido de permissão, o teclado serve só para respondê-lo.
		if m.pending != nil {
			return m.answerPermission(msg)
		}
		// Com a configuração aberta, as teclas vão para ela (exceto Ctrl+C).
		if m.mode != modeChat && msg.String() != "ctrl+c" {
			return m.updateSetup(msg)
		}
		switch msg.String() {
		case "ctrl+c":
			if m.cancel != nil {
				m.cancel() // encerra a chamada à API e comandos em execução antes de sair
			}
			return m, tea.Quit
		case "esc":
			// Cancelar não para nada na hora: só avisa o contexto. O agente percebe,
			// encerra o que estava fazendo e manda o Done, que fecha o turno normalmente.
			if m.cancel != nil {
				m.cancel()
			}
			return m, nil
		case "pgup", "pgdown":
			// Só estas teclas vão para o viewport; as demais são do campo de texto.
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		case "enter":
			return m.submit()
		}
	}

	// Qualquer outra tecla vai para o campo de texto.
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// submit envia o texto digitado para o agente.
func (m Model) submit() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	if text == "" || m.busy() {
		return m, nil
	}
	m.input.Reset()

	if strings.HasPrefix(text, "/") {
		return m.command(text)
	}
	if !m.agent.Ready() {
		m.fail("nenhum provedor configurado: use /model")
		return m, nil
	}

	m.entries = append(m.entries, entry{role: roleUser, text: text})

	// WithCancel cria um contexto filho e a função que o cancela. O contexto vai
	// para o agente, que o repassa para a API e para os comandos; a função fica
	// com a TUI, que a chama quando o usuário aperta Esc.
	ctx, cancel := context.WithCancel(context.Background())

	// O agente roda numa goroutine separada e fala com a TUI pelo canal.
	// O buffer de 64 deixa o agente adiantar alguns eventos sem esperar a tela.
	ch := make(chan agent.Event, 64)
	m.events, m.cancel = ch, cancel
	go m.agent.Run(ctx, text, ch)

	m.refresh()
	m.viewport.GotoBottom() // ao enviar, sempre volta para o fim da conversa
	// tea.Batch roda vários Cmds em paralelo: ouvir o canal e animar o spinner.
	return m, tea.Batch(waitEvent(ch), m.spinner.Tick)
}

// command executa um slash command. Eles são tratados só na TUI e nunca vão para o modelo.
func (m Model) command(text string) (tea.Model, tea.Cmd) {
	// strings.Fields separa por espaços: "/ingest ./docs" vira ["/ingest", "./docs"].
	fields := strings.Fields(text)
	args := fields[1:]
	switch fields[0] {
	case "/ingest":
		return m.ingestCommand(args)
	case "/db":
		return m.dbCommand(args)
	case "/embed":
		return m.embedCommand(args)
	}

	switch text {
	case "/exit", "/quit":
		return m, tea.Quit
	case "/clear":
		m.agent.Reset() // seguro: submit só chega aqui quando não há turno em andamento
		m.entries = nil
	case "/help":
		m.entries = append(m.entries, entry{role: roleAssistant, text: helpText, done: true})
	case "/model":
		m.startProviderPicker(purposeChat)
	case "/key":
		m.startProviderPicker(purposeKey)
	default:
		m.entries = append(m.entries, entry{role: roleError, text: "comando desconhecido: " + text + " (veja /help)"})
	}
	m.refresh()
	m.viewport.GotoBottom()
	return m, nil
}

// answerPermission trata a resposta ao pedido de permissão.
func (m Model) answerPermission(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var allowed bool
	switch strings.ToLower(msg.String()) {
	case "s", "y", "enter":
		allowed = true
	case "n", "esc":
		allowed = false
	case "ctrl+c":
		m.pending.Reply <- false // libera o agente antes de sair
		if m.cancel != nil {
			m.cancel()
		}
		return m, tea.Quit
	default:
		return m, nil // ignora outras teclas
	}
	// Manda a resposta pelo canal; o agente, parado no select, segue em frente.
	m.pending.Reply <- allowed
	m.pending = nil
	return m, nil
}

// truncate corta s em n caracteres, para caber numa linha.
func truncate(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	n = max(n, 10)
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// resize ajusta os componentes ao novo tamanho do terminal.
func (m *Model) resize(width, height int) {
	m.width = width
	m.input.SetWidth(width - 2)

	// Altura do histórico = tela - cabeçalho - linha de status - input (com borda).
	vpHeight := max(height-1-1-(m.input.Height()+2), 3)
	if !m.ready {
		m.viewport = viewport.New(viewport.WithWidth(width), viewport.WithHeight(vpHeight))
		m.ready = true
	} else {
		m.viewport.SetWidth(width)
		m.viewport.SetHeight(vpHeight)
	}

	// O renderer quebra linhas numa largura fixa, então é recriado a cada resize
	// e o cache de markdown já renderizado é descartado.
	m.renderer, _ = glamour.NewTermRenderer(
		glamour.WithStandardStyle(styles.DarkStyle),
		glamour.WithWordWrap(max(width-4, 20)),
	)
	for i := range m.entries {
		m.entries[i].rendered = ""
	}
	m.refresh()
}

// handleEvent aplica um evento do agente ao estado da tela.
func (m *Model) handleEvent(ev agent.Event) {
	switch ev := ev.(type) {
	case agent.TextDelta:
		// Se a última entrada é a resposta em andamento, emenda o texto nela.
		if n := len(m.entries); n > 0 && m.entries[n-1].role == roleAssistant && !m.entries[n-1].done {
			m.entries[n-1].text += ev.Text
		} else {
			m.entries = append(m.entries, entry{role: roleAssistant, text: ev.Text})
		}
	case agent.ToolCall:
		// O texto que veio antes da ferramenta ("Vou ler o arquivo...") já está completo.
		m.finishAssistant()
		m.entries = append(m.entries, entry{role: roleTool, text: fmt.Sprintf("%s(%s)", ev.Name, ev.Preview)})
	case agent.ToolResult:
		m.entries = append(m.entries, entry{role: roleResult, text: ev.Output, isError: ev.IsError})
	case agent.PermissionRequest:
		m.pending = &ev // a View passa a mostrar a pergunta [s/n]
	case agent.Done:
		m.finishAssistant()
		m.pending = nil // um pedido de permissão em aberto perde o sentido quando o turno acaba
		switch {
		case errors.Is(ev.Err, context.Canceled):
			// Interromper não é um erro: mostramos só um aviso discreto.
			m.entries = append(m.entries, entry{role: roleNotice, text: "interrompido"})
		case ev.Err != nil:
			m.entries = append(m.entries, entry{role: roleError, text: ev.Err.Error()})
		}
	}
}

// finishAssistant marca a resposta em andamento como completa, para virar markdown.
func (m *Model) finishAssistant() {
	if n := len(m.entries); n > 0 && m.entries[n-1].role == roleAssistant {
		m.entries[n-1].done = true
	}
}

// refresh remonta o conteúdo do viewport a partir das entradas.
func (m *Model) refresh() {
	if !m.ready {
		return
	}
	// Se o usuário rolou para cima para ler algo, não o puxamos de volta para baixo.
	follow := m.viewport.AtBottom()

	wrap := lipgloss.NewStyle().Width(max(m.width-2, 10))
	var parts []string
	for i := range m.entries {
		e := &m.entries[i]
		switch e.role {
		case roleUser:
			parts = append(parts, userStyle.Render(wrap.Render("> "+e.text)))
		case roleAssistant:
			parts = append(parts, m.renderAssistant(e, wrap))
		case roleTool:
			parts = append(parts, toolStyle.Render(wrap.Render("⏺ "+e.text)))
		case roleResult:
			style := dimStyle
			if e.isError {
				style = errorStyle
			}
			parts = append(parts, style.Render(wrap.Render(summarize(e.text))))
		case roleNotice:
			parts = append(parts, dimStyle.Render("· "+e.text))
		case roleError:
			parts = append(parts, errorStyle.Render(wrap.Render("✗ "+e.text)))
		}
	}
	m.viewport.SetContent(strings.Join(parts, "\n\n"))
	if follow {
		m.viewport.GotoBottom()
	}
}

// summarize mostra só as primeiras linhas do resultado de uma ferramenta.
// O modelo recebe o resultado inteiro; a tela só precisa de uma prévia.
func summarize(s string) string {
	const maxLines = 5
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	extra := 0
	if len(lines) > maxLines {
		extra = len(lines) - maxLines
		lines = lines[:maxLines]
	}
	for i, l := range lines {
		prefix := "    "
		if i == 0 {
			prefix = "  ⎿ "
		}
		lines[i] = prefix + l
	}
	if extra > 0 {
		lines = append(lines, fmt.Sprintf("    … +%d linhas", extra))
	}
	return strings.Join(lines, "\n")
}

// renderAssistant mostra texto cru enquanto a resposta chega e markdown quando termina.
// Renderizar markdown a cada pedaço seria lento e faria a tela "pular", já que um
// bloco de código ou uma tabela só ficam corretos quando estão completos.
func (m *Model) renderAssistant(e *entry, wrap lipgloss.Style) string {
	if !e.done || m.renderer == nil {
		return wrap.Render(e.text)
	}
	if e.rendered == "" {
		out, err := m.renderer.Render(e.text)
		if err != nil {
			out = e.text
		}
		e.rendered = strings.Trim(out, "\n")
	}
	return e.rendered
}

// View desenha a tela a partir do estado. Nunca altera o estado.
func (m Model) View() tea.View {
	content := "carregando…"
	if m.ready {
		header := headerStyle.Render("✻ agente-ai") + dimStyle.Render("  "+m.agent.ProviderName()+" · "+m.agent.Model)
		// Durante a configuração, a área do histórico mostra o seletor ou o campo da chave.
		body := m.viewport.View()
		if m.mode != modeChat {
			body = lipgloss.NewStyle().Height(m.viewport.Height()).MaxHeight(m.viewport.Height()).
				Render(m.setupView(m.viewport.Height()))
		}

		var status string
		switch {
		case m.mode == modeProvider || m.mode == modeModel:
			status = dimStyle.Render("digite para filtrar · ↑/↓ escolhem · Enter confirma · Esc cancela")
		case m.mode != modeChat:
			status = dimStyle.Render("Esc cancela")
		case m.pending != nil:
			status = permStyle.Render(fmt.Sprintf("Permitir %s: %s ? [s/n]",
				m.pending.Name, truncate(m.pending.Preview, m.width-30)))
		case m.busy():
			doing := " pensando…"
			if m.ingest != nil {
				doing = " indexando…"
			}
			status = m.spinner.View() + dimStyle.Render(doing+" (esc para interromper)")
		default:
			status = dimStyle.Render("/help para comandos · PgUp/PgDn rolam · ctrl+c sai")
		}
		content = lipgloss.JoinVertical(lipgloss.Left,
			header,
			body,
			status,
			inputBorder.Render(m.input.View()),
		)
	}

	v := tea.NewView(content)
	v.AltScreen = true // ocupa a tela inteira, como o vim ou o Claude Code
	return v
}
