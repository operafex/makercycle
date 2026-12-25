package main

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Testes de comportamento do experimento A/B (-ab-*). Usam os helpers cg* de cycle_graph_test.go.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Experimento A/B (-ab-dir, -ab-arm, -ab-expected)
// ---------------------------------------------------------------------------

// cgScoreRow lê a única linha de dados do SCORES.csv como mapa coluna → valor.
func cgScoreRow(t *testing.T, path string) map[string]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(cgReadFile(t, path))).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("SCORES.csv deve ter cabeçalho + 1 linha (err=%v): %v", err, rows)
	}
	out := map[string]string{}
	for i, col := range rows[0] {
		out[col] = rows[1][i]
	}
	return out
}

// cgRunDir localiza a única pasta de registro <dir>/<braço>/<run-id> (contém MANIFEST.json).
func cgRunDir(t *testing.T, pattern string) string {
	t.Helper()
	m, err := filepath.Glob(pattern)
	if err != nil || len(m) != 1 {
		t.Fatalf("esperava exatamente 1 registro em %s; achei %v (err=%v)", pattern, m, err)
	}
	return filepath.Dir(m[0])
}

// AB-H1: com -ab-dir/-ab-arm/-ab-expected o ciclo grava, fora do repositório, o MANIFEST, os artefatos, o git.diff,
// o SCORES.csv (recall/precisão do IMPACT.md e do KNOWLEDGE_IMPACT.md) e o RELATORIO.md.
func TestExperimentoABGravaRegistrosForaDoRepositorio(t *testing.T) {
	h := cgNewHarness(t)
	cgWithCodeGraph(t, h)
	cgWithKnowledgeGraph(t, h)
	abDir := filepath.Join(t.TempDir(), "ab")
	r := h.Run("-task", cgTask, "-graph", "-knowledge-graph",
		"-ab-dir", abDir, "-ab-arm", "B-teste", "-ab-expected", "pkg/a.go,pkg/dep.go,docs/PROJECT_CONTEXT.md")
	cgRequireOK(t, r)
	if !strings.Contains(r.Out, "[A/B] Registro salvo em ") {
		t.Errorf("a saída deve informar onde o registro foi salvo:\n%s", r.Out)
	}

	runDir := cgRunDir(t, filepath.Join(abDir, "B-teste", "*", "MANIFEST.json"))
	var m experimentManifest
	if err := json.Unmarshal([]byte(cgReadFile(t, filepath.Join(runDir, "MANIFEST.json"))), &m); err != nil {
		t.Fatal(err)
	}
	if m.Arm != "B-teste" || m.Repo != "proj" || !m.GraphEnabled || m.GraphVersion != "fakegraph 9.9" ||
		!m.KnowledgeGraphEnabled || m.PlanEffort != "low" || strings.Join(m.ExpectedFiles, ",") != "pkg/a.go,pkg/dep.go,docs/PROJECT_CONTEXT.md" ||
		m.HeadCommit == "" || m.RunID != filepath.Base(runDir) {
		t.Errorf("MANIFEST.json inesperado: %+v", m)
	}
	for _, name := range []string{"IMPACT.md", "KNOWLEDGE_IMPACT.md", "PLAN.md", "DECISION.md", "git.diff"} {
		if _, err := os.Stat(filepath.Join(runDir, name)); err != nil {
			t.Errorf("artefato %s ausente no registro: %v", name, err)
		}
	}
	if fi, err := os.Stat(filepath.Join(runDir, "MANIFEST.json")); err != nil || fi.Mode().Perm()&0o222 != 0 {
		t.Errorf("o registro deve ser somente leitura: %v %v", fi, err)
	}

	row := cgScoreRow(t, filepath.Join(abDir, "SCORES.csv"))
	want := map[string]string{
		"Arm": "B-teste", "FinalStatus": "APPROVED", "GraphEnabled": "true",
		"ImpactFiles": "4", "ImpactRecall": "1.00", "ImpactPrecision": "0.50", // a.go, b.go, dep.go, dep_test.go; esperado a.go e dep.go
		"KnowledgeEnabled": "true", "KnowledgeFiles": "1", "KnowledgeRecall": "1.00", "ForbiddenTouched": "0",
	}
	for col, v := range want {
		if row[col] != v {
			t.Errorf("SCORES.csv: %s = %q; want %q", col, row[col], v)
		}
	}
	if !strings.Contains(cgReadFile(t, filepath.Join(abDir, "RELATORIO.md")), "B-teste") {
		t.Error("RELATORIO.md deve citar o braço")
	}
	// O experimento não contamina o repositório medido.
	if _, err := os.Stat(filepath.Join(h.Proj, "SCORES.csv")); err == nil {
		t.Error("SCORES.csv não pode ser gravado dentro do repositório")
	}
}

// AB-H2: o gancho roda em qualquer desfecho, não só na aprovação: um GATEKEEPER que escala o PLANNER (código 4)
// também deixa o registro, com o status final; e ForbiddenTouched conta o arquivo proibido deixado pelo MAKER.
func TestExperimentoABGravaRegistroEmDesfechoNaoAprovado(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
	h.Hook("maker", `mkdir -p secret && echo x > secret/key.txt`)
	h.Hook("gatekeeper", `printf 'ATTEMPT: %s\nDECISION: ESCALATE_PLANNER\n' "$k" > .makercycle/state/DECISION.md`)
	abDir := filepath.Join(t.TempDir(), "ab")
	r := h.Run("-task", cgTask, "-ab-dir", abDir, "-ab-arm", "A-teste")
	if r.Code != 4 {
		t.Fatalf("código = %d; want 4 (ESCALATE_PLANNER)\n%s", r.Code, r.Out)
	}
	row := cgScoreRow(t, filepath.Join(abDir, "SCORES.csv"))
	if row["FinalStatus"] != "ESCALATE_PLANNER" || row["ForbiddenTouched"] != "1" || row["GraphEnabled"] != "false" {
		t.Errorf("SCORES.csv = %v", row)
	}
	runDir := cgRunDir(t, filepath.Join(abDir, "A-teste", "*", "MANIFEST.json"))
	if !strings.Contains(cgReadFile(t, filepath.Join(runDir, "DECISION.md")), "ESCALATE_PLANNER") {
		t.Error("o registro deve copiar o DECISION.md final")
	}
}

// AB-H3: sem nenhuma flag -ab-* o experimento fica desligado: nada é gravado e a saída não menciona [A/B].
func TestExperimentoABDesligadoPorPadrao(t *testing.T) {
	h := cgNewHarness(t)
	r := h.Run("-task", cgTask)
	cgRequireOK(t, r)
	if strings.Contains(r.Out, "[A/B]") {
		t.Errorf("saída não deve mencionar o experimento:\n%s", r.Out)
	}
	if _, err := os.Stat(filepath.Join(h.Home, ".makercycle", "experiments")); err == nil {
		t.Error("nenhum registro deveria ser criado em ~/.makercycle/experiments")
	}
}

// AB-H4: só com -ab-arm, os registros vão para a pasta padrão ~/.makercycle/experiments/<repo>/<data>/<braço>/.
func TestExperimentoABPastaPadraoNaHome(t *testing.T) {
	h := cgNewHarness(t)
	cgRequireOK(t, h.Run("-task", cgTask, "-ab-arm", "A-padrao"))
	pattern := filepath.Join(h.Home, ".makercycle", "experiments", "proj", "*", "A-padrao", "*", "MANIFEST.json")
	cgRunDir(t, pattern)
	if m, _ := filepath.Glob(filepath.Join(h.Home, ".makercycle", "experiments", "proj", "*", "SCORES.csv")); len(m) != 1 {
		t.Errorf("SCORES.csv da pasta padrão ausente: %v", m)
	}
}

// AB-H5: configuração inválida aborta na fronteira (código 1, nenhum agente): pasta dentro do repositório,
// -ab-dir sem -ab-arm e braço com caracteres inválidos.
func TestExperimentoABConfigInvalidaAbortaAntesDosAgentes(t *testing.T) {
	cases := []struct {
		name string
		args func(h *cycleHarness) []string
		msg  string
	}{
		{"dentro do repositório", func(h *cycleHarness) []string {
			// O processo vê o diretório real (no macOS /var é link para /private/var) e a checagem é léxica.
			real, err := filepath.EvalSymlinks(h.Proj)
			if err != nil {
				t.Fatal(err)
			}
			return []string{"-ab-dir", filepath.Join(real, "ab"), "-ab-arm", "A"}
		}, "fora do repositório"},
		{"sem braço", func(h *cycleHarness) []string {
			return []string{"-ab-dir", filepath.Join(h.Home, "ab")}
		}, "-ab-arm é obrigatório"},
		{"braço inválido", func(h *cycleHarness) []string {
			return []string{"-ab-arm", "a/b"}
		}, "-ab-arm inválido"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := cgNewHarness(t)
			r := h.Run(append([]string{"-task", cgTask}, tc.args(h)...)...)
			if r.Code != 1 || !strings.Contains(r.Out, tc.msg) {
				t.Errorf("código = %d; want 1 com %q\n%s", r.Code, tc.msg, r.Out)
			}
			if got := h.Roles(); len(got) != 0 {
				t.Errorf("nenhum agente deveria rodar; sequência = %v", got)
			}
		})
	}
}

// AB-H6 (GW-H2 antigo): recordRunTelemetryPlan dispara o gancho do experimento em TODOS os desfechos, repassando
// status, tokens e plano, e continua gravando o runs.csv (unitário, com um gancho espião).
func TestRecordRunTelemetryPlanCallsExperimentHook(t *testing.T) {
	statuses := []string{"APPROVED", "AMEND_TEST", "ESCALATE_PLANNER", "CIRCUIT_BREAKER_TRIPPED", "QUOTA_PAUSED", "UNKNOWN_VERDICT", "MANUAL_ABORTED"}
	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			testutil.ChdirTemp(t)
			prev := experimentHook
			t.Cleanup(func() { experimentHook = prev })

			var gotStatus string
			var gotTokens core.TokenStats
			var gotPlan planning.Telemetry
			calls := 0
			experimentHook = func(s string, tokens core.TokenStats, plan planning.Telemetry) {
				calls++
				gotStatus, gotTokens, gotPlan = s, tokens, plan
			}
			plan := planning.Telemetry{Effort: planning.EffortHigh, Tasks: 5, TasksOverLimit: 1, SpecRounds: 2}
			recordRunTelemetryPlan("run-1", "Go", "docs/demands/x.md", 3, 2, core.TokenStats{Input: 4, Output: 5, Total: 9}, status, "nota", plan)

			if calls != 1 || gotStatus != status || gotTokens.Total != 9 || gotPlan != plan {
				t.Errorf("gancho: chamadas=%d status=%q tokens=%+v plano=%+v", calls, gotStatus, gotTokens, gotPlan)
			}
			rows := testutil.ReadCSV(t, runsCSVPath)
			if len(rows) != 2 || rows[1][9] != status {
				t.Errorf("runs.csv deveria registrar o desfecho %s mesmo com o gancho: %v", status, rows)
			}
		})
	}
}

// AB-H7: sem gancho definido (execução comum), recordRunTelemetryPlan só grava o runs.csv e não entra em pânico.
func TestRecordRunTelemetryPlanWithoutExperimentHook(t *testing.T) {
	testutil.ChdirTemp(t)
	prev := experimentHook
	t.Cleanup(func() { experimentHook = prev })
	experimentHook = nil
	recordRunTelemetryPlan("run-2", "Go", "", 3, 1, core.TokenStats{Total: 1}, "APPROVED", "", planning.Telemetry{})
	if rows := testutil.ReadCSV(t, runsCSVPath); len(rows) != 2 {
		t.Errorf("runs.csv deveria ter cabeçalho + 1 linha: %v", rows)
	}
}
