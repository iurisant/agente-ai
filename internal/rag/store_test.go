package rag

import (
	"context"
	"errors"
	"os"
	"testing"
)

// openTestStore conecta ao banco de testes indicado em AGENTE_TEST_DATABASE_URL.
// Sem a variável, o teste é pulado: assim `go test ./...` funciona em qualquer
// máquina, e os testes de banco rodam onde houver um PostgreSQL disponível (como no CI).
//
// ATENÇÃO: os testes apagam as tabelas. Use um banco só para testes.
func openTestStore(t *testing.T, dims int) *Store {
	t.Helper()
	url := os.Getenv("AGENTE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("defina AGENTE_TEST_DATABASE_URL para rodar os testes de banco")
	}

	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close) // roda no fim do teste, mesmo se ele falhar

	if err := s.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx, dims); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveAndSearch(t *testing.T) {
	s := openTestStore(t, 3)
	ctx := context.Background()

	// Vetores de 3 dimensões, fáceis de raciocinar: cada eixo é um "assunto".
	err := s.SaveDocument(ctx, "go.md", "hash-1", []Chunk{
		{Index: 0, Content: "goroutines e canais", Embedding: []float32{1, 0, 0}},
		{Index: 1, Content: "interfaces implícitas", Embedding: []float32{0.9, 0.1, 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.SaveDocument(ctx, "receita.md", "hash-2", []Chunk{
		{Index: 0, Content: "bolo de cenoura", Embedding: []float32{0, 0, 1}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Uma pergunta "sobre Go" deve trazer os trechos de go.md primeiro.
	results, err := s.Search(ctx, []float32{1, 0.05, 0}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Path != "go.md" || results[1].Path != "go.md" {
		t.Errorf("resultados inesperados: %+v", results)
	}
	if results[0].Distance > results[1].Distance {
		t.Errorf("resultados deveriam vir do mais parecido para o menos: %+v", results)
	}
}

func TestSaveReplacesDocument(t *testing.T) {
	s := openTestStore(t, 3)
	ctx := context.Background()

	if err := s.SaveDocument(ctx, "a.md", "v1", []Chunk{{Content: "antigo", Embedding: []float32{1, 0, 0}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDocument(ctx, "a.md", "v2", []Chunk{{Content: "novo", Embedding: []float32{1, 0, 0}}}); err != nil {
		t.Fatal(err)
	}

	results, err := s.Search(ctx, []float32{1, 0, 0}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Content != "novo" {
		t.Errorf("a versão antiga deveria ter sido substituída: %+v", results)
	}
	if hash, _ := s.DocumentHash(ctx, "a.md"); hash != "v2" {
		t.Errorf("hash = %q, esperado v2", hash)
	}
	if hash, _ := s.DocumentHash(ctx, "nao-existe.md"); hash != "" {
		t.Errorf("documento inexistente deveria ter hash vazio, veio %q", hash)
	}
}

func TestMigrateRejectsOtherDimensions(t *testing.T) {
	s := openTestStore(t, 3)
	if err := s.Migrate(context.Background(), 1024); !errors.Is(err, ErrDimensionMismatch) {
		t.Errorf("esperava ErrDimensionMismatch, veio %v", err)
	}
}
