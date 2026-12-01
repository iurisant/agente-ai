package rag

import (
	"context"
	"strings"
	"testing"
)

func TestKeywords(t *testing.T) {
	cases := map[string]string{
		"Quem fundou a empresa e onde?": "fundou,empresa",
		"O que é SEV-1?":                "sev-1",
		"férias, férias e FÉRIAS":       "férias",
		"'; DROP TABLE chunks; --":      "drop,table,chunks", // só palavras sobrevivem
		"?!":                            "",
	}
	for in, want := range cases {
		if got := strings.Join(Keywords(in), ","); got != want {
			t.Errorf("Keywords(%q) = %q, esperado %q", in, got, want)
		}
	}
}

// A busca híbrida precisa achar um trecho pela palavra exata mesmo quando o vetor
// dele está longe do vetor da pergunta, que é o caso de siglas e nomes próprios.
func TestHybridSearchFindsExactTerms(t *testing.T) {
	s := openTestStore(t, 3)
	ctx := context.Background()

	err := s.SaveDocument(ctx, "faq.md", "h1", []Chunk{
		{Index: 0, Content: "Planos e preços do produto", Embedding: []float32{1, 0, 0}},
		{Index: 1, Content: "Incidentes graves são classificados como SEV-1", Embedding: []float32{0, 0, 1}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// O vetor da pergunta aponta para "preços", mas a pergunta cita SEV-1.
	query := []float32{1, 0.1, 0}

	vectorOnly, err := s.Search(ctx, query, 1)
	if err != nil {
		t.Fatal(err)
	}
	if vectorOnly[0].Index != 0 {
		t.Fatalf("pré-condição: a busca só vetorial deveria errar e trazer o trecho 0, trouxe %+v", vectorOnly)
	}

	hybrid, err := s.HybridSearch(ctx, query, Keywords("o que é SEV-1?"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(hybrid) != 1 || hybrid[0].Index != 1 {
		t.Errorf("a busca híbrida deveria trazer o trecho com SEV-1, trouxe %+v", hybrid)
	}

	// Sem palavras-chave úteis, a híbrida ainda funciona só com a parte vetorial.
	if res, err := s.HybridSearch(ctx, query, nil, 2); err != nil || len(res) != 2 {
		t.Errorf("busca sem palavras-chave falhou: %v, %+v", err, res)
	}
}
