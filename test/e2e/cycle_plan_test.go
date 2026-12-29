package e2e

import (
	"encoding/csv"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Etapas 1 e 2 (PLAN/CHALLENGE) e skill de UI observadas pelo binário real, com agentes falsos
// (cycle_harness_test.go). Substituem os antigos testes que procuravam texto em makercycle.go
// (TestMainWiresPlanEffort, TestMainUsesSpecLoop, TestMainWiresConditionalUISkill e
// TestMainDeclaresSelectStackFlag).
// ---------------------------------------------------------------------------

// criticRejectsFirst faz o CRITIC reprovar as primeiras n rodadas e aprovar depois.
func criticRejectsFirst(h *cycleHarness, n string) {
	h.Hook("critic", `if [ "$k" -le `+n+` ]; then printf 'SPEC_STATUS: REVISION_REQUIRED\n- ajuste X\n' > .makercycle/state/SPEC_REVIEW.md; else default_behavior; fi`)
}

// lastRun devolve a última linha de .makercycle/telemetry/runs.csv indexada pelo nome da coluna.
func lastRun(t *testing.T, h *cycleHarness) map[string]string {
	t.Helper()
	raw := h.ReadFile(".makercycle/telemetry/runs.csv")
	if raw == "" {
		t.Fatal("runs.csv não foi gravado")
	}
	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("runs.csv inválido (err=%v):\n%s", err, raw)
	}
	run := map[string]string{}
	for i, col := range rows[0] {
		if i < len(rows[len(rows)-1]) {
			run[col] = rows[len(rows)-1][i]
		}
	}
	return run
}

// ---------------------------------------------------------------------------
// MC_PLAN_EFFORT: nível resolvido, instruções por etapa e telemetria do plano
// ---------------------------------------------------------------------------

// PW-H1: no nível padrão (low) nenhuma instrução de esforço entra nos prompts, e a telemetria registra "low".
func TestCycleEsforcoPadraoNaoInjetaInstrucoes(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "demo esforco padrao")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	for _, c := range h.Calls() {
		for _, proibido := range []string{"MC_PLAN_EFFORT", "PERFIL DE ESFORÇO", "Escopo de escrita"} {
			if strings.Contains(c.Prompt, proibido) {
				t.Errorf("%s (nível low) não deve receber %q no prompt:\n%s", c.Role, proibido, c.Prompt)
			}
		}
	}
	if strings.Contains(r.Out, "Esforço:") {
		t.Errorf("o banner da Etapa 1 não deve citar esforço no nível low:\n%s", r.Out)
	}
	if run := lastRun(t, h); run["PlanEffort"] != "low" || run["FinalStatus"] != "APPROVED" {
		t.Errorf("runs.csv: PlanEffort=%q FinalStatus=%q; want low/APPROVED", run["PlanEffort"], run["FinalStatus"])
	}
}

// PW-H2: no nível medium o PLANNER recebe o perfil, o CRITIC a exigência de Arquivos: e
// MAKER/AUDITOR/GATEKEEPER a instrução de escopo de escrita; o banner informa o nível.
func TestCycleEsforcoMediumInjetaInstrucoesPorEtapa(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_PLAN_EFFORT", "medium")
	r := h.Run("-task", "demo esforco medium")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	planner := h.CallsOf("planner")[0].Prompt
	if !strings.Contains(planner, "MC_PLAN_EFFORT=medium") || !strings.Contains(planner, testutil.ReadRepoFile(t, "internal/assets/profiles/medium.md")) {
		t.Errorf("PLANNER deve receber o perfil medium completo:\n%s", planner)
	}
	if got := h.CallsOf("critic")[0].Prompt; !strings.Contains(got, "MC_PLAN_EFFORT=medium") || !strings.Contains(got, "omitir Arquivos:") {
		t.Errorf("CRITIC deve exigir PLAN_EFFORT/Arquivos: no nível medium:\n%s", got)
	}
	for _, role := range []string{"maker", "auditor", "gatekeeper"} {
		if got := h.CallsOf(role)[0].Prompt; !strings.Contains(got, "Escopo de escrita (MC_PLAN_EFFORT=medium)") {
			t.Errorf("%s deve receber a instrução de escopo de escrita:\n%s", role, got)
		}
	}
	if !strings.Contains(r.Out, "| Esforço: medium") {
		t.Errorf("banner da Etapa 1 deve informar o nível:\n%s", r.Out)
	}
	if run := lastRun(t, h); run["PlanEffort"] != "medium" {
		t.Errorf("PlanEffort em runs.csv = %q; want medium", run["PlanEffort"])
	}
}

// PW-H3: no nível high o limite MC_PLAN_MAX_FILES chega ao PLANNER (com o placeholder resolvido) e ao CRITIC.
func TestCycleEsforcoHighPropagaLimiteDeArquivos(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_PLAN_EFFORT", "high")
	h.ProjectEnv("MC_PLAN_MAX_FILES", "3")
	r := h.Run("-task", "demo esforco high")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	planner := h.CallsOf("planner")[0].Prompt
	if !strings.Contains(planner, "MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=3") || !strings.Contains(planner, "mais de 3 arquivos em `Arquivos:`") {
		t.Errorf("PLANNER deve receber o perfil high com o limite 3:\n%s", planner)
	}
	if strings.Contains(planner, "{{MC_PLAN_MAX_FILES}}") {
		t.Errorf("placeholder do limite não foi substituído no prompt do PLANNER")
	}
	if got := h.CallsOf("critic")[0].Prompt; !strings.Contains(got, "MC_PLAN_MAX_FILES=3") || !strings.Contains(got, "mais de 3 arquivos") {
		t.Errorf("CRITIC deve receber o limite 3:\n%s", got)
	}
	if !strings.Contains(r.Out, "| Esforço: high (máx. 3 arquivos/Task)") {
		t.Errorf("banner da Etapa 1 deve informar o limite:\n%s", r.Out)
	}
}

// PW-H4: valores inválidos são recusados na fronteira, antes de qualquer agente (nível resolvido antes do loop PLAN<->CHALLENGE).
func TestCycleEsforcoInvalidoFalhaAntesDoPlanner(t *testing.T) {
	casos := []struct {
		nome, effort, maxFiles, msg string
	}{
		{"nível desconhecido", "ultra", "", "MC_PLAN_EFFORT inválido"},
		{"limite não numérico", "high", "abc", "MC_PLAN_MAX_FILES inválido"},
		{"limite zero", "high", "0", "MC_PLAN_MAX_FILES inválido"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			h := newCycleHarness(t)
			h.ProjectEnv("MC_PLAN_EFFORT", c.effort)
			if c.maxFiles != "" {
				h.ProjectEnv("MC_PLAN_MAX_FILES", c.maxFiles)
			}
			r := h.Run("-task", "demo esforco invalido")
			if r.Code == 0 || !strings.Contains(r.Out, c.msg) {
				t.Errorf("código = %d; want != 0 com %q\n%s", r.Code, c.msg, r.Out)
			}
			if got := h.Roles(); len(got) != 0 {
				t.Errorf("nenhum agente deve rodar com configuração inválida; rodaram %v", got)
			}
		})
	}
}

// PW-H5: a telemetria do plano (nível, Tasks, Tasks acima do limite, rodadas do CRITIC) é lida do PLAN.md final
// e gravada em runs.csv.
func TestCycleTelemetriaDoPlanoEmRunsCSV(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_PLAN_EFFORT", "high")
	h.ProjectEnv("MC_PLAN_MAX_FILES", "2")
	h.Hook("planner", `cat > .makercycle/state/PLAN.md <<'PLANO'
UI_SKILL: NONE
HUMANIZER: NONE
PLAN_EFFORT: high

## Tasks

### Task 1: pequena

**Arquivos:**
- a.go
- b.go

### Task 2: grande demais

**Arquivos:**
- c.go
- d.go
- e.go

### Task 3: sem lista
PLANO
printf '# casos\n' > .makercycle/state/TEST_CASES.md`)
	criticRejectsFirst(h, "1")
	r := h.Run("-task", "demo telemetria do plano")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	run := lastRun(t, h)
	want := map[string]string{"PlanEffort": "high", "PlanTasks": "3", "PlanTasksOverLimit": "1", "SpecRounds": "2", "FinalStatus": "APPROVED"}
	for col, v := range want {
		if run[col] != v {
			t.Errorf("runs.csv %s = %q; want %q", col, run[col], v)
		}
	}
}

// PW-H6: a telemetria do plano é gravada também quando a execução não termina em aprovação
// (aqui, especificação reprovada em todas as rodadas).
func TestCycleTelemetriaDoPlanoEmDesfechoDeReprovacao(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_PLAN_EFFORT", "medium")
	criticRejectsFirst(h, "99")
	r := h.Run("-task", "demo telemetria reprovada", "-max-attempts", "2")
	if r.Code != cycle.ExitSpecRejected {
		t.Fatalf("código = %d; want %d\n%s", r.Code, cycle.ExitSpecRejected, r.Out)
	}
	run := lastRun(t, h)
	if run["FinalStatus"] != "SPEC_REVISION_REQUIRED" || run["PlanEffort"] != "medium" || run["SpecRounds"] != "2" {
		t.Errorf("runs.csv: FinalStatus=%q PlanEffort=%q SpecRounds=%q; want SPEC_REVISION_REQUIRED/medium/2",
			run["FinalStatus"], run["PlanEffort"], run["SpecRounds"])
	}
}

// PW-H7: HUMANIZER: REQUIRED no PLAN.md leva a revisão editorial só ao prompt do GATEKEEPER; com NONE nada entra.
func TestCycleHumanizerSoNoGatekeeperQuandoExigido(t *testing.T) {
	for _, c := range []struct {
		marcador string
		quer     bool
	}{{"REQUIRED", true}, {"NONE", false}} {
		t.Run(c.marcador, func(t *testing.T) {
			h := newCycleHarness(t)
			h.Hook("planner", `printf 'UI_SKILL: NONE\nHUMANIZER: `+c.marcador+`\n\n# plano\n' > .makercycle/state/PLAN.md
printf '# casos\n' > .makercycle/state/TEST_CASES.md`)
			r := h.Run("-task", "demo humanizer")
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			for _, call := range h.Calls() {
				tem := strings.Contains(call.Prompt, "## Revisão Editorial (Humanizer)")
				if want := c.quer && call.Role == "gatekeeper"; tem != want {
					t.Errorf("%s: revisão editorial no prompt = %v; want %v", call.Role, tem, want)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Loop autônomo PLAN <-> CHALLENGE
// ---------------------------------------------------------------------------

// SL-H1: CRITIC reprova na 1ª rodada, o PLANNER roda de novo com a instrução de revisão e o ciclo segue após a aprovação.
func TestCycleSpecLoopReprovaPlanejaDeNovoEAprova(t *testing.T) {
	h := newCycleHarness(t)
	criticRejectsFirst(h, "1")
	r := h.Run("-task", "demo spec loop")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := "planner,critic,planner,critic,maker,auditor,gatekeeper"
	if got := strings.Join(h.Roles(), ","); got != want {
		t.Errorf("sequência = %s; want %s", got, want)
	}
	planners := h.CallsOf("planner")
	if strings.Contains(planners[0].Prompt, "SPEC_REVIEW.md") {
		t.Errorf("1ª rodada do PLANNER não deve trazer a instrução de revisão:\n%s", planners[0].Prompt)
	}
	if !strings.Contains(planners[1].Prompt, "Rodada de revisão da especificação") || !strings.Contains(planners[1].Prompt, "@.makercycle/state/SPEC_REVIEW.md") {
		t.Errorf("2ª rodada do PLANNER deve trazer a instrução de revisão:\n%s", planners[1].Prompt)
	}
	if !strings.Contains(r.Out, "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)...") {
		t.Errorf("saída deve avisar a nova rodada:\n%s", r.Out)
	}
	if !strings.Contains(r.Out, "Especificação aprovada (SPEC_STATUS: APPROVED)") {
		t.Errorf("saída deve confirmar a aprovação:\n%s", r.Out)
	}
}

// SL-H2: esgotadas as tentativas, o ciclo sai com exitSpecRejected sem rodar MAKER, AUDITOR nem GATEKEEPER.
func TestCycleSpecLoopEsgotaTentativasSaiComCodigoDeRejeicao(t *testing.T) {
	h := newCycleHarness(t)
	criticRejectsFirst(h, "99")
	r := h.Run("-task", "demo spec reprovada")
	if r.Code != cycle.ExitSpecRejected {
		t.Fatalf("código = %d; want %d\n%s", r.Code, cycle.ExitSpecRejected, r.Out)
	}
	want := "planner,critic,planner,critic,planner,critic"
	if got := strings.Join(h.Roles(), ","); got != want {
		t.Errorf("sequência = %s; want %s (MC_MAX_ATTEMPTS padrão = 3)", got, want)
	}
	if !strings.Contains(r.Out, "BLOQUEIO NA ETAPA 2 (CHALLENGE)") || !strings.Contains(r.Out, "3 tentativa(s)") {
		t.Errorf("saída deve explicar o bloqueio:\n%s", r.Out)
	}
	if run := lastRun(t, h); run["FinalStatus"] != "SPEC_REVISION_REQUIRED" {
		t.Errorf("FinalStatus = %q; want SPEC_REVISION_REQUIRED", run["FinalStatus"])
	}
}

// SL-H3: -max-attempts limita as rodadas do loop (1 rodada = sem nova tentativa do PLANNER).
func TestCycleSpecLoopRespeitaMaxAttempts(t *testing.T) {
	h := newCycleHarness(t)
	criticRejectsFirst(h, "99")
	r := h.Run("-task", "demo spec max um", "-max-attempts", "1")
	if r.Code != cycle.ExitSpecRejected {
		t.Fatalf("código = %d; want %d\n%s", r.Code, cycle.ExitSpecRejected, r.Out)
	}
	if got := strings.Join(h.Roles(), ","); got != "planner,critic" {
		t.Errorf("sequência = %s; want planner,critic", got)
	}
	if strings.Contains(r.Out, "Reexecutando Etapa 1") {
		t.Errorf("com 1 tentativa não deve haver aviso de reexecução:\n%s", r.Out)
	}
}

// ---------------------------------------------------------------------------
// Skill de UI condicional
// ---------------------------------------------------------------------------

// planoComUI faz o PLANNER gravar o PLAN.md com a 1ª linha dada.
func planoComUI(h *cycleHarness, primeiraLinha string) {
	h.Hook("planner", `printf '`+primeiraLinha+`\nHUMANIZER: NONE\n\n# plano\n' > .makercycle/state/PLAN.md
printf '# casos\n' > .makercycle/state/TEST_CASES.md`)
}

// skillsNosPrompts devolve, por papel, se o prompt da 1ª chamada contém a skill de UI.
func skillsNosPrompts(h *cycleHarness, skill string) map[string]bool {
	out := map[string]bool{}
	for _, role := range []string{"planner", "critic", "maker", "auditor", "gatekeeper"} {
		calls := h.CallsOf(role)
		out[role] = len(calls) > 0 && strings.Contains(calls[0].Prompt, skill)
	}
	return out
}

// UI-T7-H1: com UI_SKILL: REQUIRED no PLAN.md e MC_UI_SKILL definido, só MAKER e GATEKEEPER recebem a skill.
func TestCycleSkillDeUIEntraSoNoMakerEGatekeeperQuandoExigida(t *testing.T) {
	h := newCycleHarness(t)
	h.ModelsEnv("MC_UI_SKILL", "acme/ui-skill")
	planoComUI(h, "UI_SKILL: REQUIRED")
	r := h.Run("-task", "demo ui exigida")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	got := skillsNosPrompts(h, "aplicando a skill acme/ui-skill")
	want := map[string]bool{"planner": false, "critic": false, "maker": true, "auditor": false, "gatekeeper": true}
	for role, w := range want {
		if got[role] != w {
			t.Errorf("%s: skill de UI no prompt = %v; want %v", role, got[role], w)
		}
	}
	if !strings.Contains(r.Out, "Skill: acme/ui-skill | Contexto Higienizado") {
		t.Errorf("banner do MAKER deve listar a skill de UI:\n%s", r.Out)
	}
}

// UI-T7-H2: sem o marcador REQUIRED na 1ª linha (NONE, ausente ou fora da 1ª linha) a skill não entra.
func TestCycleSkillDeUINaoEntraSemMarcadorRequired(t *testing.T) {
	casos := []struct{ nome, plano string }{
		{"UI_SKILL: NONE", `printf 'UI_SKILL: NONE\nHUMANIZER: NONE\n' > .makercycle/state/PLAN.md`},
		{"sem marcador", `printf '# plano sem marcador\n' > .makercycle/state/PLAN.md`},
		{"marcador fora da primeira linha", `printf '# plano\nUI_SKILL: REQUIRED\n' > .makercycle/state/PLAN.md`},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			h := newCycleHarness(t)
			h.ModelsEnv("MC_UI_SKILL", "acme/ui-skill")
			h.Hook("planner", c.plano+"\nprintf '# casos\\n' > .makercycle/state/TEST_CASES.md")
			r := h.Run("-task", "demo ui nao exigida")
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			for role, tem := range skillsNosPrompts(h, "acme/ui-skill") {
				if tem {
					t.Errorf("%s não deve receber a skill de UI", role)
				}
			}
		})
	}
}

// UI-T7-H3: sem skill de UI configurada (MC_UI_SKILL vazio) nada é injetado, mesmo com UI_SKILL: REQUIRED.
func TestCycleSkillDeUISemConfiguracaoNaoInjeta(t *testing.T) {
	h := newCycleHarness(t)
	planoComUI(h, "UI_SKILL: REQUIRED")
	r := h.Run("-task", "demo ui sem skill")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	for _, role := range []string{"maker", "gatekeeper"} {
		if p := h.CallsOf(role)[0].Prompt; strings.Contains(p, "aplicando") {
			t.Errorf("%s não deve aplicar skill alguma: %s", role, p)
		}
	}
}

// UI-T7-H4: -no-ui desliga a injeção mesmo com o plano exigindo UI e MC_UI_SKILL definido.
func TestCycleFlagNoUIDesligaSkillDeUI(t *testing.T) {
	h := newCycleHarness(t)
	h.ModelsEnv("MC_UI_SKILL", "acme/ui-skill")
	planoComUI(h, "UI_SKILL: REQUIRED")
	r := h.Run("-task", "demo no-ui", "-no-ui")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	for role, tem := range skillsNosPrompts(h, "acme/ui-skill") {
		if tem {
			t.Errorf("%s não deve receber a skill de UI com -no-ui", role)
		}
	}
}

// UI-T7-H5: -ui-skill sobrescreve MC_UI_SKILL e se soma (sem duplicar) às skills já configuradas da etapa.
func TestCycleFlagUISkillSobrescreveEnvEMesclaComSkillsDaEtapa(t *testing.T) {
	h := newCycleHarness(t)
	h.ModelsEnv("MC_UI_SKILL", "acme/ui-env")
	h.ModelsEnv("MC_MAKER_SKILL", "acme/maker")
	h.ModelsEnv("MC_GATEKEEPER_SKILL", "acme/gate, acme/ui-flag")
	planoComUI(h, "UI_SKILL: REQUIRED")
	r := h.Run("-task", "demo ui-skill flag", "-ui-skill", "acme/ui-flag")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if p := h.CallsOf("maker")[0].Prompt; !strings.Contains(p, "aplicando as skills: acme/maker, acme/ui-flag.") || strings.Contains(p, "acme/ui-env") {
		t.Errorf("MAKER deve aplicar acme/maker + acme/ui-flag (e não a do env):\n%s", p)
	}
	if p := h.CallsOf("gatekeeper")[0].Prompt; !strings.Contains(p, "aplicando as skills: acme/gate, acme/ui-flag.") {
		t.Errorf("GATEKEEPER não deve duplicar a skill de UI já configurada:\n%s", p)
	}
}

// UI-T7-H6: as skills próprias do MAKER valem mesmo quando a skill de UI não entra.
func TestCycleSkillDoMakerIndependeDaSkillDeUI(t *testing.T) {
	h := newCycleHarness(t)
	h.ModelsEnv("MC_UI_SKILL", "acme/ui-skill")
	h.ModelsEnv("MC_MAKER_SKILL", "acme/maker")
	r := h.Run("-task", "demo skill do maker") // PLAN.md padrão do harness: UI_SKILL: NONE
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	p := h.CallsOf("maker")[0].Prompt
	if !strings.Contains(p, "aplicando a skill acme/maker.") || strings.Contains(p, "acme/ui-skill") {
		t.Errorf("MAKER deve aplicar só acme/maker:\n%s", p)
	}
}

// ---------------------------------------------------------------------------
// Flag -select-stack
// ---------------------------------------------------------------------------

// ST-H1: com project.env válido a stack é usada em silêncio; nenhum menu é aberto.
func TestCycleSemSelectStackUsaProjectEnvEmSilencio(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "demo stack silenciosa")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if !strings.Contains(r.Out, "[INFO] Stack do projeto: Go (via project.env)") || strings.Contains(r.Out, "Qual stack deve ser utilizada nesta execução?") {
		t.Errorf("sem -select-stack não deve haver menu:\n%s", r.Out)
	}
}

// ST-H2: -select-stack abre o menu mesmo com project.env válido, aplica a escolha à execução e a grava em project.env.
func TestCycleSelectStackAbreMenuEGravaEscolha(t *testing.T) {
	h := newCycleHarness(t)
	r := h.RunWithStdin("5\n", "-task", "demo select stack", "-select-stack") // [1] stack do projeto; [2] a [6] presets: [5] Python
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if !strings.Contains(r.Out, "Qual stack deve ser utilizada nesta execução?") || strings.Contains(r.Out, "[INFO] Stack do projeto") {
		t.Errorf("-select-stack deve abrir o menu no lugar da linha [INFO]:\n%s", r.Out)
	}
	env := projectsetup.ParseEnvContent(h.ReadFile(".makercycle/config/project.env"))
	if env["MC_STACK_NAME"] != "Python" {
		t.Errorf("MC_STACK_NAME em project.env = %q; want o preset Python escolhido", env["MC_STACK_NAME"])
	}
	if p := h.CallsOf("planner")[0].Prompt; !strings.Contains(p, "Stack: "+env["MC_STACK_NAME"]) {
		t.Errorf("o PLANNER deve receber a stack escolhida (%q):\n%s", env["MC_STACK_NAME"], p)
	}
}

// ST-H3: no -setup a stack detectada é confirmada com o usuário (confirmSetupStack) e gravada em project.env.
func TestCycleSetupConfirmaStackDetectada(t *testing.T) {
	h := newCycleHarness(t)
	h.pEnv = []string{`MC_DOCS_DIR="docs"`} // sem stack gravada; a já configurada não é perguntada de novo (PRD 6, R3.9)
	h.WriteFile("go.mod", "module demo\n\ngo 1.22\n")
	h.Hook("scout", `mkdir -p docs && printf '# contexto\n' > docs/PROJECT_CONTEXT.md`)
	r := h.RunWithStdin("\n\n", "-setup") // Enter = docs padrão; Enter = confirma a stack
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if !strings.Contains(r.Out, "[STACK] Detectada: Go") || !strings.Contains(r.Out, "Confirmar esta stack como padrão do projeto?") {
		t.Errorf("-setup deve pedir a confirmação da stack detectada:\n%s", r.Out)
	}
	if env := projectsetup.ParseEnvContent(h.ReadFile(".makercycle/config/project.env")); env["MC_STACK_NAME"] != "Go" {
		t.Errorf("MC_STACK_NAME em project.env = %q; want Go", env["MC_STACK_NAME"])
	}
	if got := h.Roles(); len(got) != 1 || got[0] != "scout" {
		t.Errorf("-setup deve rodar só o SCOUT; rodaram %v", got)
	}
}
