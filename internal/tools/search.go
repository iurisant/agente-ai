package tools

import (
	"context"
	"encoding/json"
)

// SearchFunc faz a busca de fato. A ferramenta só conhece esta assinatura, não o
// banco nem os embeddings: quem a cria (o main) decide como buscar. Isso mantém o
// pacote tools independente e permite testá-lo com uma função falsa.
type SearchFunc func(ctx context.Context, query string) (string, error)

// SearchDocs cria a ferramenta que consulta a base de conhecimento do usuário.
func SearchDocs(search SearchFunc) Tool {
	return Tool{
		Name: "search_docs",
		// A descrição é o que faz o modelo decidir usar a ferramenta, então ela
		// diz claramente QUANDO usar e o que esperar do resultado.
		Description: "Busca na base de conhecimento do usuário: documentos que ele indexou com /ingest " +
			"(manuais, políticas, documentação de projetos, anotações). Use sempre que a pergunta puder " +
			"ser sobre a empresa, os projetos ou os documentos do usuário, antes de responder com " +
			"conhecimento geral. Devolve trechos numerados com o arquivo de origem.",
		Properties: map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "O que procurar, em linguagem natural. Inclua termos específicos (nomes, siglas) se houver.",
			},
		},
		Required: []string{"query"},
		Preview:  func(raw json.RawMessage) string { return field(raw, "query") },
		Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
			var in struct {
				Query string `json:"query"`
			}
			if err := decode(raw, &in, "query"); err != nil {
				return "", err
			}
			return search(ctx, in.Query)
		},
	}
}
