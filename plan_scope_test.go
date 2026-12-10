package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// ---------------------------------------------------------------------------
// Task 4: parser de Tasks/Arquivos do PLAN.md e métricas estruturais do plano
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PS-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P2, P3, P5)
// ---------------------------------------------------------------------------

const samplePlanMedium = `UI_SKILL: NONE
HUMANIZER: NONE
PLAN_EFFORT: medium

# Plano

## Metadados

## Tasks

### Task 1: Parser
**Arquivos:**
- ` + "`plan_scope.go`" + ` (criar)
- ` + "`./plan_scope_test.go`" + `
- [ ] Passo 1: escrever o parser

### Task 2: Telemetria
Arquivos: ` + "`makercycle.go`, `telemetry_md.go`" + `

- [ ] Passo 1

### Task 3: Sem lista
- [ ] Passo único

## Impacto de Regressão
- Arquivos: ` + "`nao_conta.go`" + `
`

// PS-H1: reconhece headings "### Task N", lista em bloco, lista inline, "./" e ignora checkboxes.
func TestParsePlanTasks(t *testing.T) {
	got := parsePlanTasks(samplePlanMedium)
	want := []planTask{
		{Title: "Task 1: Parser", Files: []string{"plan_scope.go", "plan_scope_test.go"}, HasFilesList: true},
		{Title: "Task 2: Telemetria", Files: []string{"makercycle.go", "telemetry_md.go"}, HasFilesList: true},
		{Title: "Task 3: Sem lista", Files: nil, HasFilesList: false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsePlanTasks =\n%#v\nwant\n%#v", got, want)
	}
}

// PS-E1: variações de rótulo (**Arquivos**:, - Arquivos:, ## / #### Task), itens com "*" e sem crase.
func TestParsePlanTasksLabelVariants(t *testing.T) {
	plan := "## Task 1: a\n- **Arquivos**:\n  * a.go\n  * b/c.go — modificar\n\n" +
		"#### Task 2: b\nArquivos: x.go, y.go\n" +
		"### Task 3: c\n**Arquivos:** `z.go`\n"
	got := parsePlanTasks(plan)
	if len(got) != 3 {
		t.Fatalf("esperava 3 Tasks, veio %d: %#v", len(got), got)
	}
	if !reflect.DeepEqual(got[0].Files, []string{"a.go", "b/c.go"}) {
		t.Errorf("Task 1 Files = %#v", got[0].Files)
	}
	if !reflect.DeepEqual(got[1].Files, []string{"x.go", "y.go"}) {
		t.Errorf("Task 2 Files = %#v", got[1].Files)
	}
	if !reflect.DeepEqual(got[2].Files, []string{"z.go"}) {
		t.Errorf("Task 3 Files = %#v", got[2].Files)
	}
}

// PS-E2: arquivos repetidos são deduplicados preservando a ordem; só o 1º rótulo Arquivos: da Task conta.
func TestParsePlanTasksDedupAndFirstLabelOnly(t *testing.T) {
	plan := "### Task 1: a\nArquivos: `a.go`, `b.go`, `a.go`\nArquivos: `c.go`\n"
	got := parsePlanTasks(plan)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Files, []string{"a.go", "b.go"}) {
		t.Errorf("parsePlanTasks = %#v", got)
	}
}

// PS-E3: rótulo presente mas sem arquivos conta como lista declarada vazia.
func TestParsePlanTasksEmptyFilesList(t *testing.T) {
	got := parsePlanTasks("### Task 1: a\nArquivos:\n\n- [ ] passo\n")
	if len(got) != 1 || !got[0].HasFilesList || len(got[0].Files) != 0 {
		t.Errorf("parsePlanTasks = %#v", got)
	}
}

// PS-E4: sem Tasks (plano low livre, vazio ou com BOM) devolve nil.
func TestParsePlanTasksNoTasks(t *testing.T) {
	for _, in := range []string{"", "UI_SKILL: NONE\n# Plano\n- [ ] fazer x\n", "\uFEFF## Tarefas\n", "Task 1: sem heading\n"} {
		if got := parsePlanTasks(in); got != nil {
			t.Errorf("parsePlanTasks(%q) = %#v; want nil", in, got)
		}
	}
}

// PS-E5: CRLF é aceito.
func TestParsePlanTasksCRLF(t *testing.T) {
	got := parsePlanTasks("### Task 1: a\r\nArquivos:\r\n- `a.go`\r\n")
	if len(got) != 1 || got[0].Title != "Task 1: a" || !reflect.DeepEqual(got[0].Files, []string{"a.go"}) {
		t.Errorf("parsePlanTasks(CRLF) = %#v", got)
	}
}

// PS-H2: Tasks acima do limite; limite <= 0 significa sem limite rígido.
func TestCountTasksOverLimit(t *testing.T) {
	tasks := []planTask{
		{Files: []string{"a", "b", "c"}},
		{Files: []string{"a", "b"}},
		{Files: []string{"a", "b", "c", "d"}},
		{},
	}
	cases := map[int]int{2: 2, 3: 1, 4: 0, 0: 0, -1: 0}
	for limit, want := range cases {
		if got := countTasksOverLimit(tasks, limit); got != want {
			t.Errorf("countTasksOverLimit(limit=%d) = %d; want %d", limit, got, want)
		}
	}
	if got := countTasksOverLimit(nil, 5); got != 0 {
		t.Errorf("nil = %d", got)
	}
}

// PS-H3: collectPlanTelemetry consolida nível, total de Tasks, Tasks acima do limite e rodadas.
func TestCollectPlanTelemetry(t *testing.T) {
	got := collectPlanTelemetry(samplePlanMedium, planEffortHigh, 1, 2)
	want := planTelemetry{Effort: planEffortHigh, Tasks: 3, TasksOverLimit: 2, SpecRounds: 2}
	if got != want {
		t.Errorf("collectPlanTelemetry(high,1) = %+v; want %+v", got, want)
	}
	got = collectPlanTelemetry(samplePlanMedium, planEffortMedium, 0, 1)
	want = planTelemetry{Effort: planEffortMedium, Tasks: 3, TasksOverLimit: 0, SpecRounds: 1}
	if got != want {
		t.Errorf("collectPlanTelemetry(medium) = %+v; want %+v", got, want)
	}
}

// PS-H4 / PS-X1: collectPlanTelemetryAt lê o arquivo; arquivo ausente ou diretório vira plano vazio (sem erro).
func TestCollectPlanTelemetryAt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "PLAN.md")
	if err := os.WriteFile(p, []byte(samplePlanMedium), 0644); err != nil {
		t.Fatal(err)
	}
	if got := collectPlanTelemetryAt(p, planEffortLow, 0, 1); got != (planTelemetry{Effort: planEffortLow, Tasks: 3, SpecRounds: 1}) {
		t.Errorf("collectPlanTelemetryAt = %+v", got)
	}
	if got := collectPlanTelemetryAt(filepath.Join(dir, "nao-existe.md"), planEffortHigh, 5, 0); got != (planTelemetry{Effort: planEffortHigh}) {
		t.Errorf("arquivo ausente = %+v", got)
	}
	if got := collectPlanTelemetryAt(dir, planEffortMedium, 0, 3); got != (planTelemetry{Effort: planEffortMedium, SpecRounds: 3}) {
		t.Errorf("diretório = %+v", got)
	}
}

// PS-H5: colunas do runs.csv; sem nível (execuções legadas / -setup) as quatro ficam vazias.
func TestPlanTelemetryCSVFields(t *testing.T) {
	got := planTelemetry{Effort: planEffortHigh, Tasks: 7, TasksOverLimit: 1, SpecRounds: 2}.csvFields()
	if !reflect.DeepEqual(got, []string{"high", "7", "1", "2"}) {
		t.Errorf("csvFields = %#v", got)
	}
	got = planTelemetry{Effort: planEffortLow}.csvFields()
	if !reflect.DeepEqual(got, []string{"low", "0", "0", "0"}) {
		t.Errorf("csvFields(low) = %#v", got)
	}
	got = planTelemetry{}.csvFields()
	if !reflect.DeepEqual(got, []string{"", "", "", ""}) {
		t.Errorf("csvFields(vazio) = %#v", got)
	}
}
