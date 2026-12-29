package e2e

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Contrato do COMPARATOR, models.env e documentação da comparação (PRD 7, R3.1, R7.4, R8). Ver TEST_CASES.md: CD-*
// ---------------------------------------------------------------------------

// CD-H1: o contrato traz os dois modos, os formatos que o Go lê e as proibições.
func TestComparatorContract(t *testing.T) {
	c := testutil.ReadRepoFile(t, "internal/assets/agents/06_COMPARATOR.md")
	for _, want := range []string{"MODO: pesos", "MODO: comparação", ".makercycle/state/COMPARE_WEIGHTS.md", ".makercycle/state/COMPARISON.md",
		"OBJETIVO:", "PESO |", "EXTRA |", "MOTIVO:", "VEREDITO: vencedor", "VEREDITO: combinação", "levar de", "(evidência:", "conflito:"} {
		if !strings.Contains(c, want) {
			t.Errorf("06_COMPARATOR.md sem %q", want)
		}
	}
	assertContainsFold(t, "06_COMPARATOR.md", c, "nunca edite", "não calcule")
	auditor := testutil.ReadRepoFile(t, "internal/assets/agents/04_AUDITOR.md")
	for _, want := range []string{"- [CRITICAL]", "- [HIGH]", "- [MEDIUM]", "- [LOW]"} {
		if !strings.Contains(auditor, want) {
			t.Errorf("04_AUDITOR.md sem %q: o Go conta os achados por esse formato", want)
		}
	}
}

// CD-H2: o template declara o COMPARATOR e as chaves, comentadas com o padrão.
func TestModelsEnvDocumentsCompare(t *testing.T) {
	c := testutil.ReadRepoFile(t, "internal/assets/config/models.env")
	for _, want := range []string{"MC_COMPARATOR_BIN=", "MC_COMPARATOR_MODEL=", "MC_COMPARATOR_ARGS=", "MC_COMPARATOR_SKILL=",
		"# MC_COMPARE_MAX_ALTERNATIVES=4", "# MC_COMPARE_MIN_MARGIN=5", "# MC_COMPARE_CRITERIA=", "# MC_COMPARE_FINAL=\"true\"", "# MC_COMPARE_DETECT=\"true\"",
		"# MC_COMPARE_MAX_SIMULATIONS=5", "# MC_COMPARE_SIM_TIMEOUT=\"10m\"", "# MC_COMPARE_ALLOW_COMBINATION=\"true\""} {
		if !strings.Contains(c, want) {
			t.Errorf("models.env sem %q", want)
		}
	}
}

// CD-H3: READMEs, guias e SKILL.md descrevem o fluxo nos dois idiomas, com o código 8 (critério 21).
func TestDocsCoverCompare(t *testing.T) {
	flags := []string{"-compare", "-alt", "-compare-only", "-decide", "-no-compare", "-sim", "-goal", "05-compare-alternatives.md"}
	for file, head := range map[string]string{"README.md": "(`-compare`)", "README.pt-BR.md": "(`-compare`)"} {
		c := testutil.ReadRepoFile(t, file)
		for _, want := range append([]string{head, "comparisons/"}, flags...) {
			if !strings.Contains(c, want) {
				t.Errorf("%s sem %q", file, want)
			}
		}
	}
	for _, lang := range []string{"en", "pt-BR"} {
		guide := testutil.ReadRepoFile(t, "docs/guides/"+lang+"/05-compare-alternatives.md")
		for _, want := range []string{"### A:", "METRIC ", "-compare-id", "MC_COMPARE_CRITERIA", "MC_COMPARE_SIM_TIMEOUT", "MC_COMPARE_ALLOW_COMBINATION", "MATRIZ.csv", "RESUMO.md",
			"awaiting_decision", "-resume -manual=false", "`8`"} {
			if !strings.Contains(guide, want) {
				t.Errorf("guia %s sem %q", lang, want)
			}
		}
		cfg := testutil.ReadRepoFile(t, "docs/guides/"+lang+"/01-configuration.md")
		for _, want := range []string{"MC_COMPARATOR_BIN", "MC_COMPARATOR_MODEL", "MC_COMPARATOR_ARGS", "MC_COMPARATOR_SKILL",
			"MC_COMPARE_MAX_ALTERNATIVES", "MC_COMPARE_MIN_MARGIN", "MC_COMPARE_CRITERIA", "MC_COMPARE_FINAL", "MC_COMPARE_DETECT",
			"MC_COMPARE_MAX_SIMULATIONS", "MC_COMPARE_SIM_TIMEOUT", "MC_COMPARE_ALLOW_COMBINATION"} {
			if !strings.Contains(cfg, want) {
				t.Errorf("01-configuration %s sem %q", lang, want)
			}
		}
		ref := testutil.ReadRepoFile(t, "docs/guides/"+lang+"/04-reference.md")
		for _, want := range []string{"| `8` |", "comparisons/", "COMPARE.json", "-decide", "06_COMPARATOR.md"} {
			if !strings.Contains(ref, want) {
				t.Errorf("04-reference %s sem %q", lang, want)
			}
		}
	}
	skill := testutil.ReadRepoFile(t, "skills/makercycle/SKILL.md")
	for _, want := range []string{"## Alternativas", "## Objetivo da comparação", "## Simulações", "## Critérios de decisão", "-compare-only", "-decide", "| `8` |"} {
		if !strings.Contains(skill, want) {
			t.Errorf("SKILL.md sem %q", want)
		}
	}
	if gi := testutil.ReadRepoFile(t, ".gitignore"); !strings.Contains(gi, "docs/comparisons/*") || !strings.Contains(gi, "!docs/comparisons/.gitkeep") {
		t.Error(".gitignore do repositório sem docs/comparisons")
	}
}

// CD-H4: o -h cita as flags novas e o código 8.
func TestE2EHelpListsCompareFlags(t *testing.T) {
	parallelE2E(t)
	r := runE2E(t, buildE2EBinary(t), t.TempDir(), t.TempDir(), "", "-h")
	for _, want := range []string{"-compare", "-alt", "-compare-only", "-no-compare", "-decide", "-compare-id", "-sim", "-goal", "código 8"} {
		if !strings.Contains(r.Out, want) {
			t.Errorf("-h sem %q", want)
		}
	}
}
