# agente-ai

[![CI](https://github.com/iurisant/agente-ai/actions/workflows/ci.yml/badge.svg)](https://github.com/iurisant/agente-ai/actions/workflows/ci.yml)

Um agente de IA para o terminal, no estilo do Claude Code, escrito em **Go** com **Bubble Tea**.
Funciona com 10 provedores de IA, todos configuráveis pelo próprio terminal.

> 🚧 Em construção. O projeto está sendo desenvolvido em etapas; veja o roadmap abaixo.

## Stack

| Camada | Tecnologia |
|---|---|
| Linguagem | Go |
| Interface (TUI) | [Bubble Tea v2](https://charm.land/bubbletea) + Bubbles + Lip Gloss + Glamour |
| LLM | [anthropic-sdk-go](https://github.com/anthropics/anthropic-sdk-go) + [openai-go](https://github.com/openai/openai-go) (APIs compatíveis com OpenAI) |

## Como rodar

Pré-requisito: Go 1.27+.

```bash
go run ./cmd/agente
```

Na primeira execução o app abre um seletor: escolha o provedor, cole a chave de API e escolha
o modelo (a lista vem da API do provedor). A escolha fica salva e é usada nas próximas vezes.
Para trocar depois, use `/model`.

## Provedores

| Provedor | ID | Variável de ambiente (opcional) |
|---|---|---|
| Anthropic | `anthropic` | `ANTHROPIC_API_KEY` |
| OpenAI | `openai` | `OPENAI_API_KEY` |
| Google Gemini | `google` | `GEMINI_API_KEY` |
| NVIDIA | `nvidia` | `NVIDIA_API_KEY` |
| Kimi (Moonshot) | `kimi` | `MOONSHOT_API_KEY` |
| DeepSeek | `deepseek` | `DEEPSEEK_API_KEY` |
| Llama (API da Meta) | `llama` | `LLAMA_API_KEY` |
| Llama local via [Ollama](https://ollama.com) | `ollama` | — (não precisa de chave) |
| Grok (xAI) | `grok` | `XAI_API_KEY` |
| Mistral | `mistral` | `MISTRAL_API_KEY` |

A Anthropic usa o SDK nativo; os demais usam a API compatível com OpenAI de cada provedor.
O agente depende de *tool calling*, então escolha um modelo que suporte ferramentas.

### Onde a configuração fica salva

As chaves e a última escolha de provedor/modelo ficam num arquivo **fora do projeto**,
então nunca vão para o Git:

| Sistema | Caminho |
|---|---|
| Windows | `%AppData%\agente-ai\config.json` |
| Linux | `~/.config/agente-ai/config.json` |
| macOS | `~/Library/Application Support/agente-ai/config.json` |

Variáveis de ambiente têm prioridade sobre o arquivo. Isso é útil em scripts:
`AGENTE_PROVIDER`, `AGENTE_MODEL` e as variáveis de chave da tabela acima.

## Uso

| Tecla / comando | Ação |
|---|---|
| `Enter` | envia a mensagem |
| `Esc` | interrompe a resposta em andamento |
| `PgUp` / `PgDn` | rola o histórico |
| `s` / `n` | aprova ou nega um pedido de permissão |
| `/model` | escolhe o provedor e o modelo |
| `/key` | salva a chave de API de um provedor |
| `/clear` | começa uma conversa nova |
| `/help` | mostra a ajuda |
| `/exit` ou `Ctrl+C` | sai |

O agente pode ler arquivos e listar pastas livremente. Escrever arquivos e rodar comandos
sempre pede sua confirmação antes. Trocar de modelo com `/model` mantém a conversa.

## Testes

```bash
go test ./...
```

A cada push, o [GitHub Actions](https://github.com/iurisant/agente-ai/actions) verifica a formatação
(`gofmt`), roda o `go vet`, os testes com detector de *race conditions* e o build em Linux,
Windows e macOS.

## Roadmap

- [x] TUI básica com Bubble Tea
- [x] Integração com o Claude
- [x] Respostas em streaming
- [x] Markdown, rolagem e indicador de carregamento
- [x] Ferramentas (ler arquivos, listar diretórios) com loop de tool use
- [x] Ferramentas com permissão (escrever arquivos, rodar comandos)
- [x] Interrupção com Esc e slash commands
- [x] Múltiplos provedores de IA
- [x] Escolha de provedor, modelo e chave pelo terminal (`/model`, `/key`)
- [x] Integração contínua com GitHub Actions
- [ ] RAG com PostgreSQL + pgvector
