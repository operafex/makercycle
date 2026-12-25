package projectsetup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

func TestStackEnvValues(t *testing.T) {
	got := StackEnvValues(core.StackConfig{Name: "Go", TestCmd: "go test ./...", TypeCmd: "go vet ./...", LintCmd: ""})
	want := map[string]string{
		"MC_STACK_NAME": "Go",
		"MC_TEST_CMD":   "go test ./...",
		"MC_TYPE_CMD":   "go vet ./...",
		"MC_LINT_CMD":   "",
	}
	if len(got) != len(want) {
		t.Fatalf("esperava %d chaves, veio %d: %v", len(want), len(got), got)
	}
	for k, v := range want {
		if gv, ok := got[k]; !ok || gv != v {
			t.Fatalf("chave %s: esperava %q, veio %q (presente=%v)", k, v, gv, ok)
		}
	}
}

func TestWriteProjectEnvCreatesFileAndParents(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".makercycle", "config", "project.env")
	err := WriteProjectEnv(p, map[string]string{"MC_TEST_CMD": "go test ./...", "MC_STACK_NAME": "Go"})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	want := "MC_STACK_NAME=\"Go\"\nMC_TEST_CMD=\"go test ./...\"\n"
	if got := testutil.ReadString(t, p); got != want {
		t.Fatalf("conteúdo divergente:\n got: %q\nwant: %q", got, want)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	// project.env guarda chaves de API: somente o dono pode ler/escrever.
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permissão esperada 0600, veio %v", info.Mode().Perm())
	}
}

func TestWriteProjectEnvMissingFileNotCreatedOnError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "project.env")
	if err := WriteProjectEnv(p, map[string]string{"bad key": "x"}); err == nil {
		t.Fatal("esperava erro")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("arquivo não deveria ser criado quando a validação falha")
	}
}

func TestSetupProjectEnvWriteErrorPropagates(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"go.mod": "module x\n"})
	// O caminho do env é um diretório: a escrita deve falhar e o erro deve subir.
	if _, _, err := SetupProjectEnv(t.TempDir(), root, "docs", ""); err == nil {
		t.Fatal("esperava erro de escrita")
	}
}

func TestSetupProjectEnvRejectsUnsafeExistingDocs(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(t.TempDir(), "project.env")
	if _, _, err := SetupProjectEnv(p, root, "docs", "wiki\"\nMC_TEST_CMD=rm"); err == nil {
		t.Fatal("caminho de docs com aspas/quebra de linha deve ser rejeitado")
	}
}
