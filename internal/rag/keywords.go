package rag

import (
	"strings"
	"unicode"
)

// stopwords são palavras tão comuns que não ajudam a achar nada.
var stopwords = map[string]bool{
	"a": true, "o": true, "as": true, "os": true, "um": true, "uma": true, "de": true, "da": true,
	"do": true, "das": true, "dos": true, "em": true, "no": true, "na": true, "nos": true, "nas": true,
	"e": true, "ou": true, "que": true, "com": true, "por": true, "para": true, "pra": true, "se": true,
	"como": true, "qual": true, "quais": true, "quem": true, "onde": true, "quando": true, "quanto": true,
	"quanta": true, "meu": true, "minha": true, "eu": true, "é": true, "são": true, "foi": true, "ao": true,
	"the": true, "of": true, "and": true, "to": true, "in": true, "is": true, "how": true, "what": true,
}

// Keywords extrai da pergunta as palavras relevantes para a busca por palavras-chave.
//
// "Quem fundou a empresa?" vira ["fundou", "empresa"].
//
// A consulta full-text em si é montada pelo PostgreSQL (ver HybridSearch), e não aqui:
// o parser dele tem regras próprias (ex.: em "SEV-1", o "-1" vira um número negativo),
// e só usando o mesmo parser da indexação a pergunta casa com o texto indexado.
//
// Só letras, números e hífen sobrevivem.
func Keywords(question string) []string {
	seen := map[string]bool{}
	var terms []string
	for _, word := range strings.FieldsFunc(strings.ToLower(question), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-'
	}) {
		word = strings.Trim(word, "-")
		if len([]rune(word)) < 2 || stopwords[word] || seen[word] {
			continue
		}
		seen[word] = true
		terms = append(terms, word)
	}
	return terms
}
