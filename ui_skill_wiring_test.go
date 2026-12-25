package main

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Skill de UI condicional — prompts, fiação no main e contratos dos agentes
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: UI-T6..UI-T8)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — builders de prompt (MAKER, GATEKEEPER, AUDITOR, PLANNER, CRITIC)
// ---------------------------------------------------------------------------

// UI-T6-H6: PLANNER e CRITIC aceitam várias skills (uma skill continua idêntica — ver spec_loop_test.go).
func TestPlannerAndCriticPromptsAcceptMultipleSkills(t *testing.T) {
	p := buildPlannerPrompt("obra/superpowers, x/y", "docs", "Go", "t", "d.md", nil, 1)
	if !strings.HasPrefix(p, "Siga estritamente as instruções de @.makercycle/agents/01_PLANNER.md aplicando as skills: obra/superpowers, x/y. Diretório de documentação: docs/.") {
		t.Errorf("PLANNER com várias skills: %q", p)
	}
	c := buildCriticPrompt("google/elephant-goldfish-model,x/y", "docs")
	if !strings.HasPrefix(c, "Siga estritamente as instruções de @.makercycle/agents/02_CRITIC.md aplicando as skills: google/elephant-goldfish-model, x/y. Diretório de documentação: docs/.") {
		t.Errorf("CRITIC com várias skills: %q", c)
	}
	if p := buildPlannerPrompt("", "docs", "Go", "t", "d.md", nil, 1); !strings.HasPrefix(p, "Siga estritamente as instruções de @.makercycle/agents/01_PLANNER.md. Diretório") {
		t.Errorf("PLANNER sem skill não deve conter \"aplicando a skill .\": %q", p)
	}
}

// ---------------------------------------------------------------------------
// Task 7 — fiação em makercycle.go (flags e uso dos builders)
// ---------------------------------------------------------------------------

// UI-T7-H2 (E2E): -h lista as novas flags.
func TestE2EHelpListsUISkillFlags(t *testing.T) {
	bin := buildE2EBinary(t)
	r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", "-h")
	for _, f := range []string{"-no-ui", "-ui-skill", "-maker-skill", "-gatekeeper-skill"} {
		if !strings.Contains(r.Out, f) {
			t.Errorf("-h deveria listar %s:\n%s", f, r.Out)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 8 — contratos 01_PLANNER.md / CLAUDE.md / 02_CRITIC.md
// ---------------------------------------------------------------------------

// UI-T8-H1: o PLANNER manda gravar o marcador como primeira linha do PLAN.md.
func TestPlannerContractRequiresUISkillMarker(t *testing.T) {
	c := testutil.ReadRepoFile(t, ".makercycle/agents/01_PLANNER.md")
	for _, want := range []string{"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "primeira linha", ".makercycle/state/PLAN.md", "backend", "interface"} {
		if !strings.Contains(c, want) {
			t.Errorf("01_PLANNER.md deve conter %q", want)
		}
	}
}

// UI-T8-H2: CLAUDE.md continua espelho exato de 01_PLANNER.md.
func TestClaudeMdMirrorsPlannerContract(t *testing.T) {
	if testutil.ReadRepoFile(t, "CLAUDE.md") != testutil.ReadRepoFile(t, ".makercycle/agents/01_PLANNER.md") {
		t.Error("CLAUDE.md deve ser idêntico a .makercycle/agents/01_PLANNER.md")
	}
}

// UI-T8-H3: o CRITIC audita o marcador e reprova classificação errada.
func TestCriticContractAuditsUISkillMarker(t *testing.T) {
	c := testutil.ReadRepoFile(t, ".makercycle/agents/02_CRITIC.md")
	for _, want := range []string{"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "SPEC_STATUS: REVISION_REQUIRED", "primeira linha", "backend", "frontend"} {
		if !strings.Contains(c, want) {
			t.Errorf("02_CRITIC.md deve conter %q", want)
		}
	}
}
