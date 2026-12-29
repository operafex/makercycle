package compare

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Métricas, COMPARE.json, relatórios, estimativa e flags (R1.3, R2.5, R4, R7).
// Ver .makercycle/state/TEST_CASES.md: MT-*, ST-*, RP-*, FL-*
// ---------------------------------------------------------------------------

const samplePatch = "diff --git a/app.go b/app.go\nindex 1..2 100644\n--- a/app.go\n+++ b/app.go\n@@ -1,2 +1,3 @@\n-velho\n+novo\n+mais\n" +
	"diff --git a/app_test.go b/app_test.go\nnew file mode 100644\n--- /dev/null\n+++ b/app_test.go\n@@ -0,0 +1,2 @@\n+func TestX(t *testing.T) {}\n+++ conteudo que parece cabeçalho\n" +
	"diff --git a/tests/cache_test.py b/tests/cache_test.py\nnew file mode 100644\n--- /dev/null\n+++ b/tests/cache_test.py\n@@ -0,0 +1 @@\n+def test_x(): pass\n"

// MT-H1: arquivos, linhas e arquivos de teste adicionados saem do patch.
func TestPatchStats(t *testing.T) {
	files, added, removed, tests := PatchStats(samplePatch)
	if strings.Join(files, ",") != "app.go,app_test.go,tests/cache_test.py" || added != 5 || removed != 1 || tests != 2 {
		t.Errorf("= %v +%d -%d testes=%d", files, added, removed, tests)
	}
	if files, a, r, n := PatchStats(""); len(files) != 0 || a+r+n != 0 {
		t.Error("patch vazio deveria zerar tudo")
	}
}

// MT-H2: achados do AUDITOR no formato "- [SEVERIDADE] ..."; vulnerabilidade sem item reconhecido não some.
func TestFindingsBySeverity(t *testing.T) {
	got := FindingsBySeverity("SEC_STATUS: VULNERABILITY_FOUND\n\n- [HIGH] app.go:3 — injeção\n- **MEDIUM** b.go:1\n1. [HIGH] c.go\nTexto que cita HIGH no meio.\n")
	if !reflect.DeepEqual(got, map[string]int{"HIGH": 2, "MEDIUM": 1}) {
		t.Errorf("achados = %v", got)
	}
	if got := FindingsBySeverity("SEC_STATUS: PASS\n\nNenhum achado.\n"); len(got) != 0 {
		t.Errorf("PASS = %v", got)
	}
	if got := FindingsBySeverity("SEC_STATUS: VULNERABILITY_FOUND\n\ntexto solto\n"); got["UNSPECIFIED"] != 1 {
		t.Errorf("sem severidade = %v", got)
	}
}

// MT-H3: fora do escopo conta o que não está em "Arquivos:", menos testes, <docsDir>/ e .makercycle/; plano sem lista = desconhecido.
// Item terminado em "/" casa por pasta; os demais, só por igualdade.
func TestOutOfScope(t *testing.T) {
	plan := "### Task 1: x\n\n**Arquivos:**\n- `app.go`\n- `internal/`\n"
	changed := []string{"app.go", "internal/a.go", "extra.go", "app_test.go", "docs/x.md", ".makercycle/config/project.env"}
	if n, known := OutOfScope(changed, plan, "docs"); n != 1 || !known {
		t.Errorf("= %d, %v; want 1, true", n, known)
	}
	if n, known := OutOfScope(changed, "# plano sem tasks\n", "docs"); n != 0 || known {
		t.Errorf("sem lista = %d, %v; want 0, false", n, known)
	}
	if n, known := OutOfScope(changed, "### Task 1: x\n\n**Arquivos:**\n\n- [ ] passo\n", "docs"); n != 0 || known {
		t.Errorf("lista vazia = %d, %v; want 0, false", n, known)
	}
	if n, known := OutOfScope([]string{"internalx/a.go", "docs2/x.md", "app.go.bak", "tests/cache_test.py"}, plan, "docs"); n != 3 || !known {
		t.Errorf("nomes parecidos = %d, %v; want 3, true", n, known)
	}
	if n, known := OutOfScope([]string{"wiki/x.md", "docs/x.md"}, plan, "wiki"); n != 1 || !known {
		t.Errorf("docsDir wiki = %d, %v; want 1, true", n, known)
	}
}

const runsHeader = "RunID,Timestamp,Stack,DemandFile,MaxAttempts,TotalAttempts,TotalTokensIn,TotalTokensOut,TotalTokens,FinalStatus,Note,PlanEffort,PlanTasks,PlanTasksOverLimit,SpecRounds,CompareID,Alternative,CompareRole\n"

// MT-H4: a execução retomada soma tokens, durações e SpecRounds das duas partes; desfecho e Attempts são os da última,
// porque TotalAttempts já continua a contagem na retomada.
func TestCollectRuns(t *testing.T) {
	dir := t.TempDir()
	runs, events := filepath.Join(dir, "runs.csv"), filepath.Join(dir, "events.csv")
	testutil.WriteTestFile(t, runs, runsHeader+
		"1,2026-12-28T10:00:00Z,Go,d,3,1,100,10,110,QUOTA_PAUSED,,low,0,0,2,c,B,alt\n"+
		"9,2026-12-28T10:30:00Z,Go,d,3,1,999,999,1998,APPROVED,,low,0,0,1,c,A,alt\n"+
		"2,2026-12-28T11:00:00Z,Go,d,3,2,50,5,55,APPROVED,,low,0,0,0,c,B,alt\n")
	testutil.WriteTestFile(t, events, "RunID,Timestamp,Stage,Agent,Model,Attempt,TokensIn,TokensOut,TotalTokens,DurationSeconds\n"+
		"1,x,S1,P,m,1,1,1,2,10.5\n1,x,S3,M,m,1,1,1,2,4\n2,x,S3,M,m,2,1,1,2,6\n9,x,S3,M,m,1,1,1,2,500\n")
	m, err := CollectRuns(runs, events, []string{"1", "2"})
	if err != nil || m.TokensIn != 150 || m.TokensOut != 15 || m.Tokens != 165 || m.Attempts != 2 || m.SpecRounds != 2 || m.Verdict != "APPROVED" {
		t.Errorf("métricas = %+v, %v", m, err)
	}
	if !near(m.Seconds, 20.5) || !near(m.StageSeconds["S3"], 10) || !near(m.StageSeconds["S1"], 10.5) {
		t.Errorf("durações = %+v", m)
	}
	// O ciclo que morre com erro fatal não grava runs.csv: os tokens das etapas concluídas não podem sumir.
	if m, err = CollectRuns(runs, filepath.Join(dir, "events.csv"), []string{"404"}); err != nil || m.Tokens != 0 {
		t.Errorf("execução sem registro = %+v, %v", m, err)
	}
}

func sampleState(dir string) State {
	crit := DefaultCriteria(false)
	if len(crit) == 0 {
		crit = []Criterion{{ID: "correcao", Name: "Correção e testes", Weight: 100}}
	}
	alt := func(label, name, status string, v float64) AltState {
		a := AltState{Alternative: Alternative{Label: label, Name: name, Description: name + " detalhado"}, Status: status,
			RunIDs: []string{"run-" + label}, Metrics: Metrics{Tokens: 420000, Seconds: 754, Attempts: 1, Verdict: "APPROVED", ChecksPassed: true}, Scores: map[string]Score{}}
		if status == AltApproved {
			for _, c := range crit {
				a.Scores[c.ID] = Score{Value: v, Evidence: "PLAN.md: \"x\""}
			}
			a.Total = v * 20
		} else {
			a.Reason = "AMEND_TEST (código 3)"
		}
		return a
	}
	return State{CompareID: "2026-12-28-cache", Dir: dir, BaseCommit: "abc123", Task: "cache", Demand: "docs/demands/x.md", DetectedFrom: "-alt",
		Config: map[string]string{"MC_PLAN_EFFORT": "low"}, Objective: "pagamentos seguros", Weights: crit, WeightsSource: "default",
		Alternatives: []AltState{alt("A", "Redis", AltApproved, 3.5), alt("B", "LRU", AltApproved, 4.1), alt("C", "SQLite", AltRejected, 0)},
		Ranking:      Ranking{Winner: "B", Margin: 12, Order: []RankEntry{{"B", 82}, {"A", 70}}},
		Winner:       "B", Margin: 12, Verdict: Verdict{Kind: VerdictWinner, Labels: []string{"B"}}, Reason: "B é mais simples.",
		Mode: "auto", Status: StatusAwaiting, Phase: "decisao"}
}

// ST-H1: o estado vai para .makercycle/state e para a pasta da comparação, com os campos do contrato (critério 12).
func TestSaveAndLoadState(t *testing.T) {
	main := t.TempDir()
	st := sampleState("docs/comparisons/2026-12-28-cache")
	if err := SaveState(main, st, func(b []byte) []byte { return b }); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{StatePath, "docs/comparisons/2026-12-28-cache/COMPARE.json"} {
		got, err := LoadState(filepath.Join(main, p))
		if err != nil || !reflect.DeepEqual(got, st) {
			t.Errorf("%s não volta igual (%v):\n%+v", p, err, got)
		}
	}
	raw := map[string]any{}
	if err := json.Unmarshal([]byte(testutil.ReadString(t, filepath.Join(main, StatePath))), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"compare_id", "base_commit", "demand", "detected_from", "config", "objective", "comparison_goal", "weights",
		"weights_source", "alternatives", "ranking", "winner", "margin", "verdict", "mode", "status", "phase"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("COMPARE.json sem %q", k)
		}
	}
	testutil.WriteTestFile(t, filepath.Join(main, StatePath), "{quebrado")
	if _, err := LoadState(filepath.Join(main, StatePath)); err == nil {
		t.Error("JSON inválido deveria falhar")
	}
}

// ST-X1: nenhum valor de chave vai para o arquivo, venha de onde vier (critério 13).
func TestRedactorRemovesKeyValues(t *testing.T) {
	main := t.TempDir()
	st := sampleState("docs/comparisons/x")
	st.Reason = "o agente imprimiu sk-sentinela-1 e senha-db"
	red := NewRedactor(testutil.FakeGetenv(map[string]string{"ANTHROPIC_API_KEY": "sk-sentinela-1", "DB_PASSWORD": "senha-db", "OPENAI_API_KEY": ""}), []string{"DB_PASSWORD"})
	if err := SaveState(main, st, red); err != nil {
		t.Fatal(err)
	}
	c := testutil.ReadString(t, filepath.Join(main, StatePath))
	if strings.Contains(c, "sk-sentinela-1") || strings.Contains(c, "senha-db") || !strings.Contains(c, "[REDACTED]") {
		t.Errorf("valor de chave gravado:\n%s", c)
	}
	if got := string(red([]byte("texto comum"))); got != "texto comum" {
		t.Errorf("chave vazia não pode apagar o texto: %q", got)
	}
}

// ST-H2: -decide usa a pendente mais recente ou a de -compare-id, que nunca sai de docs/comparisons.
func TestFindAwaiting(t *testing.T) {
	main := testutil.ChdirTemp(t)
	save := func(id, status, created string) {
		st := sampleState("docs/comparisons/" + id)
		st.CompareID, st.Status, st.CreatedAt = id, status, created
		if err := SaveState(main, st, func(b []byte) []byte { return b }); err != nil {
			t.Fatal(err)
		}
	}
	save("2026-12-28-b", StatusAwaiting, "2026-12-28T10:00:00Z")
	save("2026-12-28-a", StatusAwaiting, "2026-12-28T12:00:00Z")
	save("2026-12-28-z", StatusDone, "2026-12-28T15:00:00Z")
	if st, err := FindAwaiting("docs", ""); err != nil || st.CompareID != "2026-12-28-a" {
		t.Errorf("mais recente = %q, %v", st.CompareID, err)
	}
	if st, err := FindAwaiting("docs", "2026-12-28-b"); err != nil || st.CompareID != "2026-12-28-b" {
		t.Errorf("por id = %q, %v", st.CompareID, err)
	}
	for _, id := range []string{"2026-12-28-z", "nao-existe", "../comparisons/2026-12-28-a", ".."} {
		if _, err := FindAwaiting("docs", id); err == nil {
			t.Errorf("-compare-id %q deveria falhar", id)
		}
	}
	if err := os.RemoveAll("docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := FindAwaiting("docs", ""); err == nil {
		t.Error("sem comparações deveria falhar")
	}
}

// RP-H1: o total de cada alternativa se refaz só com o CSV (critérios 8 e 12).
func TestMatrixCSVIsRecomputable(t *testing.T) {
	st := sampleState("d")
	out, err := RenderMatrixCSV(st)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil || len(rows) < 3 || strings.Join(rows[0], ",") != "criterio,peso,A,B,C" {
		t.Fatalf("CSV = %v, %v", rows, err)
	}
	sums, totals, situation := map[int]float64{}, map[int]string{}, map[int]string{}
	for _, r := range rows[1:] {
		for i := 2; i < len(r); i++ {
			switch r[0] {
			case "total":
				totals[i] = r[i]
			case "situacao":
				situation[i] = r[i]
			default:
				w, werr := strconv.ParseFloat(r[1], 64)
				if werr != nil {
					t.Fatalf("peso ilegível em %v", r)
				}
				if v, verr := strconv.ParseFloat(r[i], 64); verr == nil {
					sums[i] += w * v / 5
				}
			}
		}
	}
	for i, want := range map[int]string{2: "aprovada", 3: "aprovada", 4: "reprovada"} {
		if situation[i] != want {
			t.Errorf("situação da coluna %d = %q; want %q", i, situation[i], want)
		}
	}
	for _, i := range []int{2, 3} {
		if v, perr := strconv.ParseFloat(totals[i], 64); perr != nil || math.Abs(v-sums[i]) > 0.05 {
			t.Errorf("total impresso %q; refeito %v", totals[i], sums[i])
		}
	}
	if totals[4] != "" {
		t.Errorf("reprovada não tem total: %q", totals[4])
	}
}

// RP-H2: os três Markdown trazem o que o PRD pede e não quebram com barra ou quebra de linha no nome.
func TestReportsContent(t *testing.T) {
	st := sampleState("docs/comparisons/x")
	st.Alternatives[0].Name = "Redis | cluster\nnovo"
	st.Weights[0].Justification = "dinheiro não pode errar"
	st.Simulations = nil
	st.Warnings = []string{"combinação ignorada: item sem evidência"}
	matrix := RenderMatrixMarkdown(st)
	if !containsAll(matrix, "reprovada", "dinheiro não pode errar", "padrão", "82") {
		t.Errorf("MATRIZ.md:\n%s", matrix)
	}
	summary := RenderSummary(st)
	if !strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(summary), strings.SplitN(strings.TrimSpace(summary), "\n", 2)[0])), "Objetivo do projeto: pagamentos seguros") {
		t.Errorf("RESUMO.md deve abrir com o objetivo:\n%s", summary)
	}
	if !containsAll(summary, "Objetivo da comparação: não declarado", "B", "B é mais simples.") {
		t.Errorf("RESUMO.md:\n%s", summary)
	}
	report := RenderReport(st)
	if !containsAll(report, "abc123", "nenhuma simulação declarada", "AMEND_TEST", "combinação ignorada", "run-A", "Metodologia") {
		t.Errorf("RELATORIO.md:\n%s", report)
	}
	for _, md := range []string{matrix, summary, report} {
		if strings.Contains(md, "Redis | cluster\nnovo") {
			t.Error("o nome da alternativa deve ser neutralizado nas tabelas")
		}
	}
}

// RP-H3: falha de teste final ou de simulação vira alerta na matriz e no resumo (critério 33).
func TestReportsAlertOnFailedChecks(t *testing.T) {
	st := sampleState("d")
	st.Simulations = []Simulation{{Name: "carga", Command: "./c.sh"}}
	st.Alternatives[1].Simulations = []CheckResult{{Name: "carga", TimedOut: true, ExitCode: -1}}
	st.Alternatives[0].FinalChecks = []CheckResult{{Name: "testes", ExitCode: 2}}
	for name, md := range map[string]string{"matriz": RenderMatrixMarkdown(st), "resumo": RenderSummary(st)} {
		if !containsAll(md, "ALERTA", "carga", "testes") {
			t.Errorf("%s sem alerta:\n%s", name, md)
		}
	}
}

// RP-H4: resumo do terminal curto, com tabela, margem e pasta (critério 23).
func TestTerminalSummary(t *testing.T) {
	st := sampleState("docs/comparisons/2026-12-28-cache")
	s := TerminalSummary(st)
	if n := len(strings.Split(strings.TrimSpace(s), "\n")); n > 15 {
		t.Errorf("%d linhas; want até 15", n)
	}
	if !containsAll(s, "alternativa", "situação", "total", "tokens", "tempo", "reprovada", "420", "B (82/100, margem 12)", "B é mais simples.", st.Dir) {
		t.Errorf("resumo:\n%s", s)
	}
}

// RP-H5: estimativa pela média das 5 últimas execuções de ciclo; sem histórico, só o número de ciclos (critério 3).
func TestEstimate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "runs.csv")
	row := func(id, tokens, status, role string) string {
		return id + ",2026-12-28T10:00:00Z,Go,d,3,1,1,1," + tokens + "," + status + ",,low,0,0,1,c,," + role + "\n"
	}
	testutil.WriteTestFile(t, p, runsHeader+row("0", "9000000", "APPROVED", "")+row("1", "400000", "APPROVED", "")+row("2", "440000", "AMEND_TEST", "alt")+
		row("3", "420000", "APPROVED", "")+row("4", "420000", "APPROVED", "final")+row("5", "1000", "SETUP_OK", "")+row("6", "5000", "COMPARED", "compare")+
		row("7", "0", "APPROVED", "")+row("8", "420000", "APPROVED", ""))
	avg, n := EstimateTokens(p)
	if avg != 420000 || n != 5 {
		t.Fatalf("média = %d de %d; want 420000 de 5", avg, n)
	}
	if got, want := EstimateLine(3, avg, n), "[COMPARAR] 3 alternativas × ~420k tokens (média das últimas 5 execuções) ≈ 1,3M tokens"; got != want {
		t.Errorf("= %q; want %q", got, want)
	}
	if avg, n := EstimateTokens(filepath.Join(t.TempDir(), "nada.csv")); avg != 0 || n != 0 {
		t.Errorf("sem arquivo = %d, %d", avg, n)
	}
	if got := EstimateLine(3, 0, 0); !strings.Contains(got, "3 ciclos") || strings.Contains(got, "tokens") {
		t.Errorf("sem histórico = %q", got)
	}
}

// FL-H1: repassa aos ciclos as flags de configuração e nunca as que escolhem demanda, modo ou worktree.
func TestForwardArgs(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	for _, n := range []string{"task", "demand", "maker-model", "docs-dir", "worktree-dir", "ab-arm"} {
		fs.String(n, "", "")
	}
	for _, n := range []string{"manual", "yes", "y", "graph", "worktree", "resume", "refine", "json-metrics"} {
		fs.Bool(n, false, "")
	}
	fs.Int("max-attempts", 3, "")
	var refs core.StringList
	fs.Var(&refs, "ref", "")
	f := RegisterFlags(fs)
	if err := fs.Parse([]string{"-task", "x", "-alt", "A: um", "-alt", "B: dois", "-sim", "s: ./s.sh", "-goal", "g", "-compare-only", "-maker-model", "m 1",
		"-graph=false", "-max-attempts", "2", "-manual", "-yes", "-worktree", "-worktree-dir", "/w", "-ref", "r.md", "-docs-dir", "wiki"}); err != nil {
		t.Fatal(err)
	}
	if len(f.Alts) != 2 || len(f.Sims) != 1 || f.Goal != "g" || !f.CompareOnly {
		t.Errorf("flags = %+v", f)
	}
	if got, want := strings.Join(ForwardArgs(fs), "|"), "-docs-dir=wiki|-graph=false|-maker-model=m 1|-max-attempts=2"; got != want {
		t.Errorf("repassadas = %q; want %q", got, want)
	}
}

// FL-X1: combinações inválidas são recusadas antes de qualquer trabalho (critério 1).
func TestFlagsValidate(t *testing.T) {
	alts := core.StringList{"A: x", "B: y"}
	for name, c := range map[string]struct {
		f Flags
		u Usage
	}{
		"com -ab-arm":               {Flags{Compare: true}, Usage{Task: true, ABArm: "B"}},
		"-resume com -alt":          {Flags{Alts: alts}, Usage{Resume: true}},
		"-resume com -compare":      {Flags{Compare: true}, Usage{Resume: true}},
		"-compare e -no-compare":    {Flags{Compare: true, NoCompare: true}, Usage{Task: true}},
		"-stage 3":                  {Flags{Alts: alts}, Usage{Demand: true, StageSet: true, Stage: 3}},
		"-decide com -task":         {Flags{Decide: "A"}, Usage{Task: true}},
		"-decide com -compare":      {Flags{Decide: "A", Compare: true}, Usage{}},
		"-compare-id sem -decide":   {Flags{CompareID: "x"}, Usage{Task: true}},
		"-sim sem comparação e -no": {Flags{Sims: core.StringList{"a: b"}, NoCompare: true}, Usage{Task: true}},
	} {
		if err := c.f.Validate(c.u); err == nil {
			t.Errorf("%s: esperava erro", name)
		}
	}
	for name, c := range map[string]struct {
		f Flags
		u Usage
	}{
		"-alt com -task":     {Flags{Alts: alts}, Usage{Task: true, Stage: 1}},
		"-decide sozinha":    {Flags{Decide: "A", CompareID: "x"}, Usage{Stage: 1}},
		"-resume sozinha":    {Flags{}, Usage{Resume: true, Stage: 1}},
		"-ab-arm sozinha":    {Flags{}, Usage{Task: true, ABArm: "B", Stage: 1}},
		"-compare e -refine": {Flags{Compare: true}, Usage{Task: true, Refine: true, Stage: 1}},
	} {
		if err := c.f.Validate(c.u); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// FL-H2: o contexto do ciclo filho viaja numa variável só e volta igual; o texto da alternativa sai da demanda.
func TestChildEnvAndPromptSuffix(t *testing.T) {
	c := Child{CompareID: "2026-12-28-cache", Alternative: "B", Role: RoleAlt, RunID: "7", MainDir: "/p q", Index: 2, Total: 3}
	k, v, ok := strings.Cut(c.EnvEntry(), "=")
	if !ok || k != ChildEnv {
		t.Fatalf("EnvEntry = %q", c.EnvEntry())
	}
	got, err := ChildFromEnv(testutil.FakeGetenv(map[string]string{ChildEnv: v}))
	if err != nil || got == nil || *got != c {
		t.Errorf("volta = %+v, %v", got, err)
	}
	if got, err := ChildFromEnv(testutil.FakeGetenv(nil)); got != nil || err != nil {
		t.Errorf("sem a variável = %+v, %v", got, err)
	}
	if _, err := ChildFromEnv(testutil.FakeGetenv(map[string]string{ChildEnv: "{"})); err == nil {
		t.Error("valor inválido deveria falhar")
	}
	for _, title := range []string{"## Alternativa a implementar", "## Alternativa escolhida", "## Combinação escolhida"} {
		s := PromptSuffix("# Demanda: x\n\n## Descrição Original\n\nd\n\n" + title + "\n\nLRU com limite.\n\n## Plano\n\nnada\n")
		if !strings.Contains(s, "LRU com limite.") || strings.Contains(s, "nada") {
			t.Errorf("%s: %q", title, s)
		}
	}
	if s := PromptSuffix("# Demanda: x\n"); s != "" {
		t.Errorf("demanda comum = %q", s)
	}
}

// FL-H3: o COMPARATOR herda o binding do juiz (GATEKEEPER) quando o models.env do projeto ainda não o tem.
func TestResolveBinding(t *testing.T) {
	gate := core.AgentBinding{Label: "ETAPA 5", Alias: "GATEKEEPER", Bin: "gemini", Model: "pro", Args: "--yolo", Skill: "s"}
	b := ResolveBinding(gate, testutil.FakeGetenv(nil))
	if b.Alias != "COMPARATOR" || b.Bin != "gemini" || b.Model != "pro" || b.Args != "--yolo" || b.Skill != "" {
		t.Errorf("herdado = %+v", b)
	}
	b = ResolveBinding(gate, testutil.FakeGetenv(map[string]string{"MC_COMPARATOR_BIN": "claude", "MC_COMPARATOR_MODEL": "opus", "MC_COMPARATOR_ARGS": "-x", "MC_COMPARATOR_SKILL": "a/b"}))
	if b.Bin != "claude" || b.Model != "opus" || b.Args != "-x" || b.Skill != "a/b" {
		t.Errorf("próprio = %+v", b)
	}
}
