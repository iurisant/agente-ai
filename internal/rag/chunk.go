package rag

import "strings"

// Split divide um texto em trechos de até size caracteres, com overlap caracteres
// repetidos entre um trecho e o próximo.
//
// Por que dividir? O embedding resume o significado de um texto num vetor só.
// Um arquivo inteiro misturaria vários assuntos num vetor "médio" que não se parece
// com nenhuma pergunta específica. Trechos menores dão buscas mais precisas.
//
// Por que sobrepor? Se uma ideia cai bem na fronteira entre dois trechos, a
// sobreposição garante que ela apareça inteira em pelo menos um deles.
//
// A divisão tenta respeitar a estrutura: primeiro por parágrafos, depois por linhas,
// e só corta no meio de uma linha quando ela sozinha passa do tamanho.
func Split(text string, size, overlap int) []string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil
	}

	var chunks []string
	var current []rune
	flush := func() {
		if s := strings.TrimSpace(string(current)); s != "" {
			chunks = append(chunks, s)
		}
		// O próximo trecho começa com o fim deste (a sobreposição).
		if len(current) > overlap {
			current = append([]rune(nil), current[len(current)-overlap:]...)
		}
	}

	for _, piece := range pieces(text, size) {
		p := []rune(piece)
		if len(current)+len(p) > size && len(current) > overlap {
			flush()
		}
		current = append(current, p...)
	}
	if s := strings.TrimSpace(string(current)); s != "" {
		// Evita um último trecho que seja só a sobreposição do anterior.
		if len(chunks) == 0 || !strings.HasSuffix(chunks[len(chunks)-1], s) {
			chunks = append(chunks, s)
		}
	}
	return chunks
}

// pieces quebra o texto em pedaços que cabem em size, mantendo os separadores.
func pieces(text string, size int) []string {
	var out []string
	for _, para := range strings.SplitAfter(text, "\n\n") {
		if len([]rune(para)) <= size {
			out = append(out, para)
			continue
		}
		for _, line := range strings.SplitAfter(para, "\n") {
			r := []rune(line)
			for len(r) > size { // linha gigante (ex.: JSON minificado): corta no tamanho
				out = append(out, string(r[:size]))
				r = r[size:]
			}
			out = append(out, string(r))
		}
	}
	return out
}
