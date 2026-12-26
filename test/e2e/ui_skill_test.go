package e2e

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/assets"

	"github.com/operafex/makercycle/internal/agentskills"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// ---------------------------------------------------------------------------
// Skill de UI condicional e múltiplas skills (ui_skill.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: UI-*)
// Referência: docs/references/especifica_o_t_cnica_skill_de_ui_condicional.md
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 1 — MC_UI_SKILL no template models.env e leitura do ambiente
// ---------------------------------------------------------------------------

// UI-T1-H1: o template embutido declara MC_UI_SKILL="" (vazio por padrão).
func TestModelsEnvDeclaresEmptyUISkill(t *testing.T) {
	content := string(assets.ModelsEnv)
	found := false
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == `MC_UI_SKILL=""` {
			found = true
		}
	}
	if !found {
		t.Fatalf("models.env deve conter a linha exata MC_UI_SKILL=\"\"")
	}
	env := projectsetup.ParseEnvContent(content)
	v, ok := env["MC_UI_SKILL"]
	if !ok || v != "" {
		t.Errorf("parseEnvContent(models.env)[MC_UI_SKILL] = %q (ok=%v); want \"\" presente", v, ok)
	}
}

// UI-T1-H2: a sugestão emilkowalski/apple-design aparece só em comentário.
func TestModelsEnvSuggestsAppleDesignInComment(t *testing.T) {
	inComment := false
	for _, line := range strings.Split(string(assets.ModelsEnv), "\n") {
		l := strings.TrimSpace(line)
		if !strings.Contains(l, agentskills.UISkillSuggestion) {
			continue
		}
		if strings.HasPrefix(l, "#") {
			inComment = true
		} else {
			t.Errorf("a sugestão %q só pode aparecer em comentário; linha ativa: %q", agentskills.UISkillSuggestion, l)
		}
	}
	if !inComment {
		t.Errorf("models.env deve sugerir %q num comentário", agentskills.UISkillSuggestion)
	}
}

// ---------------------------------------------------------------------------
// Task 2 — -init: MC_UI_SKILL recolhida e listas com vírgula
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 3 — lista de skills: splitSkills / joinSkills / mergeSkills / skillInstruction
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 4 — detecção do marcador no PLAN.md
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 5 — decisão de anexar a skill de UI (MAKER e GATEKEEPER)
// ---------------------------------------------------------------------------
