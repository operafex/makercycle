package agentskills

import (
	"strings"
	"testing"
)

const (
	legacyMakerPrompt = "Siga estritamente as instruções de @.makercycle/agents/03_MAKER.md. Diretório de docs: docs/. " +
		"Leia @.makercycle/state/PLAN.md e @.makercycle/state/TEST_CASES.md e implemente as Tasks no código de produção."
	legacyMakerRetry = " ATENÇÃO: Rodada de correção. Leia @.makercycle/state/DECISION.md, @.makercycle/state/VERIFY_REPORT.md " +
		"e @.makercycle/state/SECURITY_REPORT.md e corrija todos os apontamentos."
	gatekeeperBody = "Esta é a tentativa ATTEMPT: 2 de 3. " +
		"Analise @.makercycle/state/PLAN.md, @.makercycle/state/TEST_CASES.md, @.makercycle/state/VERIFY_REPORT.md, @.makercycle/state/SECURITY_REPORT.md e execute git diff. " +
		"Grave seu veredito em .makercycle/state/DECISION.md."
)

// UI-T6-H1: sem skill, o prompt do MAKER é idêntico ao texto legado.
func TestBuildMakerPromptWithoutSkillKeepsLegacyText(t *testing.T) {
	if got := BuildMakerPrompt("", "docs", 1); got != legacyMakerPrompt {
		t.Errorf("buildMakerPrompt sem skill:\n got: %q\nwant: %q", got, legacyMakerPrompt)
	}
}

// UI-T6-H2: rodada de correção (attempt > 1) acrescenta a instrução legada.
func TestBuildMakerPromptRetry(t *testing.T) {
	if got := BuildMakerPrompt("", "docs", 2); got != legacyMakerPrompt+legacyMakerRetry {
		t.Errorf("buildMakerPrompt attempt 2:\n got: %q\nwant: %q", got, legacyMakerPrompt+legacyMakerRetry)
	}
	if got := BuildMakerPrompt("", "docs", 0); got != legacyMakerPrompt {
		t.Errorf("attempt 0 não é rodada de correção: %q", got)
	}
}

// UI-T6-H3: com uma ou várias skills, a instrução entra logo após o contrato.
func TestBuildMakerPromptWithSkills(t *testing.T) {
	one := "Siga estritamente as instruções de @.makercycle/agents/03_MAKER.md aplicando a skill emilkowalski/apple-design. Diretório de docs: web/. " +
		"Leia @.makercycle/state/PLAN.md e @.makercycle/state/TEST_CASES.md e implemente as Tasks no código de produção."
	if got := BuildMakerPrompt("emilkowalski/apple-design", "web", 1); got != one {
		t.Errorf("uma skill:\n got: %q\nwant: %q", got, one)
	}
	many := "Siga estritamente as instruções de @.makercycle/agents/03_MAKER.md aplicando as skills: x/maker, emilkowalski/apple-design. Diretório de docs: docs/. " +
		"Leia @.makercycle/state/PLAN.md e @.makercycle/state/TEST_CASES.md e implemente as Tasks no código de produção." + legacyMakerRetry
	if got := BuildMakerPrompt("x/maker, emilkowalski/apple-design", "docs", 3); got != many {
		t.Errorf("várias skills:\n got: %q\nwant: %q", got, many)
	}
}

// UI-T6-H4: GATEKEEPER sem skill mantém o texto legado; com skills, usa skillInstruction.
func TestBuildGatekeeperPrompt(t *testing.T) {
	legacy := "Siga estritamente as instruções de @.makercycle/agents/05_GATEKEEPER.md. " + gatekeeperBody
	if got := BuildGatekeeperPrompt("", 2, 3); got != legacy {
		t.Errorf("sem skill:\n got: %q\nwant: %q", got, legacy)
	}
	withUI := "Siga estritamente as instruções de @.makercycle/agents/05_GATEKEEPER.md aplicando as skills: x/gate, emilkowalski/apple-design. " + gatekeeperBody
	if got := BuildGatekeeperPrompt("x/gate, emilkowalski/apple-design", 2, 3); got != withUI {
		t.Errorf("com skills:\n got: %q\nwant: %q", got, withUI)
	}
}

// UI-T6-H5: AUDITOR extraído do main, com o texto legado para uma skill.
func TestBuildAuditorPrompt(t *testing.T) {
	want := "Siga estritamente as instruções de @.makercycle/agents/04_AUDITOR.md aplicando a skill cloudflare/security-audit-skill. " +
		"Audite o git diff atual e grave o relatório em .makercycle/state/SECURITY_REPORT.md."
	if got := BuildAuditorPrompt("cloudflare/security-audit-skill"); got != want {
		t.Errorf("buildAuditorPrompt:\n got: %q\nwant: %q", got, want)
	}
	if got := BuildAuditorPrompt("a/b,c/d"); !strings.HasPrefix(got, "Siga estritamente as instruções de @.makercycle/agents/04_AUDITOR.md aplicando as skills: a/b, c/d. Audite") {
		t.Errorf("várias skills no AUDITOR: %q", got)
	}
}
