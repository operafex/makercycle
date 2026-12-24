package main

import (
	"encoding/csv"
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
