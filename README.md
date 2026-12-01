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
| Banco vetorial | PostgreSQL + [pgvector](https://github.com/pgvector/pgvector), via [pgx](https://github.com/jackc/pgx) |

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
| `/ingest [--reset] [pasta]` | indexa os arquivos de uma pasta na base de conhecimento |
| `/embed` | escolhe o modelo de embedding (ou `/embed <provedor> <modelo>`) |
| `/db [url]` | mostra ou troca o banco PostgreSQL |
| `/clear` | começa uma conversa nova |
| `/help` | mostra a ajuda |
| `/exit` ou `Ctrl+C` | sai |

O agente pode ler arquivos e listar pastas livremente. Escrever arquivos e rodar comandos
sempre pede sua confirmação antes. Trocar de modelo com `/model` mantém a conversa.

## Base de conhecimento (RAG)

O agente guarda os documentos indexados no **PostgreSQL** com a extensão
[pgvector](https://github.com/pgvector/pgvector) (busca por similaridade de vetores).

1. Instale o PostgreSQL e o pgvector. No Linux/macOS há pacotes prontos (`apt install postgresql-17-pgvector`,
   `brew install pgvector`); no Windows é preciso compilar, seguindo as
   [instruções do pgvector](https://github.com/pgvector/pgvector#windows).
2. Crie o banco: `CREATE DATABASE agente_ai;`
3. No app, indexe uma pasta: `/ingest ./docs`
4. Pergunte algo sobre os documentos. O agente usa a ferramenta `search_docs` sozinho e cita as fontes.

Para experimentar, há documentos fictícios em [`exemplos/docs`](exemplos/docs): rode `/ingest exemplos/docs`
e pergunte, por exemplo, "com quanta antecedência preciso pedir férias?".

A busca é **híbrida**: combina a busca vetorial (significado) com a busca full-text do PostgreSQL
(palavras exatas, boa para siglas e nomes), usando *Reciprocal Rank Fusion*.

Por padrão o app conecta em `postgres://postgres:postgres@localhost:5432/agente_ai`; troque com
`/db <url>` ou com a variável `AGENTE_DATABASE_URL`.

**Embeddings** (o texto vira vetor para a busca por significado): a Anthropic não oferece API de
embeddings, então o app usa outro provedor. Por padrão usa a NVIDIA (se houver chave) ou o Ollama local.

| Provedor | Modelo padrão |
|---|---|
| `nvidia` | `nvidia/llama-nemotron-embed-1b-v2` |
| `ollama` | `nomic-embed-text` (rode `ollama pull nomic-embed-text`) |
| `openai` | `text-embedding-3-small` |
| `google` | `gemini-embedding-001` |
| `mistral` | `mistral-embed` |

Para escolher outro, digite `/embed`: abre um seletor de provedor e depois a lista de modelos de
embedding do provedor (vinda da API), com o recomendado no topo. A escolha fica salva.
Também dá para definir direto: `/embed <provedor> <modelo>`.
Ao trocar de modelo, reindexe com `/ingest --reset <pasta>`.
Rodar `/ingest` de novo só reprocessa os arquivos que mudaram.

## Testes

```bash
go test ./...
```

Os testes do banco são pulados se não houver um PostgreSQL configurado. Para rodá-los,
aponte para um banco **só de testes** (as tabelas são apagadas a cada execução):

```bash
AGENTE_TEST_DATABASE_URL=postgres://postgres:senha@localhost:5432/agente_test go test -p 1 ./...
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
- [x] RAG com PostgreSQL + pgvector
  - [x] Armazenamento de trechos e busca vetorial
  - [x] Embeddings e indexação de pastas (`/ingest`)
  - [x] Ferramenta `search_docs` com busca híbrida
