// Package agent conversa com o Claude e guarda o histórico da conversa.
package agent

import (
	"context"
	"errors"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

const systemPrompt = `Você é um assistente de programação que roda no terminal do usuário.
Responda em português, de forma direta.`

// Event é tudo o que o agente comunica para a interface enquanto trabalha.
// É uma interface "fechada": só os tipos deste pacote a implementam.
type Event interface{ isEvent() }

// TextDelta é um pedaço da resposta, entregue assim que chega da API.
type TextDelta struct{ Text string }

// Done avisa que o turno acabou. Err é nil quando deu tudo certo.
type Done struct{ Err error }

func (TextDelta) isEvent() {}
func (Done) isEvent()      {}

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

// Run envia a mensagem do usuário e transmite a resposta pelo canal out,
// pedaço por pedaço. Sempre termina com um evento Done e fecha o canal.
//
// Foi feito para rodar numa goroutine própria: go agent.Run(ctx, texto, canal)
func (a *Agent) Run(ctx context.Context, prompt string, out chan<- Event) {
	defer close(out) // avisa quem está lendo que não vem mais nada

	checkpoint := len(a.messages)
	a.messages = append(a.messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt)))

	err := a.stream(ctx, out)
	if err != nil {
		// Volta o histórico ao estado anterior para não deixar a conversa pela metade.
		a.messages = a.messages[:checkpoint]
	}
	out <- Done{Err: err}
}

func (a *Agent) stream(ctx context.Context, out chan<- Event) error {
	stream := a.client.Beta.Messages.NewStreaming(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(a.Model),
		MaxTokens: 64000, // com streaming não há risco de timeout HTTP, então damos folga
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Messages:  a.messages,
		// Se o modelo recusar o pedido por política de segurança, a própria API
		// refaz a chamada num modelo de fallback, dentro da mesma requisição.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})

	// A API manda uma sequência de eventos (início da mensagem, início de bloco,
	// deltas de texto, fim de bloco...). Fazemos duas coisas com cada um:
	//   1. Accumulate monta a mensagem completa, para guardar no histórico.
	//   2. Se for um delta de texto, repassamos na hora para a interface.
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return err
		}
		if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok {
				out <- TextDelta{Text: text.Text}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return err
	}

	a.messages = append(a.messages, msg.ToParam())

	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return errors.New("o modelo recusou este pedido")
	}
	return nil
}
