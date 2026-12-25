package cycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/cycle/cycletest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// slugify — Task 1 (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: S-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// parseJSONUsage — Task 2 (P-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// extractOrEstimateTokens — Task 3 (T-*)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// updateIndexStatus — Task 4 (U-*)
// ---------------------------------------------------------------------------

// setupIndex cria <tmp>/docs/{demands,logs,references} e demands/INDEX.md com o conteúdo dado.
func setupIndex(t *testing.T, content string) (docsDir, indexPath string) {
	t.Helper()
	docsDir = filepath.Join(t.TempDir(), "docs")
	if err := core.EnsureDocsDirs(docsDir); err != nil {
		t.Fatal(err)
	}
	indexPath = filepath.Join(docsDir, "demands", "INDEX.md")
	if err := os.WriteFile(indexPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return docsDir, indexPath
}

func TestUpdateIndexStatus(t *testing.T) {
	// U-H1: apenas a linha da demanda alvo muda.
	docs, index := setupIndex(t, cycletest.IndexHeader+cycletest.IndexRow("2026-01-01-x.md", "IN_PROGRESS")+cycletest.IndexRow("2026-01-01-y.md", "IN_PROGRESS"))
	UpdateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
	want := cycletest.IndexHeader + cycletest.IndexRow("2026-01-01-x.md", "APPROVED") + cycletest.IndexRow("2026-01-01-y.md", "IN_PROGRESS")
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("índice inesperado:\n got:\n%s\n want:\n%s", got, want)
	}
}

func TestUpdateIndexStatusUnicodeFileName(t *testing.T) {
	// U-H2: nome com acentos (como as demandas reais).
	file := "2026-11-15-criar-testes-unitários.md"
	docs, index := setupIndex(t, cycletest.IndexHeader+cycletest.IndexRow(file, "IN_PROGRESS"))
	UpdateIndexStatus(filepath.Join(docs, "demands", file), "FAILED")
	if got := testutil.ReadString(t, index); got != cycletest.IndexHeader+cycletest.IndexRow(file, "FAILED") {
		t.Errorf("linha unicode não atualizada:\n%s", got)
	}
}

func TestUpdateIndexStatusUpdatesAllInProgressRowsOfSameDemand(t *testing.T) {
	// U-E1: demanda re-executada aparece 2x no índice → ambas atualizadas.
	f := "2026-01-01-x.md"
	docs, index := setupIndex(t, cycletest.IndexHeader+cycletest.IndexRow(f, "IN_PROGRESS")+cycletest.IndexRow(f, "IN_PROGRESS"))
	UpdateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != cycletest.IndexHeader+cycletest.IndexRow(f, "APPROVED")+cycletest.IndexRow(f, "APPROVED") {
		t.Errorf("todas as linhas IN_PROGRESS deveriam mudar:\n%s", got)
	}
}

func TestUpdateIndexStatusDoesNotTouchFinalizedRows(t *testing.T) {
	// U-E2: linhas já finalizadas (sem IN_PROGRESS) permanecem intactas.
	f := "2026-01-01-x.md"
	content := cycletest.IndexHeader + cycletest.IndexRow(f, "FAILED") + cycletest.IndexRow(f, "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	UpdateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != cycletest.IndexHeader+cycletest.IndexRow(f, "FAILED")+cycletest.IndexRow(f, "APPROVED") {
		t.Errorf("linha finalizada foi alterada:\n%s", got)
	}
}

func TestUpdateIndexStatusNoSuffixCollision(t *testing.T) {
	// U-E3: "x.md" não pode casar com "2026-01-01-x.md".
	content := cycletest.IndexHeader + cycletest.IndexRow("2026-01-01-x.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	UpdateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("demanda com sufixo igual foi alterada indevidamente:\n%s", got)
	}
}

func TestUpdateIndexStatusPreservesLayout(t *testing.T) {
	// U-E4: CRLF e ausência de newline final preservados byte a byte.
	f := "2026-01-01-x.md"
	content := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |"
	docs, index := setupIndex(t, content)
	UpdateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `APPROVED` |"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("layout alterado:\n got %q\nwant %q", got, want)
	}
}

func TestUpdateIndexStatusReplacesOnlyFirstStatusToken(t *testing.T) {
	// U-E5: se a descrição contiver `IN_PROGRESS`, só a 1ª ocorrência da linha muda (comportamento atual).
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` | nota `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, cycletest.IndexHeader+row)
	UpdateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := cycletest.IndexHeader + "| d | [`" + f + "`](demands/" + f + ") | `APPROVED` | nota `IN_PROGRESS` |\n"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateIndexStatusNoMatchDoesNotRewrite(t *testing.T) {
	// U-X2: sem linha correspondente → arquivo não é regravado (mtime intacto).
	content := cycletest.IndexHeader + cycletest.IndexRow("2026-01-01-y.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(index, old, old); err != nil {
		t.Fatal(err)
	}
	UpdateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
	fi, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old) {
		t.Errorf("índice regravado sem necessidade (mtime %v != %v)", fi.ModTime(), old)
	}
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("conteúdo alterado:\n%s", got)
	}
}

func TestUpdateIndexStatusEmptyDemandPathIsNoop(t *testing.T) {
	// U-X3: demandPath vazio não pode alterar nada (nem um índice no cwd).
	content := cycletest.IndexHeader + cycletest.IndexRow("2026-01-01-x.md", "IN_PROGRESS")
	_, index := setupIndex(t, content)
	UpdateIndexStatus("", "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("conteúdo alterado:\n%s", got)
	}
}

func TestUpdateIndexStatusRejectsBlankStatus(t *testing.T) {
	// U-R1 (RED): status vazio/só espaços corromperia a tabela com "``";
	// deve ser no-op e manter `IN_PROGRESS`.
	f := "2026-01-01-x.md"
	content := cycletest.IndexHeader + cycletest.IndexRow(f, "IN_PROGRESS")
	for _, status := range []string{"", "   "} {
		docs, index := setupIndex(t, content)
		UpdateIndexStatus(filepath.Join(docs, "demands", f), status)
		if got := testutil.ReadString(t, index); got != content {
			t.Errorf("status %q alterou o índice:\n%s", status, got)
		}
	}
}

func TestUpdateIndexStatusLegacyDemandsLink(t *testing.T) {
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, cycletest.IndexHeader+row)
	UpdateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); !strings.Contains(got, "`APPROVED`") {
		t.Errorf("link legado não atualizado:\n%s", got)
	}
}

// ---------------------------------------------------------------------------
// Telemetria CSV relacional: runs.csv (1 linha por execução) e events.csv (1 linha por etapa)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// -ref: arquivos de referência para enriquecer a demanda
// ---------------------------------------------------------------------------
