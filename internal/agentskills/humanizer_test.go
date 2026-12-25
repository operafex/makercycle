package agentskills

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// HZ-H1: constantes do contrato.
func TestHumanizerConstants(t *testing.T) {
	if humanizerRequiredMarker != "HUMANIZER: REQUIRED" || humanizerNoneMarker != "HUMANIZER: NONE" {
		t.Errorf("marcadores = %q / %q", humanizerRequiredMarker, humanizerNoneMarker)
	}
	if HumanizerSkillPath != ".makercycle/skills/humanizer/SKILL.md" {
		t.Errorf("humanizerSkillPath = %q", HumanizerSkillPath)
	}
	if humanizerSkillSHA256 != "804a119e924ac30295b298213e0b71b3e38b2667b8ef4fb7b69e9246369b9045" {
		t.Errorf("humanizerSkillSHA256 = %q", humanizerSkillSHA256)
	}
}

// HZ-H2 / HZ-E1: REQUIRED só vale na linha não vazia logo após o UI_SKILL.
func TestPlanRequiresHumanizer(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"required na 2ª linha", "UI_SKILL: NONE\nHUMANIZER: REQUIRED\n# Plano", true},
		{"com UI REQUIRED", "UI_SKILL: REQUIRED\nHUMANIZER: REQUIRED\n", true},
		{"linhas em branco e espaços", "\n  UI_SKILL: NONE  \n\n  HUMANIZER: REQUIRED \n", true},
		{"BOM e CRLF", "\uFEFFUI_SKILL: NONE\r\nHUMANIZER: REQUIRED\r\n", true},
		{"none", "UI_SKILL: NONE\nHUMANIZER: NONE\n", false},
		{"ausente (plano legado)", "UI_SKILL: NONE\n# Plano\nHUMANIZER: REQUIRED\n", false},
		{"na 1ª linha sem UI_SKILL", "HUMANIZER: REQUIRED\nUI_SKILL: NONE\n", false},
		{"caixa diferente", "UI_SKILL: NONE\nhumanizer: required\n", false},
		{"com sufixo", "UI_SKILL: NONE\nHUMANIZER: REQUIRED (README)\n", false},
		{"vazio", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := planRequiresHumanizer(c.in); got != c.want {
				t.Errorf("planRequiresHumanizer(%q) = %v; want %v", c.in, got, c.want)
			}
		})
	}
}

// HZ-H3 / HZ-X1: leitura do PLAN.md; erros (ausente, diretório) viram false.
func TestIsHumanizerRequiredAt(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "PLAN.md")
	if err := os.WriteFile(p, []byte("UI_SKILL: NONE\nHUMANIZER: REQUIRED\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !isHumanizerRequiredAt(p) {
		t.Error("PLAN.md com HUMANIZER: REQUIRED deve retornar true")
	}
	if isHumanizerRequiredAt(filepath.Join(dir, "x.md")) || isHumanizerRequiredAt(dir) {
		t.Error("arquivo ausente ou diretório deve retornar false")
	}
}

// HZ-H4: isHumanizerRequired usa .makercycle/state/PLAN.md relativo ao diretório atual.
func TestIsHumanizerRequiredUsesStatePlan(t *testing.T) {
	testutil.ChdirTemp(t)
	if IsHumanizerRequired() {
		t.Error("sem PLAN.md deve ser false")
	}
	testutil.WriteTestFile(t, PlanFilePath, "UI_SKILL: NONE\nHUMANIZER: REQUIRED\n")
	if !IsHumanizerRequired() {
		t.Error("com PLAN.md REQUIRED deve ser true")
	}
}

// HZ-H5: disponibilidade do SKILL.md versionado (arquivo regular).
func TestHumanizerSkillAvailable(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "SKILL.md")
	if HumanizerSkillAvailable(p) || HumanizerSkillAvailable(dir) {
		t.Error("ausente ou diretório deve ser false")
	}
	if err := os.WriteFile(p, []byte("---\nname: humanizer\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !HumanizerSkillAvailable(p) {
		t.Error("arquivo existente deve ser true")
	}
}

// HZ-H6: instrução condicional do GATEKEEPER (só com REQUIRED; cita o SKILL.md se disponível).
func TestHumanizerGateInstruction(t *testing.T) {
	if got := HumanizerGateInstruction(false, true); got != "" {
		t.Errorf("sem REQUIRED deve ser vazio: %q", got)
	}
	common := []string{
		" HUMANIZER: REQUIRED",
		"PT-BR",
		"sem alterar fatos, números, links, requisitos ou comportamento de código",
		"## Revisão Editorial (Humanizer)",
		".makercycle/state/DECISION.md",
	}
	with := HumanizerGateInstruction(true, true)
	without := HumanizerGateInstruction(true, false)
	for name, s := range map[string]string{"com skill": with, "sem skill": without} {
		if !strings.HasPrefix(s, " ") {
			t.Errorf("%s: deve começar com espaço: %q", name, s)
		}
		for _, want := range common {
			if !strings.Contains(s, want) {
				t.Errorf("%s: deve conter %q: %q", name, want, s)
			}
		}
	}
	if !strings.Contains(with, "@"+HumanizerSkillPath) {
		t.Errorf("com skill disponível deve referenciar @%s: %q", HumanizerSkillPath, with)
	}
	if strings.Contains(without, HumanizerSkillPath) {
		t.Errorf("sem skill disponível não deve referenciar o arquivo: %q", without)
	}
}

// HZ-H7: o SKILL.md auditado (blader/humanizer v4.0.0, commit b48c832) está versionado byte a byte.
func TestHumanizerSkillVersionedAndAudited(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(t), HumanizerSkillPath))
	if err != nil {
		t.Fatalf("lendo %s: %v", HumanizerSkillPath, err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != humanizerSkillSHA256 {
		t.Errorf("SHA-256 de %s = %s; want %s (blader/humanizer@b48c832f0f809c1b5658edbb838c2521b72f2413)", HumanizerSkillPath, got, humanizerSkillSHA256)
	}
	for _, want := range []string{"name: humanizer", "license: MIT", `version: "4.0.0"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s deve conter %q", HumanizerSkillPath, want)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 5: Humanizer condicional (marcador HUMANIZER no PLAN.md + instrução no GATE)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: HZ-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P6)
// ---------------------------------------------------------------------------

// HZ-H8: o .gitignore (que ignora "skills") reinclui .makercycle/skills/ para versionar o SKILL.md.
func TestGitignoreReincludesMakercycleSkills(t *testing.T) {
	lines := strings.Split(testutil.ReadRepoFile(t, ".gitignore"), "\n")
	iSkills, iNeg := -1, -1
	for i, l := range lines {
		switch strings.TrimSpace(l) {
		case "skills":
			iSkills = i
		case "!.makercycle/skills/":
			iNeg = i
		}
	}
	if iNeg < 0 {
		t.Fatal(".gitignore deve conter a linha !.makercycle/skills/")
	}
	if iSkills >= 0 && iNeg < iSkills {
		t.Error("!.makercycle/skills/ deve vir depois da linha skills")
	}
}
