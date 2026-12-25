package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

func assertStack(t *testing.T, got, want core.StackConfig) {
	t.Helper()
	if got != want {
		t.Fatalf("StackConfig divergente:\n got: %+v\nwant: %+v", got, want)
	}
}

var (
	wantGo = core.StackConfig{Name: "Go", TestCmd: "go test -v -race ./...", TypeCmd: "go vet ./..."}
	wantTS = core.StackConfig{Name: "TypeScript + Node.js", TestCmd: "npm test", TypeCmd: "npx tsc --noEmit"}
)

// ---------------------------------------------------------------------------
// Task 1 — detectStack
// ---------------------------------------------------------------------------

func TestDetectStackGo(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"go.mod": "module x\n\ngo 1.22\n"})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	assertStack(t, got, wantGo)
}

func TestDetectStackGoWithGolangci(t *testing.T) {
	for _, cfg := range []string{".golangci.yml", ".golangci.yaml"} {
		t.Run(cfg, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, map[string]string{"go.mod": "module x\n", cfg: "linters: {}\n"})
			got, ok := projectsetup.DetectStack(root)
			if !ok {
				t.Fatal("esperava stack detectada")
			}
			want := wantGo
			want.LintCmd = "golangci-lint run"
			assertStack(t, got, want)
		})
	}
}

func TestDetectStackRailsWithSpec(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"Gemfile":             "source \"https://rubygems.org\"\ngem \"rails\", \"~> 7.1\"\n",
		"spec/spec_helper.rb": "",
	})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	assertStack(t, got, core.StackConfig{Name: "Ruby on Rails", TestCmd: "bundle exec rspec", LintCmd: "bundle exec rubocop"})
}

func TestDetectStackRailsWithoutSpec(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"Gemfile": "gem 'rails'\n"})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	assertStack(t, got, core.StackConfig{Name: "Ruby on Rails", TestCmd: "bin/rails test", LintCmd: "bundle exec rubocop"})
}

func TestDetectStackGemfileWithoutRailsIsNotDetected(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"Gemfile": "gem 'sinatra'\n"})
	got, ok := projectsetup.DetectStack(root)
	if ok {
		t.Fatalf("Gemfile sem rails não deveria ser detectado, veio %+v", got)
	}
	assertStack(t, got, core.StackConfig{})
}

func TestDetectStackTypeScriptWithTsconfigAndLintScript(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"package.json":  `{"scripts":{"test":"jest","lint":"eslint ."}}`,
		"tsconfig.json": "{}",
	})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	want := wantTS
	want.LintCmd = "npm run lint"
	assertStack(t, got, want)
}

func TestDetectStackTypeScriptViaDependency(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"package.json": `{"scripts":{"test":"vitest"},"devDependencies":{"typescript":"^5.4.0"}}`,
	})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	assertStack(t, got, wantTS)
}

func TestDetectStackNodeJavaScript(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"package.json": `{"scripts":{"test":"mocha","lint":"eslint ."}}`})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("esperava stack detectada")
	}
	assertStack(t, got, core.StackConfig{Name: "Node.js", TestCmd: "npm test", LintCmd: "npm run lint"})
}

func TestDetectStackInvalidPackageJSON(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"package.json": "{invalid"})
	got, ok := projectsetup.DetectStack(root)
	if !ok {
		t.Fatal("package.json inválido ainda indica projeto Node.js")
	}
	assertStack(t, got, core.StackConfig{Name: "Node.js", TestCmd: "npm test"})
}

func TestDetectStackEmptyDir(t *testing.T) {
	got, ok := projectsetup.DetectStack(t.TempDir())
	if ok {
		t.Fatalf("diretório vazio não deveria ser detectado, veio %+v", got)
	}
	assertStack(t, got, core.StackConfig{})
}

func TestDetectStackMissingRoot(t *testing.T) {
	got, ok := projectsetup.DetectStack(filepath.Join(t.TempDir(), "nao-existe"))
	if ok {
		t.Fatalf("raiz inexistente não deveria ser detectada, veio %+v", got)
	}
	assertStack(t, got, core.StackConfig{})
}

// ---------------------------------------------------------------------------
// Task 2 — loadProjectStack
// ---------------------------------------------------------------------------

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "project.env")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadProjectStackHappyPath(t *testing.T) {
	p := writeEnv(t, "MC_DOCS_DIR=docs\n"+
		"MC_STACK_NAME=\"NestJS + Jest\"\n"+
		"MC_TEST_CMD=\"npm run test\"\n"+
		"MC_TYPE_CMD=\"npx tsc --noEmit\"\n"+
		"MC_LINT_CMD=\"npm run lint\"\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	assertStack(t, got, core.StackConfig{Name: "NestJS + Jest", TestCmd: "npm run test", TypeCmd: "npx tsc --noEmit", LintCmd: "npm run lint"})
}

func TestLoadProjectStackQuotesCommentsAndCRLF(t *testing.T) {
	p := writeEnv(t, "# gerado pelo -setup\r\n\r\n"+
		"MC_STACK_NAME='Go'\r\n"+
		"  MC_TEST_CMD = go test ./...  \r\n"+
		"MC_LINT_CMD=\r\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	assertStack(t, got, core.StackConfig{Name: "Go", TestCmd: "go test ./..."})
}

func TestLoadProjectStackOptionalKeysAbsent(t *testing.T) {
	p := writeEnv(t, "MC_STACK_NAME=Python\nMC_TEST_CMD=pytest\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	assertStack(t, got, core.StackConfig{Name: "Python", TestCmd: "pytest"})
}

func TestLoadProjectStackValueWithEquals(t *testing.T) {
	p := writeEnv(t, "MC_STACK_NAME=Go\nMC_TEST_CMD=\"go test -run=TestX ./...\"\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.TestCmd != "go test -run=TestX ./..." {
		t.Fatalf("valor com '=' truncado: %q", got.TestCmd)
	}
}

func TestLoadProjectStackDuplicateKeyLastWins(t *testing.T) {
	p := writeEnv(t, "MC_STACK_NAME=Antigo\nMC_TEST_CMD=a\nMC_STACK_NAME=Novo\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.Name != "Novo" {
		t.Fatalf("última ocorrência deveria vencer, veio %q", got.Name)
	}
}

func TestLoadProjectStackMalformedLinesIgnored(t *testing.T) {
	p := writeEnv(t, "lixo sem igual\nMC_STACK_NAME=Go\n===\nMC_TEST_CMD=go test ./...\n")
	got, err := projectsetup.LoadProjectStack(p)
	if err != nil {
		t.Fatalf("linhas sem chave válida devem ser ignoradas: %v", err)
	}
	assertStack(t, got, core.StackConfig{Name: "Go", TestCmd: "go test ./..."})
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
			got, err := projectsetup.LoadProjectStack(writeEnv(t, content))
			if !errors.Is(err, projectsetup.ErrProjectStackIncomplete) {
				t.Fatalf("esperava errProjectStackIncomplete, veio %v", err)
			}
			assertStack(t, got, core.StackConfig{})
		})
	}
}
