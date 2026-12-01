package config

import (
	"path/filepath"
	"testing"
)

func TestSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")

	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Provider != "" || len(c.Keys) != 0 {
		t.Fatalf("primeira execução deveria vir vazia: %+v", c)
	}

	c.Provider, c.Model = "nvidia", "meta/llama-3.3-70b-instruct"
	c.Keys["nvidia"] = "nvapi-teste"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "nvidia" || got.Model != "meta/llama-3.3-70b-instruct" || got.Keys["nvidia"] != "nvapi-teste" {
		t.Errorf("configuração lida diferente da salva: %+v", got)
	}
}

func TestKeyPrefersEnv(t *testing.T) {
	c := &Config{Keys: map[string]string{"nvidia": "do-arquivo"}}

	t.Setenv("NVIDIA_API_KEY", "")
	if got := c.Key("nvidia", "NVIDIA_API_KEY"); got != "do-arquivo" {
		t.Errorf("sem variável de ambiente: %q", got)
	}

	t.Setenv("NVIDIA_API_KEY", "do-ambiente")
	if got := c.Key("nvidia", "NVIDIA_API_KEY"); got != "do-ambiente" {
		t.Errorf("variável de ambiente deveria ter prioridade: %q", got)
	}
}
