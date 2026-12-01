package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// option é um item do seletor: o texto exibido e o valor devolvido ao escolher.
type option struct {
	label string
	value string
}

// picker é um seletor de lista com filtro por digitação.
//
// É um componente próprio, no mesmo estilo dos componentes do Bubbles:
// guarda o próprio estado, tem um update que reage às teclas e um view que o desenha.
// As listas de modelos podem ter centenas de itens (a NVIDIA tem mais de 100),
// por isso o filtro: digite parte do nome e a lista encolhe.
type picker struct {
	title       string
	options     []option
	filtered    []option
	filter      string
	cursor      int
	allowCustom bool // Enter com o filtro digitado vale mesmo sem item correspondente
}

func newPicker(title string, options []option, allowCustom bool) picker {
	p := picker{title: title, options: options, allowCustom: allowCustom}
	p.applyFilter()
	return p
}

// applyFilter recalcula a lista visível a partir do texto do filtro.
func (p *picker) applyFilter() {
	p.filtered = p.filtered[:0]
	needle := strings.ToLower(p.filter)
	for _, o := range p.options {
		if strings.Contains(strings.ToLower(o.label), needle) {
			p.filtered = append(p.filtered, o)
		}
	}
	p.cursor = min(p.cursor, max(len(p.filtered)-1, 0))
}

// update trata uma tecla. Devolve o valor escolhido e chosen=true quando o usuário
// aperta Enter numa opção válida.
func (p picker) update(msg tea.KeyPressMsg) (_ picker, value string, chosen bool) {
	switch msg.String() {
	case "up", "ctrl+p":
		p.cursor = max(p.cursor-1, 0)
	case "down", "ctrl+n":
		p.cursor = min(p.cursor+1, max(len(p.filtered)-1, 0))
	case "enter":
		if len(p.filtered) > 0 {
			return p, p.filtered[p.cursor].value, true
		}
		if p.allowCustom && strings.TrimSpace(p.filter) != "" {
			return p, strings.TrimSpace(p.filter), true
		}
	case "backspace":
		if r := []rune(p.filter); len(r) > 0 {
			p.filter = string(r[:len(r)-1])
			p.applyFilter()
		}
	default:
		// Key().Text só vem preenchido para teclas que produzem texto (letras, números...).
		if text := msg.Key().Text; text != "" {
			p.filter += text
			p.applyFilter()
		}
	}
	return p, "", false
}

// view desenha o seletor ocupando no máximo height linhas.
func (p picker) view(height int) string {
	var b strings.Builder
	b.WriteString(headerStyle.Render(p.title) + "\n")
	b.WriteString(dimStyle.Render("filtro: ") + p.filter + "▏\n\n")

	visible := max(height-4, 1)
	// Janela deslizante: mantém o cursor sempre visível em listas longas.
	start := max(0, min(p.cursor-visible/2, len(p.filtered)-visible))
	end := min(start+visible, len(p.filtered))

	for i := start; i < end; i++ {
		if i == p.cursor {
			b.WriteString(toolStyle.Render("❯ "+p.filtered[i].label) + "\n")
		} else {
			b.WriteString("  " + p.filtered[i].label + "\n")
		}
	}

	switch {
	case len(p.filtered) == 0 && p.allowCustom && p.filter != "":
		b.WriteString(dimStyle.Render(fmt.Sprintf("  nenhum item na lista; Enter usa %q", p.filter)) + "\n")
	case len(p.filtered) == 0:
		b.WriteString(dimStyle.Render("  nenhum item encontrado") + "\n")
	case len(p.filtered) > visible:
		b.WriteString(dimStyle.Render(fmt.Sprintf("  %d de %d", end-start, len(p.filtered))) + "\n")
	}
	return b.String()
}
