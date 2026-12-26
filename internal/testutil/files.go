// Package testutil reúne helpers de teste compartilhados entre os pacotes do makercycle.
package testutil

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
)

// ReadString lê o arquivo inteiro ou falha o teste.
func ReadString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ChdirTemp muda para um diretório temporário e volta ao original ao fim do teste.
func ChdirTemp(t *testing.T) string {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	return dir
}

// ReadCSV lê um CSV inteiro, falhando o teste se alguma linha tiver número de colunas diferente.
func ReadCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll() // também valida que todas as linhas têm o mesmo nº de colunas
	if err != nil {
		t.Fatalf("CSV inválido em %s: %v", path, err)
	}
	return rows
}

// WriteTestFile grava um arquivo criando os diretórios intermediários.
func WriteTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// RepoRoot devolve a raiz do repositório (a pasta do go.mod mais próxima, subindo a partir do diretório atual).
func RepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod não encontrado acima do diretório de teste")
		}
		dir = parent
	}
}

// ReadRepoFile lê um arquivo versionado do repositório; caminhos relativos valem a partir da raiz,
// de qualquer pacote.
func ReadRepoFile(t *testing.T, path string) string {
	t.Helper()
	full := path
	if !filepath.IsAbs(path) {
		full = filepath.Join(RepoRoot(t), path)
	}
	b, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("lendo %s: %v", path, err)
	}
	return string(b)
}

// writeFiles cria arquivos (e diretórios pais) relativos a root.
// WriteFiles grava vários arquivos (caminho relativo a dir -> conteúdo).
func WriteFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
