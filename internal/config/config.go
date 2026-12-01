// Package config guarda as preferências do usuário entre execuções:
// provedor, modelo e chaves de API.
//
// O arquivo fica na pasta de configuração do usuário, FORA do projeto:
//   - Windows: %AppData%\agente-ai\config.json
//   - Linux:   ~/.config/agente-ai/config.json
//   - macOS:   ~/Library/Application Support/agente-ai/config.json
//
// Assim as chaves nunca correm o risco de ir parar no Git.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// DefaultDatabaseURL é o banco usado se nada for configurado: o PostgreSQL local
// com o usuário e a senha padrão de instalação.
const DefaultDatabaseURL = "postgres://postgres:postgres@localhost:5432/agente_ai"

// Config é o conteúdo do arquivo de configuração.
type Config struct {
	Provider string            `json:"provider,omitempty"`
	Model    string            `json:"model,omitempty"`
	Keys     map[string]string `json:"keys,omitempty"` // chave de API por ID de provedor

	// Base de conhecimento (RAG).
	DatabaseURL string    `json:"database_url,omitempty"`
	Embedding   Embedding `json:"embedding,omitzero"`

	path string // onde o arquivo é salvo (não vai para o JSON: campo minúsculo)
}

// Embedding é o provedor e o modelo usados para gerar os vetores dos documentos.
type Embedding struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// DBURL devolve a connection string do banco: variável de ambiente, arquivo ou padrão.
func (c *Config) DBURL() string {
	if v := os.Getenv("AGENTE_DATABASE_URL"); v != "" {
		return v
	}
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	return DefaultDatabaseURL
}

// DefaultPath devolve o caminho padrão do arquivo de configuração.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "agente-ai", "config.json"), nil
}

// Load lê a configuração de path. Se o arquivo ainda não existe, devolve uma vazia.
func Load(path string) (*Config, error) {
	c := &Config{Keys: map[string]string{}, path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil // primeira execução
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, err
	}
	if c.Keys == nil {
		c.Keys = map[string]string{}
	}
	return c, nil
}

// Save grava a configuração no disco.
func (c *Config) Save() error {
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// 0600: só o dono do arquivo pode ler, já que ele contém chaves de API.
	return os.WriteFile(c.path, data, 0o600)
}

// Path devolve onde o arquivo é salvo.
func (c *Config) Path() string { return c.path }

// Key devolve a chave de um provedor. A variável de ambiente, se existir,
// tem prioridade sobre a chave salva no arquivo.
func (c *Config) Key(providerID, envVar string) string {
	if envVar != "" {
		if v := os.Getenv(envVar); v != "" {
			return v
		}
	}
	return c.Keys[providerID]
}
