package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"agente-ai/internal/agent"
	"agente-ai/internal/config"
	"agente-ai/internal/llm"
)

// fakeProvider é um provedor de mentira, para testar sem chamar nenhuma API.
type fakeProvider struct{}

func (fakeProvider) Name() string { return "Fake" }
func (fakeProvider) Stream(context.Context, llm.Request, func(string)) (llm.Response, error) {
	return llm.Response{}, nil
}
func (fakeProvider) ListModels(context.Context) ([]string, error) { return nil, nil }

// typeText simula a digitação de um texto, tecla por tecla.
func typeText(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	return m
}

func press(m Model, code rune) Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: code})
	return next.(Model)
}

// Simula o fluxo completo do /model na primeira execução:
// escolher o provedor → digitar a chave → escolher o modelo.
func TestSetupFlow(t *testing.T) {
	t.Setenv("NVIDIA_API_KEY", "") // garante que a chave não venha do ambiente
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}

	m := New(agent.New(nil, "", t.TempDir()), cfg)
	m.resize(100, 30)
	if m.mode != modeProvider {
		t.Fatalf("sem provedor configurado, deveria abrir o seletor; mode = %v", m.mode)
	}

	// Filtra por "nvi" e confirma: como não há chave, deve pedir a chave.
	m = typeText(t, m, "nvi")
	if len(m.picker.filtered) != 1 {
		t.Fatalf("filtro deveria deixar só a NVIDIA, sobrou %v", m.picker.filtered)
	}
	m = press(m, tea.KeyEnter)
	if m.mode != modeKey {
		t.Fatalf("deveria pedir a chave; mode = %v", m.mode)
	}

	// Digita a chave e confirma: salva e começa a buscar os modelos.
	m = typeText(t, m, "nvapi-teste")
	m = press(m, tea.KeyEnter)
	if m.mode != modeLoading {
		t.Fatalf("deveria buscar os modelos; mode = %v", m.mode)
	}
	if cfg.Keys["nvidia"] != "nvapi-teste" {
		t.Errorf("chave não foi salva: %v", cfg.Keys)
	}

	// Simula a resposta da API com a lista de modelos e escolhe um pelo filtro.
	next, _ := m.Update(modelsMsg{provider: fakeProvider{}, models: []string{"meta/llama-a", "meta/llama-b"}})
	m = next.(Model)
	m = typeText(t, m, "-b")
	m = press(m, tea.KeyEnter)

	if m.mode != modeChat || !m.agent.Ready() || m.agent.Model != "meta/llama-b" {
		t.Fatalf("configuração não aplicada: mode=%v pronto=%v modelo=%q", m.mode, m.agent.Ready(), m.agent.Model)
	}

	// A escolha precisa sobreviver a um reinício do app.
	saved, err := config.Load(cfg.Path())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Provider != "nvidia" || saved.Model != "meta/llama-b" || saved.Keys["nvidia"] != "nvapi-teste" {
		t.Errorf("arquivo salvo incorreto: %+v", saved)
	}
}

// Colar a chave precisa ir para o campo da chave, não para o chat.
func TestPasteKey(t *testing.T) {
	t.Setenv("NVIDIA_API_KEY", "")
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := New(agent.New(nil, "", t.TempDir()), cfg)
	m.resize(100, 30)

	// Colar também funciona no filtro do seletor.
	next, _ := m.Update(tea.PasteMsg{Content: "nvidia"})
	m = next.(Model)
	m = press(m, tea.KeyEnter)
	if m.mode != modeKey {
		t.Fatalf("deveria pedir a chave; mode = %v", m.mode)
	}

	// A chave colada vem com quebra de linha no fim, como acontece ao copiar de sites.
	next, _ = m.Update(tea.PasteMsg{Content: "nvapi-colada\n"})
	m = next.(Model)
	if m.input.Value() != "" {
		t.Errorf("a chave vazou para o campo do chat: %q", m.input.Value())
	}
	m = press(m, tea.KeyEnter)
	if cfg.Keys["nvidia"] != "nvapi-colada" {
		t.Errorf("chave salva = %q, esperado %q", cfg.Keys["nvidia"], "nvapi-colada")
	}
}

// /embed abre o seletor, mostra só provedores com embeddings e salva o modelo escolhido.
func TestEmbedFlow(t *testing.T) {
	t.Setenv("NVIDIA_API_KEY", "")
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Keys["nvidia"] = "nvapi-teste"
	m := New(agent.New(fakeProvider{}, "modelo", t.TempDir()), cfg)
	m.resize(100, 30)

	m.input.SetValue("/embed")
	m = press(m, tea.KeyEnter)
	if m.mode != modeProvider {
		t.Fatalf("/embed deveria abrir o seletor; mode = %v", m.mode)
	}
	for _, o := range m.picker.options {
		if o.value == "anthropic" {
			t.Error("a Anthropic não tem embeddings e não deveria aparecer")
		}
	}

	// Já há chave da NVIDIA: vai direto buscar os modelos.
	m = typeText(t, m, "nvidia")
	m = press(m, tea.KeyEnter)
	if m.mode != modeLoading {
		t.Fatalf("deveria buscar os modelos; mode = %v", m.mode)
	}

	// A lista do provedor mistura modelos de conversa e de embedding.
	next, _ := m.Update(modelsMsg{provider: fakeProvider{}, models: []string{
		"meta/llama-3.3-70b-instruct", "nvidia/outro-embed-v1", "nvidia/llama-nemotron-embed-1b-v2",
	}})
	m = next.(Model)
	var values []string
	for _, o := range m.picker.filtered {
		values = append(values, o.value)
	}
	if strings.Join(values, ",") != "nvidia/llama-nemotron-embed-1b-v2,nvidia/outro-embed-v1" {
		t.Errorf("deveria listar só embeddings, com o recomendado primeiro: %v", values)
	}

	m = press(m, tea.KeyDown) // escolhe o segundo
	m = press(m, tea.KeyEnter)
	if cfg.Embedding.Provider != "nvidia" || cfg.Embedding.Model != "nvidia/outro-embed-v1" {
		t.Errorf("embedding salvo incorreto: %+v", cfg.Embedding)
	}
	if m.agent.Model != "modelo" {
		t.Errorf("escolher o embedding não deveria trocar o modelo de conversa: %q", m.agent.Model)
	}
}

// A senha do banco nunca deve aparecer na tela.
func TestMaskURL(t *testing.T) {
	got := maskURL("postgres://postgres:segredo@localhost:5432/agente_ai")
	if got != "postgres://postgres:****@localhost:5432/agente_ai" {
		t.Errorf("maskURL = %q", got)
	}
}

// Quando a lista não vem, o usuário ainda pode digitar o nome do modelo.
func TestPickerCustomValue(t *testing.T) {
	p := newPicker("modelos", nil, true)
	for _, r := range "meu-modelo" {
		p, _, _ = p.update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, value, chosen := p.update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !chosen || value != "meu-modelo" {
		t.Errorf("esperava escolher o texto digitado, veio %q (chosen=%v)", value, chosen)
	}
}
