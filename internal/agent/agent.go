// Package agent conversa com o Claude e guarda o histórico da conversa.
package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const systemPrompt = `Você é um assistente de programação que roda no terminal do usuário.
Responda em português, de forma direta.`

// Agent mantém o cliente da API e o histórico da conversa.
type Agent struct {
	Model string

	client   anthropic.Client
	messages []anthropic.BetaMessageParam
}

// New cria um agente. O cliente lê a chave da variável de ambiente ANTHROPIC_API_KEY.
func New(model string) *Agent {
	return &Agent{
		Model:  model,
		client: anthropic.NewClient(),
	}
}

// Send envia uma mensagem do usuário e devolve a resposta em texto.
//
// A API não guarda estado: a cada chamada mandamos o histórico inteiro.
// Por isso o Agent acumula as mensagens em a.messages.
func (a *Agent) Send(ctx context.Context, prompt string) (string, error) {
	a.messages = append(a.messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt)))

	resp, err := a.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(a.Model),
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Messages:  a.messages,
		// Se o modelo recusar o pedido por política de segurança, a própria API
		// refaz a chamada num modelo de fallback, dentro da mesma requisição.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})
	if err != nil {
		// Desfaz a mensagem do usuário para o histórico não ficar com
		// duas mensagens de usuário seguidas na próxima tentativa.
		a.messages = a.messages[:len(a.messages)-1]
		return "", err
	}

	// A resposta do modelo também entra no histórico.
	a.messages = append(a.messages, resp.ToParam())

	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("o modelo recusou este pedido")
	}

	// A resposta vem como uma lista de blocos (texto, raciocínio, uso de ferramenta...).
	// Por enquanto só nos interessam os blocos de texto.
	var b strings.Builder
	for _, block := range resp.Content {
		if text, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(text.Text)
		}
	}
	return b.String(), nil
}
