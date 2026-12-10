package main

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

// ---------------------------------------------------------------------------
// Tasks 1 e 2: níveis de esforço MC_PLAN_EFFORT / MC_PLAN_MAX_FILES e perfis embutidos
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PE-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P1, P3)
// ---------------------------------------------------------------------------

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// PE-H1: constantes públicas do contrato.
func TestPlanEffortConstants(t *testing.T) {
	if planEffortLow != "low" || planEffortMedium != "medium" || planEffortHigh != "high" {
		t.Errorf("níveis = %q/%q/%q; want low/medium/high", planEffortLow, planEffortMedium, planEffortHigh)
	}
	if planEffortEnvKey != "MC_PLAN_EFFORT" || planMaxFilesEnvKey != "MC_PLAN_MAX_FILES" {
		t.Errorf("chaves = %q/%q", planEffortEnvKey, planMaxFilesEnvKey)
	}
	if defaultPlanMaxFiles != 5 {
		t.Errorf("defaultPlanMaxFiles = %d; want 5", defaultPlanMaxFiles)
	}
	if embeddedProfilesDir != ".makercycle/profiles" {
		t.Errorf("embeddedProfilesDir = %q", embeddedProfilesDir)
	}
	if planMaxFilesPlaceholder != "{{MC_PLAN_MAX_FILES}}" {
		t.Errorf("planMaxFilesPlaceholder = %q", planMaxFilesPlaceholder)
	}
}

// PE-H2 / PE-E1: valores válidos, caixa e espaços normalizados; vazio vira low (retrocompatibilidade).
func TestParsePlanEffortValid(t *testing.T) {
	cases := map[string]planEffort{
		"":        planEffortLow,
		"   ":     planEffortLow,
		"low":     planEffortLow,
		"medium":  planEffortMedium,
		"high":    planEffortHigh,
		" HIGH ":  planEffortHigh,
		"Medium":  planEffortMedium,
		"\tlow\n": planEffortLow,
	}
	for in, want := range cases {
		got, err := parsePlanEffort(in)
		if err != nil || got != want {
			t.Errorf("parsePlanEffort(%q) = %q, %v; want %q, nil", in, got, err, want)
		}
	}
}

// PE-X1: valor inválido gera erro citando a variável, o valor e os níveis aceitos.
func TestParsePlanEffortInvalid(t *testing.T) {
	for _, in := range []string{"light", "standard", "deep", "max", "lowx", "1"} {
		got, err := parsePlanEffort(in)
		if err == nil {
			t.Errorf("parsePlanEffort(%q) = %q; esperava erro", in, got)
			continue
		}
		for _, want := range []string{"MC_PLAN_EFFORT", in, "low", "medium", "high"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("erro de %q deve citar %q: %v", in, want, err)
			}
		}
	}
}

// PE-H3: resolvePlanEffort lê MC_PLAN_EFFORT via getenv injetado.
func TestResolvePlanEffort(t *testing.T) {
	got, err := resolvePlanEffort(envMap(map[string]string{"MC_PLAN_EFFORT": "high"}))
	if err != nil || got != planEffortHigh {
		t.Errorf("resolvePlanEffort(high) = %q, %v", got, err)
	}
	got, err = resolvePlanEffort(envMap(nil))
	if err != nil || got != planEffortLow {
		t.Errorf("sem MC_PLAN_EFFORT deve ser low: %q, %v", got, err)
	}
	if _, err := resolvePlanEffort(envMap(map[string]string{"MC_PLAN_EFFORT": "deep"})); err == nil {
		t.Error("MC_PLAN_EFFORT=deep deve gerar erro")
	}
}

// PE-H4: MC_PLAN_MAX_FILES só vale no high (padrão 5); low/medium não têm limite rígido (0).
func TestResolvePlanMaxFiles(t *testing.T) {
	cases := []struct {
		name   string
		env    map[string]string
		effort planEffort
		want   int
	}{
		{"high sem valor usa o padrão", nil, planEffortHigh, 5},
		{"high com valor vazio usa o padrão", map[string]string{"MC_PLAN_MAX_FILES": "  "}, planEffortHigh, 5},
		{"high com valor customizado", map[string]string{"MC_PLAN_MAX_FILES": " 3 "}, planEffortHigh, 3},
		{"medium ignora o valor", map[string]string{"MC_PLAN_MAX_FILES": "3"}, planEffortMedium, 0},
		{"low ignora o valor", map[string]string{"MC_PLAN_MAX_FILES": "3"}, planEffortLow, 0},
		{"medium ignora até valor inválido", map[string]string{"MC_PLAN_MAX_FILES": "abc"}, planEffortMedium, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := resolvePlanMaxFiles(envMap(c.env), c.effort)
			if err != nil || got != c.want {
				t.Errorf("resolvePlanMaxFiles = %d, %v; want %d, nil", got, err, c.want)
			}
		})
	}
}

// PE-X2: no high, valor não numérico, zero ou negativo é erro citando MC_PLAN_MAX_FILES.
func TestResolvePlanMaxFilesInvalidOnHigh(t *testing.T) {
	for _, v := range []string{"abc", "0", "-2", "2.5"} {
		_, err := resolvePlanMaxFiles(envMap(map[string]string{"MC_PLAN_MAX_FILES": v}), planEffortHigh)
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
	entries, err := fs.ReadDir(embeddedProfilesFS, embeddedProfilesDir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", embeddedProfilesDir, err)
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
		b, err := fs.ReadFile(embeddedProfilesFS, embeddedProfilesDir+"/"+n)
		if err != nil {
			t.Fatal(err)
		}
		if len(strings.TrimSpace(string(b))) == 0 {
			t.Errorf("%s embutido está vazio", n)
		}
		if string(b) != readRepoFile(t, ".makercycle/profiles/"+n) {
			t.Errorf("%s embutido difere de .makercycle/profiles/%s", n, n)
		}
	}
}

// PE-H6: embed.go declara a diretiva dos perfis (sem ocupar a flag -ref).
func TestEmbedGoDeclaresProfiles(t *testing.T) {
	src := readRepoFile(t, "embed.go")
	if !strings.Contains(src, "//go:embed all:.makercycle/profiles\n") {
		t.Error("embed.go deve conter //go:embed all:.makercycle/profiles")
	}
	if !strings.Contains(src, "var embeddedProfilesFS embed.FS") {
		t.Error("embed.go deve declarar var embeddedProfilesFS embed.FS")
	}
}

// PE-H7: medium e high trazem a estrutura OpenSpec (P4) e a lista Arquivos: (P2); só o high usa o placeholder do limite (P3).
func TestEmbeddedProfilesContent(t *testing.T) {
	read := func(n string) string {
		b, err := fs.ReadFile(embeddedProfilesFS, embeddedProfilesDir+"/"+n)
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
	if !strings.Contains(read("high.md"), planMaxFilesPlaceholder) {
		t.Errorf("high.md deve conter o placeholder %s", planMaxFilesPlaceholder)
	}
	for _, n := range []string{"low.md", "medium.md"} {
		if strings.Contains(read(n), planMaxFilesPlaceholder) {
			t.Errorf("%s não deve conter o placeholder %s (sem limite rígido)", n, planMaxFilesPlaceholder)
		}
	}
	if !strings.Contains(read("low.md"), "low") {
		t.Error("low.md deve identificar o nível low")
	}
}

// PE-H8: planEffortProfile lê o arquivo do nível no FS informado.
func TestPlanEffortProfile(t *testing.T) {
	fsys := fstest.MapFS{
		".makercycle/profiles/medium.md": {Data: []byte("guia medium")},
	}
	got, err := planEffortProfile(fsys, planEffortMedium)
	if err != nil || got != "guia medium" {
		t.Errorf("planEffortProfile(medium) = %q, %v", got, err)
	}
	if _, err := planEffortProfile(fsys, planEffortHigh); err == nil {
		t.Error("perfil ausente deve gerar erro")
	}
}

// ---------------------------------------------------------------------------
// Task 3: instruções de prompt por nível (PLANNER, CRITIC, MAKER, AUDITOR, GATEKEEPER)
// ---------------------------------------------------------------------------

// PE-H9: low (padrão) não injeta nada: os prompts ficam idênticos aos atuais (P1, retrocompatibilidade).
func TestEffortInstructionsAreEmptyOnLow(t *testing.T) {
	got, err := plannerEffortInstruction(embeddedProfilesFS, planEffortLow, 0)
	if err != nil || got != "" {
		t.Errorf("plannerEffortInstruction(low) = %q, %v; want \"\", nil", got, err)
	}
	for name, s := range map[string]string{
		"criticEffortInstruction":    criticEffortInstruction(planEffortLow, 0),
		"makerScopeInstruction":      makerScopeInstruction(planEffortLow),
		"auditorScopeInstruction":    auditorScopeInstruction(planEffortLow),
		"gatekeeperScopeInstruction": gatekeeperScopeInstruction(planEffortLow),
		"planEffortBannerSuffix":     planEffortBannerSuffix(planEffortLow, 0),
	} {
		if s != "" {
			t.Errorf("%s(low) = %q; want \"\"", name, s)
		}
	}
	base := buildPlannerPrompt("obra/superpowers", "docs", "Go", "t", "d.md", nil, 1)
	if base+got != base {
		t.Error("com low o prompt do PLANNER deve ser idêntico ao atual")
	}
}

// PE-H10: medium injeta o cabeçalho do nível e o guia embutido integral.
func TestPlannerEffortInstructionMedium(t *testing.T) {
	fsys := fstest.MapFS{".makercycle/profiles/medium.md": {Data: []byte("GUIA MEDIUM\nArquivos: obrigatório")}}
	got, err := plannerEffortInstruction(fsys, planEffortMedium, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=medium.\nGUIA MEDIUM\nArquivos: obrigatório"
	if got != want {
		t.Errorf("plannerEffortInstruction(medium) =\n%q\nwant\n%q", got, want)
	}
}

// PE-H11: high injeta o limite no cabeçalho e substitui todas as ocorrências do placeholder.
func TestPlannerEffortInstructionHigh(t *testing.T) {
	fsys := fstest.MapFS{".makercycle/profiles/high.md": {Data: []byte("máx {{MC_PLAN_MAX_FILES}} arquivos; repito {{MC_PLAN_MAX_FILES}}")}}
	got, err := plannerEffortInstruction(fsys, planEffortHigh, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := "\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=4.\nmáx 4 arquivos; repito 4"
	if got != want {
		t.Errorf("plannerEffortInstruction(high) =\n%q\nwant\n%q", got, want)
	}
}

// PE-E2: o perfil high real, com o padrão 5, não deixa placeholder no prompt.
func TestPlannerEffortInstructionHighEmbedded(t *testing.T) {
	got, err := plannerEffortInstruction(embeddedProfilesFS, planEffortHigh, defaultPlanMaxFiles)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, planMaxFilesPlaceholder) || !strings.Contains(got, "MC_PLAN_MAX_FILES=5") {
		t.Errorf("prompt high deve trazer o limite 5 sem placeholder:\n%s", got)
	}
}

// PE-X3: perfil ausente no FS (medium/high) propaga erro.
func TestPlannerEffortInstructionMissingProfile(t *testing.T) {
	if _, err := plannerEffortInstruction(fstest.MapFS{}, planEffortHigh, 5); err == nil {
		t.Error("perfil high ausente deve gerar erro")
	}
}

// PE-H12: CRITIC cobra Arquivos: no medium e o limite no high (P2/P3).
func TestCriticEffortInstruction(t *testing.T) {
	med := criticEffortInstruction(planEffortMedium, 0)
	high := criticEffortInstruction(planEffortHigh, 5)
	for name, s := range map[string]string{"medium": med, "high": high} {
		if !strings.HasPrefix(s, " ") {
			t.Errorf("%s: a instrução deve começar com espaço para concatenar ao prompt: %q", name, s)
		}
		for _, want := range []string{"MC_PLAN_EFFORT=" + name, "PLAN_EFFORT: " + name, "Arquivos:", "SPEC_STATUS: REVISION_REQUIRED"} {
			if !strings.Contains(s, want) {
				t.Errorf("criticEffortInstruction(%s) deve conter %q: %q", name, want, s)
			}
		}
	}
	if !strings.Contains(high, "MC_PLAN_MAX_FILES=5") {
		t.Errorf("high deve citar MC_PLAN_MAX_FILES=5: %q", high)
	}
	if strings.Contains(med, "MC_PLAN_MAX_FILES") {
		t.Errorf("medium não tem limite rígido: %q", med)
	}
}

// PE-H13: MAKER mantém leitura total e restringe escrita aos Arquivos: da Task (P2).
func TestMakerScopeInstruction(t *testing.T) {
	for _, e := range []planEffort{planEffortMedium, planEffortHigh} {
		s := makerScopeInstruction(e)
		for _, want := range []string{" Escopo de escrita (MC_PLAN_EFFORT=" + string(e) + ")", "LER", "Arquivos:", "PLAN.md"} {
			if !strings.Contains(s, want) {
				t.Errorf("makerScopeInstruction(%s) deve conter %q: %q", e, want, s)
			}
		}
	}
}

// PE-H14: AUDITOR e GATEKEEPER conferem o git diff contra as listas Arquivos: (P2).
func TestAuditorAndGatekeeperScopeInstruction(t *testing.T) {
	for _, e := range []planEffort{planEffortMedium, planEffortHigh} {
		for name, s := range map[string]string{
			"auditorScopeInstruction":    auditorScopeInstruction(e),
			"gatekeeperScopeInstruction": gatekeeperScopeInstruction(e),
		} {
			for _, want := range []string{" Escopo de escrita (MC_PLAN_EFFORT=" + string(e) + ")", "git diff", "Arquivos:"} {
				if !strings.Contains(s, want) {
					t.Errorf("%s(%s) deve conter %q: %q", name, e, want, s)
				}
			}
		}
	}
}

// PE-H15: sufixo do banner da Etapa 1.
func TestPlanEffortBannerSuffix(t *testing.T) {
	if got := planEffortBannerSuffix(planEffortMedium, 0); got != " | Esforço: medium" {
		t.Errorf("medium = %q", got)
	}
	if got := planEffortBannerSuffix(planEffortHigh, 5); got != " | Esforço: high (máx. 5 arquivos/Task)" {
		t.Errorf("high = %q", got)
	}
}
