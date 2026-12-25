package e2e

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/operafex/makercycle"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 1 e 2: skill oficial skills/makercycle/SKILL.md, //go:embed e provisionamento no -init
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: AS-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A1, A2; critério 1)
// ---------------------------------------------------------------------------

// AS-H2: o binário embute a skill byte a byte igual ao arquivo do repositório (critério 1).
func TestEmbeddedAssistantSkillMatchesRepo(t *testing.T) {
	if len(makercycle.AssistantSkill) == 0 {
		t.Fatal("makercycle.AssistantSkill vazio")
	}
	if string(makercycle.AssistantSkill) != testutil.ReadRepoFile(t, "skills/makercycle/SKILL.md") {
		t.Error("makercycle.AssistantSkill difere de skills/makercycle/SKILL.md")
	}
}

// AS-H3: os protocolos operacionais do A2 estão na skill (triagem, -ref, esforço, polling, pós-falha).
func TestAssistantSkillDocumentsProtocols(t *testing.T) {
	c := testutil.ReadRepoFile(t, "skills/makercycle/SKILL.md")
	for _, want := range []string{
		// A2.1 triagem de pré-ciclo
		"git status", "secrets.env", ".gitignore", "makercycle -init",
		// A2.2 co-criação da referência
		"docs/references/", "## Objetivo", "## Escopo / Arquivos prováveis", "## Fora de escopo", "## Critérios de aceite",
		"-ref <slug>.md", "makercycle -task",
		// A2.3 esforço e flags
		"MC_PLAN_EFFORT=low", "MC_PLAN_EFFORT=medium", "MC_PLAN_EFFORT=high", "-graph", "-knowledge-graph", "-manual",
		// A2.4 proibição de polling e progresso sem tokens
		"polling", "sleep", "PROGRESS.json", "makercycle -watch", "MC_NOTIFY",
		// A2.5 recuperação e diagnóstico
		"DECISION.md", "SECURITY_REPORT.md", "-stage 4", "-resume", ".makercycle/telemetry/TELEMETRY.md",
		// A4 alternativa no terminal
		"-refine",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("SKILL.md deve conter %q", want)
		}
	}
	// Os códigos de saída documentados são os reais do binário (o PRD cita 3 = MAX_ATTEMPTS, mas 3 é AMEND_TEST).
	for code, verdict := range map[string]string{"`2`": "SPEC_REVISION_REQUIRED", "`3`": "AMEND_TEST", "`4`": "ESCALATE_PLANNER", "`5`": "RESUME.env"} {
		found := false
		for _, line := range strings.Split(c, "\n") {
			if strings.Contains(line, code) && strings.Contains(line, verdict) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("SKILL.md deve ter uma linha com o código %s e %q", code, verdict)
		}
	}
}

// AS-H4: o .gitignore versiona a skill oficial, mas continua ignorando as skills de terceiros em skills/.
func TestGitignoreKeepsOfficialSkillVersioned(t *testing.T) {
	lines := strings.Split(testutil.ReadRepoFile(t, ".gitignore"), "\n")
	has := func(s string) bool {
		for _, l := range lines {
			if strings.TrimSpace(l) == s {
				return true
			}
		}
		return false
	}
	if !has("!skills/makercycle/") {
		t.Error(".gitignore deve conter a negação !skills/makercycle/")
	}
	if has("skills") {
		t.Error(".gitignore não pode ignorar a pasta skills inteira (a negação de subpasta não funcionaria); use skills/*")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git ausente")
	}
	check := func(p string) int {
		cmd := exec.Command("git", "check-ignore", "-q", p)
		cmd.Dir = testutil.RepoRoot(t)
		err := cmd.Run()
		var ee *exec.ExitError
		switch {
		case err == nil:
			return 0
		case errors.As(err, &ee):
			return ee.ExitCode()
		}
		return -1
	}
	switch code := check("skills/makercycle/SKILL.md"); code {
	case 0:
		t.Error("skills/makercycle/SKILL.md está ignorado pelo git (o go install @latest não a encontraria)")
	case 1:
	default:
		t.Skipf("git check-ignore indisponível (código %d)", code)
	}
	if check("skills/terceiro/SKILL.md") != 0 {
		t.Error("skills de terceiros (skills/terceiro/) devem continuar ignoradas")
	}
}
