package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	if got := Split("   ", 100, 10); len(got) != 0 {
		t.Errorf("texto vazio deveria gerar 0 trechos, veio %v", got)
	}
	if got := Split("curto", 100, 10); len(got) != 1 || got[0] != "curto" {
		t.Errorf("texto curto deveria virar 1 trecho, veio %v", got)
	}

	// 20 parágrafos de 50 caracteres: com size=200 devem virar vários trechos.
	para := strings.Repeat("a", 49) + "."
	text := strings.Repeat(para+"\n\n", 20)
	chunks := Split(text, 200, 40)
	if len(chunks) < 5 {
		t.Fatalf("esperava vários trechos, veio %d", len(chunks))
	}
	for i, c := range chunks {
		if n := len([]rune(c)); n > 200+40 {
			t.Errorf("trecho %d tem %d caracteres, acima do limite", i, n)
		}
	}

	// Uma linha gigante sem quebras também precisa ser cortada.
	if got := Split(strings.Repeat("x", 1000), 300, 50); len(got) < 3 {
		t.Errorf("linha gigante deveria ser cortada, veio %d trechos", len(got))
	}
}

func TestFindFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	write("README.md", "# olá")
	write("src/main.go", "package main")
	write("foto.png", "\x89PNG\x00\x00")           // extensão não indexada
	write("falso.txt", "texto\x00binário")         // binário disfarçado
	write("node_modules/lib/index.js", "ignorado") // pasta de dependências
	write(".git/config", "ignorado")               // pasta oculta

	files, err := findFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		names = append(names, filepath.ToSlash(rel))
	}
	want := "README.md,src/main.go"
	if got := strings.Join(names, ","); got != want {
		t.Errorf("arquivos = %s, esperado %s", got, want)
	}
}

// fakeEmbedder gera vetores determinísticos sem chamar API nenhuma:
// conta quantas vezes cada palavra-chave aparece no texto.
type fakeEmbedder struct{ calls int }

func (f *fakeEmbedder) Embed(_ context.Context, texts []string, _ InputType) ([][]float32, error) {
	f.calls++
	out := make([][]float32, len(texts))
	for i, t := range texts {
		t = strings.ToLower(t)
		out[i] = []float32{
			float32(strings.Count(t, "go")) + 0.01,
			float32(strings.Count(t, "bolo")) + 0.01,
			float32(strings.Count(t, "carro")) + 0.01,
		}
	}
	return out, nil
}

func TestIngest(t *testing.T) {
	s := openTestStore(t, 3)
	ctx := context.Background()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.md"), []byte("Go tem goroutines. Go é rápido."), 0o644)
	os.WriteFile(filepath.Join(dir, "receita.md"), []byte("Receita de bolo: bolo de cenoura."), 0o644)

	emb := &fakeEmbedder{}
	ix := &Indexer{Store: s, Embedder: emb}
	if err := ix.Prepare(ctx); err != nil {
		t.Fatal(err)
	}

	var events []Progress
	stats, err := ix.Ingest(ctx, dir, func(p Progress) { events = append(events, p) })
	if err != nil {
		t.Fatal(err)
	}
	if stats.Indexed != 2 || len(events) != 2 {
		t.Fatalf("esperava 2 arquivos indexados: %+v", stats)
	}

	// A busca por "bolo" deve trazer a receita.
	q, _ := emb.Embed(ctx, []string{"bolo"}, Query)
	results, err := s.Search(ctx, q[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || filepath.Base(results[0].Path) != "receita.md" {
		t.Errorf("busca por bolo deveria achar a receita: %+v", results)
	}

	// Rodar de novo sem mudar nada: tudo deve ser pulado, sem chamar o embedder.
	before := emb.calls
	stats, err = ix.Ingest(ctx, dir, func(Progress) {})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Skipped != 2 || emb.calls != before {
		t.Errorf("arquivos sem mudança deveriam ser pulados: %+v (chamadas %d → %d)", stats, before, emb.calls)
	}
}
