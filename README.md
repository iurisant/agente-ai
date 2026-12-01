# agente-ai

Um agente de IA para o terminal, no estilo do Claude Code, escrito em **Go** com **Bubble Tea**.

> 🚧 Em construção. O projeto está sendo desenvolvido em etapas; veja o roadmap abaixo.

## Stack

| Camada | Tecnologia |
|---|---|
| Linguagem | Go |
| Interface (TUI) | [Bubble Tea v2](https://charm.land/bubbletea) + Bubbles + Lip Gloss + Glamour |
| LLM | [anthropic-sdk-go](https://github.com/anthropics/anthropic-sdk-go) + [openai-go](https://github.com/openai/openai-go) (APIs compatíveis com OpenAI) |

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

## Provedores

Escolha o provedor com `AGENTE_PROVIDER` e o modelo com `AGENTE_MODEL`:

```bash
# Linux/macOS
AGENTE_PROVIDER=deepseek AGENTE_MODEL=deepseek-chat go run ./cmd/agente
# Windows (PowerShell)
$env:AGENTE_PROVIDER = "deepseek"; $env:AGENTE_MODEL = "deepseek-chat"; go run ./cmd/agente
```

| `AGENTE_PROVIDER` | Provedor | Variável da chave |
|---|---|---|
| `anthropic` *(padrão)* | Anthropic | `ANTHROPIC_API_KEY` |
| `openai` | OpenAI | `OPENAI_API_KEY` |
| `google` | Google Gemini | `GEMINI_API_KEY` |
| `nvidia` | NVIDIA | `NVIDIA_API_KEY` |
| `kimi` | Kimi (Moonshot) | `MOONSHOT_API_KEY` |
| `deepseek` | DeepSeek | `DEEPSEEK_API_KEY` |
| `llama` | Llama (API da Meta) | `LLAMA_API_KEY` |
| `ollama` | Llama local via [Ollama](https://ollama.com) | — |
| `grok` | Grok (xAI) | `XAI_API_KEY` |
| `mistral` | Mistral | `MISTRAL_API_KEY` |

A Anthropic usa o SDK nativo; os demais usam a API compatível com OpenAI de cada provedor.
O agente depende de *tool calling*, então escolha um modelo que suporte ferramentas.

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
- [x] Múltiplos provedores de IA
- [ ] Escolha de provedor, modelo e chave pelo terminal (`/model`, `/key`)
- [ ] RAG com PostgreSQL + pgvector
