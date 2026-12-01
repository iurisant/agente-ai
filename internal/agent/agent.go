// Package agent implementa o loop de tool use com o Claude, com streaming.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"agente-ai/internal/tools"
)

// Event é tudo o que o agente comunica para a interface enquanto trabalha.
// É uma interface "fechada": só os tipos deste pacote a implementam.
type Event interface{ isEvent() }

// TextDelta é um pedaço da resposta, entregue assim que chega da API.
type TextDelta struct{ Text string }

// ToolCall avisa que o modelo pediu para executar uma ferramenta.
type ToolCall struct{ Name, Preview string }

// ToolResult traz o resultado da execução de uma ferramenta.
type ToolResult struct {
	Name, Output string
	IsError      bool
}

// PermissionRequest pede ao usuário que aprove uma ferramenta.
// A interface responde mandando true ou false no canal Reply,
// e o agente fica parado esperando essa resposta.
type PermissionRequest struct {
	Name, Preview string
	Reply         chan<- bool
}

// Done avisa que o turno acabou. Err é nil quando deu tudo certo.
type Done struct{ Err error }

func (TextDelta) isEvent()         {}
func (ToolCall) isEvent()          {}
func (ToolResult) isEvent()        {}
func (PermissionRequest) isEvent() {}
func (Done) isEvent()              {}

// Agent mantém o cliente da API, as ferramentas e o histórico da conversa.
type Agent struct {
	Model string

	client     anthropic.Client
	system     string
	tools      map[string]tools.Tool          // para achar a ferramenta pelo nome
	toolParams []anthropic.BetaToolUnionParam // a descrição das ferramentas enviada à API
	messages   []anthropic.BetaMessageParam
}

// New cria um agente que trabalha no diretório workdir.
// O cliente lê a chave da variável de ambiente ANTHROPIC_API_KEY.
func New(model, workdir string) *Agent {
	a := &Agent{
		Model:  model,
		client: anthropic.NewClient(),
		tools:  map[string]tools.Tool{},
		system: fmt.Sprintf(`Você é um assistente de programação que roda no terminal do usuário.
Responda em português, de forma direta. Use as ferramentas para inspecionar arquivos,
editar código e executar comandos quando isso ajudar. O usuário aprova cada escrita de
arquivo e cada comando; se ele negar, não insista na mesma ação. Respostas em Markdown.

Diretório de trabalho: %s
Sistema operacional: %s`, workdir, runtime.GOOS),
	}

	for _, t := range tools.Default(workdir) {
		a.tools[t.Name] = t
		a.toolParams = append(a.toolParams, anthropic.BetaToolUnionParam{OfTool: &anthropic.BetaToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{
				Properties: t.Properties,
				Required:   t.Required,
			},
			// O input da ferramenta chega em streaming, sem a API esperar o JSON completo.
			// Em troca, a API deixa de validá-lo: quem valida é tools.decode.
			EagerInputStreaming: anthropic.Bool(true),
		}})
	}
	return a
}

// Reset apaga o histórico e começa uma conversa nova.
// Só deve ser chamado quando não há um Run em andamento.
func (a *Agent) Reset() { a.messages = nil }

// Run envia a mensagem do usuário e executa o loop do agente, transmitindo
// tudo pelo canal out. Sempre termina com um evento Done e fecha o canal.
//
// Foi feito para rodar numa goroutine própria: go agent.Run(ctx, texto, canal)
func (a *Agent) Run(ctx context.Context, prompt string, out chan<- Event) {
	defer close(out) // avisa quem está lendo que não vem mais nada

	checkpoint := len(a.messages)
	a.messages = append(a.messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt)))

	err := a.loop(ctx, out)
	if err != nil && ctx.Err() != nil {
		// Se o contexto foi cancelado (Esc), o erro que chega pode vir embrulhado
		// pelo SDK de várias formas. Padronizamos para context.Canceled, que a TUI
		// reconhece e mostra como "interrompido" em vez de erro.
		err = ctx.Err()
	}
	if err != nil {
		// Volta o histórico ao estado anterior. Sem isso, um erro no meio do loop
		// poderia deixar um pedido de ferramenta sem resposta, e a API rejeitaria
		// todas as mensagens seguintes.
		a.messages = a.messages[:checkpoint]
	}
	out <- Done{Err: err}
}

// loop é o coração do agente:
//
//	chama o modelo → ele pediu ferramentas? → executa → devolve os resultados → repete
//
// O loop termina quando o modelo responde sem pedir nenhuma ferramenta.
func (a *Agent) loop(ctx context.Context, out chan<- Event) error {
	for {
		msg, err := a.call(ctx, out)
		if err != nil {
			return err
		}
		a.messages = append(a.messages, msg.ToParam())

		switch msg.StopReason {
		case anthropic.BetaStopReasonToolUse:
			// o modelo quer usar ferramentas: segue para executá-las
		case anthropic.BetaStopReasonRefusal:
			return errors.New("o modelo recusou este pedido")
		case anthropic.BetaStopReasonMaxTokens:
			return errors.New("a resposta atingiu o limite de tokens e foi cortada")
		default:
			return nil // resposta final: fim do turno
		}

		// Uma resposta pode pedir várias ferramentas de uma vez. Todos os resultados
		// voltam juntos, numa única mensagem de usuário.
		var results []anthropic.BetaContentBlockParamUnion
		for _, block := range msg.Content {
			if use, ok := block.AsAny().(anthropic.BetaToolUseBlock); ok {
				output, isErr := a.execute(ctx, use, out)
				results = append(results, anthropic.NewBetaToolResultBlock(use.ID, output, isErr))
			}
		}
		// Se o usuário interrompeu durante as ferramentas, paramos aqui
		// em vez de fazer mais uma chamada à API.
		if err := ctx.Err(); err != nil {
			return err
		}
		a.messages = append(a.messages, anthropic.NewBetaUserMessage(results...))
	}
}

// call faz uma chamada à API em streaming e devolve a mensagem completa.
func (a *Agent) call(ctx context.Context, out chan<- Event) (anthropic.BetaMessage, error) {
	stream := a.client.Beta.Messages.NewStreaming(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(a.Model),
		MaxTokens: 64000, // com streaming não há risco de timeout HTTP, então damos folga
		System:    []anthropic.BetaTextBlockParam{{Text: a.system}},
		Messages:  a.messages,
		Tools:     a.toolParams,
		// Se o modelo recusar o pedido por política de segurança, a própria API
		// refaz a chamada num modelo de fallback, dentro da mesma requisição.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})

	msg := anthropic.BetaMessage{}
	for stream.Next() {
		event := stream.Current()
		if err := msg.Accumulate(event); err != nil {
			return msg, err
		}
		if delta, ok := event.AsAny().(anthropic.BetaRawContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.BetaTextDelta); ok {
				out <- TextDelta{Text: text.Text}
			}
		}
	}
	return msg, stream.Err()
}

// execute roda uma ferramenta pedida pelo modelo. Erros não interrompem o loop:
// eles voltam para o modelo como resultado (isError=true), e ele decide o que fazer,
// por exemplo tentar outro caminho de arquivo.
func (a *Agent) execute(ctx context.Context, use anthropic.BetaToolUseBlock, out chan<- Event) (string, bool) {
	tool, ok := a.tools[use.Name]
	if !ok {
		return "ferramenta desconhecida: " + use.Name, true
	}

	raw := json.RawMessage(use.JSON.Input.Raw())
	preview := tool.Preview(raw)
	out <- ToolCall{Name: use.Name, Preview: preview}

	// finish emite o resultado para a tela e o devolve para o loop.
	finish := func(output string, isErr bool) (string, bool) {
		out <- ToolResult{Name: use.Name, Output: output, IsError: isErr}
		return output, isErr
	}

	if tool.NeedsPermission {
		// Canal com buffer de 1: a TUI consegue responder sem ficar bloqueada,
		// mesmo que o agente já tenha desistido de esperar.
		reply := make(chan bool, 1)
		out <- PermissionRequest{Name: use.Name, Preview: preview, Reply: reply}

		// select espera o que acontecer primeiro: a resposta do usuário
		// ou o cancelamento do contexto (usado na próxima etapa, com o Esc).
		select {
		case allowed := <-reply:
			if !allowed {
				// A negação volta para o modelo como resultado, e ele se adapta.
				return finish("o usuário negou a execução desta ferramenta", true)
			}
		case <-ctx.Done():
			return finish("cancelado pelo usuário", true)
		}
	}

	result, err := tool.Run(ctx, raw)
	if err != nil {
		return finish(err.Error(), true)
	}
	return finish(result, false)
}
