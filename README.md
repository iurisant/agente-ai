# agente-ai

Um agente de IA para o terminal, no estilo do Claude Code, escrito em **Go** com **Bubble Tea**.

> 🚧 Em construção. O projeto está sendo desenvolvido em etapas; veja o roadmap abaixo.

## Stack

| Camada | Tecnologia |
|---|---|
| Linguagem | Go |
| Interface (TUI) | [Bubble Tea v2](https://charm.land/bubbletea) + Bubbles + Lip Gloss |
| LLM | Claude via [anthropic-sdk-go](https://github.com/anthropics/anthropic-sdk-go) *(em breve)* |

## Como rodar

Pré-requisito: Go 1.27+.

```bash
go run ./cmd/agente
```

## Roadmap

- [x] TUI básica com Bubble Tea
- [ ] Integração com o Claude
- [ ] Respostas em streaming
- [ ] Markdown, rolagem e indicador de carregamento
- [ ] Ferramentas (ler arquivos, listar diretórios) com loop de tool use
- [ ] Ferramentas com permissão (escrever arquivos, rodar comandos)
- [ ] Interrupção com Esc e slash commands
- [ ] RAG com PostgreSQL + pgvector
