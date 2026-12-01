// Package agent implementa o loop de tool use, independente do provedor de IA.
package agent

import (
	"context"
	"errors"
	"fmt"
	"runtime"

	"agente-ai/internal/llm"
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

// Agent mantém o provedor, as ferramentas e o histórico da conversa.
type Agent struct {
	Model string

	provider llm.Provider
	system   string
	tools    map[string]tools.Tool // para achar a ferramenta pelo nome
	specs    []llm.ToolSpec        // a descrição das ferramentas enviada ao modelo
	messages []llm.Message
}

// New cria um agente que usa o provedor e o modelo informados, trabalhando em workdir.
// provider pode ser nil: nesse caso o agente só funciona depois de SetProvider.
// extra são ferramentas adicionais às padrão (por exemplo, a search_docs).
func New(provider llm.Provider, model, workdir string, extra ...tools.Tool) *Agent {
	a := &Agent{
		Model:    model,
		provider: provider,
		tools:    map[string]tools.Tool{},
		system: fmt.Sprintf(`Você é um assistente de programação que roda no terminal do usuário.
Responda em português, de forma direta. Use as ferramentas para inspecionar arquivos,
editar código e executar comandos quando isso ajudar. O usuário aprova cada escrita de
arquivo e cada comando; se ele negar, não insista na mesma ação. Respostas em Markdown.

O usuário pode ter uma base de conhecimento com documentos próprios. Quando a pergunta
puder ser sobre a empresa, os projetos ou os documentos dele, use search_docs antes de
responder, e cite as fontes (o nome do arquivo) de onde tirou cada informação. Se a busca
não trouxer a resposta, diga que não encontrou nos documentos em vez de inventar.

Diretório de trabalho: %s
Sistema operacional: %s`, workdir, runtime.GOOS),
	}

	for _, t := range append(tools.Default(workdir), extra...) {
		a.tools[t.Name] = t
		a.specs = append(a.specs, llm.ToolSpec{
			Name:        t.Name,
			Description: t.Description,
			Properties:  t.Properties,
			Required:    t.Required,
		})
	}
	return a
}

// ProviderName devolve o nome do provedor em uso.
func (a *Agent) ProviderName() string {
	if a.provider == nil {
		return "sem provedor"
	}
	return a.provider.Name()
}

// Ready diz se já há provedor e modelo configurados.
func (a *Agent) Ready() bool { return a.provider != nil && a.Model != "" }

// SetProvider troca o provedor e o modelo, mantendo o histórico da conversa.
// Isso funciona porque o histórico está no formato neutro do pacote llm.
// Só deve ser chamado quando não há um Run em andamento.
func (a *Agent) SetProvider(p llm.Provider, model string) {
	a.provider, a.Model = p, model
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
	a.messages = append(a.messages, llm.Message{Role: llm.RoleUser, Text: prompt})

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
		resp, err := a.provider.Stream(ctx, llm.Request{
			Model:    a.Model,
			System:   a.system,
			Messages: a.messages,
			Tools:    a.specs,
		}, func(text string) { out <- TextDelta{Text: text} })
		if err != nil {
			return err
		}
		a.messages = append(a.messages, resp.Message)

		switch resp.Stop {
		case llm.StopToolUse:
			// o modelo quer usar ferramentas: segue para executá-las
		case llm.StopRefusal:
			return errors.New("o modelo recusou este pedido")
		case llm.StopMaxTokens:
			return errors.New("a resposta atingiu o limite de tokens e foi cortada")
		default:
			return nil // resposta final: fim do turno
		}

		// Uma resposta pode pedir várias ferramentas de uma vez. Todos os resultados
		// voltam juntos, numa única mensagem de usuário.
		var results []llm.ToolResult
		for _, call := range resp.Message.ToolCalls {
			output, isErr := a.execute(ctx, call, out)
			results = append(results, llm.ToolResult{CallID: call.ID, Content: output, IsError: isErr})
		}
		// Se o usuário interrompeu durante as ferramentas, paramos aqui
		// em vez de fazer mais uma chamada à API.
		if err := ctx.Err(); err != nil {
			return err
		}
		a.messages = append(a.messages, llm.Message{Role: llm.RoleUser, ToolResults: results})
	}
}

// execute roda uma ferramenta pedida pelo modelo. Erros não interrompem o loop:
// eles voltam para o modelo como resultado (isError=true), e ele decide o que fazer,
// por exemplo tentar outro caminho de arquivo.
func (a *Agent) execute(ctx context.Context, call llm.ToolCall, out chan<- Event) (string, bool) {
	tool, ok := a.tools[call.Name]
	if !ok {
		return "ferramenta desconhecida: " + call.Name, true
	}

	preview := tool.Preview(call.Input)
	out <- ToolCall{Name: call.Name, Preview: preview}

	// finish emite o resultado para a tela e o devolve para o loop.
	finish := func(output string, isErr bool) (string, bool) {
		out <- ToolResult{Name: call.Name, Output: output, IsError: isErr}
		return output, isErr
	}

	if tool.NeedsPermission {
		// Canal com buffer de 1: a TUI consegue responder sem ficar bloqueada,
		// mesmo que o agente já tenha desistido de esperar.
		reply := make(chan bool, 1)
		out <- PermissionRequest{Name: call.Name, Preview: preview, Reply: reply}

		// select espera o que acontecer primeiro: a resposta do usuário
		// ou o cancelamento do contexto (Esc).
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

	result, err := tool.Run(ctx, call.Input)
	if err != nil {
		return finish(err.Error(), true)
	}
	return finish(result, false)
}
