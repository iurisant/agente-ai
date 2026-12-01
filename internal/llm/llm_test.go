package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProvidersRegistry(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Providers {
		if seen[p.ID] {
			t.Errorf("ID duplicado: %s", p.ID)
		}
		seen[p.ID] = true

		if p.ID != "anthropic" && !strings.HasPrefix(p.BaseURL, "http") {
			t.Errorf("%s: BaseURL inválida %q", p.ID, p.BaseURL)
		}
	}
	for _, id := range []string{"anthropic", "openai", "google", "nvidia", "kimi", "deepseek", "llama", "ollama", "grok", "mistral"} {
		if _, ok := Lookup(id); !ok {
			t.Errorf("provedor %q não registrado", id)
		}
	}
}

func TestConnectRequiresKey(t *testing.T) {
	info, _ := Lookup("deepseek")
	t.Setenv(info.KeyEnv, "") // t.Setenv restaura o valor original no fim do teste
	if _, err := Connect(info); err == nil {
		t.Error("esperava erro sem a chave")
	}

	t.Setenv(info.KeyEnv, "chave-de-teste")
	if p, err := Connect(info); err != nil || p.Name() != "DeepSeek" {
		t.Errorf("Connect = %v, %v", p, err)
	}

	ollama, _ := Lookup("ollama")
	if _, err := Connect(ollama); err != nil {
		t.Errorf("Ollama não deveria exigir chave: %v", err)
	}
}

// Confere a tradução do histórico neutro para o formato da OpenAI.
func TestToOpenAIMessages(t *testing.T) {
	history := []Message{
		{Role: RoleUser, Text: "leia o go.mod"},
		{Role: RoleAssistant, Text: "Vou ler.", ToolCalls: []ToolCall{
			{ID: "call_1", Name: "read_file", Input: json.RawMessage(`{"path":"go.mod"}`)},
		}},
		{Role: RoleUser, ToolResults: []ToolResult{
			{CallID: "call_1", Content: "não encontrado", IsError: true},
		}},
	}

	msgs := toOpenAIMessages("seja útil", history)
	raw, err := json.Marshal(msgs)
	if err != nil {
		t.Fatal(err)
	}

	var got []map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	wantRoles := []string{"system", "user", "assistant", "tool"}
	if len(got) != len(wantRoles) {
		t.Fatalf("esperava %d mensagens, veio %d: %s", len(wantRoles), len(got), raw)
	}
	for i, role := range wantRoles {
		if got[i]["role"] != role {
			t.Errorf("mensagem %d: role = %v, esperado %s", i, got[i]["role"], role)
		}
	}
	if got[3]["tool_call_id"] != "call_1" || !strings.HasPrefix(got[3]["content"].(string), "ERRO:") {
		t.Errorf("resultado da ferramenta incorreto: %v", got[3])
	}
}
