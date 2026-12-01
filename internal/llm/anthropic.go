package llm

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fallbackModels são os modelos que aceitam o fallback de recusa no servidor.
var fallbackModels = map[string]bool{
	"claude-fable-5-2":  true,
	"claude-fable-5-1":  true,
	"claude-opus-5-5":   true,
	"claude-opus-5":     true,
	"claude-sonnet-5-5": true,
}

// Anthropic implementa Provider usando o SDK oficial da Anthropic.
type Anthropic struct {
	client anthropic.Client
}

// NewAnthropic cria o provedor. Com apiKey vazia, o SDK lê ANTHROPIC_API_KEY do ambiente.
func NewAnthropic(apiKey string) *Anthropic {
	var opts []option.RequestOption
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	return &Anthropic{client: anthropic.NewClient(opts...)}
}

func (p *Anthropic) Name() string { return "Anthropic" }

// ListModels consulta a API de modelos. A Anthropic já devolve os mais recentes primeiro.
func (p *Anthropic) ListModels(ctx context.Context) ([]string, error) {
	var ids []string
	// O AutoPager busca as próximas páginas sozinho enquanto iteramos.
	iter := p.client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for iter.Next() {
		ids = append(ids, iter.Current().ID)
	}
	return ids, iter.Err()
}

func (p *Anthropic) Stream(ctx context.Context, req Request, onText func(string)) (Response, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(req.Model),
		MaxTokens: 64000, // com streaming não há risco de timeout HTTP, então damos folga
		System:    []anthropic.BetaTextBlockParam{{Text: req.System}},
		Messages:  toAnthropicMessages(req.Messages),
		Tools:     toAnthropicTools(req.Tools),
	}
	if fallbackModels[req.Model] {
		// Se o modelo recusar o pedido por política de segurança, a própria API
		// refaz a chamada num modelo de fallback, dentro da mesma requisição.
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}

	stream := p.client.Beta.Messages.NewStreaming(ctx, params)
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return Response{}, err
		}
		if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok {
				onText(text.Text)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return Response{}, err
	}

	// Converte a resposta para o formato neutro, guardando a original em Native.
	out := Message{Role: RoleAssistant, Native: msg.ToParam()}
	var text strings.Builder
	for _, block := range msg.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			text.WriteString(b.Text)
		case anthropic.BetaToolUseBlock:
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:    b.ID,
				Name:  b.Name,
				Input: json.RawMessage(b.JSON.Input.Raw()),
			})
		}
	}
	out.Text = text.String()

	stop := StopEndTurn
	switch msg.StopReason {
	case anthropic.BetaStopReasonToolUse:
		stop = StopToolUse
	case anthropic.BetaStopReasonMaxTokens:
		stop = StopMaxTokens
	case anthropic.BetaStopReasonRefusal:
		stop = StopRefusal
	}
	return Response{Message: out, Stop: stop}, nil
}

// toAnthropicMessages converte o histórico neutro para o formato da Anthropic.
func toAnthropicMessages(msgs []Message) []anthropic.BetaMessageParam {
	out := make([]anthropic.BetaMessageParam, 0, len(msgs))
	for _, m := range msgs {
		// Mensagem gerada pela própria Anthropic: reaproveita a original, sem perdas.
		if native, ok := m.Native.(anthropic.BetaMessageParam); ok {
			out = append(out, native)
			continue
		}

		var blocks []anthropic.BetaContentBlockParamUnion
		for _, r := range m.ToolResults {
			blocks = append(blocks, anthropic.NewBetaToolResultBlock(r.CallID, r.Content, r.IsError))
		}
		if m.Text != "" {
			blocks = append(blocks, anthropic.NewBetaTextBlock(m.Text))
		}
		for _, c := range m.ToolCalls {
			var input any
			_ = json.Unmarshal(c.Input, &input)
			blocks = append(blocks, anthropic.NewBetaToolUseBlock(c.ID, input, c.Name))
		}

		if m.Role == RoleAssistant {
			out = append(out, anthropic.BetaMessageParam{
				OfAssistant: &anthropic.BetaAssistantMessageParam{Content: blocks},
			})
		} else {
			out = append(out, anthropic.NewBetaUserMessage(blocks...))
		}
	}
	return out
}

// toAnthropicTools converte as ferramentas para o formato da Anthropic.
func toAnthropicTools(specs []ToolSpec) []anthropic.BetaToolUnionParam {
	out := make([]anthropic.BetaToolUnionParam, 0, len(specs))
	for _, s := range specs {
		out = append(out, anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name:        s.Name,
			Description: anthropic.String(s.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{
				Properties: s.Properties,
				Required:   s.Required,
			},
			// O input da ferramenta chega em streaming, sem a API esperar o JSON completo.
			// Em troca, a API deixa de validá-lo: quem valida é tools.decode.
			EagerInputStreaming: anthropic.Bool(true),
		}})
	}
	return out
}
