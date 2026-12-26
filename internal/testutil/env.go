package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

// FakeGetenv devolve um getenv injetável baseado em mapa (chave ausente => "").
func FakeGetenv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func WriteEnv(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "project.env")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
