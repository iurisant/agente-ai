# agente-ai

Um agente de IA para o terminal, no estilo do Claude Code, escrito em **Go** com **Bubble Tea**.

> 🚧 Em construção. O projeto está sendo desenvolvido em etapas; veja o roadmap abaixo.

## Stack

| Camada | Tecnologia |
|---|---|
| Linguagem | Go |
| Interface (TUI) | [Bubble Tea v2](https://charm.land/bubbletea) + Bubbles + Lip Gloss + Glamour |
| LLM | Claude via [anthropic-sdk-go](https://github.com/anthropics/anthropic-sdk-go) |

## Como rodar

Pré-requisitos: Go 1.27+ e uma chave da API da Anthropic ([platform.claude.com](https://platform.claude.com)).

```bash
# Linux/macOS
export ANTHROPIC_API_KEY="sk-ant-..."
# Windows (PowerShell)
$env:ANTHROPIC_API_KEY = "sk-ant-..."

go run ./cmd/agente
```

O modelo padrão é `claude-opus-5-5`. Para trocar, defina `AGENTE_MODEL` (ex.: `claude-sonnet-5-5`).

## Uso

| Tecla / comando | Ação |
|---|---|
| `Enter` | envia a mensagem |
| `Esc` | interrompe a resposta em andamento |
| `PgUp` / `PgDn` | rola o histórico |
| `s` / `n` | aprova ou nega um pedido de permissão |
| `/clear` | começa uma conversa nova |
| `/help` | mostra a ajuda |
| `/exit` ou `Ctrl+C` | sai |

O agente pode ler arquivos e listar pastas livremente. Escrever arquivos e rodar comandos
sempre pede sua confirmação antes.

## Testes

```bash
go test ./...
```

## Roadmap

- [x] TUI básica com Bubble Tea
- [x] Integração com o Claude
- [x] Respostas em streaming
- [x] Markdown, rolagem e indicador de carregamento
- [x] Ferramentas (ler arquivos, listar diretórios) com loop de tool use
- [x] Ferramentas com permissão (escrever arquivos, rodar comandos)
- [x] Interrupção com Esc e slash commands
- [ ] RAG com PostgreSQL + pgvector
