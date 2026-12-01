package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// find busca uma ferramenta pelo nome; t.Helper() faz o erro apontar para quem chamou.
func find(t *testing.T, ts []Tool, name string) Tool {
	t.Helper()
	for _, tool := range ts {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("ferramenta %q não encontrada", name)
	return Tool{}
}

// writeFile cria um arquivo de teste dentro de dir.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListFiles(t *testing.T) {
	dir := t.TempDir() // pasta temporária, apagada automaticamente no fim do teste
	writeFile(t, dir, "b.txt", "")
	writeFile(t, dir, "a.txt", "")
	writeFile(t, dir, "sub/c.txt", "")

	got, err := find(t, Default(dir), "list_files").Run(context.Background(), json.RawMessage(`{"path":"."}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := "a.txt\nb.txt\nsub/"; got != want {
		t.Errorf("list_files = %q, esperado %q", got, want)
	}
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "sub/a.txt", "olá")

	got, err := find(t, Default(dir), "read_file").Run(context.Background(), json.RawMessage(`{"path":"sub/a.txt"}`))
	if err != nil || got != "olá" {
		t.Errorf("read_file = %q, %v", got, err)
	}
}

func TestReadFileTruncates(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "big.txt", strings.Repeat("x", maxReadBytes+10))

	got, err := find(t, Default(dir), "read_file").Run(context.Background(), json.RawMessage(`{"path":"big.txt"}`))
	if err != nil || !strings.Contains(got, "[arquivo truncado") {
		t.Errorf("esperava aviso de truncamento (err=%v)", err)
	}
}

func TestReadFileMissing(t *testing.T) {
	_, err := find(t, Default(t.TempDir()), "read_file").Run(context.Background(), json.RawMessage(`{"path":"nao-existe.txt"}`))
	if err == nil {
		t.Error("esperava erro para arquivo inexistente")
	}
}

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	ts := Default(dir)

	// Cria pastas intermediárias que não existem.
	if _, err := find(t, ts, "write_file").Run(context.Background(), json.RawMessage(`{"path":"novo/a.txt","content":"oi"}`)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "novo", "a.txt"))
	if err != nil || string(data) != "oi" {
		t.Errorf("conteúdo = %q, %v", data, err)
	}
}

func TestRunCommand(t *testing.T) {
	run := find(t, Default(t.TempDir()), "run_command")

	out, err := run.Run(context.Background(), json.RawMessage(`{"command":"echo oi"}`))
	if err != nil || !strings.Contains(out, "oi") {
		t.Errorf("run_command = %q, %v", out, err)
	}

	// Comando que falha deve virar erro, levando a saída junto.
	if _, err := run.Run(context.Background(), json.RawMessage(`{"command":"comando-que-nao-existe-123"}`)); err == nil {
		t.Error("esperava erro para comando inexistente")
	}
}

// Garante que nenhuma ferramenta perigosa fique sem pedido de permissão.
func TestPermissions(t *testing.T) {
	want := map[string]bool{
		"list_files":  false,
		"read_file":   false,
		"write_file":  true,
		"run_command": true,
	}
	for _, tool := range Default(t.TempDir()) {
		needs, ok := want[tool.Name]
		if !ok {
			t.Errorf("ferramenta nova %q: decida se ela precisa de permissão e adicione aqui", tool.Name)
			continue
		}
		if tool.NeedsPermission != needs {
			t.Errorf("%s: NeedsPermission = %v, esperado %v", tool.Name, tool.NeedsPermission, needs)
		}
	}
}

// Teste em tabela: o jeito idiomático em Go de testar vários casos parecidos.
func TestInvalidInput(t *testing.T) {
	read := find(t, Default(t.TempDir()), "read_file")
	cases := map[string]string{
		"json inválido":  `{"path":`,
		"campo ausente":  `{}`,
		"campo vazio":    `{"path":"  "}`,
		"tipo incorreto": `{"path":123}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := read.Run(context.Background(), json.RawMessage(in)); err == nil {
				t.Error("esperava erro")
			}
		})
	}
}
