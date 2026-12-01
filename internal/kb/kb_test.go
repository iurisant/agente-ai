package kb

import (
	"context"
	"os"
	"strings"
	"testing"

	"agente-ai/internal/config"
	"agente-ai/internal/rag"
)

// fakeEmbedder gera vetores sem API: um eixo por assunto.
type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string, _ rag.InputType) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		t = strings.ToLower(t)
		out[i] = []float32{
			float32(strings.Count(t, "férias")) + 0.01,
			float32(strings.Count(t, "preço")) + 0.01,
			0.01,
		}
	}
	return out, nil
}

func TestSearch(t *testing.T) {
	url := os.Getenv("AGENTE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("defina AGENTE_TEST_DATABASE_URL para rodar os testes de banco")
	}
	ctx := context.Background()
	store, err := rag.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Reset(ctx); err != nil {
		t.Fatal(err)
	}

	// Base ainda não criada: a resposta orienta o usuário em vez de dar erro.
	out, err := search(ctx, store, fakeEmbedder{}, "férias", 3)
	if err != nil || !strings.Contains(out, "/ingest") {
		t.Fatalf("base vazia deveria sugerir /ingest: %q, %v", out, err)
	}

	if err := store.Migrate(ctx, 3); err != nil {
		t.Fatal(err)
	}
	err = store.SaveDocument(ctx, "C:/docs/manual.md", "h", []rag.Chunk{
		{Index: 0, Content: "Peça férias com 45 dias de antecedência.", Embedding: []float32{1, 0, 0}},
		{Index: 1, Content: "O plano Clínica tem preço de R$ 189.", Embedding: []float32{0, 1, 0}},
	})
	if err != nil {
		t.Fatal(err)
	}

	out, err = search(ctx, store, fakeEmbedder{}, "quando pedir férias?", 1)
	if err != nil {
		t.Fatal(err)
	}
	// O modelo precisa receber o conteúdo E a fonte, para poder citá-la.
	for _, want := range []string{"45 dias", "fonte: C:/docs/manual.md (trecho 0)"} {
		if !strings.Contains(out, want) {
			t.Errorf("resultado deveria conter %q:\n%s", want, out)
		}
	}
}

func TestEmbedderDefaults(t *testing.T) {
	t.Setenv("NVIDIA_API_KEY", "")
	cfg := &config.Config{Keys: map[string]string{}}

	// Sem chave da NVIDIA, o padrão é o Ollama local.
	if _, label, err := Embedder(cfg); err != nil || !strings.Contains(label, "Ollama") {
		t.Errorf("sem chave deveria usar o Ollama: %q, %v", label, err)
	}

	cfg.Keys["nvidia"] = "nvapi-teste"
	if _, label, err := Embedder(cfg); err != nil || !strings.Contains(label, "NVIDIA") {
		t.Errorf("com chave deveria usar a NVIDIA: %q, %v", label, err)
	}

	// A Anthropic não tem embeddings: erro claro em vez de falha estranha na API.
	cfg.Embedding = config.Embedding{Provider: "anthropic"}
	if _, _, err := Embedder(cfg); err == nil {
		t.Error("a Anthropic deveria ser recusada como provedor de embeddings")
	}
}
