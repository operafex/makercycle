package main

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Testes de comportamento do resumo por etapa e da pergunta de banco de dados. Rodam o binário real com o
// harness de ciclo e substituem TestStageSummaryWiring e TestDatabaseWiring, que procuravam strings no código-fonte.
// ---------------------------------------------------------------------------

// WR-H6: cada etapa do -task imprime o resumo ao concluir, com o acumulado de tokens crescendo.
func TestCycleStageSummaryPrintedAfterEachStage(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "demo do resumo por etapa")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	indexAll(t, r.Out,
		"✓ E1 PLAN concluída em", "✓ E2 CHALLENGE concluída em", "✓ E3 MAKE concluída em",
		"✓ E4 VERIFY concluída em", "✓ E5 GATE concluída em")
	if n := strings.Count(r.Out, "| Acumulado: ~"); n < 5 {
		t.Errorf("o resumo de cada etapa deve trazer o acumulado de tokens; encontrado em %d linhas\n%s", n, r.Out)
	}
}

// WR-H6b: o SCAN do -setup também imprime o resumo da etapa 0.
func TestCycleStageSummaryPrintedAfterSetupScan(t *testing.T) {
	h := newCycleHarness(t)
	h.WriteFile("go.mod", "module demo\n\ngo 1.22\n")
	// O SCOUT falso não gera o contexto do projeto, então o código de saída não importa aqui: só o resumo da etapa.
	r := h.RunWithStdin("\n\n", "-setup")
	if !strings.Contains(r.Out, "✓ E0 SCAN concluída em") {
		t.Errorf("o -setup deve imprimir o resumo da etapa 0:\n%s", r.Out)
	}
}

// WR-H7: MC_DATABASE chega aos prompts do PLANNER, do MAKER e do GATEKEEPER (e só a eles).
func TestCycleDatabaseContextReachesPlannerMakerGatekeeper(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_DATABASE", "PostgreSQL")
	r := h.Run("-task", "criar tabela de clientes")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := "Banco de dados do projeto (MC_DATABASE): PostgreSQL."
	for _, role := range []string{"planner", "maker", "gatekeeper"} {
		calls := h.CallsOf(role)
		if len(calls) == 0 || !strings.Contains(calls[0].Prompt, want) {
			t.Errorf("o prompt do %s deve conter %q", role, want)
		}
	}
	for _, role := range []string{"critic", "auditor"} {
		for _, c := range h.CallsOf(role) {
			if strings.Contains(c.Prompt, "MC_DATABASE") {
				t.Errorf("o prompt do %s não deve citar o banco de dados", role)
			}
		}
	}
	if strings.Contains(r.Out, "Qual banco de dados o projeto deve usar?") {
		t.Errorf("com MC_DATABASE definido a pergunta não deve aparecer:\n%s", r.Out)
	}
}

// WR-H7b: demanda que menciona persistência, sem MC_DATABASE, pergunta o banco antes da Etapa 1 e grava a escolha.
func TestCycleDatabasePromptBeforePlanWhenDemandMentionsPersistence(t *testing.T) {
	h := newCycleHarness(t)
	r := h.RunWithStdin("2\n", "-task", "criar tabela de clientes")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	indexAll(t, r.Out, "Qual banco de dados o projeto deve usar?", "ETAPA 1")
	if !strings.Contains(h.ReadFile(".makercycle/config/project.env"), "SQLite") {
		t.Errorf("a escolha deve ser gravada em project.env:\n%s", h.ReadFile(".makercycle/config/project.env"))
	}
	if p := h.CallsOf("planner"); len(p) == 0 || !strings.Contains(p[0].Prompt, "MC_DATABASE): SQLite") {
		t.Errorf("o PLANNER deve receber o banco escolhido")
	}
}

// WR-H7c: demanda que não fala de persistência não pergunta o banco.
func TestCycleDatabasePromptSkippedWhenDemandIsUnrelated(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "ajustar a cor do botão")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if strings.Contains(r.Out, "Qual banco de dados o projeto deve usar?") {
		t.Errorf("demanda sem persistência não deve perguntar o banco:\n%s", r.Out)
	}
}
