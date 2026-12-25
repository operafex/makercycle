package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/runlog"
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

const indexHeader = "# Índice\n\n| Data | Stack | Demanda | Arquivo | Status |\n| :--- | :--- | :--- | :--- | :--- |\n"

func indexRow(file, status string) string {
	return "| 2026-01-01 | Go | d | [`" + file + "`](" + file + ") | `" + status + "` |\n"
}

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
	docs, index := setupIndex(t, indexHeader+indexRow("2026-01-01-x.md", "IN_PROGRESS")+indexRow("2026-01-01-y.md", "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
	want := indexHeader + indexRow("2026-01-01-x.md", "APPROVED") + indexRow("2026-01-01-y.md", "IN_PROGRESS")
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("índice inesperado:\n got:\n%s\n want:\n%s", got, want)
	}
}

func TestUpdateIndexStatusUnicodeFileName(t *testing.T) {
	// U-H2: nome com acentos (como as demandas reais).
	file := "2026-11-15-criar-testes-unitários.md"
	docs, index := setupIndex(t, indexHeader+indexRow(file, "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", file), "FAILED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(file, "FAILED") {
		t.Errorf("linha unicode não atualizada:\n%s", got)
	}
}

func TestUpdateIndexStatusUpdatesAllInProgressRowsOfSameDemand(t *testing.T) {
	// U-E1: demanda re-executada aparece 2x no índice → ambas atualizadas.
	f := "2026-01-01-x.md"
	docs, index := setupIndex(t, indexHeader+indexRow(f, "IN_PROGRESS")+indexRow(f, "IN_PROGRESS"))
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(f, "APPROVED")+indexRow(f, "APPROVED") {
		t.Errorf("todas as linhas IN_PROGRESS deveriam mudar:\n%s", got)
	}
}

func TestUpdateIndexStatusDoesNotTouchFinalizedRows(t *testing.T) {
	// U-E2: linhas já finalizadas (sem IN_PROGRESS) permanecem intactas.
	f := "2026-01-01-x.md"
	content := indexHeader + indexRow(f, "FAILED") + indexRow(f, "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); got != indexHeader+indexRow(f, "FAILED")+indexRow(f, "APPROVED") {
		t.Errorf("linha finalizada foi alterada:\n%s", got)
	}
}

func TestUpdateIndexStatusNoSuffixCollision(t *testing.T) {
	// U-E3: "x.md" não pode casar com "2026-01-01-x.md".
	content := indexHeader + indexRow("2026-01-01-x.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("demanda com sufixo igual foi alterada indevidamente:\n%s", got)
	}
}

func TestUpdateIndexStatusPreservesLayout(t *testing.T) {
	// U-E4: CRLF e ausência de newline final preservados byte a byte.
	f := "2026-01-01-x.md"
	content := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |"
	docs, index := setupIndex(t, content)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := "# Índice\r\n| a | [`" + f + "`](demands/" + f + ") | `APPROVED` |"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("layout alterado:\n got %q\nwant %q", got, want)
	}
}

func TestUpdateIndexStatusReplacesOnlyFirstStatusToken(t *testing.T) {
	// U-E5: se a descrição contiver `IN_PROGRESS`, só a 1ª ocorrência da linha muda (comportamento atual).
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` | nota `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, indexHeader+row)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	want := indexHeader + "| d | [`" + f + "`](demands/" + f + ") | `APPROVED` | nota `IN_PROGRESS` |\n"
	if got := testutil.ReadString(t, index); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestUpdateIndexStatusMissingIndexIsNoop(t *testing.T) {
	// U-X1: sem demands/INDEX.md → não cria arquivo nem entra em pânico.
	docs := filepath.Join(t.TempDir(), "docs")
	if err := core.EnsureDocsDirs(docs); err != nil {
		t.Fatal(err)
	}
	updateIndexStatus(filepath.Join(docs, "demands", "x.md"), "APPROVED")
	if _, err := os.Stat(filepath.Join(docs, "demands", "INDEX.md")); !os.IsNotExist(err) {
		t.Errorf("índice não deveria ser criado: %v", err)
	}
}

func TestUpdateIndexStatusNoMatchDoesNotRewrite(t *testing.T) {
	// U-X2: sem linha correspondente → arquivo não é regravado (mtime intacto).
	content := indexHeader + indexRow("2026-01-01-y.md", "IN_PROGRESS")
	docs, index := setupIndex(t, content)
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(index, old, old); err != nil {
		t.Fatal(err)
	}
	updateIndexStatus(filepath.Join(docs, "demands", "2026-01-01-x.md"), "APPROVED")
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
	content := indexHeader + indexRow("2026-01-01-x.md", "IN_PROGRESS")
	_, index := setupIndex(t, content)
	updateIndexStatus("", "APPROVED")
	if got := testutil.ReadString(t, index); got != content {
		t.Errorf("conteúdo alterado:\n%s", got)
	}
}

func TestUpdateIndexStatusRejectsBlankStatus(t *testing.T) {
	// U-R1 (RED): status vazio/só espaços corromperia a tabela com "``";
	// deve ser no-op e manter `IN_PROGRESS`.
	f := "2026-01-01-x.md"
	content := indexHeader + indexRow(f, "IN_PROGRESS")
	for _, status := range []string{"", "   "} {
		docs, index := setupIndex(t, content)
		updateIndexStatus(filepath.Join(docs, "demands", f), status)
		if got := testutil.ReadString(t, index); got != content {
			t.Errorf("status %q alterou o índice:\n%s", status, got)
		}
	}
}

func TestRegisterDemandLinksLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	logName := "2026-11-15_163000-criar-x.log"
	demandPath := registerDemandInDocs(dir, "Go", "Criar x", "F1:opus", logName, nil)

	b, err := os.ReadFile(demandPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "- **Log de Execução:** [`" + logName + "`](../logs/" + logName + ")"
	if !strings.Contains(string(b), want) {
		t.Errorf("vínculo do log ausente em %s:\n%s", demandPath, b)
	}
	if strings.Contains(string(b), "Detalhamento por") || !strings.Contains(string(b), "## Descrição Original") {
		t.Errorf("estrutura da demanda alterada:\n%s", b)
	}

	idx, _ := os.ReadFile(filepath.Join(dir, "demands", "INDEX.md"))
	lines := strings.Split(strings.TrimSpace(string(idx)), "\n")
	if !strings.HasPrefix(lines[2], "| Data | Stack | Demanda | Arquivo | Status |") {
		t.Errorf("cabeçalho do índice alterado: %q", lines[2])
	}
	row := lines[len(lines)-1]
	if n := strings.Count(row, "|"); n != 6 { // 5 colunas
		t.Errorf("linha do índice deve ter 5 colunas, tem %d separadores: %q", n, row)
	}
	if strings.Contains(row, "logs/") {
		t.Errorf("índice não deve citar o log: %q", row)
	}

	// Status da demanda continua sincronizado com o índice.
	updateDemandStatus(demandPath, "APPROVED", 1, core.TokenStats{Total: 1})
	idx, _ = os.ReadFile(filepath.Join(dir, "demands", "INDEX.md"))
	if !strings.Contains(string(idx), "`APPROVED`") {
		t.Errorf("índice não sincronizado:\n%s", idx)
	}
}

func TestRegisterDemandExistingFileGetsNewLogLink(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-a.log", nil)
	registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil)
	registerDemandInDocs(dir, "Go", "Mesma demanda", "m", "log-b.log", nil) // idempotente
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), "(../logs/log-a.log)") || strings.Count(string(b), "(../logs/log-b.log)") != 1 {
		t.Errorf("vínculos de log incorretos:\n%s", b)
	}
}

func TestRegisterDemandWithoutLogOmitsField(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	p := registerDemandInDocs(dir, "Go", "Sem log", "m", "", nil)
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "Log de Execução") {
		t.Errorf("campo de log não deveria existir:\n%s", b)
	}
}

func TestSpinnerDoesNotInterfereWithCapture(t *testing.T) {
	var buf bytes.Buffer
	var out string
	core.WithSpinnerTo(&buf, true, "x", func() {
		out, _ = runShellCommand("echo olá")
	})
	if strings.TrimSpace(out) != "olá" || strings.Contains(out, "\033") {
		t.Errorf("captura contaminada: %q", out)
	}
}

func TestAgentLabelAndHeader(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: "claude", Model: "opus", Skill: "superpowers"}
	if got := agentLabel(a); got != "ETAPA 1: PLAN — PLANNER | opus" {
		t.Errorf("label = %q", got)
	}
	h := runlog.BuildRunHeader(core.StackConfig{Name: "Go", TestCmd: "go test ./..."}, []core.AgentBinding{a}, "", "", 1, 3, "docs")
	for _, want := range []string{"Stack: Go", "go test ./...", `modelo="opus"`, `skill="superpowers"`, "Demanda: (sem demanda)"} {
		if !strings.Contains(h, want) {
			t.Errorf("cabeçalho sem %q:\n%s", want, h)
		}
	}
}

func TestRunAgentLogsPromptAndFullResponse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := runlog.InitRunLog(dir, "stage3")
	if err != nil {
		t.Fatal(err)
	}
	prev := runlog.Current
	runlog.Current = l
	defer func() { runlog.Current = prev }()

	// "echo" faz o papel do binário do agente: devolve os argumentos (inclui o prompt) como resposta.
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "echo", Model: "m1"}
	stats, err := runAgent(a, "PROMPT-UNICO-123", false)
	l.Close()
	if err != nil || stats.Total <= 0 {
		t.Fatalf("stats=%+v err=%v", stats, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
	got := string(b)
	for _, want := range []string{"PROMPT ENVIADO — ETAPA 3: MAKE — MAKER | m1", "RESPOSTA RECEBIDA", "--model m1 -p PROMPT-UNICO-123", "concluído em"} {
		if !strings.Contains(got, want) {
			t.Errorf("log sem %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\033") {
		t.Error("log com ANSI")
	}
}

func TestAgentLabelUsesEtapa(t *testing.T) {
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Model: "m"}
	if got := agentLabel(a); got != "ETAPA 3: MAKE — MAKER | m" {
		t.Errorf("label = %q", got)
	}
}

func TestUpdateIndexStatusLegacyDemandsLink(t *testing.T) {
	f := "2026-01-01-x.md"
	row := "| d | [`" + f + "`](demands/" + f + ") | `IN_PROGRESS` |\n"
	docs, index := setupIndex(t, indexHeader+row)
	updateIndexStatus(filepath.Join(docs, "demands", f), "APPROVED")
	if got := testutil.ReadString(t, index); !strings.Contains(got, "`APPROVED`") {
		t.Errorf("link legado não atualizado:\n%s", got)
	}
}

// ---------------------------------------------------------------------------
// Telemetria CSV relacional: runs.csv (1 linha por execução) e events.csv (1 linha por etapa)
// ---------------------------------------------------------------------------

func TestUpdateDemandStatusHasNoBreakdownLine(t *testing.T) {
	dir := t.TempDir()
	p := registerDemandInDocs(dir, "Go", "Criar y", "F1:opus", "", nil)
	updateDemandStatus(p, "APPROVED", 2, core.TokenStats{Input: 1, Output: 2, Total: 3})
	got := testutil.ReadString(t, p)
	for _, w := range []string{"- **Status:** `APPROVED`", "- **Tentativas:** `2`", "- **Tokens Totais:** `1 in / 2 out (3 total)`"} {
		if !strings.Contains(got, w) {
			t.Errorf("faltou %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, "Detalhamento") {
		t.Errorf("linha de detalhamento não deveria existir:\n%s", got)
	}
}

// ---------------------------------------------------------------------------
// -ref: arquivos de referência para enriquecer a demanda
// ---------------------------------------------------------------------------

func TestResolveReferences(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join("docs", "references"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"docs/references/auth.md", "notas.txt"} {
		if err := os.WriteFile(f, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := resolveReferences([]string{"auth.md", "./docs/references/auth.md", "notas.txt"}, "docs")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"docs/references/auth.md", "notas.txt"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %v; want %v (nome curto em references/, duplicata removida, caminho direto)", got, want)
	}
	if got, err := resolveReferences(nil, "docs"); err != nil || len(got) != 0 {
		t.Errorf("sem refs: got %v err=%v", got, err)
	}
}

func TestResolveReferencesErrors(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join("docs", "references"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, in string }{{"inexistente", "nao-existe.md"}, {"vazio", "  "}, {"diretorio", "docs/references"}} {
		if _, err := resolveReferences([]string{c.in}, "docs"); err == nil {
			t.Errorf("%s: esperava erro para %q", c.name, c.in)
		}
	}
}

func TestReferencesPrompt(t *testing.T) {
	if referencesPrompt(nil) != "" {
		t.Error("sem refs, o prompt não deve mudar")
	}
	got := referencesPrompt([]string{"docs/references/a.md", "b.md"})
	if !strings.Contains(got, "@docs/references/a.md, @b.md.") {
		t.Errorf("prompt sem as referências: %q", got)
	}
}

func TestRegisterDemandListsReferences(t *testing.T) {
	dir := t.TempDir()
	refs := []string{"docs/references/auth.md", "openapi.yaml"}
	p := registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", refs)
	got := testutil.ReadString(t, p)
	if !strings.Contains(got, "- **Referências:** `docs/references/auth.md`, `openapi.yaml`\n") {
		t.Errorf("linha de referências ausente:\n%s", got)
	}
	if strings.Index(got, "- **Referências:**") > strings.Index(got, "## Descrição Original") {
		t.Errorf("referências devem ficar no cabeçalho da demanda:\n%s", got)
	}

	// Nova execução no mesmo dia: só as referências inéditas são acrescentadas; idempotente.
	registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	registerDemandInDocs(dir, "Go", "Com refs", "m", "log-a.log", append(refs, "extra.md"))
	got = testutil.ReadString(t, p)
	if n := strings.Count(got, "`extra.md`"); n != 1 {
		t.Errorf("extra.md deveria aparecer 1 vez, apareceu %d:\n%s", n, got)
	}
	if n := strings.Count(got, "`openapi.yaml`"); n != 1 {
		t.Errorf("openapi.yaml duplicado:\n%s", got)
	}
}

func TestRegisterDemandWithoutReferencesOmitsField(t *testing.T) {
	p := registerDemandInDocs(t.TempDir(), "Go", "Sem refs", "m", "", nil)
	if got := testutil.ReadString(t, p); strings.Contains(got, "Referências") {
		t.Errorf("campo não deveria existir:\n%s", got)
	}
}

func TestUpdateDemandStatusKeepsReferencesLine(t *testing.T) {
	p := registerDemandInDocs(t.TempDir(), "Go", "Refs status", "m", "", []string{"a.md"})
	updateDemandStatus(p, "APPROVED", 1, core.TokenStats{Total: 1})
	if got := testutil.ReadString(t, p); !strings.Contains(got, "- **Referências:** `a.md`") || !strings.Contains(got, "`APPROVED`") {
		t.Errorf("got:\n%s", got)
	}
}
