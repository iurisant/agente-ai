// Package llm define uma interface comum para provedores de modelos de linguagem.
//
// Cada provedor (Anthropic, OpenAI, Google...) tem seu próprio formato de API.
// O agente não conhece nenhum deles: ele fala só com os tipos deste pacote, e cada
// implementação de Provider traduz de/para o formato do seu provedor.
package llm

import (
	"context"
	"encoding/json"
)

// Role é o autor de uma mensagem.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// ToolCall é um pedido do modelo para executar uma ferramenta.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// ToolResult é a resposta que devolvemos ao modelo depois de executar uma ferramenta.
type ToolResult struct {
	CallID  string
	Content string
	IsError bool
}

// Message é uma mensagem no formato neutro, independente de provedor.
type Message struct {
	Role        Role
	Text        string
	ToolCalls   []ToolCall   // só em mensagens do assistente
	ToolResults []ToolResult // só em mensagens do usuário

	// Native guarda a mensagem original no formato do provedor que a gerou.
	// Alguns provedores devolvem dados que o formato neutro não representa
	// (a Anthropic, por exemplo, devolve blocos de raciocínio que precisam voltar
	// intactos na próxima chamada). O mesmo provedor reaproveita Native; os outros
	// o ignoram e usam os campos neutros.
	Native any
}

// ToolSpec descreve uma ferramenta para o modelo.
type ToolSpec struct {
	Name        string
	Description string
	Properties  map[string]any // propriedades do JSON Schema do input
	Required    []string
}

// Request é tudo que o provedor precisa para uma chamada.
type Request struct {
	Model    string
	System   string
	Messages []Message
	Tools    []ToolSpec
}

// StopReason diz por que o modelo parou de gerar.
type StopReason int

const (
	StopEndTurn   StopReason = iota // terminou a resposta
	StopToolUse                     // quer executar ferramentas
	StopMaxTokens                   // atingiu o limite de tokens
	StopRefusal                     // recusou o pedido
)

// Response é o resultado de uma chamada.
type Response struct {
	Message Message
	Stop    StopReason
}

// Provider é implementado por cada provedor de modelos.
type Provider interface {
	// Name devolve o nome do provedor para exibição (ex.: "Anthropic").
	Name() string

	// Stream faz uma chamada em streaming. Cada pedaço de texto é entregue a onText
	// assim que chega; no fim, devolve a mensagem completa.
	Stream(ctx context.Context, req Request, onText func(string)) (Response, error)

	// ListModels devolve os IDs dos modelos disponíveis para a chave em uso.
	ListModels(ctx context.Context) ([]string, error)
}
