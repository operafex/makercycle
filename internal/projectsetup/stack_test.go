package projectsetup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

func TestDetectStackLintOnlyFromScripts(t *testing.T) {
	root := t.TempDir()
	// "lint" aparece como valor e como chave fora de "scripts": não conta.
	testutil.WriteFiles(t, root, map[string]string{"package.json": `{"name":"lint","config":{"lint":true},"scripts":{"test":"jest"}}`})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	if got.LintCmd != "" {
		t.Fatalf("LintCmd deveria ser vazio sem scripts.lint, veio %q", got.LintCmd)
	}
}

func TestDetectStackPriorityGoOverRailsAndNode(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"go.mod":       "module x\n",
		"Gemfile":      "gem 'rails'\n",
		"package.json": `{"scripts":{"test":"jest"}}`,
	})
	got, _ := DetectStack(root)
	if got.Name != "Go" {
		t.Fatalf("go.mod deve ter prioridade, veio %q", got.Name)
	}
}

func TestDetectStackPriorityRailsOverNode(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"Gemfile":      "gem 'rails'\n",
		"package.json": `{"scripts":{"test":"jest"}}`,
	})
	got, _ := DetectStack(root)
	if got.Name != "Ruby on Rails" {
		t.Fatalf("Gemfile com rails deve ter prioridade sobre package.json, veio %q", got.Name)
	}
}

func TestDetectStackIgnoresMarkerDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := DetectStack(root); ok {
		t.Fatal("go.mod como diretório não deveria indicar projeto Go")
	}
}

func TestLoadProjectStackMissingFile(t *testing.T) {
	_, err := LoadProjectStack(filepath.Join(t.TempDir(), "project.env"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("esperava erro fs.ErrNotExist, veio %v", err)
	}
}

func TestLoadProjectStackPathIsDirectory(t *testing.T) {
	if _, err := LoadProjectStack(t.TempDir()); err == nil {
		t.Fatal("diretório no lugar do arquivo deveria retornar erro")
	}
}

func TestErrProjectStackIncompleteMentionsKeys(t *testing.T) {
	msg := ErrProjectStackIncomplete.Error()
	if !strings.Contains(msg, "MC_STACK_NAME") || !strings.Contains(msg, "MC_TEST_CMD") {
		t.Fatalf("mensagem deve citar as chaves obrigatórias: %q", msg)
	}
}
