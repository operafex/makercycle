package setupflow

import (
	"fmt"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// legacyScoutPrompt replica literalmente o prompt montado hoje em runProjectSetup.
func legacyScoutPrompt(existingDocs, docsDir, detectedName string) string {
	sourceHint := existingDocs
	if sourceHint == "" {
		sourceHint = "Nenhuma documentação prévia informada (criar estrutura inicial em " + docsDir + "/)"
	}
	detectedHint := "(nenhuma)"
	if detectedName != "" {
		detectedHint = detectedName
	}
	return fmt.Sprintf(
		"Siga estritamente as instruções de @.makercycle/agents/00_SCOUT.md. "+
			"Documentação existente informada pelo usuário: '%s'. "+
			"Diretório oficial de saída para documentação: '%s/'. "+
			"Stack pré-detectada pelo CLI: '%s'. Valide ou corrija as chaves MC_STACK_NAME, MC_TEST_CMD, MC_TYPE_CMD e MC_LINT_CMD em .makercycle/config/project.env, preservando as demais chaves. "+
			"Analise a estrutura do código existente, leia a documentação informada e gere %s/PROJECT_CONTEXT.md e %s/demands/INDEX.md.",
		sourceHint, docsDir, detectedHint, docsDir, docsDir,
	)
}

// IF-H7: o prompt do SCOUT extraído para buildScoutPrompt é idêntico ao legado (sem regressão no -setup).
func TestBuildScoutPromptMatchesLegacy(t *testing.T) {
	cases := [][3]string{
		{"", "docs", "Go"},
		{"wiki", "wiki", ""},
		{"README.md", "docs", "Rails"},
	}
	for _, c := range cases {
		if got, want := buildScoutPrompt(c[0], c[1], c[2]), legacyScoutPrompt(c[0], c[1], c[2]); got != want {
			t.Errorf("buildScoutPrompt(%q,%q,%q) =\n%s\nwant\n%s", c[0], c[1], c[2], got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// init.go — Task 4: orquestração pura do -init (provisionamento, detecção de
// código, skills, binários, rebind de agentes e prompt do SCOUT)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: IF-*)
// ---------------------------------------------------------------------------

// IF-H6: rebind dos agentes a partir do models.env recém-provisionado.
func TestRefreshBindingFromEnv(t *testing.T) {
	a := core.AgentBinding{Alias: "SCOUT", Bin: "claude", Model: "opus", Args: "", Skill: ""}
	env := testutil.FakeGetenv(map[string]string{
		"MC_SCOUT_BIN":   "gemini",
		"MC_SCOUT_MODEL": "  ",
		"MC_SCOUT_ARGS":  "--yolo",
		"MC_SCOUT_SKILL": "x/y",
	})
	got := projectsetup.RefreshBindingFromEnv(a, env, map[string]bool{})
	want := core.AgentBinding{Alias: "SCOUT", Bin: "gemini", Model: "opus", Args: "--yolo", Skill: "x/y"}
	if got != want {
		t.Errorf("refreshBindingFromEnv = %+v; want %+v", got, want)
	}
}

// IF-E6: flags explícitas (-scout-bin etc.) prevalecem sobre o models.env.
func TestRefreshBindingFromEnvRespectsExplicitFlags(t *testing.T) {
	a := core.AgentBinding{Alias: "PLANNER", Bin: "meu-claude", Model: "opus", Skill: "obra/superpowers"}
	env := testutil.FakeGetenv(map[string]string{"MC_PLANNER_BIN": "agy", "MC_PLANNER_MODEL": "sonnet", "MC_PLANNER_SKILL": "outra/skill"})
	got := projectsetup.RefreshBindingFromEnv(a, env, map[string]bool{"planner-bin": true, "planner-skill": true})
	if got.Bin != "meu-claude" || got.Skill != "obra/superpowers" {
		t.Errorf("flags explícitas sobrescritas: %+v", got)
	}
	if got.Model != "sonnet" {
		t.Errorf("Model = %q; want sonnet (flag não explícita)", got.Model)
	}
}
