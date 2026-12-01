package llm

import (
	"fmt"
	"strings"
)

// ProviderInfo descreve um provedor disponível.
type ProviderInfo struct {
	ID      string // identificador usado na configuração (ex.: "openai")
	Name    string // nome para exibição
	BaseURL string // URL da API compatível com OpenAI (vazio para a Anthropic, que usa o SDK próprio)
	KeyEnv  string // variável de ambiente com a chave (vazio se não precisa de chave)
}

// NeedsKey diz se o provedor exige chave de API.
func (p ProviderInfo) NeedsKey() bool { return p.KeyEnv != "" }

// Providers é o registro de todos os provedores suportados.
// Para adicionar um provedor compatível com OpenAI, basta uma linha nova aqui.
var Providers = []ProviderInfo{
	{ID: "anthropic", Name: "Anthropic", KeyEnv: "ANTHROPIC_API_KEY"},
	{ID: "openai", Name: "OpenAI", BaseURL: "https://api.openai.com/v1", KeyEnv: "OPENAI_API_KEY"},
	{ID: "google", Name: "Google Gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai/", KeyEnv: "GEMINI_API_KEY"},
	{ID: "nvidia", Name: "NVIDIA", BaseURL: "https://integrate.api.nvidia.com/v1", KeyEnv: "NVIDIA_API_KEY"},
	{ID: "kimi", Name: "Kimi (Moonshot)", BaseURL: "https://api.moonshot.ai/v1", KeyEnv: "MOONSHOT_API_KEY"},
	{ID: "deepseek", Name: "DeepSeek", BaseURL: "https://api.deepseek.com/v1", KeyEnv: "DEEPSEEK_API_KEY"},
	{ID: "llama", Name: "Llama (Meta API)", BaseURL: "https://api.llama.com/compat/v1/", KeyEnv: "LLAMA_API_KEY"},
	{ID: "ollama", Name: "Llama local (Ollama)", BaseURL: "http://localhost:11434/v1"},
	{ID: "grok", Name: "Grok (xAI)", BaseURL: "https://api.x.ai/v1", KeyEnv: "XAI_API_KEY"},
	{ID: "mistral", Name: "Mistral", BaseURL: "https://api.mistral.ai/v1", KeyEnv: "MISTRAL_API_KEY"},
}

// Lookup encontra um provedor pelo ID.
func Lookup(id string) (ProviderInfo, bool) {
	for _, p := range Providers {
		if p.ID == strings.ToLower(id) {
			return p, true
		}
	}
	return ProviderInfo{}, false
}

// IDs lista os IDs de todos os provedores, para mensagens de ajuda.
func IDs() string {
	ids := make([]string, len(Providers))
	for i, p := range Providers {
		ids[i] = p.ID
	}
	return strings.Join(ids, ", ")
}

// Connect cria o Provider correspondente usando a chave informada.
func Connect(info ProviderInfo, key string) (Provider, error) {
	if info.ID == "anthropic" {
		// Com a chave vazia, o SDK da Anthropic ainda tenta outras credenciais do
		// ambiente, então não exigimos a chave aqui.
		return NewAnthropic(key), nil
	}
	if info.NeedsKey() && key == "" {
		return nil, fmt.Errorf("falta a chave do %s: use /key ou defina %s", info.Name, info.KeyEnv)
	}
	if key == "" {
		key = "sem-chave" // o Ollama ignora a chave, mas o SDK exige uma
	}
	return NewOpenAICompat(info.Name, info.BaseURL, key), nil
}
