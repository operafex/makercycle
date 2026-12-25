package cycle

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// MR-T6-H1: Manual=true é persistido e relido.
func TestResumeStateManualRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "RESUME.env")
	want := ResumeState{Stage: 3, Demand: "docs/demands/2026-11-24-x.md", Stack: "Go", Attempt: 2, Manual: true}
	if err := WriteResumeState(p, want); err != nil {
		t.Fatal(err)
	}
	if c := testutil.ReadRepoFile(t, p); !strings.Contains(c, `MC_RESUME_MANUAL="true"`) {
		t.Fatalf("RESUME.env sem MC_RESUME_MANUAL=\"true\":\n%s", c)
	}
	got, err := LoadResumeState(p)
	if err != nil || got != want {
		t.Fatalf("loadResumeState = %+v, %v; want %+v", got, err, want)
	}
}

// MR-T6-H2: Manual=false grava "false"; uma gravação posterior não duplica a chave.
func TestResumeStateManualFalseOverwrites(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RESUME.env")
	_ = WriteResumeState(p, ResumeState{Stage: 2, Stack: "Go", Attempt: 1, Manual: true})
	if err := WriteResumeState(p, ResumeState{Stage: 4, Stack: "Go", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	c := testutil.ReadRepoFile(t, p)
	if strings.Count(c, "MC_RESUME_MANUAL=") != 1 || !strings.Contains(c, `MC_RESUME_MANUAL="false"`) {
		t.Fatalf("MC_RESUME_MANUAL duplicada ou não atualizada:\n%s", c)
	}
}

// MR-T6-E1: RESUME.env legado (sem MC_RESUME_MANUAL) carrega Manual=false.
func TestLoadResumeStateLegacyWithoutManual(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RESUME.env")
	testutil.WriteTestFile(t, p, "MC_RESUME_STAGE=\"3\"\nMC_RESUME_STACK=\"Go\"\nMC_RESUME_ATTEMPT=\"1\"\n")
	got, err := LoadResumeState(p)
	if err != nil || got.Manual {
		t.Fatalf("legado: %+v, %v; want Manual=false sem erro", got, err)
	}
}

// MR-T6-X1: valor inválido em MC_RESUME_MANUAL é rejeitado citando a chave.
func TestLoadResumeStateRejectsInvalidManual(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RESUME.env")
	testutil.WriteTestFile(t, p, "MC_RESUME_STAGE=\"3\"\nMC_RESUME_STACK=\"Go\"\nMC_RESUME_MANUAL=\"talvez\"\n")
	if _, err := LoadResumeState(p); err == nil || !strings.Contains(err.Error(), "MC_RESUME_MANUAL") {
		t.Fatalf("esperado erro citando MC_RESUME_MANUAL, veio %v", err)
	}
}
