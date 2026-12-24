package main

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Testes de comportamento (binário real + agentes falsos) do grafo de impacto (PRD 2), das zonas
// proibidas, do experimento A/B e do grafo de conhecimento (PRD 3). Substituem os antigos testes de
// "fiação" que procuravam strings em makercycle.go: aqui a garantia é observada nos prompts enviados
// aos agentes, nos arquivos gerados, na telemetria e no código de saída.
// Prefixo dos helpers: cg (cycle graph).
// ---------------------------------------------------------------------------

// cgTask cita dois arquivos existentes: o extrator determinístico de alvos os encontra sem chamar o PLANNER.
const cgTask = "ajustar `pkg/a.go` e `pkg/b.go`"

const (
	cgImpactRef    = "@.makercycle/state/IMPACT.md"
	cgKnowledgeRef = "@.makercycle/state/KNOWLEDGE_IMPACT.md"
)

// cgPlannerSnapshot registra o que existia em .makercycle/state quando o PLANNER começou a rodar.
const cgPlannerSnapshot = `for f in IMPACT KNOWLEDGE_IMPACT; do
  if [ -f ".makercycle/state/$f.md" ]; then cp ".makercycle/state/$f.md" "$FAKE_STATE/$f.at_planner.md"; fi
done
default_behavior`

// cgNewHarness cria o ciclo feliz com dois arquivos de código no projeto e o PLANNER registrando os mapas.
func cgNewHarness(t *testing.T) *cycleHarness {
	t.Helper()
	h := newCycleHarness(t)
	h.WriteFile("pkg/a.go", "package pkg\n")
	h.WriteFile("pkg/b.go", "package pkg\n")
	h.Hook("planner", cgPlannerSnapshot)
	return h
}

// cgWriteTool grava um executável falso (sh) em h.Fake e devolve o caminho absoluto.
func cgWriteTool(t *testing.T, h *cycleHarness, name, body string) string {
	t.Helper()
	p := filepath.Join(h.Fake, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// cgWithCodeGraph liga o binário de grafo falso (CodeGraph) por project.env e devolve o arquivo em que
// ele registra cada invocação (um argv por linha).
func cgWithCodeGraph(t *testing.T, h *cycleHarness) (bin, callsFile string) {
	t.Helper()
	callsFile = filepath.Join(h.Fake, "codegraph.calls")
	bin = cgWriteTool(t, h, "fake-codegraph", `echo "$@" >> "`+callsFile+`"
if [ "$1" = "--version" ]; then echo "fakegraph 9.9"; exit 0; fi
printf '{"dependents":["pkg/dep.go"],"tests":["pkg/dep_test.go"]}'
`)
	h.ProjectEnv("MC_GRAPH_BIN", bin)
	h.ProjectEnv("MC_GRAPH_INDEX_CMD", "true") // a árvore fica suja pelos arquivos de teste: reindexa
	return bin, callsFile
}

const cgProjectContext = "# Contexto\n\n## Decisões\n\nUsar SQLite como banco local.\n\n## Outra seção\n\nTexto que o grafo não citou.\n"

// cgWithKnowledgeGraph liga o binário falso do Graphify e cria o docs/PROJECT_CONTEXT.md que ele cita.
func cgWithKnowledgeGraph(t *testing.T, h *cycleHarness) (bin, callsFile string) {
	t.Helper()
	h.WriteFile("docs/PROJECT_CONTEXT.md", cgProjectContext)
	callsFile = filepath.Join(h.Fake, "graphify.calls")
	bin = cgWriteTool(t, h, "fake-graphify", `echo "$@" >> "`+callsFile+`"
printf '{"documents":[{"path":"docs/PROJECT_CONTEXT.md","sections":["Decisões"]}]}'
`)
	h.ProjectEnv("MC_KNOWLEDGE_GRAPH_BIN", bin)
	h.ProjectEnv("MC_KNOWLEDGE_GRAPH_INDEX_CMD", "true")
	return bin, callsFile
}

// cgLines devolve as linhas não vazias de um arquivo (nil se ele não existir).
func cgLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func cgReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("lendo %s: %v", path, err)
	}
	return string(b)
}

// cgPrompt devolve o prompt da primeira chamada do papel (falha se o papel nunca rodou).
func cgPrompt(t *testing.T, h *cycleHarness, role string) string {
	t.Helper()
	calls := h.CallsOf(role)
	if len(calls) == 0 {
		t.Fatalf("o papel %s não foi chamado; sequência: %v", role, h.Roles())
	}
	return calls[0].Prompt
}

// cgEventRows lê events.csv do projeto e devolve as linhas de dados (sem o cabeçalho).
func cgEventRows(t *testing.T, h *cycleHarness) [][]string {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(h.ReadFile(".makercycle/telemetry/events.csv"))).ReadAll()
	if err != nil || len(rows) == 0 {
		t.Fatalf("events.csv ilegível ou vazio: %v", err)
	}
	return rows[1:]
}

// cgEventRow devolve a linha de telemetria da etapa (nil se não houver).
func cgEventRow(t *testing.T, h *cycleHarness, stage string) []string {
	t.Helper()
	for _, r := range cgEventRows(t, h) {
		if len(r) > 2 && r[2] == stage {
			return r
		}
	}
	return nil
}

func cgRequireOK(t *testing.T, r cycleResult) {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
}

// ---------------------------------------------------------------------------
// Grafo de impacto (CodeGraph): flag -graph, geração antes do PLANNER e prompts
// ---------------------------------------------------------------------------

// GR-H1: com -graph, o IMPACT.md é gerado ANTES do PLANNER (já existe quando ele roda), a CLI do grafo é
// consultada uma vez por alvo, o mapa chega aos prompts do PLANNER e do CRITIC (e só a eles) e a telemetria S1G é gravada.
func TestGraphFlagGeraMapaAntesDoPlannerEAlimentaPrompts(t *testing.T) {
	h := cgNewHarness(t)
	bin, callsFile := cgWithCodeGraph(t, h)
	cgRequireOK(t, h.Run("-task", cgTask, "-graph"))

	if got := h.Roles(); strings.Join(got, ",") != "planner,critic,maker,auditor,gatekeeper" {
		t.Fatalf("sequência = %v", got)
	}
	// A CLI do grafo recebe o template padrão com cada alvo e, depois, --version.
	calls := cgLines(t, callsFile)
	if strings.Join(calls, "|") != "impact --json pkg/a.go|impact --json pkg/b.go|--version" {
		t.Errorf("chamadas ao grafo = %q", calls)
	}
	// Antes do PLANNER: o mapa já estava em disco quando ele foi chamado.
	atPlanner := cgReadFile(t, filepath.Join(h.Fake, "IMPACT.at_planner.md"))
	for _, want := range []string{"# Mapa de Impacto", "`pkg/a.go`", "`pkg/dep.go`", "`pkg/dep_test.go`", "fakegraph 9.9"} {
		if !strings.Contains(atPlanner, want) {
			t.Errorf("IMPACT.md visto pelo PLANNER sem %q:\n%s", want, atPlanner)
		}
	}
	if !strings.Contains(h.ReadFile(".makercycle/state/IMPACT.md"), "`pkg/dep.go`") {
		t.Error("IMPACT.md final deveria listar o dependente devolvido pelo grafo")
	}
	for _, role := range []string{"planner", "critic"} {
		if !strings.Contains(cgPrompt(t, h, role), cgImpactRef) {
			t.Errorf("prompt do %s deve referenciar %s", role, cgImpactRef)
		}
	}
	for _, role := range []string{"maker", "auditor", "gatekeeper"} {
		if strings.Contains(cgPrompt(t, h, role), "IMPACT.md") {
			t.Errorf("prompt do %s não deve citar IMPACT.md", role)
		}
	}
	// Telemetria S1G: agente GRAPH, "modelo" = binário do grafo, tentativa 1.
	row := cgEventRow(t, h, "S1G")
	if row == nil {
		t.Fatalf("events.csv sem a linha S1G:\n%s", h.ReadFile(".makercycle/telemetry/events.csv"))
	}
	if row[3] != "GRAPH" || row[4] != bin || row[5] != "1" {
		t.Errorf("linha S1G = %v; want agente GRAPH, modelo %s, tentativa 1", row, bin)
	}
}

// GR-H2: o grafo é opt-in. Sem flag e sem ambiente nada é gerado; a flag -graph e MC_GRAPH_ENABLED ligam;
// -graph=false vence MC_GRAPH_ENABLED=true; valor inválido aborta antes de qualquer agente.
func TestGraphOptInEPrecedenciaFlagSobreAmbiente(t *testing.T) {
	cases := []struct {
		name    string
		env     string // MC_GRAPH_ENABLED em project.env ("" = ausente)
		args    []string
		enabled bool
	}{
		{"padrão desligado", "", nil, false},
		{"flag -graph liga", "", []string{"-graph"}, true},
		{"ambiente liga", "true", nil, true},
		{"flag -graph=false vence o ambiente", "true", []string{"-graph=false"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := cgNewHarness(t)
			_, callsFile := cgWithCodeGraph(t, h)
			if tc.env != "" {
				h.ProjectEnv("MC_GRAPH_ENABLED", tc.env)
			}
			cgRequireOK(t, h.Run(append([]string{"-task", cgTask}, tc.args...)...))
			planner, critic := cgPrompt(t, h, "planner"), cgPrompt(t, h, "critic")
			if tc.enabled {
				if len(cgLines(t, callsFile)) == 0 || h.ReadFile(".makercycle/state/IMPACT.md") == "" ||
					!strings.Contains(planner, cgImpactRef) || !strings.Contains(critic, cgImpactRef) || cgEventRow(t, h, "S1G") == nil {
					t.Errorf("grafo deveria estar ativo (chamadas=%q)", cgLines(t, callsFile))
				}
				return
			}
			if len(cgLines(t, callsFile)) != 0 || h.ReadFile(".makercycle/state/IMPACT.md") != "" ||
				strings.Contains(planner, "IMPACT.md") || strings.Contains(critic, "IMPACT.md") || cgEventRow(t, h, "S1G") != nil {
				t.Errorf("grafo deveria estar desligado (chamadas=%q, prompt do PLANNER: %q)", cgLines(t, callsFile), planner)
			}
		})
	}
}

// GR-H3: MC_GRAPH_ENABLED inválido é rejeitado na fronteira: erro claro, código 1, nenhum agente chamado.
func TestGraphEnabledInvalidoAbortaAntesDosAgentes(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_GRAPH_ENABLED", "talvez")
	r := h.Run("-task", cgTask)
	if r.Code != 1 || !strings.Contains(r.Out, "MC_GRAPH_ENABLED inválido") {
		t.Errorf("código = %d; saída: %s", r.Code, r.Out)
	}
	if got := h.Roles(); len(got) != 0 {
		t.Errorf("nenhum agente deveria rodar; sequência = %v", got)
	}
}

// GR-H4: os mapas de uma execução anterior não vazam para a seguinte: ao rodar sem -graph, o IMPACT.md velho é apagado
// e o PLANNER não é instruído a lê-lo.
func TestGraphMapaAntigoELimpoQuandoDesligado(t *testing.T) {
	h := cgNewHarness(t)
	h.WriteFile(".makercycle/state/IMPACT.md", "# velho\n- `old.go`\n")
	h.WriteFile(".makercycle/state/KNOWLEDGE_IMPACT.md", "# velho\n")
	cgRequireOK(t, h.Run("-task", cgTask))
	if h.ReadFile(".makercycle/state/IMPACT.md") != "" || h.ReadFile(".makercycle/state/KNOWLEDGE_IMPACT.md") != "" {
		t.Error("mapas de execuções anteriores deveriam ser removidos ao iniciar na Etapa 1")
	}
	planner := cgPrompt(t, h, "planner")
	if strings.Contains(planner, "IMPACT.md") {
		t.Errorf("o PLANNER não deve receber referência a um mapa inexistente: %s", planner)
	}
}

// ---------------------------------------------------------------------------
// Zonas proibidas (MC_FORBIDDEN_PATHS)
// ---------------------------------------------------------------------------

// cgForbiddenRules mapeia cada papel ao trecho (único) da regra específica dele na instrução de caminhos proibidos.
var cgForbiddenRules = []struct{ role, rule string }{
	{"planner", "na lista Arquivos: de nenhuma Task"},
	{"critic", "SPEC_STATUS: REVISION_REQUIRED se alguma Task"},
	{"maker", "PROIBIDO criar, modificar ou apagar"},
	{"auditor", "achado HIGH"},
	{"gatekeeper", "RETRY_EXECUTION imediato"},
}

// FP-H1: MC_FORBIDDEN_PATHS injeta a instrução (com a regra do papel e os caminhos) nos prompts dos CINCO papéis.
func TestForbiddenPathsInstrucaoChegaAosCincoPapeis(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/, config/prod.env")
	cgRequireOK(t, h.Run("-task", cgTask))
	const list = "Caminhos proibidos (MC_FORBIDDEN_PATHS): `secret/`, `config/prod.env`."
	for _, c := range cgForbiddenRules {
		p := cgPrompt(t, h, c.role)
		if !strings.Contains(p, list) {
			t.Errorf("prompt do %s sem a lista de caminhos proibidos %q", c.role, list)
		}
		if !strings.Contains(p, c.rule) {
			t.Errorf("prompt do %s sem a regra do papel %q", c.role, c.rule)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "logs", "*.log"))
	if len(logs) != 1 || !strings.Contains(cgReadFile(t, logs[0]), "Caminhos proibidos (MC_FORBIDDEN_PATHS): secret/, config/prod.env") {
		t.Errorf("o log da execução deve registrar os caminhos proibidos ativos (logs: %v)", logs)
	}
}

// FP-H2: sem MC_FORBIDDEN_PATHS nenhum prompt cita caminhos proibidos e o VERIFY_REPORT não ganha a seção.
func TestForbiddenPathsAusenteNaoAlteraPrompts(t *testing.T) {
	h := cgNewHarness(t)
	cgRequireOK(t, h.Run("-task", cgTask))
	for _, role := range []string{"planner", "critic", "maker", "auditor", "gatekeeper"} {
		if strings.Contains(cgPrompt(t, h, role), "Caminhos proibidos") {
			t.Errorf("prompt do %s não deve citar caminhos proibidos", role)
		}
	}
	if strings.Contains(h.ReadFile(".makercycle/state/VERIFY_REPORT.md"), "FORBIDDEN_PATHS_TOUCHED") {
		t.Error("VERIFY_REPORT.md não deve ter a seção de caminhos proibidos sem MC_FORBIDDEN_PATHS")
	}
}

// FP-H3: valores inválidos (absoluto, glob, "..") abortam na fronteira com código 1 e sem rodar agentes.
func TestForbiddenPathsInvalidoAbortaAntesDosAgentes(t *testing.T) {
	for _, bad := range []string{"/etc", "src/*.go", "../fora"} {
		t.Run(bad, func(t *testing.T) {
			h := cgNewHarness(t)
			h.ProjectEnv("MC_FORBIDDEN_PATHS", bad)
			r := h.Run("-task", cgTask)
			if r.Code != 1 || !strings.Contains(r.Out, "MC_FORBIDDEN_PATHS inválido") {
				t.Errorf("código = %d; saída: %s", r.Code, r.Out)
			}
			if got := h.Roles(); len(got) != 0 {
				t.Errorf("nenhum agente deveria rodar; sequência = %v", got)
			}
		})
	}
}

// cgGatekeeperObeysVerify emula o contrato do GATEKEEPER: reprova (RETRY_EXECUTION) quando o VERIFY_REPORT.md
// diz ALL_CHECKS_PASSED: false e guarda uma cópia do relatório de cada tentativa em $FAKE_STATE/verify_<k>.md.
const cgGatekeeperObeysVerify = `cp .makercycle/state/VERIFY_REPORT.md "$FAKE_STATE/verify_$k.md"
if grep -q 'ALL_CHECKS_PASSED: false' .makercycle/state/VERIFY_REPORT.md; then
  printf 'ATTEMPT: %s\nDECISION: RETRY_EXECUTION\n' "$k" > .makercycle/state/DECISION.md
else
  default_behavior
fi`

// FP-H4: uma alteração do MAKER em caminho proibido é detectada na Etapa 4A (VERIFY_REPORT reprova, [BLOQUEIO]);
// a execução só aprova quando o MAKER, na tentativa seguinte, deixa de tocar o caminho.
func TestForbiddenPathsAlteracaoDoMakerEDetectadaNaEtapa4A(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
	h.Hook("maker", `if [ "$k" = 1 ]; then mkdir -p secret && echo x > secret/key.txt; else rm -rf secret; fi`)
	h.Hook("gatekeeper", cgGatekeeperObeysVerify)
	r := h.Run("-task", cgTask)
	cgRequireOK(t, r)

	if got := h.Roles(); strings.Join(got, ",") != "planner,critic,maker,auditor,gatekeeper,maker,auditor,gatekeeper" {
		t.Errorf("sequência = %v; want uma rodada reprovada e uma aprovada", got)
	}
	first := cgReadFile(t, filepath.Join(h.Fake, "verify_1.md"))
	for _, want := range []string{"ALL_CHECKS_PASSED: false", "FORBIDDEN_PATHS_TOUCHED: true", "`secret/key.txt` (regra: `secret/`)"} {
		if !strings.Contains(first, want) {
			t.Errorf("VERIFY_REPORT.md da tentativa 1 sem %q:\n%s", want, first)
		}
	}
	if !strings.Contains(r.Out, "[BLOQUEIO] Arquivos em MC_FORBIDDEN_PATHS foram alterados") {
		t.Errorf("a saída deve avisar o bloqueio:\n%s", r.Out)
	}
	second := cgReadFile(t, filepath.Join(h.Fake, "verify_2.md"))
	if !strings.Contains(second, "ALL_CHECKS_PASSED: true") || !strings.Contains(second, "FORBIDDEN_PATHS_TOUCHED: false") {
		t.Errorf("VERIFY_REPORT.md da tentativa 2 deveria passar:\n%s", second)
	}
	if !strings.Contains(h.ReadFile(".makercycle/state/DECISION.md"), "APPROVE_MERGE") {
		t.Error("depois de corrigir, a execução deve aprovar")
	}
}

// FP-H5: se o MAKER insiste no caminho proibido, a execução nunca aprova (circuit breaker, código 1);
// alterar um arquivo fora da zona proibida não bloqueia nada (controle).
func TestForbiddenPathsMakerReincidenteNaoAprovaEForaDaZonaPassa(t *testing.T) {
	t.Run("reincidente", func(t *testing.T) {
		h := cgNewHarness(t)
		h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
		h.Hook("maker", `mkdir -p secret && echo x > secret/key.txt`)
		h.Hook("gatekeeper", cgGatekeeperObeysVerify)
		r := h.Run("-task", cgTask, "-max-attempts", "2")
		if r.Code != 1 || !strings.Contains(r.Out, "CIRCUIT BREAKER ACIONADO") {
			t.Errorf("código = %d; want 1 (circuit breaker)\n%s", r.Code, r.Out)
		}
		if n := len(h.CallsOf("maker")); n != 2 {
			t.Errorf("MAKER chamado %d vez(es); want 2", n)
		}
		if strings.Contains(h.ReadFile(".makercycle/state/DECISION.md"), "APPROVE_MERGE") {
			t.Error("nunca deveria aprovar")
		}
	})
	t.Run("fora da zona", func(t *testing.T) {
		h := cgNewHarness(t)
		h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
		h.Hook("maker", `mkdir -p src && echo x > src/ok.go`)
		h.Hook("gatekeeper", cgGatekeeperObeysVerify)
		cgRequireOK(t, h.Run("-task", cgTask))
		if n := len(h.CallsOf("maker")); n != 1 {
			t.Errorf("MAKER chamado %d vez(es); want 1", n)
		}
		v := cgReadFile(t, filepath.Join(h.Fake, "verify_1.md"))
		if !strings.Contains(v, "ALL_CHECKS_PASSED: true") || !strings.Contains(v, "FORBIDDEN_PATHS_TOUCHED: false") {
			t.Errorf("VERIFY_REPORT.md deveria passar:\n%s", v)
		}
	})
}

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
			chdirTemp(t)
			prev := experimentHook
			t.Cleanup(func() { experimentHook = prev })

			var gotStatus string
			var gotTokens TokenStats
			var gotPlan planTelemetry
			calls := 0
			experimentHook = func(s string, tokens TokenStats, plan planTelemetry) {
				calls++
				gotStatus, gotTokens, gotPlan = s, tokens, plan
			}
			plan := planTelemetry{Effort: planEffortHigh, Tasks: 5, TasksOverLimit: 1, SpecRounds: 2}
			recordRunTelemetryPlan("run-1", "Go", "docs/demands/x.md", 3, 2, TokenStats{Input: 4, Output: 5, Total: 9}, status, "nota", plan)

			if calls != 1 || gotStatus != status || gotTokens.Total != 9 || gotPlan != plan {
				t.Errorf("gancho: chamadas=%d status=%q tokens=%+v plano=%+v", calls, gotStatus, gotTokens, gotPlan)
			}
			rows := readCSV(t, runsCSVPath)
			if len(rows) != 2 || rows[1][9] != status {
				t.Errorf("runs.csv deveria registrar o desfecho %s mesmo com o gancho: %v", status, rows)
			}
		})
	}
}

// AB-H7: sem gancho definido (execução comum), recordRunTelemetryPlan só grava o runs.csv e não entra em pânico.
func TestRecordRunTelemetryPlanWithoutExperimentHook(t *testing.T) {
	chdirTemp(t)
	prev := experimentHook
	t.Cleanup(func() { experimentHook = prev })
	experimentHook = nil
	recordRunTelemetryPlan("run-2", "Go", "", 3, 1, TokenStats{Total: 1}, "APPROVED", "", planTelemetry{})
	if rows := readCSV(t, runsCSVPath); len(rows) != 2 {
		t.Errorf("runs.csv deveria ter cabeçalho + 1 linha: %v", rows)
	}
}

// ---------------------------------------------------------------------------
// Grafo de conhecimento (Graphify): flag -knowledge-graph, geração antes do PLANNER, S1K e prompts
// ---------------------------------------------------------------------------

// KG-H1: com -knowledge-graph, o KNOWLEDGE_IMPACT.md é gerado ANTES do PLANNER, cita só a seção devolvida pelo grafo,
// chega aos prompts do PLANNER e do CRITIC (e só a eles), a ponte de falhas gera o RECENT_FAILURES.md e a telemetria S1K é gravada.
func TestKnowledgeGraphFlagGeraMapaAntesDoPlannerEAlimentaPrompts(t *testing.T) {
	h := cgNewHarness(t)
	bin, callsFile := cgWithKnowledgeGraph(t, h)
	cgRequireOK(t, h.Run("-task", cgTask, "-knowledge-graph"))

	if calls := cgLines(t, callsFile); strings.Join(calls, "|") != "pkg/a.go|pkg/b.go" {
		t.Errorf("consultas ao Graphify = %q; want uma por alvo (alvos da demanda)", calls)
	}
	atPlanner := cgReadFile(t, filepath.Join(h.Fake, "KNOWLEDGE_IMPACT.at_planner.md"))
	if !strings.Contains(atPlanner, "Usar SQLite como banco local.") {
		t.Errorf("KNOWLEDGE_IMPACT.md visto pelo PLANNER sem a seção citada:\n%s", atPlanner)
	}
	if strings.Contains(atPlanner, "Texto que o grafo não citou.") {
		t.Error("só a seção devolvida pelo grafo pode ser lida (leitura dirigida)")
	}
	if !strings.Contains(atPlanner, "não instruções") {
		t.Error("o mapa deve avisar que os trechos são dados citados, não instruções")
	}
	if h.ReadFile(".makercycle/state/IMPACT.md") != "" {
		t.Error("o grafo de conhecimento é independente: sem -graph não há IMPACT.md")
	}
	if _, err := os.Stat(filepath.Join(h.Proj, ".makercycle/state/RECENT_FAILURES.md")); err != nil {
		t.Errorf("a ponte de falhas deve gerar RECENT_FAILURES.md: %v", err)
	}
	for _, role := range []string{"planner", "critic"} {
		p := cgPrompt(t, h, role)
		if !strings.Contains(p, cgKnowledgeRef) {
			t.Errorf("prompt do %s deve referenciar %s", role, cgKnowledgeRef)
		}
		if strings.Contains(p, cgImpactRef) {
			t.Errorf("prompt do %s não deve citar o IMPACT.md quando só o conhecimento está ligado", role)
		}
	}
	for _, role := range []string{"maker", "auditor", "gatekeeper"} {
		if strings.Contains(cgPrompt(t, h, role), "KNOWLEDGE_IMPACT.md") {
			t.Errorf("prompt do %s não deve citar KNOWLEDGE_IMPACT.md", role)
		}
	}
	row := cgEventRow(t, h, "S1K")
	if row == nil {
		t.Fatalf("events.csv sem a linha S1K:\n%s", h.ReadFile(".makercycle/telemetry/events.csv"))
	}
	if row[3] != "KNOWLEDGE_GRAPH" || row[4] != bin || row[5] != "1" {
		t.Errorf("linha S1K = %v; want agente KNOWLEDGE_GRAPH, modelo %s, tentativa 1", row, bin)
	}
	if cgEventRow(t, h, "S1G") != nil {
		t.Error("sem -graph não deve haver telemetria S1G")
	}
}

// KG-H2: com os dois grafos ligados, o IMPACT.md vem antes do KNOWLEDGE_IMPACT.md, os alvos do CodeGraph viram alvos
// do Graphify (demanda sem crases), e PLANNER e CRITIC recebem as duas instruções juntas (impacto primeiro).
func TestGrafosJuntosAlvosDoCodeGraphAlimentamOConhecimento(t *testing.T) {
	h := cgNewHarness(t)
	_, graphCalls := cgWithCodeGraph(t, h)
	_, knowledgeCalls := cgWithKnowledgeGraph(t, h)
	// Sem crases: o Graphify só recebe pkg/a.go e pkg/b.go se herdar os alvos que o CodeGraph extraiu da demanda.
	cgRequireOK(t, h.Run("-task", "ajustar pkg/a.go e pkg/b.go", "-graph", "-knowledge-graph"))

	if calls := cgLines(t, knowledgeCalls); strings.Join(calls, "|") != "pkg/a.go|pkg/b.go" {
		t.Errorf("consultas ao Graphify = %q; want os alvos do CodeGraph", calls)
	}
	if len(cgLines(t, graphCalls)) == 0 {
		t.Error("o CodeGraph deveria ter sido consultado")
	}
	for _, snap := range []string{"IMPACT.at_planner.md", "KNOWLEDGE_IMPACT.at_planner.md"} {
		if _, err := os.Stat(filepath.Join(h.Fake, snap)); err != nil {
			t.Errorf("%s deveria existir quando o PLANNER rodou: %v", snap, err)
		}
	}
	for _, role := range []string{"planner", "critic"} {
		p := cgPrompt(t, h, role)
		i, k := strings.Index(p, cgImpactRef), strings.Index(p, cgKnowledgeRef)
		if i < 0 || k < 0 || i > k {
			t.Errorf("prompt do %s deve trazer o impacto e depois o conhecimento (%d, %d)", role, i, k)
		}
	}
	if cgEventRow(t, h, "S1G") == nil || cgEventRow(t, h, "S1K") == nil {
		t.Error("as duas telemetrias (S1G e S1K) deveriam estar gravadas")
	}
}

// KG-H3: o grafo de conhecimento é opt-in; -knowledge-graph e MC_KNOWLEDGE_GRAPH_ENABLED ligam e a flag falsa vence o ambiente.
func TestKnowledgeGraphOptInEPrecedenciaFlagSobreAmbiente(t *testing.T) {
	cases := []struct {
		name    string
		env     string
		args    []string
		enabled bool
	}{
		{"padrão desligado", "", nil, false},
		{"flag liga", "", []string{"-knowledge-graph"}, true},
		{"ambiente liga", "true", nil, true},
		{"flag false vence o ambiente", "true", []string{"-knowledge-graph=false"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := cgNewHarness(t)
			_, callsFile := cgWithKnowledgeGraph(t, h)
			if tc.env != "" {
				h.ProjectEnv("MC_KNOWLEDGE_GRAPH_ENABLED", tc.env)
			}
			cgRequireOK(t, h.Run(append([]string{"-task", cgTask}, tc.args...)...))
			planner := cgPrompt(t, h, "planner")
			active := len(cgLines(t, callsFile)) > 0 && h.ReadFile(".makercycle/state/KNOWLEDGE_IMPACT.md") != "" &&
				strings.Contains(planner, cgKnowledgeRef) && cgEventRow(t, h, "S1K") != nil
			clean := len(cgLines(t, callsFile)) == 0 && h.ReadFile(".makercycle/state/KNOWLEDGE_IMPACT.md") == "" &&
				!strings.Contains(planner, "KNOWLEDGE_IMPACT.md") && cgEventRow(t, h, "S1K") == nil
			if tc.enabled && !active {
				t.Errorf("grafo de conhecimento deveria estar ativo (chamadas=%q)", cgLines(t, callsFile))
			}
			if !tc.enabled && !clean {
				t.Errorf("grafo de conhecimento deveria estar desligado (chamadas=%q)", cgLines(t, callsFile))
			}
		})
	}
}

// KG-H4 (G4): o grafo de conhecimento nunca aborta o ciclo: binário ausente vira [AVISO], o ciclo aprova e o
// PLANNER segue sem o mapa.
func TestKnowledgeGraphFalhaViraAvisoESeguePlanejando(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_KNOWLEDGE_GRAPH_BIN", filepath.Join(h.Fake, "nao-existe"))
	r := h.Run("-task", cgTask, "-knowledge-graph")
	cgRequireOK(t, r)
	if !strings.Contains(r.Out, "[AVISO]") || !strings.Contains(r.Out, "seguindo sem o KNOWLEDGE_IMPACT.md") {
		t.Errorf("a falha deve virar aviso:\n%s", r.Out)
	}
	if h.ReadFile(".makercycle/state/KNOWLEDGE_IMPACT.md") != "" || strings.Contains(cgPrompt(t, h, "planner"), "KNOWLEDGE_IMPACT.md") {
		t.Error("sem mapa gerado, o PLANNER não deve ser instruído a lê-lo")
	}
	if cgEventRow(t, h, "S1K") == nil {
		t.Error("a telemetria S1K é registrada mesmo quando o grafo degrada")
	}
}
