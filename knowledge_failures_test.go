package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 2: ponte Go dos logs para .makercycle/state/RECENT_FAILURES.md (knowledge_failures.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KF-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G1 — Ponte Go para Histórico)
// ---------------------------------------------------------------------------

// kgFailingLog imita um log real de execução com vereditos de falha (formato de logEvent/logBlock).
func kgFailingLog(demand string) string {
	return strings.Join([]string{
		"[15:27:02] ----- INÍCIO: CABEÇALHO DA EXECUÇÃO -----",
		"Data/Hora: 2026-12-10T15:27:02-03:00",
		"Stack: Go",
		"Demanda: " + demand,
		"[15:27:02] ----- FIM: CABEÇALHO DA EXECUÇÃO -----",
		"[15:45:22] ----- INÍCIO: .makercycle/state/SPEC_REVIEW.md -----",
		"SPEC_STATUS: REVISION_REQUIRED",
		"",
		"## Pontos",
		"[15:45:22] [AVISO] CRITIC solicitou revisão.",
		"1. Falta o literal PLAN_EFFORT: no bloco de metadados.",
		"[15:53:39] ----- INÍCIO: ETAPA 4A — Suíte de Testes (go test) — PASSED [00:03] -----",
		"DECISION: ESCALATE_PLANNER",
		"[15:53:43] ----- FIM: ETAPA 4A — Suíte de Testes (go test) — PASSED [00:03] -----",
		"`SEC_STATUS: VULNERABILITY_FOUND`",
		"O AUDITOR achou Path Traversal.",
		"DECISION: RETRY_EXECUTION",
		"texto qualquer citando DECISION: ESCALATE_PLANNER no meio da frase",
		"",
	}, "\n")
}

// KF-H1: vereditos distintos em ordem, data/demanda do cabeçalho e motivo objetivo.
func TestParseRunLogFailure(t *testing.T) {
	name := "2026-12-10_152702-implementar-perfis.log"
	f, ok, err := parseRunLogFailure(name, strings.NewReader(kgFailingLog("Implementar perfis de esforço")))
	if err != nil || !ok {
		t.Fatalf("parseRunLogFailure = %v, %v", ok, err)
	}
	if f.Date != "2026-12-10 15:27" || f.Demand != "Implementar perfis de esforço" || f.LogFile != name {
		t.Errorf("cabeçalho: %+v", f)
	}
	if got := strings.Join(f.Verdicts, ","); got != "REVISION_REQUIRED,VULNERABILITY_FOUND,RETRY_EXECUTION" {
		t.Errorf("vereditos = %s (linhas da 4A e menções no meio da frase não contam)", got)
	}
	if f.Reason != "1. Falta o literal PLAN_EFFORT: no bloco de metadados." {
		t.Errorf("motivo = %q", f.Reason)
	}
}

// KF-E1: log sem falha, nome fora do padrão, demanda ausente e motivo ausente.
func TestParseRunLogFailureEdgeCases(t *testing.T) {
	if _, ok, err := parseRunLogFailure("2026-12-10_100000-ok.log", strings.NewReader("Demanda: x\nSPEC_STATUS: APPROVED\nDECISION: APPROVE_MERGE\n")); ok || err != nil {
		t.Errorf("log aprovado não é falha: %v, %v", ok, err)
	}
	if _, ok, err := parseRunLogFailure("notas.log", strings.NewReader("DECISION: RETRY_EXECUTION\n")); ok || err != nil {
		t.Errorf("nome fora do padrão AAAA-MM-DD_HHMMSS-<slug>.log é ignorado: %v, %v", ok, err)
	}
	f, ok, err := parseRunLogFailure("2026-12-11_093254-stage4.log", strings.NewReader("Demanda: (sem demanda)\n**DECISION: ESCALATE_PLANNER**\n"))
	if err != nil || !ok {
		t.Fatalf("parse: %v, %v", ok, err)
	}
	if f.Demand != "stage4" {
		t.Errorf("sem demanda, usa o slug do arquivo: %q", f.Demand)
	}
	if f.Reason != "(motivo não registrado no log)" {
		t.Errorf("motivo ausente: %q", f.Reason)
	}
	long := strings.Repeat("é", 400)
	f, _, _ = parseRunLogFailure("2026-12-11_093254-x.log", strings.NewReader("DECISION: RETRY_EXECUTION\n"+long+"\n"))
	if n := utf8.RuneCountInString(f.Reason); n > 281 || !strings.HasSuffix(f.Reason, "…") {
		t.Errorf("motivo deve ser truncado em 280 runas + reticências: %d", n)
	}
}

// KF-X1: linha gigante (> 1 MiB) não derruba a leitura; o que já foi lido é aproveitado.
func TestParseRunLogFailureHugeLine(t *testing.T) {
	content := "Demanda: grande\nDECISION: RETRY_EXECUTION\nmotivo curto\n" + strings.Repeat("x", 2<<20) + "\nDECISION: ESCALATE_PLANNER\n"
	f, ok, err := parseRunLogFailure("2026-12-11_100000-grande.log", strings.NewReader(content))
	if err != nil || !ok {
		t.Fatalf("linha gigante: %v, %v", ok, err)
	}
	if f.Verdicts[0] != "RETRY_EXECUTION" || f.Reason != "motivo curto" {
		t.Errorf("falha anterior à linha gigante deve ser preservada: %+v", f)
	}
}

// KF-H2/KF-E2/KF-X2: últimas 10 execuções com falha, da mais recente para a mais antiga,
// sem o log da execução corrente, sem symlinks e sem arquivos fora do padrão.
func TestCollectRecentFailures(t *testing.T) {
	dir := t.TempDir()
	for i := 1; i <= 12; i++ {
		testutil.WriteTestFile(t, filepath.Join(dir, fmt.Sprintf("2026-12-%02d_100000-falha-%02d.log", i, i)), kgFailingLog(fmt.Sprintf("Demanda %02d", i)))
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "2026-12-13_100000-ok.log"), "Demanda: ok\nDECISION: APPROVE_MERGE\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "2026-12-14_100000-corrente.log"), kgFailingLog("Execução corrente"))
	testutil.WriteTestFile(t, filepath.Join(dir, "notes.txt"), "DECISION: RETRY_EXECUTION\n")
	if err := os.Symlink(filepath.Join(dir, "2026-12-01_100000-falha-01.log"), filepath.Join(dir, "2026-12-15_100000-link.log")); err != nil {
		t.Skipf("symlink indisponível: %v", err)
	}

	got, err := collectRecentFailures(dir, "2026-12-14_100000-corrente.log", recentFailuresMaxRuns)
	if err != nil {
		t.Fatalf("collectRecentFailures: %v", err)
	}
	if recentFailuresMaxRuns != 10 || len(got) != 10 {
		t.Fatalf("limite de 10 execuções: max=%d len=%d", recentFailuresMaxRuns, len(got))
	}
	if got[0].Demand != "Demanda 12" || got[9].Demand != "Demanda 03" {
		t.Errorf("ordem decrescente por data: primeiro=%q último=%q", got[0].Demand, got[9].Demand)
	}
	for _, f := range got {
		if f.Demand == "Execução corrente" || strings.Contains(f.LogFile, "link") {
			t.Errorf("log corrente/symlink não pode entrar: %+v", f)
		}
	}
	if got, err := collectRecentFailures(filepath.Join(dir, "nao-existe"), "", 10); err != nil || len(got) != 0 {
		t.Errorf("pasta de logs ausente não é erro: %v, %v", got, err)
	}
}

// KF-H3/KF-X3: Markdown com títulos indexáveis (## <data> — <demanda> (<veredito>)), determinístico e sem injeção de títulos.
func TestRenderRecentFailuresMarkdown(t *testing.T) {
	fails := []recentFailure{
		{Date: "2026-12-10 15:27", Demand: "Implementar perfis de esforço", LogFile: "2026-12-10_152702-x.log",
			Verdicts: []string{"REVISION_REQUIRED", "RETRY_EXECUTION"}, Reason: "Falta o literal PLAN_EFFORT:."},
		{Date: "2026-12-09 10:00", Demand: "x\n## injetado", LogFile: "2026-12-09_100000-y.log",
			Verdicts: []string{"ESCALATE_PLANNER"}, Reason: "motivo\n## outro"},
	}
	md := renderRecentFailuresMarkdown(fails)
	for _, want := range []string{
		"# Falhas Recentes do MakerCycle",
		"## 2026-12-10 15:27 — Implementar perfis de esforço (REVISION_REQUIRED, RETRY_EXECUTION)",
		"`2026-12-10_152702-x.log`",
		"**Motivo:** Falta o literal PLAN_EFFORT:.",
		"RETRY_EXECUTION, ESCALATE_PLANNER, VULNERABILITY_FOUND, REVISION_REQUIRED",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("RECENT_FAILURES.md deve conter %q:\n%s", want, md)
		}
	}
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "## injetado") || strings.HasPrefix(line, "## outro") {
			t.Errorf("quebra de linha vinda do log não pode criar título: %q", line)
		}
	}
	if md != renderRecentFailuresMarkdown(fails) || strings.Contains(md, "Gerado em") {
		t.Error("render deve ser determinístico (sem relógio), para não invalidar o carimbo do índice à toa")
	}
	if empty := renderRecentFailuresMarkdown(nil); !strings.Contains(empty, "Nenhuma execução com falha ou retrabalho") {
		t.Errorf("sem falhas: %q", empty)
	}
}

// KF-H4: gravação em .makercycle/state/RECENT_FAILURES.md, estável entre execuções.
func TestWriteRecentFailures(t *testing.T) {
	dir := testutil.ChdirTemp(t)
	logs := filepath.Join(dir, "docs", "logs")
	testutil.WriteTestFile(t, filepath.Join(logs, "2026-12-10_152702-a.log"), kgFailingLog("A"))
	testutil.WriteTestFile(t, filepath.Join(logs, "2026-12-11_100000-b.log"), "Demanda: B\nDECISION: APPROVE_MERGE\n")

	n, err := writeRecentFailures(recentFailuresPath, "docs/logs", "")
	if err != nil || n != 1 {
		t.Fatalf("writeRecentFailures = %d, %v; want 1, nil", n, err)
	}
	first, err := os.ReadFile(recentFailuresPath)
	if err != nil || !strings.Contains(string(first), "## 2026-12-10 15:27 — A (") {
		t.Fatalf("RECENT_FAILURES.md = %q, %v", first, err)
	}
	if _, err := writeRecentFailures(recentFailuresPath, "docs/logs", ""); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(recentFailuresPath)
	if string(first) != string(second) {
		t.Error("sem logs novos, o conteúdo deve ser byte a byte igual (carimbo estável)")
	}
}
