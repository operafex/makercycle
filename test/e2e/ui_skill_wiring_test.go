package e2e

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

// ---------------------------------------------------------------------------
// Task 7 — fiação em makercycle.go (flags e uso dos builders)
// ---------------------------------------------------------------------------

// UI-T7-H2 (E2E): -h lista as novas flags.
func TestE2EHelpListsUISkillFlags(t *testing.T) {
	parallelE2E(t)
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
	c := testutil.ReadRepoFile(t, "internal/assets/agents/01_PLANNER.md")
	for _, want := range []string{"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "primeira linha", ".makercycle/state/PLAN.md", "backend", "interface"} {
		if !strings.Contains(c, want) {
			t.Errorf("01_PLANNER.md deve conter %q", want)
		}
	}
}

// UI-T8-H2: o CLAUDE.md da raiz orienta quem desenvolve o makercycle e não repete o contrato do PLANNER
// (senão o Claude Code, ao abrir este repositório, assumiria o papel do PLANNER e não escreveria em internal/).
func TestClaudeMdIsContributorGuide(t *testing.T) {
	c := testutil.ReadRepoFile(t, "CLAUDE.md")
	if c == testutil.ReadRepoFile(t, "internal/assets/agents/01_PLANNER.md") {
		t.Error("CLAUDE.md não pode ser cópia de 01_PLANNER.md")
	}
	for _, want := range []string{"make check", "internal/assets/", "cmd/makercycle"} {
		if !strings.Contains(c, want) {
			t.Errorf("CLAUDE.md deve orientar sobre %q", want)
		}
	}
}

// UI-T8-H3: o CRITIC audita o marcador e reprova classificação errada.
func TestCriticContractAuditsUISkillMarker(t *testing.T) {
	c := testutil.ReadRepoFile(t, "internal/assets/agents/02_CRITIC.md")
	for _, want := range []string{"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "SPEC_STATUS: REVISION_REQUIRED", "primeira linha", "backend", "frontend"} {
		if !strings.Contains(c, want) {
			t.Errorf("02_CRITIC.md deve conter %q", want)
		}
	}
}
