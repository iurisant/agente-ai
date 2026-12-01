package rag

import (
	"context"
	"errors"
	"fmt"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

// InputType diz para que serve o texto. Alguns modelos (como os da NVIDIA) geram
// vetores diferentes para documentos e para perguntas, o que melhora a busca.
type InputType string

const (
	Passage InputType = "passage" // trecho de documento, na indexação
	Query   InputType = "query"   // pergunta do usuário, na busca
)

// Embedder transforma textos em vetores.
type Embedder interface {
	Embed(ctx context.Context, texts []string, kind InputType) ([][]float32, error)
}

// DefaultEmbeddingModels sugere um modelo de embedding por provedor.
// A Anthropic não aparece porque não oferece API de embeddings.
var DefaultEmbeddingModels = map[string]string{
	"nvidia":  "nvidia/llama-nemotron-embed-1b-v2", // multilíngue, grátis no plano de desenvolvedor
	"ollama":  "nomic-embed-text",                  // local: rode `ollama pull nomic-embed-text`
	"openai":  "text-embedding-3-small",
	"google":  "gemini-embedding-001",
	"mistral": "mistral-embed",
}

// OpenAIEmbedder usa o endpoint /embeddings das APIs compatíveis com a OpenAI.
type OpenAIEmbedder struct {
	client openai.Client
	model  string
	nvidia bool
}

// NewOpenAIEmbedder cria um embedder. nvidia liga os parâmetros extras que a API
// da NVIDIA exige.
func NewOpenAIEmbedder(baseURL, apiKey, model string, nvidia bool) *OpenAIEmbedder {
	return &OpenAIEmbedder{
		client: openai.NewClient(option.WithBaseURL(baseURL), option.WithAPIKey(apiKey)),
		model:  model,
		nvidia: nvidia,
	}
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string, kind InputType) ([][]float32, error) {
	var opts []option.RequestOption
	if e.nvidia {
		// Campos que não existem na API da OpenAI: WithJSONSet os adiciona ao corpo da requisição.
		opts = append(opts,
			option.WithJSONSet("input_type", string(kind)), // obrigatório nos modelos "embedqa"
			option.WithJSONSet("truncate", "END"),          // corta textos longos em vez de dar erro
		)
	}

	resp, err := e.client.Embeddings.New(ctx, openai.EmbeddingNewParams{
		Model: openai.EmbeddingModel(e.model),
		Input: openai.EmbeddingNewParamsInputUnion{OfArrayOfStrings: texts},
	}, opts...)
	if err != nil {
		// errors.As procura, dentro do erro, um erro do tipo da API com o código HTTP.
		var apiErr *openai.Error
		if errors.As(err, &apiErr) {
			switch apiErr.StatusCode {
			case 404, 410: // 410 Gone = existia, mas foi removido
				return nil, fmt.Errorf("o modelo de embedding %q não está disponível no provedor (HTTP %d): escolha outro com /embed <provedor> <modelo>", e.model, apiErr.StatusCode)
			case 401, 403:
				return nil, fmt.Errorf("chave recusada pelo provedor de embeddings (HTTP %d): confira com /key", apiErr.StatusCode)
			}
		}
		return nil, err
	}
	if len(resp.Data) != len(texts) {
		return nil, fmt.Errorf("pedi %d embeddings e recebi %d", len(texts), len(resp.Data))
	}

	// A API devolve float64, mas o pgvector guarda float32 (ou menos): convertemos.
	// Index garante a ordem certa mesmo se a resposta vier embaralhada.
	out := make([][]float32, len(texts))
	for _, d := range resp.Data {
		vec := make([]float32, len(d.Embedding))
		for i, v := range d.Embedding {
			vec[i] = float32(v)
		}
		out[d.Index] = vec
	}
	return out, nil
}
