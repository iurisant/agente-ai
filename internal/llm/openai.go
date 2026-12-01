package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
)

// OpenAICompat implementa Provider para qualquer API compatível com a Chat Completions
// da OpenAI. Serve para a própria OpenAI e para os vários provedores que copiaram
// o formato (Google, DeepSeek, Grok, Mistral...): só mudam a URL e a chave.
type OpenAICompat struct {
	name   string
	client openai.Client
}

// NewOpenAICompat cria um provedor que fala com baseURL usando apiKey.
func NewOpenAICompat(name, baseURL, apiKey string) *OpenAICompat {
	return &OpenAICompat{
		name: name,
		// URL e chave são sempre passadas explicitamente. Sem isso o SDK leria
		// OPENAI_API_KEY e OPENAI_BASE_URL do ambiente, e poderíamos acabar mandando
		// a chave da OpenAI para outro provedor.
		client: openai.NewClient(
			option.WithBaseURL(baseURL),
			option.WithAPIKey(apiKey),
		),
	}
}

func (p *OpenAICompat) Name() string { return p.name }

// ListModels consulta o endpoint /models do provedor e devolve os IDs em ordem alfabética.
func (p *OpenAICompat) ListModels(ctx context.Context) ([]string, error) {
	var ids []string
	iter := p.client.Models.ListAutoPaging(ctx)
	for iter.Next() {
		// O Gemini devolve "models/gemini-..."; o prefixo não é usado nas chamadas.
		ids = append(ids, strings.TrimPrefix(iter.Current().ID, "models/"))
	}
	if err := iter.Err(); err != nil {
		return nil, err
	}
	sort.Strings(ids)
	return ids, nil
}

func (p *OpenAICompat) Stream(ctx context.Context, req Request, onText func(string)) (Response, error) {
	params := openai.ChatCompletionNewParams{
		Model:    shared.ChatModel(req.Model),
		Messages: toOpenAIMessages(req.System, req.Messages),
	}
	if len(req.Tools) > 0 {
		params.Tools = toOpenAITools(req.Tools)
	}

	stream := p.client.Chat.Completions.NewStreaming(ctx, params)
	// O Accumulator junta os pedaços (chunks) na resposta completa, inclusive os
	// argumentos das ferramentas, que também chegam picados.
	acc := openai.ChatCompletionAccumulator{}
	for stream.Next() {
		chunk := stream.Current()
		acc.AddChunk(chunk)
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			onText(chunk.Choices[0].Delta.Content)
		}
	}
	if err := stream.Err(); err != nil {
		return Response{}, err
	}
	if len(acc.Choices) == 0 {
		return Response{}, errors.New("o provedor devolveu uma resposta vazia")
	}

	choice := acc.Choices[0]
	out := Message{Role: RoleAssistant, Text: choice.Message.Content}
	for i, tc := range choice.Message.ToolCalls {
		args := tc.Function.Arguments
		if args == "" {
			args = "{}" // alguns provedores mandam vazio quando a ferramenta não tem parâmetros
		}
		id := tc.ID
		if id == "" {
			// Nem todo provedor gera IDs, mas o resultado precisa apontar para a chamada.
			id = fmt.Sprintf("call_%d", i)
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:    id,
			Name:  tc.Function.Name,
			Input: json.RawMessage(args),
		})
	}

	stop := StopEndTurn
	switch {
	// Alguns provedores devolvem "stop" mesmo pedindo ferramentas,
	// então a presença de tool calls é o sinal mais confiável.
	case len(out.ToolCalls) > 0 || choice.FinishReason == "tool_calls":
		stop = StopToolUse
	case choice.FinishReason == "length":
		stop = StopMaxTokens
	case choice.FinishReason == "content_filter":
		stop = StopRefusal
	}
	return Response{Message: out, Stop: stop}, nil
}

// toOpenAIMessages converte o histórico neutro para o formato Chat Completions.
// Diferenças em relação à Anthropic:
//   - o system prompt é a primeira mensagem da lista, não um campo separado;
//   - cada resultado de ferramenta é uma mensagem própria, com role "tool".
func toOpenAIMessages(system string, msgs []Message) []openai.ChatCompletionMessageParamUnion {
	out := []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(system)}
	for _, m := range msgs {
		switch m.Role {
		case RoleUser:
			for _, r := range m.ToolResults {
				content := r.Content
				if r.IsError {
					// Não existe campo "is_error" aqui; avisamos o modelo no próprio texto.
					content = "ERRO: " + content
				}
				out = append(out, openai.ToolMessage(content, r.CallID))
			}
			if m.Text != "" {
				out = append(out, openai.UserMessage(m.Text))
			}
		case RoleAssistant:
			asst := openai.ChatCompletionAssistantMessageParam{}
			if m.Text != "" {
				asst.Content.OfString = openai.String(m.Text)
			}
			for _, c := range m.ToolCalls {
				asst.ToolCalls = append(asst.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{
					OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
						ID: c.ID,
						Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
							Name:      c.Name,
							Arguments: string(c.Input),
						},
					},
				})
			}
			out = append(out, openai.ChatCompletionMessageParamUnion{OfAssistant: &asst})
		}
	}
	return out
}

// toOpenAITools converte as ferramentas para o formato "function" da OpenAI.
func toOpenAITools(specs []ToolSpec) []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(specs))
	for _, s := range specs {
		out = append(out, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        s.Name,
			Description: openai.String(s.Description),
			Parameters: shared.FunctionParameters{
				"type":       "object",
				"properties": s.Properties,
				"required":   s.Required,
			},
		}))
	}
	return out
}
