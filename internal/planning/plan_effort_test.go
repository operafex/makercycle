package planning

import (
	"strings"
	"testing"
	"testing/fstest"
)

// PE-H1: constantes públicas do contrato.
func TestPlanEffortConstants(t *testing.T) {
	if EffortLow != "low" || EffortMedium != "medium" || EffortHigh != "high" {
		t.Errorf("níveis = %q/%q/%q; want low/medium/high", EffortLow, EffortMedium, EffortHigh)
	}
	if planEffortEnvKey != "MC_PLAN_EFFORT" || planMaxFilesEnvKey != "MC_PLAN_MAX_FILES" {
		t.Errorf("chaves = %q/%q", planEffortEnvKey, planMaxFilesEnvKey)
	}
	if DefaultMaxFiles != 5 {
		t.Errorf("defaultPlanMaxFiles = %d; want 5", DefaultMaxFiles)
	}
	if EmbeddedProfilesDir != ".makercycle/profiles" {
		t.Errorf("embeddedProfilesDir = %q", EmbeddedProfilesDir)
	}
	if MaxFilesPlaceholder != "{{MC_PLAN_MAX_FILES}}" {
		t.Errorf("planMaxFilesPlaceholder = %q", MaxFilesPlaceholder)
	}
}

// PE-H2 / PE-E1: valores válidos, caixa e espaços normalizados; vazio vira low (retrocompatibilidade).
func TestParsePlanEffortValid(t *testing.T) {
	cases := map[string]Effort{
		"":        EffortLow,
		"   ":     EffortLow,
		"low":     EffortLow,
		"medium":  EffortMedium,
		"high":    EffortHigh,
		" HIGH ":  EffortHigh,
		"Medium":  EffortMedium,
		"\tlow\n": EffortLow,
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

// PE-H8: planEffortProfile lê o arquivo do nível no FS informado.
func TestPlanEffortProfile(t *testing.T) {
	fsys := fstest.MapFS{
		".makercycle/profiles/medium.md": {Data: []byte("guia medium")},
	}
	got, err := planEffortProfile(fsys, EffortMedium)
	if err != nil || got != "guia medium" {
		t.Errorf("planEffortProfile(medium) = %q, %v", got, err)
	}
	if _, err := planEffortProfile(fsys, EffortHigh); err == nil {
		t.Error("perfil ausente deve gerar erro")
	}
}

// PE-H10: medium injeta o cabeçalho do nível e o guia embutido integral.
func TestPlannerEffortInstructionMedium(t *testing.T) {
	fsys := fstest.MapFS{".makercycle/profiles/medium.md": {Data: []byte("GUIA MEDIUM\nArquivos: obrigatório")}}
	got, err := PlannerEffortInstruction(fsys, EffortMedium, 0)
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
	got, err := PlannerEffortInstruction(fsys, EffortHigh, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := "\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=4.\nmáx 4 arquivos; repito 4"
	if got != want {
		t.Errorf("plannerEffortInstruction(high) =\n%q\nwant\n%q", got, want)
	}
}

// PE-X3: perfil ausente no FS (medium/high) propaga erro.
func TestPlannerEffortInstructionMissingProfile(t *testing.T) {
	if _, err := PlannerEffortInstruction(fstest.MapFS{}, EffortHigh, 5); err == nil {
		t.Error("perfil high ausente deve gerar erro")
	}
}

// PE-H12: CRITIC cobra Arquivos: no medium e o limite no high (P2/P3).
func TestCriticEffortInstruction(t *testing.T) {
	med := CriticEffortInstruction(EffortMedium, 0)
	high := CriticEffortInstruction(EffortHigh, 5)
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
	for _, e := range []Effort{EffortMedium, EffortHigh} {
		s := MakerScopeInstruction(e)
		for _, want := range []string{" Escopo de escrita (MC_PLAN_EFFORT=" + string(e) + ")", "LER", "Arquivos:", "PLAN.md"} {
			if !strings.Contains(s, want) {
				t.Errorf("makerScopeInstruction(%s) deve conter %q: %q", e, want, s)
			}
		}
	}
}

// PE-H14: AUDITOR e GATEKEEPER conferem o git diff contra as listas Arquivos: (P2).
func TestAuditorAndGatekeeperScopeInstruction(t *testing.T) {
	for _, e := range []Effort{EffortMedium, EffortHigh} {
		for name, s := range map[string]string{
			"auditorScopeInstruction":    AuditorScopeInstruction(e),
			"gatekeeperScopeInstruction": GatekeeperScopeInstruction(e),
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
	if got := EffortBannerSuffix(EffortMedium, 0); got != " | Esforço: medium" {
		t.Errorf("medium = %q", got)
	}
	if got := EffortBannerSuffix(EffortHigh, 5); got != " | Esforço: high (máx. 5 arquivos/Task)" {
		t.Errorf("high = %q", got)
	}
}
