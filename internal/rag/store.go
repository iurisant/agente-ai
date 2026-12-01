// Package rag implementa a base de conhecimento do agente: os documentos do
// usuário, divididos em trechos (chunks), guardados no PostgreSQL com pgvector.
package rag

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

// ErrDimensionMismatch indica que a base foi criada com outro modelo de embedding.
var ErrDimensionMismatch = errors.New("a base foi criada com outro modelo de embedding")

// Chunk é um trecho de documento pronto para ser guardado.
type Chunk struct {
	Index     int       // posição do trecho dentro do documento
	Content   string    // o texto do trecho
	Embedding []float32 // o vetor que representa o significado do texto
}

// Result é um trecho encontrado numa busca.
type Result struct {
	Path     string
	Index    int
	Content  string
	Distance float64 // busca vetorial: distância de cosseno (0 = idêntico)
	Score    float64 // busca híbrida: pontuação RRF (maior = mais relevante)
}

// Store é a conexão com o banco de documentos.
type Store struct {
	pool *pgxpool.Pool
}

// Open conecta ao PostgreSQL. url é uma connection string, por exemplo:
//
//	postgres://postgres:senha@localhost:5432/agente_ai
func Open(ctx context.Context, url string) (*Store, error) {
	// Um pool mantém várias conexões abertas e as reaproveita entre consultas.
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("não foi possível conectar ao PostgreSQL: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close encerra as conexões.
func (s *Store) Close() { s.pool.Close() }

// Migrate cria a extensão e as tabelas, se ainda não existirem.
//
// dims é o tamanho dos vetores do modelo de embedding (ex.: 1024). O índice HNSW
// precisa de um tamanho fixo, então trocar para um modelo com outro tamanho exige
// apagar a base e indexar tudo de novo (ver Reset).
func (s *Store) Migrate(ctx context.Context, dims int) error {
	if _, err := s.pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS vector`); err != nil {
		return fmt.Errorf("não foi possível ativar o pgvector (a extensão está instalada?): %w", err)
	}

	// Se a tabela já existe com outro tamanho de vetor, avisamos em vez de quebrar depois.
	var current int
	err := s.pool.QueryRow(ctx, `
		SELECT atttypmod FROM pg_attribute
		WHERE attrelid = to_regclass('chunks') AND attname = 'embedding'`).Scan(&current)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// tabela ainda não existe: segue para criar
	case err != nil:
		return err
	case current != dims:
		// %w "embrulha" o erro sentinela: quem chamar pode testá-lo com errors.Is.
		return fmt.Errorf("%w (vetores de %d dimensões; o modelo atual gera %d)", ErrDimensionMismatch, current, dims)
	}

	_, err = s.pool.Exec(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS documents (
			id         bigserial PRIMARY KEY,
			path       text NOT NULL UNIQUE,
			hash       text NOT NULL,       -- detecta se o arquivo mudou desde a última indexação
			indexed_at timestamptz NOT NULL DEFAULT now()
		);

		CREATE TABLE IF NOT EXISTS chunks (
			id          bigserial PRIMARY KEY,
			document_id bigint NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			chunk_index int    NOT NULL,
			content     text   NOT NULL,
			-- halfvec guarda cada número com meia precisão (16 bits). Ocupa metade do
			-- espaço e o índice HNSW aceita até 4000 dimensões (o tipo vector aceita 2000,
			-- e alguns modelos, como o da NVIDIA, geram 2048).
			embedding   halfvec(%d) NOT NULL,
			-- Coluna gerada para a busca por palavras (full-text), usada na busca híbrida.
			tsv tsvector GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED
		);

		-- HNSW: índice de vizinhos aproximados. Sem ele, cada busca compararia
		-- o vetor da pergunta com TODOS os trechos.
		CREATE INDEX IF NOT EXISTS chunks_embedding_idx ON chunks USING hnsw (embedding halfvec_cosine_ops);
		CREATE INDEX IF NOT EXISTS chunks_tsv_idx ON chunks USING gin (tsv);`, dims))
	return err
}

// Reset apaga todos os documentos e tabelas.
func (s *Store) Reset(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `DROP TABLE IF EXISTS chunks; DROP TABLE IF EXISTS documents;`)
	return err
}

// DocumentHash devolve o hash salvo de um documento, ou "" se ele não foi indexado.
func (s *Store) DocumentHash(ctx context.Context, path string) (string, error) {
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT hash FROM documents WHERE path = $1`, path).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

// SaveDocument grava um documento e seus trechos, substituindo a versão anterior.
// Tudo acontece numa transação: ou grava tudo, ou nada.
func (s *Store) SaveDocument(ctx context.Context, path, hash string, chunks []Chunk) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	// Se algo der errado antes do Commit, o Rollback desfaz tudo.
	// Depois do Commit ele não faz nada, então é seguro deixar no defer.
	defer tx.Rollback(ctx)

	// Apagar o documento apaga os trechos antigos junto (ON DELETE CASCADE).
	if _, err := tx.Exec(ctx, `DELETE FROM documents WHERE path = $1`, path); err != nil {
		return err
	}
	var docID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO documents (path, hash) VALUES ($1, $2) RETURNING id`, path, hash,
	).Scan(&docID); err != nil {
		return err
	}

	// O Batch manda todos os INSERTs numa única ida e volta ao banco.
	batch := &pgx.Batch{}
	for _, c := range chunks {
		batch.Queue(
			`INSERT INTO chunks (document_id, chunk_index, content, embedding) VALUES ($1, $2, $3, $4)`,
			docID, c.Index, c.Content, pgvector.NewHalfVector(c.Embedding),
		)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Ready diz se a base já foi criada (se algum /ingest já rodou).
func (s *Store) Ready(ctx context.Context) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT to_regclass('chunks') IS NOT NULL`).Scan(&exists)
	return exists, err
}

// HybridSearch combina duas buscas e devolve os k trechos mais relevantes:
//
//   - vetorial (semântica): acha trechos com o mesmo SIGNIFICADO da pergunta,
//     mesmo com outras palavras ("lembretes repetidos" ≈ "mensagens duplicadas");
//   - full-text (palavras-chave): acha trechos com os TERMOS exatos da pergunta,
//     ótima para nomes, siglas e códigos ("SEV-1", "goose", "NATS").
//
// Cada uma gera um ranking, e os dois são combinados com Reciprocal Rank Fusion:
// cada trecho ganha 1/(60 + posição) em cada ranking onde aparece. Quem vai bem
// nas duas buscas sobe; quem só aparece numa ainda entra. O 60 é a constante
// usada no artigo original do RRF e suaviza a vantagem das primeiras posições.
//
// keywords são as palavras da pergunta (ver Keywords).
func (s *Store) HybridSearch(ctx context.Context, query []float32, keywords []string, k int) ([]Result, error) {
	const candidates = 20 // quantos trechos cada busca traz antes da fusão
	rows, err := s.pool.Query(ctx, `
		WITH semantic AS (
			SELECT id, row_number() OVER (ORDER BY embedding <=> $1) AS rank
			FROM chunks
			ORDER BY embedding <=> $1
			LIMIT $3
		),
		-- Cada palavra passa pelo phraseto_tsquery, que usa o mesmo parser da indexação
		-- ("sev-1" vira 'sev' <-> '-1', igual ao texto indexado). As palavras são ligadas
		-- por OU (|): com E, o trecho precisaria ter todas as palavras da pergunta.
		keyword_query AS (
			SELECT to_tsquery('simple', string_agg('(' || phraseto_tsquery('simple', t)::text || ')', ' | ')) AS q
			FROM unnest($2::text[]) AS t
			WHERE phraseto_tsquery('simple', t)::text <> ''
		),
		keyword AS (
			SELECT c.id, row_number() OVER (ORDER BY ts_rank_cd(c.tsv, kq.q) DESC) AS rank
			FROM chunks c, keyword_query kq
			WHERE kq.q IS NOT NULL AND c.tsv @@ kq.q
			ORDER BY ts_rank_cd(c.tsv, kq.q) DESC
			LIMIT $3
		)
		SELECT d.path, c.chunk_index, c.content,
		       COALESCE(1.0 / (60 + s.rank), 0) + COALESCE(1.0 / (60 + kw.rank), 0) AS score
		FROM semantic s
		FULL OUTER JOIN keyword kw ON kw.id = s.id
		JOIN chunks c ON c.id = COALESCE(s.id, kw.id)
		JOIN documents d ON d.id = c.document_id
		ORDER BY score DESC
		LIMIT $4`, pgvector.NewHalfVector(query), keywords, candidates, k)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Result, error) {
		var r Result
		err := row.Scan(&r.Path, &r.Index, &r.Content, &r.Score)
		return r, err
	})
}

// Search devolve os k trechos mais parecidos com o vetor da pergunta.
func (s *Store) Search(ctx context.Context, query []float32, k int) ([]Result, error) {
	// <=> é o operador de distância de cosseno do pgvector.
	rows, err := s.pool.Query(ctx, `
		SELECT d.path, c.chunk_index, c.content, c.embedding <=> $1 AS distance
		FROM chunks c JOIN documents d ON d.id = c.document_id
		ORDER BY distance
		LIMIT $2`, pgvector.NewHalfVector(query), k)
	if err != nil {
		return nil, err
	}
	// CollectRows percorre as linhas e monta a lista, fechando o cursor no fim.
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Result, error) {
		var r Result
		err := row.Scan(&r.Path, &r.Index, &r.Content, &r.Distance)
		return r, err
	})
}
