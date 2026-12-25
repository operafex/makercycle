package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 6: telemetria estrutural do plano em runs.csv e TELEMETRY.md (P5)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PT-*)
// ---------------------------------------------------------------------------

const (
	planColumnsLine = "PlanEffort,PlanTasks,PlanTasksOverLimit,SpecRounds"
	legacyRunsLine  = "RunID,Timestamp,Stack,DemandFile,MaxAttempts,TotalAttempts,TotalTokensIn,TotalTokensOut,TotalTokens,FinalStatus,Note"
)

// PT-H1: o cabeçalho ganha as 4 colunas no fim; as 11 legadas continuam obrigatórias e na mesma ordem.
func TestRunsCSVHeaderExtendedAtTheEnd(t *testing.T) {
	if got := strings.Join(runsCSVHeader, ","); got != legacyRunsLine+","+planColumnsLine {
		t.Errorf("runsCSVHeader = %q", got)
	}
	if got := strings.Join(runsCSVRequiredColumns, ","); got != legacyRunsLine {
		t.Errorf("runsCSVRequiredColumns = %q; want as 11 colunas legadas", got)
	}
}

// PT-H2: recordRunTelemetryPlan grava as colunas do plano.
func TestRecordRunTelemetryPlanWritesPlanColumns(t *testing.T) {
	testutil.ChdirTemp(t)
	recordRunTelemetryPlan("7", "Go", "docs/demands/x.md", 3, 1, core.TokenStats{Total: 9}, "APPROVED", "ok",
		planning.Telemetry{Effort: planning.EffortHigh, Tasks: 6, TasksOverLimit: 1, SpecRounds: 2})
	rows := testutil.ReadCSV(t, runsCSVPath)
	if len(rows) != 2 {
		t.Fatalf("esperava cabeçalho + 1 linha: %v", rows)
	}
	if got := strings.Join(rows[1][11:], ","); got != "high,6,1,2" {
		t.Errorf("colunas do plano = %q; want high,6,1,2", got)
	}
	if rows[1][9] != "APPROVED" || rows[1][10] != "ok" {
		t.Errorf("colunas legadas deslocadas: %v", rows[1])
	}
}

// PT-H3: recordRunTelemetry (sem plano: -setup e chamadas legadas) deixa as colunas do plano vazias.
func TestRecordRunTelemetryLeavesPlanColumnsEmpty(t *testing.T) {
	testutil.ChdirTemp(t)
	recordRunTelemetry("8", "Go", setupDemandLabel, 1, 1, core.TokenStats{Total: 1}, "SETUP_OK", "n")
	rows := testutil.ReadCSV(t, runsCSVPath)
	if len(rows[1]) != 15 || strings.Join(rows[1][11:], ",") != ",,," {
		t.Errorf("linha sem plano deve ter 15 colunas e as 4 últimas vazias: %#v", rows[1])
	}
}

// PT-H4: runs.csv antigo (11 colunas) é migrado: cabeçalho novo, linhas antigas preservadas e completadas com vazio.
func TestRecordRunTelemetryMigratesLegacyRunsCSV(t *testing.T) {
	testutil.ChdirTemp(t)
	legacy := legacyRunsLine + "\n" +
		"100,2026-11-19T22:02:08-03:00,Go,d.md,3,1,10,5,15,APPROVED,\"nota, com vírgula\"\n"
	testutil.WriteTestFile(t, runsCSVPath, legacy)

	recordRunTelemetryPlan("200", "Go", "e.md", 3, 1, core.TokenStats{Total: 2}, "APPROVED", "ok",
		planning.Telemetry{Effort: planning.EffortMedium, Tasks: 2, SpecRounds: 1})

	rows := testutil.ReadCSV(t, runsCSVPath) // valida mesmo nº de colunas em todas as linhas
	if len(rows) != 3 {
		t.Fatalf("esperava cabeçalho + 2 linhas: %v", rows)
	}
	if got := strings.Join(rows[0], ","); got != legacyRunsLine+","+planColumnsLine {
		t.Errorf("cabeçalho migrado = %q", got)
	}
	if rows[1][0] != "100" || rows[1][10] != "nota, com vírgula" || strings.Join(rows[1][11:], ",") != ",,," {
		t.Errorf("linha legada deve ser preservada e completada com vazio: %#v", rows[1])
	}
	if strings.Join(rows[2][11:], ",") != "medium,2,0,1" {
		t.Errorf("linha nova = %#v", rows[2])
	}
	if md := testutil.ReadString(t, telemetryMDPath); !strings.Contains(md, "| Total de Execuções | 2 |") {
		t.Errorf("TELEMETRY.md deve ser regenerado com a linha legada e a nova:\n%s", md)
	}
}

// PT-H5 / PT-E1: migrateCSVHeader é no-op para arquivo ausente, vazio, já migrado ou com cabeçalho incompatível.
func TestMigrateCSVHeaderNoOps(t *testing.T) {
	dir := t.TempDir()
	header := []string{"A", "B", "C"}

	if err := migrateCSVHeader(filepath.Join(dir, "ausente.csv"), header); err != nil {
		t.Errorf("arquivo ausente: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ausente.csv")); err == nil {
		t.Error("arquivo ausente não deve ser criado")
	}

	cases := map[string]string{
		"vazio.csv":        "",
		"atual.csv":        "A,B,C\n1,2,3\n",
		"incompativel.csv": "X,Y\n1,2\n",
		"maior.csv":        "A,B,C,D\n1,2,3,4\n",
	}
	for name, content := range cases {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		if err := migrateCSVHeader(p, header); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := testutil.ReadString(t, p); got != content {
			t.Errorf("%s não deve ser alterado: %q", name, got)
		}
	}
}

// PT-H6: migração de prefixo estrito.
func TestMigrateCSVHeaderPadsPrefix(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.csv")
	if err := os.WriteFile(p, []byte("A,B\n1,2\n3,4\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := migrateCSVHeader(p, []string{"A", "B", "C", "D"}); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, p); got != "A,B,C,D\n1,2,,\n3,4,,\n" {
		t.Errorf("migrado = %q", got)
	}
}

// PT-X1: CSV malformado devolve erro e não é alterado.
func TestMigrateCSVHeaderMalformed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.csv")
	bad := "A,B\n\"aberta,2\n"
	if err := os.WriteFile(p, []byte(bad), 0644); err != nil {
		t.Fatal(err)
	}
	if err := migrateCSVHeader(p, []string{"A", "B", "C"}); err == nil {
		t.Error("CSV malformado deve gerar erro")
	}
	if got := testutil.ReadString(t, p); got != bad {
		t.Errorf("CSV malformado não deve ser alterado: %q", got)
	}
}

// PT-H7: readTelemetryRuns lê as colunas do plano quando existem (pelo nome).
func TestReadTelemetryRunsReadsPlanColumns(t *testing.T) {
	runs := "SpecRounds,PlanEffort," + legacyRunsLine + ",PlanTasksOverLimit,PlanTasks\n" +
		"3,high,1,2026-11-19T10:00:00Z,Go,d.md,3,1,1,1,2,APPROVED,ok,1,8\n" +
		",,2,2026-11-19T11:00:00Z,Go,d.md,3,1,1,1,2,APPROVED,ok,,\n"
	_, rp, ep := writeTelemetryFiles(t, runs, "")
	got, err := readTelemetryRuns(rp, ep)
	if err != nil {
		t.Fatal(err)
	}
	a := findRun(t, got, "1")
	if a.PlanEffort != "high" || a.PlanTasks != 8 || a.PlanTasksOverLimit != 1 || a.SpecRounds != 3 {
		t.Errorf("colunas do plano incorretas: %+v", a)
	}
	b := findRun(t, got, "2")
	if b.PlanEffort != "" || b.PlanTasks != 0 || b.SpecRounds != 0 {
		t.Errorf("colunas vazias devem virar zero/vazio: %+v", b)
	}
}

// PT-E2: arquivo legado (sem as colunas novas) continua válido.
func TestReadTelemetryRunsLegacyFileStillValid(t *testing.T) {
	_, rp, ep := writeTelemetryFiles(t, sampleRuns, sampleEvents)
	got, err := readTelemetryRuns(rp, ep)
	if err != nil || len(got) != 2 {
		t.Fatalf("runs.csv legado deve continuar válido: %v %v", got, err)
	}
	if got[0].PlanEffort != "" || got[0].PlanTasks != 0 {
		t.Errorf("sem colunas novas os campos do plano ficam zerados: %+v", got[0])
	}
}

const planTelemetryTableHeader = "| Data | RunID | Esforço | Tasks | Tasks Acima do Limite | Rodadas PLAN ↔ CHALLENGE |"

// PT-H8: TELEMETRY.md ganha a seção do plano depois do histórico, só com execuções que têm nível registrado.
func TestBuildTelemetryMarkdownPlanSection(t *testing.T) {
	runs := append(sampleTelemetryRuns(),
		telemetryRun{RunID: "300", Timestamp: "2026-11-21T09:30:00-03:00", Stack: "Go", Status: "APPROVED",
			PlanEffort: "high", PlanTasks: 6, PlanTasksOverLimit: 1, SpecRounds: 2},
		telemetryRun{RunID: "400", Timestamp: "2026-11-22T09:30:00-03:00", Stack: "Go", Status: "APPROVED",
			PlanEffort: "low", PlanTasks: 3, SpecRounds: 1},
	)
	md := buildTelemetryMarkdown(runs)
	iHist, iPlan := strings.Index(md, "## Histórico de Execuções"), strings.Index(md, "## Telemetria do Plano")
	if iPlan < 0 || iPlan < iHist {
		t.Fatalf("a seção ## Telemetria do Plano deve vir depois do histórico:\n%s", md)
	}
	plan := md[iPlan:]
	if !strings.Contains(plan, planTelemetryTableHeader+"\n|"+strings.Repeat(" :--- |", 6)+"\n") {
		t.Errorf("cabeçalho exato da tabela do plano ausente:\n%s", plan)
	}
	rowHigh := "| 2026-11-21 09:30 | 300 | high | 6 | 1 | 2 |"
	rowLow := "| 2026-11-22 09:30 | 400 | low | 3 | 0 | 1 |"
	iHigh, iLow := strings.Index(plan, rowHigh), strings.Index(plan, rowLow)
	if iHigh < 0 || iLow < 0 || iLow > iHigh {
		t.Errorf("linhas do plano ausentes ou fora da ordem decrescente:\n%s", plan)
	}
	if strings.Contains(plan, "| 100 |") || strings.Contains(plan, "| 200 |") {
		t.Errorf("execuções sem nível registrado não entram na tabela do plano:\n%s", plan)
	}
	if !strings.Contains(md, telemetryTableHeader+"\n|"+strings.Repeat(" :--- |", 13)+"\n") {
		t.Errorf("o histórico continua com 13 colunas:\n%s", md)
	}
}

// PT-E3: sem execuções com plano, a seção existe com mensagem de vazio.
func TestBuildTelemetryMarkdownPlanSectionEmpty(t *testing.T) {
	for _, runs := range [][]telemetryRun{nil, sampleTelemetryRuns()} {
		md := buildTelemetryMarkdown(runs)
		if !strings.Contains(md, "## Telemetria do Plano\n\n_Nenhuma execução com telemetria de plano registrada._\n") {
			t.Errorf("seção vazia esperada:\n%s", md)
		}
		if strings.Contains(md, planTelemetryTableHeader) {
			t.Errorf("sem execuções com plano não deve haver tabela:\n%s", md)
		}
	}
}

// PT-E4: valores com pipe/quebra de linha são escapados na tabela do plano.
func TestBuildTelemetryMarkdownPlanSectionEscapes(t *testing.T) {
	md := buildTelemetryMarkdown([]telemetryRun{{RunID: "1", Timestamp: "2026-01-01T00:00:00Z", PlanEffort: "hi|gh\nx"}})
	if !strings.Contains(md, `| hi\|gh x |`) {
		t.Errorf("esforço deve ser escapado:\n%s", md)
	}
}
