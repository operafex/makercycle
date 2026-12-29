package setupflow

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R4.5 — dicas de crescimento (HN-*)
// ---------------------------------------------------------------------------

// hnGrow deixa o projeto "grande" pelo sinal de arquivos longos.
func hnGrow(t *testing.T) {
	t.Helper()
	big := strings.Repeat("x\n", 1001)
	testutil.WriteFiles(t, ".", map[string]string{"a.go": big, "b.go": big, "c.go": big})
}

// HN-H1 (critério 30): projeto grande sem opções mostra a dica uma única vez e grava o marcador.
func TestTaskHintLargeProjectOnce(t *testing.T) {
	testutil.ChdirTemp(t)
	hnGrow(t)
	got := TaskHint(true, "docs")
	if !strings.HasPrefix(got, "[DICA] O projeto cresceu (3 arquivos, 3 mil linhas") || !strings.Contains(got, "makercycle -setup") || strings.Contains(got, "\n") {
		t.Errorf("dica = %q", got)
	}
	if !projectsetup.IsFile(HintsPath) || HintsPath != ".makercycle/state/HINTS" {
		t.Errorf("marcador ausente em %s", HintsPath)
	}
	if got = TaskHint(true, "docs"); got != "" {
		t.Errorf("a dica não se repete: %q", got)
	}
}

// HN-H2: contexto inicial com código presente; no máximo uma dica por execução, uma vez por situação.
func TestTaskHintInitialContext(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{"docs/PROJECT_CONTEXT.md": InitialContextMarker + "\n# x\n"})
	if got := TaskHint(true, "docs"); got != "" {
		t.Errorf("sem código não há dica: %q", got)
	}
	hnGrow(t)
	first, second, third := TaskHint(true, "docs"), TaskHint(true, "docs"), TaskHint(true, "docs")
	if !strings.Contains(first, "cresceu") || second != "[DICA] O contexto do projeto ainda é o inicial. makercycle -setup faz o SCOUT atualizá-lo." || third != "" {
		t.Errorf("dicas = %q, %q, %q", first, second, third)
	}
}

// HN-E1: sem terminal, com opção já definida ou em projeto pequeno, nada é impresso nem gravado.
func TestTaskHintSilentCases(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{"a.go": "x\n"})
	if got := TaskHint(true, "docs"); got != "" {
		t.Errorf("projeto pequeno: %q", got)
	}
	hnGrow(t)
	if got := TaskHint(false, "docs"); got != "" {
		t.Errorf("sem terminal: %q", got)
	}
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: "MC_GRAPH_ENABLED=\"false\"\n"})
	if got := TaskHint(true, "docs"); got != "" {
		t.Errorf("com opção definida: %q", got)
	}
	if projectsetup.IsFile(HintsPath) {
		t.Error("sem dica não há marcador")
	}
}

// HN-X1: se o marcador não puder ser gravado, a dica não aparece (senão se repetiria para sempre) e nada falha.
func TestTaskHintUnwritableMarker(t *testing.T) {
	testutil.ChdirTemp(t)
	hnGrow(t)
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/state": "arquivo no lugar da pasta"})
	if got := TaskHint(true, "docs"); got != "" {
		t.Errorf("dica = %q", got)
	}
}
