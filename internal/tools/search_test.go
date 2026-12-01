package tools

import (
	"context"
	"encoding/json"
	"testing"
)

func TestSearchDocs(t *testing.T) {
	var got string
	tool := SearchDocs(func(_ context.Context, query string) (string, error) {
		got = query
		return "resultado", nil
	})

	if tool.NeedsPermission {
		t.Error("search_docs só lê dados e não deveria pedir permissão")
	}
	out, err := tool.Run(context.Background(), json.RawMessage(`{"query":"férias"}`))
	if err != nil || out != "resultado" || got != "férias" {
		t.Errorf("Run = %q, %v (query recebida: %q)", out, err, got)
	}
	if _, err := tool.Run(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Error("query vazia deveria dar erro")
	}
}
