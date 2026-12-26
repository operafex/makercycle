package e2e

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/operafex/makercycle"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 1 e 2: níveis de esforço MC_PLAN_EFFORT / MC_PLAN_MAX_FILES e perfis embutidos
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PE-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P1, P3)
// ---------------------------------------------------------------------------

// PE-H3: resolvePlanEffort lê MC_PLAN_EFFORT via getenv injetado.
func TestResolvePlanEffort(t *testing.T) {
	got, err := planning.ResolveEffort(testutil.FakeGetenv(map[string]string{"MC_PLAN_EFFORT": "high"}))
	if err != nil || got != planning.EffortHigh {
		t.Errorf("resolvePlanEffort(high) = %q, %v", got, err)
	}
	got, err = planning.ResolveEffort(testutil.FakeGetenv(nil))
	if err != nil || got != planning.EffortLow {
		t.Errorf("sem MC_PLAN_EFFORT deve ser low: %q, %v", got, err)
	}
	if _, err := planning.ResolveEffort(testutil.FakeGetenv(map[string]string{"MC_PLAN_EFFORT": "deep"})); err == nil {
		t.Error("MC_PLAN_EFFORT=deep deve gerar erro")
	}
}

// PE-H4: MC_PLAN_MAX_FILES só vale no high (padrão 5); low/medium não têm limite rígido (0).
func TestResolvePlanMaxFiles(t *testing.T) {
	cases := []struct {
		name   string
		env    map[string]string
		effort planning.Effort
		want   int
	}{
		{"high sem valor usa o padrão", nil, planning.EffortHigh, 5},
		{"high com valor vazio usa o padrão", map[string]string{"MC_PLAN_MAX_FILES": "  "}, planning.EffortHigh, 5},
		{"high com valor customizado", map[string]string{"MC_PLAN_MAX_FILES": " 3 "}, planning.EffortHigh, 3},
		{"medium ignora o valor", map[string]string{"MC_PLAN_MAX_FILES": "3"}, planning.EffortMedium, 0},
		{"low ignora o valor", map[string]string{"MC_PLAN_MAX_FILES": "3"}, planning.EffortLow, 0},
		{"medium ignora até valor inválido", map[string]string{"MC_PLAN_MAX_FILES": "abc"}, planning.EffortMedium, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := planning.ResolveMaxFiles(testutil.FakeGetenv(c.env), c.effort)
			if err != nil || got != c.want {
				t.Errorf("resolvePlanMaxFiles = %d, %v; want %d, nil", got, err, c.want)
			}
		})
	}
}

// PE-X2: no high, valor não numérico, zero ou negativo é erro citando MC_PLAN_MAX_FILES.
func TestResolvePlanMaxFilesInvalidOnHigh(t *testing.T) {
	for _, v := range []string{"abc", "0", "-2", "2.5"} {
		_, err := planning.ResolveMaxFiles(testutil.FakeGetenv(map[string]string{"MC_PLAN_MAX_FILES": v}), planning.EffortHigh)
		if err == nil || !strings.Contains(err.Error(), "MC_PLAN_MAX_FILES") {
			t.Errorf("MC_PLAN_MAX_FILES=%q no high deve gerar erro citando a variável: %v", v, err)
		}
	}
}

// ---------------------------------------------------------------------------
// Perfis embutidos (.makercycle/profiles/{low,medium,high}.md via //go:embed)
// ---------------------------------------------------------------------------

// PE-H5: exatamente os três perfis estão embutidos, byte a byte iguais aos do repositório.
func TestEmbeddedProfilesMatchRepo(t *testing.T) {
	entries, err := fs.ReadDir(makercycle.ProfilesFS, planning.EmbeddedProfilesDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", planning.EmbeddedProfilesDir, err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{"high.md", "low.md", "medium.md"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("perfis embutidos = %v; want %v", names, want)
	}
	for _, n := range want {
		b, err := fs.ReadFile(makercycle.ProfilesFS, planning.EmbeddedProfilesDir+"/"+n)
		if err != nil {
			t.Fatal(err)
		}
		if len(strings.TrimSpace(string(b))) == 0 {
			t.Errorf("%s embutido está vazio", n)
		}
		if string(b) != testutil.ReadRepoFile(t, ".makercycle/profiles/"+n) {
			t.Errorf("%s embutido difere de .makercycle/profiles/%s", n, n)
		}
	}
}

// PE-H7: medium e high trazem a estrutura OpenSpec (P4) e a lista Arquivos: (P2); só o high usa o placeholder do limite (P3).
func TestEmbeddedProfilesContent(t *testing.T) {
	read := func(n string) string {
		b, err := fs.ReadFile(makercycle.ProfilesFS, planning.EmbeddedProfilesDir+"/"+n)
		if err != nil {
			t.Fatalf("lendo perfil %s: %v", n, err)
		}
		return string(b)
	}
	sections := []string{"Metadados", "Motivo e Contexto", "Requisitos e Cenários", "Abordagem Técnica", "Impacto de Regressão", "Tasks",
		"UI_SKILL", "HUMANIZER", "PLAN_EFFORT", "Arquivos:", "### Task"}
	for _, n := range []string{"medium.md", "high.md"} {
		c := read(n)
		for _, s := range sections {
			if !strings.Contains(c, s) {
				t.Errorf("%s deve conter %q", n, s)
			}
		}
	}
	if !strings.Contains(read("high.md"), planning.MaxFilesPlaceholder) {
		t.Errorf("high.md deve conter o placeholder %s", planning.MaxFilesPlaceholder)
	}
	for _, n := range []string{"low.md", "medium.md"} {
		if strings.Contains(read(n), planning.MaxFilesPlaceholder) {
			t.Errorf("%s não deve conter o placeholder %s (sem limite rígido)", n, planning.MaxFilesPlaceholder)
		}
	}
	if !strings.Contains(read("low.md"), "low") {
		t.Error("low.md deve identificar o nível low")
	}
}

// ---------------------------------------------------------------------------
// Task 3: instruções de prompt por nível (PLANNER, CRITIC, MAKER, AUDITOR, GATEKEEPER)
// ---------------------------------------------------------------------------

// PE-H9: low (padrão) não injeta nada: os prompts ficam idênticos aos atuais (P1, retrocompatibilidade).
func TestEffortInstructionsAreEmptyOnLow(t *testing.T) {
	got, err := planning.PlannerEffortInstruction(makercycle.ProfilesFS, planning.EffortLow, 0)
	if err != nil || got != "" {
		t.Errorf("plannerEffortInstruction(low) = %q, %v; want \"\", nil", got, err)
	}
	for name, s := range map[string]string{
		"criticEffortInstruction":    planning.CriticEffortInstruction(planning.EffortLow, 0),
		"makerScopeInstruction":      planning.MakerScopeInstruction(planning.EffortLow),
		"auditorScopeInstruction":    planning.AuditorScopeInstruction(planning.EffortLow),
		"gatekeeperScopeInstruction": planning.GatekeeperScopeInstruction(planning.EffortLow),
		"planEffortBannerSuffix":     planning.EffortBannerSuffix(planning.EffortLow, 0),
	} {
		if s != "" {
			t.Errorf("%s(low) = %q; want \"\"", name, s)
		}
	}
	base := cycle.BuildPlannerPrompt("obra/superpowers", "docs", "Go", "t", "d.md", nil, 1)
	if base+got != base {
		t.Error("com low o prompt do PLANNER deve ser idêntico ao atual")
	}
}

// PE-E2: o perfil high real, com o padrão 5, não deixa placeholder no prompt.
func TestPlannerEffortInstructionHighEmbedded(t *testing.T) {
	got, err := planning.PlannerEffortInstruction(makercycle.ProfilesFS, planning.EffortHigh, planning.DefaultMaxFiles)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, planning.MaxFilesPlaceholder) || !strings.Contains(got, "MC_PLAN_MAX_FILES=5") {
		t.Errorf("prompt high deve trazer o limite 5 sem placeholder:\n%s", got)
	}
}
