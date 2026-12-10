package main

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Tasks 7, 8 e 9: fiação em makercycle.go, models.env, contratos embutidos e READMEs
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PW-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P1–P6)
// ---------------------------------------------------------------------------

// PW-H1: o main resolve o nível, injeta as instruções por etapa e grava a telemetria do plano.
func TestMainWiresPlanEffort(t *testing.T) {
	src := readRepoFile(t, "makercycle.go")
	for _, want := range []string{
		"resolvePlanEffort(os.Getenv)",
		"resolvePlanMaxFiles(os.Getenv,",
		"plannerEffortInstruction(embeddedProfilesFS,",
		"buildPlannerPrompt(planner.Skill,",
		"buildCriticPrompt(critic.Skill, docsDir)",
		"criticEffortInstruction(",
		"makerScopeInstruction(",
		"auditorScopeInstruction(",
		"gatekeeperScopeInstruction(",
		"humanizerGateInstruction(isHumanizerRequired(), humanizerSkillAvailable(humanizerSkillPath))",
		"collectPlanTelemetryAt(planFilePath,",
		"recordRunTelemetryPlan(",
		"planEffortBannerSuffix(",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("makercycle.go deve conter %q", want)
		}
	}
	main := src[strings.Index(src, "func main() {"):]
	if strings.Contains(main, "recordRunTelemetry(runID,") {
		t.Error("as execuções do ciclo no main devem usar recordRunTelemetryPlan (telemetria do plano em todos os desfechos)")
	}
	iEffort, iLoop := strings.Index(main, "resolvePlanEffort(os.Getenv)"), strings.Index(main, "runSpecLoop(")
	if iEffort < 0 || iLoop < 0 || iEffort > iLoop {
		t.Error("o nível de esforço deve ser resolvido antes do loop PLAN <-> CHALLENGE")
	}
}

// PW-H2: models.env (versionado e embutido) declara os padrões retrocompatíveis.
func TestModelsEnvDeclaresPlanEffort(t *testing.T) {
	content := readRepoFile(t, ".makercycle/config/models.env")
	env := parseEnvContent(content)
	if env["MC_PLAN_EFFORT"] != "low" {
		t.Errorf("MC_PLAN_EFFORT = %q; want low (padrão retrocompatível)", env["MC_PLAN_EFFORT"])
	}
	if env["MC_PLAN_MAX_FILES"] != "5" {
		t.Errorf("MC_PLAN_MAX_FILES = %q; want 5", env["MC_PLAN_MAX_FILES"])
	}
	for _, want := range []string{"low", "medium", "high"} {
		if !strings.Contains(content, want) {
			t.Errorf("models.env deve documentar o nível %q", want)
		}
	}
	if keys := apiKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("models.env não pode conter chaves: %v", keys)
	}
}

// PW-H3: o PLANNER (01_PLANNER.md, espelhado em CLAUDE.md) conhece HUMANIZER, níveis e Arquivos:.
func TestPlannerContractDocumentsEffortAndHumanizer(t *testing.T) {
	c := embeddedAgent(t, "01_PLANNER.md")
	for _, want := range []string{
		"UI_SKILL: REQUIRED", "UI_SKILL: NONE", "primeira linha",
		"HUMANIZER: REQUIRED", "HUMANIZER: NONE", "segunda linha",
		"MC_PLAN_EFFORT", "PLAN_EFFORT:", "Arquivos:", "MC_PLAN_MAX_FILES", "### Task",
		"## Impacto de Regressão",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("01_PLANNER.md deve conter %q", want)
		}
	}
}

// PW-H4: o CRITIC reprova HUMANIZER ausente/incoerente, Arquivos: ausente (medium/high) e excesso de arquivos (high).
func TestCriticContractEnforcesEffortAndHumanizer(t *testing.T) {
	c := embeddedAgent(t, "02_CRITIC.md")
	for _, want := range []string{"HUMANIZER: REQUIRED", "HUMANIZER: NONE", "MC_PLAN_EFFORT", "MC_PLAN_MAX_FILES", "Arquivos:", "medium", "high"} {
		if !strings.Contains(c, want) {
			t.Errorf("02_CRITIC.md deve conter %q", want)
		}
	}
	for _, anchor := range []string{"HUMANIZER: REQUIRED", "MC_PLAN_MAX_FILES"} {
		i := strings.Index(c, anchor)
		if i < 0 || !strings.Contains(c[i:], "SPEC_STATUS: REVISION_REQUIRED") {
			t.Errorf("02_CRITIC.md deve exigir SPEC_STATUS: REVISION_REQUIRED após a regra de %q", anchor)
		}
	}
	for _, legacy := range []string{"UI_SKILL: REQUIRED", "Impacto de Regressão", "cobertura de testes"} {
		if !strings.Contains(c, legacy) {
			t.Errorf("02_CRITIC.md deve manter a regra existente %q", legacy)
		}
	}
}

// PW-H5: MAKER lê tudo e escreve só nos Arquivos: da Task (medium/high).
func TestMakerContractDocumentsWriteScope(t *testing.T) {
	assertContainsFold(t, "03_MAKER.md", embeddedAgent(t, "03_MAKER.md"),
		"MC_PLAN_EFFORT", "Arquivos:", "leitura", "escrita", "PROIBIDO modificar testes")
}

// PW-H6: AUDITOR e GATEKEEPER conferem o git diff contra Arquivos:; o GATEKEEPER aplica o Humanizer condicional.
func TestAuditorAndGatekeeperContractsDocumentScopeAndHumanizer(t *testing.T) {
	assertContainsFold(t, "04_AUDITOR.md", embeddedAgent(t, "04_AUDITOR.md"), "MC_PLAN_EFFORT", "Arquivos:", "git diff")
	g := embeddedAgent(t, "05_GATEKEEPER.md")
	assertContainsFold(t, "05_GATEKEEPER.md", g, "MC_PLAN_EFFORT", "Arquivos:", "git diff")
	for _, want := range []string{
		"HUMANIZER: REQUIRED",
		"## Revisão Editorial (Humanizer)",
		"sem alterar fatos, números, links, requisitos ou comportamento de código",
		"DECISION: APPROVE_MERGE", "DECISION: RETRY_EXECUTION", "DECISION: AMEND_TEST", "DECISION: ESCALATE_PLANNER",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("05_GATEKEEPER.md deve conter %q", want)
		}
	}
}

// PW-H7: os dois READMEs documentam os níveis, o limite e o Humanizer.
func TestReadmesDocumentPlanEffort(t *testing.T) {
	for _, f := range []string{"README.md", "README.pt-BR.md"} {
		c := readRepoFile(t, f)
		for _, want := range []string{
			"MC_PLAN_EFFORT", "MC_PLAN_MAX_FILES", "`low`", "`medium`", "`high`",
			"Arquivos:", "HUMANIZER: REQUIRED", ".makercycle/skills/humanizer/SKILL.md",
			"PlanEffort", "SpecRounds",
		} {
			if !strings.Contains(c, want) {
				t.Errorf("%s deve conter %q", f, want)
			}
		}
	}
}
