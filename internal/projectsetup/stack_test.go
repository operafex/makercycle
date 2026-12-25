package projectsetup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup/projecttest"

	"github.com/operafex/makercycle/internal/core"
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

// ---------------------------------------------------------------------------
// Task 1 — detectStack
// ---------------------------------------------------------------------------

func TestDetectStackGo(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"go.mod": "module x\n\ngo 1.22\n"})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	projecttest.AssertStack(t, got, projecttest.WantGo)
}

func TestDetectStackGoWithGolangci(t *testing.T) {
	for _, cfg := range []string{".golangci.yml", ".golangci.yaml"} {
		t.Run(cfg, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, map[string]string{"go.mod": "module x\n", cfg: "linters: {}\n"})
			got, ok := DetectStack(root)
			if !ok {
				t.Fatal("esperava stack detectada")
			}
			want := projecttest.WantGo
			want.LintCmd = "golangci-lint run"
			projecttest.AssertStack(t, got, want)
		})
	}
}

func TestDetectStackRailsWithSpec(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"Gemfile":             "source \"https://rubygems.org\"\ngem \"rails\", \"~> 7.1\"\n",
		"spec/spec_helper.rb": "",
	})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Ruby on Rails", TestCmd: "bundle exec rspec", LintCmd: "bundle exec rubocop"})
}

func TestDetectStackRailsWithoutSpec(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"Gemfile": "gem 'rails'\n"})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Ruby on Rails", TestCmd: "bin/rails test", LintCmd: "bundle exec rubocop"})
}

func TestDetectStackGemfileWithoutRailsIsNotDetected(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"Gemfile": "gem 'sinatra'\n"})
	got, ok := DetectStack(root)
	if ok {
		t.Fatalf("Gemfile sem rails não deveria ser detectado, veio %+v", got)
	}
	projecttest.AssertStack(t, got, core.StackConfig{})
}

func TestDetectStackTypeScriptWithTsconfigAndLintScript(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"package.json":  `{"scripts":{"test":"jest","lint":"eslint ."}}`,
		"tsconfig.json": "{}",
	})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	want := projecttest.WantTS
	want.LintCmd = "npm run lint"
	projecttest.AssertStack(t, got, want)
}

func TestDetectStackTypeScriptViaDependency(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"package.json": `{"scripts":{"test":"vitest"},"devDependencies":{"typescript":"^5.4.0"}}`,
	})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	projecttest.AssertStack(t, got, projecttest.WantTS)
}

func TestDetectStackNodeJavaScript(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"package.json": `{"scripts":{"test":"mocha","lint":"eslint ."}}`})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Node.js", TestCmd: "npm test", LintCmd: "npm run lint"})
}

func TestDetectStackInvalidPackageJSON(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"package.json": "{invalid"})
	got, ok := DetectStack(root)
	if !ok {
		t.Fatal("package.json inválido ainda indica projeto Node.js")
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Node.js", TestCmd: "npm test"})
}

func TestDetectStackEmptyDir(t *testing.T) {
	got, ok := DetectStack(t.TempDir())
	if ok {
		t.Fatalf("diretório vazio não deveria ser detectado, veio %+v", got)
	}
	projecttest.AssertStack(t, got, core.StackConfig{})
}

func TestDetectStackMissingRoot(t *testing.T) {
	got, ok := DetectStack(filepath.Join(t.TempDir(), "nao-existe"))
	if ok {
		t.Fatalf("raiz inexistente não deveria ser detectada, veio %+v", got)
	}
	projecttest.AssertStack(t, got, core.StackConfig{})
}

// ---------------------------------------------------------------------------
// Task 2 — loadProjectStack
// ---------------------------------------------------------------------------

func TestLoadProjectStackHappyPath(t *testing.T) {
	p := testutil.WriteEnv(t, "MC_DOCS_DIR=docs\n"+
		"MC_STACK_NAME=\"NestJS + Jest\"\n"+
		"MC_TEST_CMD=\"npm run test\"\n"+
		"MC_TYPE_CMD=\"npx tsc --noEmit\"\n"+
		"MC_LINT_CMD=\"npm run lint\"\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "NestJS + Jest", TestCmd: "npm run test", TypeCmd: "npx tsc --noEmit", LintCmd: "npm run lint"})
}

func TestLoadProjectStackQuotesCommentsAndCRLF(t *testing.T) {
	p := testutil.WriteEnv(t, "# gerado pelo -setup\r\n\r\n"+
		"MC_STACK_NAME='Go'\r\n"+
		"  MC_TEST_CMD = go test ./...  \r\n"+
		"MC_LINT_CMD=\r\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Go", TestCmd: "go test ./..."})
}

func TestLoadProjectStackOptionalKeysAbsent(t *testing.T) {
	p := testutil.WriteEnv(t, "MC_STACK_NAME=Python\nMC_TEST_CMD=pytest\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Python", TestCmd: "pytest"})
}

func TestLoadProjectStackValueWithEquals(t *testing.T) {
	p := testutil.WriteEnv(t, "MC_STACK_NAME=Go\nMC_TEST_CMD=\"go test -run=TestX ./...\"\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.TestCmd != "go test -run=TestX ./..." {
		t.Fatalf("valor com '=' truncado: %q", got.TestCmd)
	}
}

func TestLoadProjectStackDuplicateKeyLastWins(t *testing.T) {
	p := testutil.WriteEnv(t, "MC_STACK_NAME=Antigo\nMC_TEST_CMD=a\nMC_STACK_NAME=Novo\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.Name != "Novo" {
		t.Fatalf("última ocorrência deveria vencer, veio %q", got.Name)
	}
}

func TestLoadProjectStackMalformedLinesIgnored(t *testing.T) {
	p := testutil.WriteEnv(t, "lixo sem igual\nMC_STACK_NAME=Go\n===\nMC_TEST_CMD=go test ./...\n")
	got, err := LoadProjectStack(p)
	if err != nil {
		t.Fatalf("linhas sem chave válida devem ser ignoradas: %v", err)
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Go", TestCmd: "go test ./..."})
}

func TestLoadProjectStackIncomplete(t *testing.T) {
	cases := map[string]string{
		"sem nome":           "MC_DOCS_DIR=docs\nMC_TEST_CMD=go test ./...\n",
		"sem teste":          "MC_STACK_NAME=Go\n",
		"teste vazio":        "MC_STACK_NAME=Go\nMC_TEST_CMD=\"\"\n",
		"nome só com espaço": "MC_STACK_NAME=\"   \"\nMC_TEST_CMD=x\n",
		"arquivo vazio":      "",
		"só lixo":            "%%%\n???\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := LoadProjectStack(testutil.WriteEnv(t, content))
			if !errors.Is(err, ErrProjectStackIncomplete) {
				t.Fatalf("esperava errProjectStackIncomplete, veio %v", err)
			}
			projecttest.AssertStack(t, got, core.StackConfig{})
		})
	}
}
