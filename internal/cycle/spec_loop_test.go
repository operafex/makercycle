package cycle

import (
	"strings"
	"testing"
)

func TestDecideSpecLoop(t *testing.T) {
	cases := []struct {
		name         string
		review       string
		attempt, max int
		want         specLoopAction
	}{
		{"aprovado na 1ª", "SPEC_STATUS: APPROVED\n", 1, 3, specActionApprove},
		{"aprovado no meio do texto", "# Parecer\n\nSPEC_STATUS: APPROVED\n\nok", 2, 3, specActionApprove},
		{"aprovado mesmo na última", "SPEC_STATUS: APPROVED", 3, 3, specActionApprove},
		{"revisão com tentativas restantes", "SPEC_STATUS: REVISION_REQUIRED", 1, 3, specActionRetry},
		{"revisão na penúltima", "SPEC_STATUS: REVISION_REQUIRED", 2, 3, specActionRetry},
		{"revisão na última", "SPEC_STATUS: REVISION_REQUIRED", 3, 3, specActionAbort},
		{"parecer vazio conta como revisão", "", 1, 3, specActionRetry},
		{"parecer vazio na última", "", 3, 3, specActionAbort},
		{"max 1 sem aprovação aborta", "SPEC_STATUS: REVISION_REQUIRED", 1, 1, specActionAbort},
		{"tentativa acima do max aborta", "x", 4, 3, specActionAbort},
		{"minúsculas não aprovam", "spec_status: approved", 1, 3, specActionRetry},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := decideSpecLoop(c.review, c.attempt, c.max); got != c.want {
				t.Errorf("decideSpecLoop(%q, %d, %d) = %v, esperava %v", c.review, c.attempt, c.max, got, c.want)
			}
		})
	}
}

func TestSpecRevisionWarningExactText(t *testing.T) {
	want := "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)..."
	if got := specRevisionWarning(2, 3); got != want {
		t.Errorf("specRevisionWarning(2, 3) = %q, esperava %q", got, want)
	}
	if got := specRevisionWarning(5, 5); got != "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 5/5)..." {
		t.Errorf("specRevisionWarning(5, 5) = %q", got)
	}
}

func TestSpecAbortNote(t *testing.T) {
	want := "Especificação reprovada pelo CRITIC após 3 tentativa(s)"
	if got := SpecAbortNote(3); got != want {
		t.Errorf("specAbortNote(3) = %q, esperava %q", got, want)
	}
}

func TestExitSpecRejectedIsTwo(t *testing.T) {
	if ExitSpecRejected != 2 {
		t.Errorf("exitSpecRejected = %d, esperava 2", ExitSpecRejected)
	}
}

func legacyPlannerPrompt(skill, docsDir, stackName, task, demandFile string, refs []string) string {
	return "Siga estritamente as instruções de @.makercycle/agents/01_PLANNER.md aplicando a skill " + skill + ". " +
		"Diretório de documentação: " + docsDir + "/. Stack: " + stackName + ". Demanda: " + task + ". Arquivo da demanda: " + demandFile + ". " +
		"Grave .makercycle/state/PLAN.md, .makercycle/state/TEST_CASES.md e os testes em estado RED." + referencesPrompt(refs)
}

func TestBuildPlannerPromptFirstAttemptIsLegacyPrompt(t *testing.T) {
	refs := []string{"docs/references/a.md"}
	got := BuildPlannerPrompt("obra/superpowers", "docs", "Go", "Fazer X", "docs/demands/x.md", refs, 1)
	want := legacyPlannerPrompt("obra/superpowers", "docs", "Go", "Fazer X", "docs/demands/x.md", refs)
	if got != want {
		t.Errorf("prompt da 1ª rodada mudou:\n got: %q\nwant: %q", got, want)
	}
	if strings.Contains(got, "SPEC_REVIEW.md") {
		t.Errorf("1ª rodada não deve citar SPEC_REVIEW.md: %q", got)
	}
}

func TestBuildPlannerPromptZeroAttemptBehavesAsFirst(t *testing.T) {
	got := BuildPlannerPrompt("s", "docs", "Go", "t", "d.md", nil, 0)
	if got != legacyPlannerPrompt("s", "docs", "Go", "t", "d.md", nil) {
		t.Errorf("specAttempt 0 deve gerar o prompt legado: %q", got)
	}
}

func TestBuildPlannerPromptRevisionRound(t *testing.T) {
	refs := []string{"docs/references/a.md"}
	base := legacyPlannerPrompt("obra/superpowers", "docs", "Go", "Fazer X", "docs/demands/x.md", refs)
	for _, attempt := range []int{2, 3} {
		got := BuildPlannerPrompt("obra/superpowers", "docs", "Go", "Fazer X", "docs/demands/x.md", refs, attempt)
		if !strings.HasPrefix(got, base) {
			t.Errorf("rodada %d deve começar pelo prompt legado (com referências):\n%q", attempt, got)
		}
		if got != base+specRevisionInstruction {
			t.Errorf("rodada %d deve ser prompt legado + specRevisionInstruction:\n%q", attempt, got)
		}
	}
}

func TestSpecRevisionInstructionContent(t *testing.T) {
	for _, want := range []string{
		"@.makercycle/state/SPEC_REVIEW.md",
		".makercycle/state/PLAN.md",
		".makercycle/state/TEST_CASES.md",
		"testes RED",
	} {
		if !strings.Contains(specRevisionInstruction, want) {
			t.Errorf("specRevisionInstruction deve conter %q: %q", want, specRevisionInstruction)
		}
	}
	if !strings.HasPrefix(specRevisionInstruction, " ") {
		t.Errorf("specRevisionInstruction deve começar com espaço (é concatenada ao prompt): %q", specRevisionInstruction)
	}
}

func TestBuildCriticPromptIsLegacyPrompt(t *testing.T) {
	want := "Siga estritamente as instruções de @.makercycle/agents/02_CRITIC.md aplicando a skill google/elephant-goldfish-model. " +
		"Diretório de documentação: docs/. Audite @.makercycle/state/PLAN.md, @.makercycle/state/TEST_CASES.md e os arquivos de teste recém-criados. " +
		"Grave seu veredito em .makercycle/state/SPEC_REVIEW.md."
	if got := BuildCriticPrompt("google/elephant-goldfish-model", "docs"); got != want {
		t.Errorf("prompt do CRITIC mudou:\n got: %q\nwant: %q", got, want)
	}
}
