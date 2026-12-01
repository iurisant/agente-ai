// Package tools define as ferramentas locais que o agente pode usar.
//
// Uma ferramenta tem duas metades:
//   - a descrição (nome, texto e JSON Schema), que vai para o modelo saber que ela existe;
//   - a função Run, que nós executamos quando o modelo pede.
//
// O modelo nunca executa nada: ele só PEDE ("chame read_file com path=main.go").
// Quem executa é o nosso código, que devolve o resultado na conversa.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// maxReadBytes limita quanto de um arquivo vai para o modelo, para não estourar o contexto.
	maxReadBytes = 100_000
	// maxOutputChars limita a saída de um comando pelo mesmo motivo.
	maxOutputChars = 30_000
	// commandTimeout mata comandos que travam (um servidor que nunca termina, por exemplo).
	commandTimeout = 2 * time.Minute
)

// Tool descreve uma ferramenta: o schema enviado ao modelo e a função que a executa.
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any // propriedades do JSON Schema do input
	Required    []string

	// NeedsPermission faz o agente pedir confirmação ao usuário antes de executar.
	// Vale para tudo que altera o sistema: escrever arquivos, rodar comandos.
	NeedsPermission bool

	// Preview resume a chamada em uma linha para exibir na tela.
	Preview func(raw json.RawMessage) string

	Run func(ctx context.Context, raw json.RawMessage) (string, error)
}

// Default retorna as ferramentas disponíveis. Caminhos relativos partem de workdir.
func Default(workdir string) []Tool {
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(workdir, p)
	}

	return []Tool{
		{
			Name:        "list_files",
			Description: "Lista arquivos e pastas de um diretório. Use '.' para o diretório atual.",
			Properties: map[string]any{
				"path": map[string]any{"type": "string", "description": "Caminho do diretório"},
			},
			Required: []string{"path"},
			Preview:  func(raw json.RawMessage) string { return field(raw, "path") },
			Run: func(_ context.Context, raw json.RawMessage) (string, error) {
				var in struct {
					Path string `json:"path"`
				}
				if err := decode(raw, &in, "path"); err != nil {
					return "", err
				}
				entries, err := os.ReadDir(resolve(in.Path))
				if err != nil {
					return "", err
				}
				names := make([]string, 0, len(entries))
				for _, e := range entries {
					name := e.Name()
					if e.IsDir() {
						name += "/"
					}
					names = append(names, name)
				}
				sort.Strings(names)
				if len(names) == 0 {
					return "(diretório vazio)", nil
				}
				return strings.Join(names, "\n"), nil
			},
		},
		{
			Name:        "read_file",
			Description: "Lê o conteúdo de um arquivo de texto.",
			Properties: map[string]any{
				"path": map[string]any{"type": "string", "description": "Caminho do arquivo"},
			},
			Required: []string{"path"},
			Preview:  func(raw json.RawMessage) string { return field(raw, "path") },
			Run: func(_ context.Context, raw json.RawMessage) (string, error) {
				var in struct {
					Path string `json:"path"`
				}
				if err := decode(raw, &in, "path"); err != nil {
					return "", err
				}
				data, err := os.ReadFile(resolve(in.Path))
				if err != nil {
					return "", err
				}
				if len(data) > maxReadBytes {
					// Avisamos o modelo do corte em vez de truncar em silêncio.
					return string(data[:maxReadBytes]) +
						fmt.Sprintf("\n\n[arquivo truncado: mostrando %d de %d bytes]", maxReadBytes, len(data)), nil
				}
				return string(data), nil
			},
		},
		{
			Name:            "write_file",
			Description:     "Cria ou sobrescreve um arquivo com o conteúdo informado. Pede confirmação ao usuário.",
			NeedsPermission: true,
			Properties: map[string]any{
				"path":    map[string]any{"type": "string", "description": "Caminho do arquivo"},
				"content": map[string]any{"type": "string", "description": "Conteúdo completo do arquivo"},
			},
			Required: []string{"path", "content"},
			Preview: func(raw json.RawMessage) string {
				return fmt.Sprintf("%s (%d bytes)", field(raw, "path"), len(field(raw, "content")))
			},
			Run: func(_ context.Context, raw json.RawMessage) (string, error) {
				var in struct {
					Path    string `json:"path"`
					Content string `json:"content"`
				}
				// Só "path" é obrigatório não-vazio: criar um arquivo vazio é válido.
				if err := decode(raw, &in, "path"); err != nil {
					return "", err
				}
				p := resolve(in.Path)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					return "", err
				}
				if err := os.WriteFile(p, []byte(in.Content), 0o644); err != nil {
					return "", err
				}
				return fmt.Sprintf("arquivo escrito: %s (%d bytes)", p, len(in.Content)), nil
			},
		},
		{
			Name: "run_command",
			Description: "Executa um comando de shell no diretório de trabalho e retorna stdout+stderr. " +
				"No Windows roda via cmd.exe; nos demais sistemas via sh. Pede confirmação ao usuário.",
			NeedsPermission: true,
			Properties: map[string]any{
				"command": map[string]any{"type": "string", "description": "Comando a executar"},
			},
			Required: []string{"command"},
			Preview:  func(raw json.RawMessage) string { return field(raw, "command") },
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				var in struct {
					Command string `json:"command"`
				}
				if err := decode(raw, &in, "command"); err != nil {
					return "", err
				}

				// Um contexto com prazo: se o comando passar do tempo, ele é encerrado.
				ctx, cancel := context.WithTimeout(ctx, commandTimeout)
				defer cancel()

				var cmd *exec.Cmd
				if runtime.GOOS == "windows" {
					cmd = exec.CommandContext(ctx, "cmd", "/C", in.Command)
				} else {
					cmd = exec.CommandContext(ctx, "sh", "-c", in.Command)
				}
				cmd.Dir = workdir

				out, err := cmd.CombinedOutput() // stdout e stderr juntos, na ordem em que saíram
				text := string(out)
				if len(text) > maxOutputChars {
					text = text[:maxOutputChars] + fmt.Sprintf("\n[saída truncada: %d caracteres no total]", len(out))
				}
				if err != nil {
					// Código de saída diferente de zero: devolvemos a saída junto,
					// porque ela costuma explicar o erro (ex.: mensagem do compilador).
					return "", fmt.Errorf("%w\n%s", err, text)
				}
				if strings.TrimSpace(text) == "" {
					return "(sem saída)", nil
				}
				return text, nil
			},
		},
	}
}

// decode faz o parse do input da ferramenta e confere os campos obrigatórios.
// O input vem do modelo e pode estar incompleto ou malformado, então validamos sempre.
func decode(raw json.RawMessage, v any, required ...string) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("INVALID_JSON: o input da ferramenta não é um JSON válido: %v", err)
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	for _, k := range required {
		s, ok := m[k].(string)
		if !ok || strings.TrimSpace(s) == "" {
			return errors.New("campo obrigatório ausente ou vazio: " + k)
		}
	}
	return nil
}

// field extrai um campo string do input, só para exibição.
func field(raw json.RawMessage, key string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
