// Package kb (knowledge base) junta as peças da base de conhecimento:
// a configuração do usuário, o provedor de embeddings e o banco com pgvector.
//
// O pacote rag sabe guardar e buscar trechos, mas não sabe de onde vêm a chave,
// o modelo ou a URL do banco. A TUI sabe da configuração, mas não deveria conhecer
// SQL. Este pacote fica no meio e é usado pelos dois lados: pelo /ingest e pela
// ferramenta search_docs do agente.
package kb

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"agente-ai/internal/config"
	"agente-ai/internal/llm"
	"agente-ai/internal/rag"
)

// Embedder monta o gerador de embeddings a partir da configuração.
// Sem nada configurado, usa a NVIDIA se houver chave, senão o Ollama local.
// Devolve também um rótulo para exibição ("NVIDIA · modelo").
func Embedder(cfg *config.Config) (rag.Embedder, string, error) {
	providerID := cfg.Embedding.Provider
	if providerID == "" {
		providerID = "ollama"
		if cfg.Key("nvidia", "NVIDIA_API_KEY") != "" {
			providerID = "nvidia"
		}
	}
	info, ok := llm.Lookup(providerID)
	if !ok || info.BaseURL == "" {
		return nil, "", fmt.Errorf("%s não oferece API de embeddings compatível; escolha outro com /embed", providerID)
	}

	model := cfg.Embedding.Model
	if model == "" {
		model = rag.DefaultEmbeddingModels[providerID]
	}
	if model == "" {
		return nil, "", fmt.Errorf("escolha o modelo de embedding com /embed")
	}

	key := cfg.Key(info.ID, info.KeyEnv)
	if info.NeedsKey() && key == "" {
		return nil, "", fmt.Errorf("falta a chave do %s para os embeddings: use /key", info.Name)
	}
	if key == "" {
		key = "sem-chave"
	}
	return rag.NewOpenAIEmbedder(info.BaseURL, key, model, info.ID == "nvidia"), info.Name + " · " + model, nil
}

// Search busca na base os trechos mais relevantes para a pergunta e devolve um
// texto pronto para o modelo ler, com a fonte de cada trecho.
func Search(ctx context.Context, cfg *config.Config, question string, k int) (string, error) {
	emb, _, err := Embedder(cfg)
	if err != nil {
		return "", err
	}
	store, err := rag.Open(ctx, cfg.DBURL())
	if err != nil {
		return "", err
	}
	defer store.Close()
	return search(ctx, store, emb, question, k)
}

// search é a parte testável de Search: recebe o banco e o embedder prontos.
func search(ctx context.Context, store *rag.Store, emb rag.Embedder, question string, k int) (string, error) {
	ready, err := store.Ready(ctx)
	if err != nil {
		return "", err
	}
	if !ready {
		// Não é um erro do agente: é uma informação para ele repassar ao usuário.
		return "A base de conhecimento está vazia. Sugira ao usuário indexar documentos com /ingest <pasta>.", nil
	}

	vecs, err := emb.Embed(ctx, []string{question}, rag.Query)
	if err != nil {
		return "", err
	}
	results, err := store.HybridSearch(ctx, vecs[0], rag.Keywords(question), k)
	if err != nil {
		if strings.Contains(err.Error(), "different") && strings.Contains(err.Error(), "dimensions") {
			return "", errors.New("a base foi indexada com outro modelo de embedding: reindexe com /ingest --reset <pasta>")
		}
		return "", err
	}
	return Format(results), nil
}

// Format monta o texto que o modelo recebe, numerando cada trecho com sua fonte
// para que ele possa citá-la na resposta.
func Format(results []rag.Result) string {
	if len(results) == 0 {
		return "Nenhum trecho encontrado na base de conhecimento."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d trecho(s) encontrado(s), do mais para o menos relevante:\n", len(results))
	for i, r := range results {
		fmt.Fprintf(&b, "\n[%d] fonte: %s (trecho %d)\n%s\n", i+1, filepath.ToSlash(r.Path), r.Index, r.Content)
	}
	return b.String()
}
