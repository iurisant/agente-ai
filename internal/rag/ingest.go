package rag

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	chunkSize    = 1500      // caracteres por trecho
	chunkOverlap = 200       // caracteres repetidos entre trechos vizinhos
	batchSize    = 32        // trechos por chamada à API de embeddings
	maxFileSize  = 1_000_000 // arquivos maiores que 1 MB são ignorados
)

// textExts são as extensões indexadas. Binários (imagens, executáveis) não têm
// texto para buscar.
var textExts = map[string]bool{
	".md": true, ".txt": true, ".rst": true, ".adoc": true,
	".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
	".java": true, ".kt": true, ".cs": true, ".rs": true, ".rb": true, ".php": true,
	".c": true, ".h": true, ".cpp": true, ".hpp": true, ".swift": true,
	".sql": true, ".sh": true, ".ps1": true,
	".html": true, ".css": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".xml": true,
}

// skipDirs são pastas que nunca vale a pena indexar.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"bin": true, "obj": true, "__pycache__": true, "venv": true,
}

// Progress informa o andamento da indexação, arquivo por arquivo.
type Progress struct {
	Path    string
	Done    int // arquivos processados até agora
	Total   int // total de arquivos encontrados
	Chunks  int // trechos gerados para este arquivo
	Skipped bool
	Err     error
}

// Stats resume uma indexação.
type Stats struct {
	Files, Indexed, Skipped, Failed, Chunks int
}

// Indexer junta o banco e o embedder para indexar arquivos.
type Indexer struct {
	Store    *Store
	Embedder Embedder
}

// Prepare descobre o tamanho dos vetores do modelo e prepara as tabelas para ele.
func (ix *Indexer) Prepare(ctx context.Context) error {
	vecs, err := ix.Embedder.Embed(ctx, []string{"teste de dimensão"}, Query)
	if err != nil {
		return fmt.Errorf("falha ao gerar embedding de teste: %w", err)
	}
	return ix.Store.Migrate(ctx, len(vecs[0]))
}

// Ingest indexa todos os arquivos de texto dentro de root.
// Falhas em arquivos individuais são reportadas em onProgress e não interrompem
// o resto; só o cancelamento do contexto (Esc) para tudo.
func (ix *Indexer) Ingest(ctx context.Context, root string, onProgress func(Progress)) (Stats, error) {
	files, err := findFiles(root)
	if err != nil {
		return Stats{}, err
	}

	stats := Stats{Files: len(files)}
	for i, path := range files {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		p := Progress{Path: path, Done: i + 1, Total: len(files)}
		p.Chunks, p.Skipped, p.Err = ix.indexFile(ctx, path)

		switch {
		case p.Err != nil:
			stats.Failed++
		case p.Skipped:
			stats.Skipped++
		default:
			stats.Indexed++
			stats.Chunks += p.Chunks
		}
		onProgress(p)
	}
	return stats, nil
}

// indexFile indexa um arquivo. Devolve skipped=true se ele não mudou desde a última vez.
func (ix *Indexer) indexFile(ctx context.Context, path string) (chunks int, skipped bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, err
	}

	// O hash identifica o conteúdo: se for igual ao salvo, o arquivo não mudou
	// e não precisamos gastar chamadas de embedding de novo.
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	saved, err := ix.Store.DocumentHash(ctx, path)
	if err != nil {
		return 0, false, err
	}
	if saved == hash {
		return 0, true, nil
	}

	texts := Split(string(data), chunkSize, chunkOverlap)
	if len(texts) == 0 {
		return 0, true, nil // arquivo vazio
	}

	// Gera os embeddings em lotes, para não estourar o limite de cada requisição.
	result := make([]Chunk, 0, len(texts))
	for start := 0; start < len(texts); start += batchSize {
		end := min(start+batchSize, len(texts))
		vecs, err := ix.Embedder.Embed(ctx, texts[start:end], Passage)
		if err != nil {
			return 0, false, err
		}
		for i, v := range vecs {
			result = append(result, Chunk{Index: start + i, Content: texts[start+i], Embedding: v})
		}
	}

	return len(result), false, ix.Store.SaveDocument(ctx, path, hash, result)
}

// findFiles lista os arquivos de texto indexáveis dentro de root.
func findFiles(root string) ([]string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{root}, nil // também dá para indexar um arquivo só
	}

	var files []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // pasta sem permissão de leitura: ignora e segue
		}
		name := d.Name()
		if d.IsDir() {
			// Pastas ocultas (.git, .venv...) e de dependências/build ficam de fora.
			if path != root && (strings.HasPrefix(name, ".") || skipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !textExts[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > maxFileSize {
			return nil
		}
		if isBinary(path) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files, err
}

// isBinary olha o começo do arquivo: byte zero ou UTF-8 inválido indicam binário.
func isBinary(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	buf := make([]byte, 8000)
	n, _ := f.Read(buf)
	buf = buf[:n]
	// Corta o fim para não acusar UTF-8 inválido num caractere partido ao meio.
	for i := 0; i < 3 && len(buf) > 0 && !utf8.Valid(buf); i++ {
		buf = buf[:len(buf)-1]
	}
	return bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(buf)
}
