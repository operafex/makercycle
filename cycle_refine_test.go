package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
)

// ---------------------------------------------------------------------------
// Testes de comportamento do -refine. Usam o harness de ciclo e os helpers de cycle_manual_test.go.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// -refine
// ---------------------------------------------------------------------------

// refineHarness prepara o harness para o -refine: o entrevistador (MC_REFINE_BIN) é o papel "scout",
// para distinguir suas chamadas das do PLANNER do ciclo; ambos respondem com hookRefine.
func refineHarness(t *testing.T) *cycleHarness {
	t.Helper()
	h := newCycleHarness(t)
	h.Hook("scout", hookRefine)
	h.Hook("planner", hookRefine)
	h.Setenv("MC_REFINE_BIN", filepath.Join(filepath.Dir(h.Proj), "bin", "scout"))
	return h
}

// PW-H4a: -refine faz a entrevista (perguntas do agente, respostas do usuário), grava a referência
// em docs/references/ e a injeta como -ref no PLANNER e na demanda; depois roda o ciclo completo.
func TestRefineGeraReferenciaEInjetaNaDemanda(t *testing.T) {
	h := refineHarness(t)
	r := h.RunWithStdin(stdinLines("resposta um", "resposta dois", "s"), "-refine", "-task", "ideia de teste")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := "scout,scout,planner,critic,maker,auditor,gatekeeper"
	if got := joinRoles(h.Roles()); got != want {
		t.Errorf("sequência = %s; want %s (MC_REFINE_BIN entrevista; o ciclo roda a seguir)", got, want)
	}
	name := core.Slugify("ideia de teste") + ".md"
	ref := h.ReadFile("docs/references/" + name)
	if !strings.Contains(ref, "## Critérios de aceite") {
		t.Errorf("referência não gravada em docs/references/%s:\n%s", name, ref)
	}
	scout := h.CallsOf("scout")
	if !strings.Contains(scout[0].Prompt, "ideia de teste") || !strings.Contains(scout[0].Prompt, "no máximo 3 perguntas") {
		t.Errorf("1ª chamada deve pedir perguntas sobre a ideia:\n%s", scout[0].Prompt)
	}
	for _, ans := range []string{"Qual o escopo?", "resposta um", "Quais arquivos?", "resposta dois"} {
		if !strings.Contains(scout[1].Prompt, ans) {
			t.Errorf("a especificação deve conter %q (entrevista)\n%s", ans, scout[1].Prompt)
		}
	}
	plannerPrompt := h.CallsOf("planner")[0].Prompt
	if !strings.Contains(plannerPrompt, "@docs/references/"+name) {
		t.Errorf("o PLANNER do ciclo deve receber a referência gerada como -ref (@docs/references/%s):\n%s", name, plannerPrompt)
	}
	if demand := h.ReadFile(demandFileOf(t, h)); !strings.Contains(demand, "**Referências:** `docs/references/"+name+"`") {
		t.Errorf("a demanda deve listar a referência:\n%s", demand)
	}
	// Telemetria: as duas chamadas do refinador entram como S1R.
	if n := strings.Count(h.ReadFile(".makercycle/telemetry/events.csv"), ",S1R,"); n != 2 {
		t.Errorf("eventos S1R = %d; want 2\n%s", n, h.ReadFile(".makercycle/telemetry/events.csv"))
	}
}

// PW-H4b: sem MC_REFINE_BIN o refinador herda o binding do PLANNER; recusar o início grava a referência,
// ensina o comando para depois e sai com 0 sem registrar demanda nem rodar o ciclo.
func TestRefineRecusarInicioNaoRodaOCiclo(t *testing.T) {
	h := newCycleHarness(t)
	h.Hook("planner", hookRefine)
	r := h.RunWithStdin(stdinLines("r1", "r2", "n"), "-refine", "-task", "ideia sem ciclo")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := joinRoles(h.Roles()); got != "planner,planner" {
		t.Errorf("sequência = %s; want planner,planner (binding do PLANNER; sem ciclo)", got)
	}
	name := core.Slugify("ideia sem ciclo") + ".md"
	if h.ReadFile("docs/references/"+name) == "" {
		t.Errorf("a referência deve ser gravada mesmo sem iniciar o ciclo")
	}
	if !strings.Contains(r.Out, `makercycle -task "ideia sem ciclo" -ref `+name) {
		t.Errorf("saída deve ensinar como iniciar depois\n%s", r.Out)
	}
	if files, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "demands", "*-ideia-sem-ciclo.md")); len(files) != 0 {
		t.Errorf("nenhuma demanda deve ser registrada: %v", files)
	}
}

// PW-H4c: sem -task o -refine pergunta a ideia inicial no terminal e a usa na entrevista.
func TestRefinePerguntaAIdeiaSemTask(t *testing.T) {
	h := newCycleHarness(t)
	h.Hook("planner", hookRefine)
	r := h.RunWithStdin(stdinLines("minha ideia solta", "r1", "r2", "n"), "-refine")
	if r.Code != 0 || !strings.Contains(r.Out, "Descreva a ideia inicial para o -refine") {
		t.Fatalf("código %d; deve perguntar a ideia\n%s", r.Code, r.Out)
	}
	if c := h.CallsOf("planner"); len(c) != 2 || !strings.Contains(c[0].Prompt, "minha ideia solta") {
		t.Errorf("a entrevista deve partir da ideia digitada: %v", c)
	}
	if h.ReadFile("docs/references/"+core.Slugify("minha ideia solta")+".md") == "" {
		t.Errorf("referência não gravada a partir da ideia digitada")
	}
}

// PW-H4d: -refine roda depois da autenticação: sem credencial nenhum agente é chamado
// e nenhuma referência é gravada.
func TestRefineExigeAutenticacaoAntesDoAgente(t *testing.T) {
	h := refineHarness(t)
	h.Setenv("ANTHROPIC_API_KEY", "")
	r := h.RunWithStdin(stdinLines("a", "b", "s"), "-refine", "-task", "ideia sem chave")
	if r.Code != 1 {
		t.Errorf("código = %d; want 1\n%s", r.Code, r.Out)
	}
	if len(h.Calls()) != 0 {
		t.Errorf("sem autenticação nenhum agente pode rodar: %v", h.Roles())
	}
	if files, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "references", "*.md")); len(files) != 0 {
		t.Errorf("nenhuma referência deve ser gravada: %v", files)
	}
}

// PW-H4e: -refine não combina com -demand, -resume nem -stage diferente de 1: recusado antes de qualquer agente.
func TestRefineRecusaFlagsIncompativeis(t *testing.T) {
	for _, args := range [][]string{
		{"-refine", "-demand", "2026-01-01-x.md"},
		{"-refine", "-resume"},
		{"-refine", "-task", "x", "-stage", "3"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			h := refineHarness(t)
			r := h.Run(args...)
			if r.Code != 1 || !strings.Contains(r.Out, "-refine") {
				t.Errorf("código %d; want 1 citando -refine\n%s", r.Code, r.Out)
			}
			if len(h.Calls()) != 0 {
				t.Errorf("nenhum agente deve rodar: %v", h.Roles())
			}
		})
	}
}
