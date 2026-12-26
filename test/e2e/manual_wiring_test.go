package e2e

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Modo -manual — checkpoint (RESUME.env), fiação no main, READMEs e E2E
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: MR-T6..MR-T9)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — ResumeState.Manual (MC_RESUME_MANUAL)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 7 — fiação em makercycle.go / init_run.go
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 8 — READMEs (EN / PT-BR)
// ---------------------------------------------------------------------------

// MR-T8-H1: seção do modo manual com -task e -resume, teclas, ABORTED e código 6.
func TestReadmesDocumentManualMode(t *testing.T) {
	heads := map[string][2]string{
		"README.md":       {"### Manual review mode (`-manual`)", "### 4. Try different model combinations"},
		"README.pt-BR.md": {"### Modo de revisão manual (`-manual`)", "### 4. Testar combinações de modelos"},
	}
	for file, h := range heads {
		t.Run(file, func(t *testing.T) {
			c := testutil.ReadDocs(t, file)
			start, next := strings.Index(c, h[0]), strings.Index(c, h[1])
			if start < 0 || next < 0 || start > next {
				t.Fatalf("%s: a seção %q deve existir antes de %q", file, h[0], h[1])
			}
			sec := c[start:next]
			for _, want := range []string{
				`makercycle -task "`, "-manual", "makercycle -resume -manual",
				"[Enter]", "[c]", "[r]", "[s]", "[q]", "ABORTED", "RESUME.env",
			} {
				if !strings.Contains(sec, want) {
					t.Errorf("%s: seção -manual sem %q", file, want)
				}
			}
			if !strings.Contains(c, "| `6` |") {
				t.Errorf("%s: tabela de códigos de saída sem a linha do código `6`", file)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Task 9 — E2E: o binário aceita -manual em qualquer posição
// ---------------------------------------------------------------------------

// MR-T9-H1: -version -manual não é recusado pelo parser.
func TestE2EManualFlagAcceptedWithVersion(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", "-version", "-manual")
	if r.Code != 0 || strings.TrimSpace(r.Out) != "makercycle v0.1.0" {
		t.Fatalf("-version -manual: código %d\n%s", r.Code, r.Out)
	}
}

// MR-T9-H2: -manual depois do valor de -task e junto de -resume não gera "flag provided but not defined".
func TestE2EManualFlagAcceptedAfterTaskAndResume(t *testing.T) {
	parallelE2E(t)
	bin := buildE2EBinary(t)
	for _, args := range [][]string{
		{"-task", "fazer x", "-manual"},
		{"-task", "-manual", "fazer x"},
		{"-resume", "-manual"},
	} {
		r := runE2E(t, bin, t.TempDir(), t.TempDir(), "", args...)
		if strings.Contains(r.Out, "flag provided but not defined") || r.Code == 2 {
			t.Errorf("%q recusado pelo parser (código %d):\n%s", args, r.Code, r.Out)
		}
	}
}
