package cycle

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Apoio do ciclo à comparação de alternativas (PRD 7, R2.1, R7.2). Ver TEST_CASES.md: CS-*
// ---------------------------------------------------------------------------

// CS-H1: Open cria e semeia o worktree sem trocar o diretório do processo; Patch traz só a entrega; Discard limpa.
func TestWorktreeOpenPatchDiscard(t *testing.T) {
	repo := cycletest.NewRepo(t)
	wtChdir(t, repo)
	testutil.WriteFiles(t, repo, map[string]string{"docs/comparisons/x/A/PLAN.md": "da A\n"})
	s, err := PlanWorktree(WorktreeConfig{Enabled: true, ApplyOnApprove: true, Dir: filepath.Join(t.TempDir(), "wts")}, repo, "", "docs", "r1")
	if err != nil {
		t.Fatal(err)
	}
	refs, err := s.Open([]string{"docs/references/spec.md"}, ".makercycle/state", "docs/comparisons")
	if err != nil || len(refs) != 1 || refs[0] != "docs/references/spec.md" {
		t.Fatalf("Open = %v, %v", refs, err)
	}
	if wd, _ := os.Getwd(); !cycletest.SameDir(t, wd, repo) {
		t.Errorf("Open mudou o diretório do processo para %s", wd)
	}
	if projectsetup.IsFile(filepath.Join(s.WorkDir, ".makercycle/state/PLAN.md")) || projectsetup.IsDir(filepath.Join(s.WorkDir, "docs/comparisons")) {
		t.Error("os caminhos excluídos não podem ser semeados")
	}
	if !projectsetup.IsFile(filepath.Join(s.WorkDir, "docs/references/spec.md")) || !projectsetup.IsDir(filepath.Join(s.WorkDir, ".makercycle/state")) {
		t.Error("referências e a pasta de estado devem existir no worktree")
	}
	if projectsetup.IsFile(filepath.Join(s.WorkDir, ".makercycle/config/secrets.env")) {
		t.Error("secrets.env nunca vai para o worktree")
	}
	testutil.WriteFiles(t, s.WorkDir, map[string]string{"app.txt": "v2\n", ".makercycle/state/PLAN.md": "x\n"})
	patch, err := s.Patch()
	if err != nil || !strings.Contains(string(patch), "+v2") || strings.Contains(string(patch), "PLAN.md") {
		t.Errorf("Patch = %s, %v", patch, err)
	}
	if err := s.Discard(); err != nil || cycletest.WorktreeCount(t, repo) != 1 {
		t.Errorf("Discard: %v, worktrees %d", err, cycletest.WorktreeCount(t, repo))
	}
	if testutil.ReadString(t, filepath.Join(repo, "app.txt")) != "v1\n" || testutil.ReadString(t, filepath.Join(repo, ".makercycle/state/PLAN.md")) != "plano da main\n" {
		t.Error("ApplyOnApprove e a cópia de estado não valem para o worktree de uma alternativa")
	}
}

// CS-E2: WorktreeConfig.Commit fixa a base; as alternativas saem do commit registrado mesmo que o HEAD ande na pausa.
func TestWorktreeOpenFromRecordedCommit(t *testing.T) {
	repo := cycletest.NewRepo(t)
	wtChdir(t, repo)
	base := cycletest.Git(t, repo, "rev-parse", "HEAD")
	testutil.WriteFiles(t, repo, map[string]string{"app.txt": "v2\n"})
	cycletest.Commit(t, repo)
	for commit, want := range map[string]string{base: "v1\n", "": "v2\n"} {
		s, err := PlanWorktree(WorktreeConfig{Enabled: true, Commit: commit, Dir: filepath.Join(t.TempDir(), "wts")}, repo, "", "docs", "r1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Open(nil); err != nil {
			t.Fatal(err)
		}
		if got := testutil.ReadString(t, filepath.Join(s.WorkDir, "app.txt")); got != want {
			t.Errorf("Commit %q: app.txt = %q; want %q", commit, got, want)
		}
		if patch, err := s.Patch(); err != nil || len(patch) != 0 {
			t.Errorf("Commit %q: sem entrega o patch é vazio: %s, %v", commit, patch, err)
		}
		if err := s.Discard(); err != nil {
			t.Fatal(err)
		}
	}
}

func compareReporter(t *testing.T, phase string, lines *bytes.Buffer) *progressReporter {
	t.Helper()
	return NewProgressReporter(ProgressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Lines: lines, RunID: "7", MaxAttempts: 3,
		Now: func() time.Time { return testutil.SetupT0 }, Compare: &CompareProgress{ID: "2026-12-28-cache", Alternative: "B", Index: 2, Total: 3, Phase: phase}})
}

// CS-H2: PROGRESS.json, as linhas do stderr e o -watch identificam a alternativa (critério 19).
func TestProgressIdentifiesAlternative(t *testing.T) {
	var lines bytes.Buffer
	p := compareReporter(t, "alternativas", &lines)
	p.StageStart("S3", 1)
	st, err := ReadProgress(p.cfg.Path)
	if err != nil || st.CompareID != "2026-12-28-cache" || st.Alternative != "B" || st.AlternativeIndex != 2 || st.AlternativesTotal != 3 || st.Phase != "alternativas" {
		t.Errorf("PROGRESS.json = %+v, %v", st, err)
	}
	if got := strings.TrimSpace(lines.String()); got != "[ALT 2/3 B] E3/5 MAKE iniciado..." {
		t.Errorf("linha = %q", got)
	}
	raw := testutil.ReadString(t, p.cfg.Path)
	for _, k := range []string{`"compare_id"`, `"alternative"`, `"alternative_index"`, `"alternatives_total"`, `"phase"`} {
		if !strings.Contains(raw, k) {
			t.Errorf("PROGRESS.json sem %s", k)
		}
	}
	panel := RenderWatchPanel(st, testutil.SetupT0)
	if !strings.Contains(panel, "2026-12-28-cache") || !strings.Contains(panel, "2/3") || !strings.Contains(panel, "alternativas") {
		t.Errorf("painel:\n%s", panel)
	}
	st.CompareID = ""
	if strings.Contains(RenderWatchPanel(st, testutil.SetupT0), "2/3") {
		t.Error("fora de uma comparação o painel não muda")
	}
}

// CS-E1: o fim de uma alternativa não encerra o -watch; a pausa por cota e o ciclo final encerram.
func TestProgressFinishDuringComparison(t *testing.T) {
	for _, c := range []struct{ phase, status, want string }{
		{"alternativas", ProgressDone, ProgressRunning},
		{"alternativas", ProgressError, ProgressRunning},
		{"alternativas", ProgressPaused, ProgressPaused},
		{"final", ProgressDone, ProgressDone},
		{"final", ProgressError, ProgressError},
	} {
		p := compareReporter(t, c.phase, &bytes.Buffer{})
		p.Finish(c.status, "X")
		if st, err := ReadProgress(p.cfg.Path); err != nil || st.Status != c.want || st.Outcome != "X" {
			t.Errorf("%s/%s = %q, %v; want %q", c.phase, c.status, st.Status, err, c.want)
		}
	}
}

// CS-H3: SetPhase troca a fase e emite a linha pedida.
func TestProgressSetPhase(t *testing.T) {
	var lines bytes.Buffer
	p := compareReporter(t, "alternativas", &lines)
	p.SetPhase("comparacao", "[COMPARAR] matriz pronta | recomendação: B")
	st, err := ReadProgress(p.cfg.Path)
	if err != nil || st.Phase != "comparacao" || st.Status != ProgressRunning || strings.TrimSpace(lines.String()) != "[COMPARAR] matriz pronta | recomendação: B" {
		t.Errorf("= %+v, %v, %q", st, err, lines.String())
	}
	var none *progressReporter
	none.SetPhase("final", "x") // nil é no-op, como os demais métodos
}

// CS-H4: 8 é "sem vencedor" no desfecho do progresso (R7.4).
func TestProgressExitNoWinner(t *testing.T) {
	if status, outcome := ProgressExitOutcome(8); status != ProgressError || outcome != "NO_WINNER" {
		t.Errorf("= %s, %s", status, outcome)
	}
}

// CS-H5: uma demanda gravada pela comparação entra no INDEX.md como as demais.
func TestAppendDemandIndex(t *testing.T) {
	dir := t.TempDir()
	AppendDemandIndex(dir, "Go", "cache | x (alternativa B)", "2026-12-28-cache--alt-B.md")
	idx := testutil.ReadString(t, filepath.Join(dir, "INDEX.md"))
	if !strings.Contains(idx, "| Data | Stack | Demanda | Arquivo | Status |") || !strings.Contains(idx, "(2026-12-28-cache--alt-B.md) | `IN_PROGRESS` |") || strings.Contains(idx, "cache | x") {
		t.Errorf("INDEX.md:\n%s", idx)
	}
	UpdateDemandStatus(filepath.Join(dir, "2026-12-28-cache--alt-B.md"), "APPROVED", 1, core.TokenStats{})
	if idx = testutil.ReadString(t, filepath.Join(dir, "INDEX.md")); !strings.Contains(idx, "`APPROVED`") {
		t.Errorf("status não atualizado:\n%s", idx)
	}
}

// CS-H6: o -refine oferece a seção opcional de alternativas, sem torná-la obrigatória.
func TestRefineSpecPromptOffersAlternatives(t *testing.T) {
	p := buildRefineSpecPrompt("cache", "", false, nil)
	if !strings.Contains(p, "## Alternativas") || !strings.Contains(p, "### A:") || !strings.Contains(strings.ToLower(p), "opcional") {
		t.Errorf("prompt sem a seção opcional:\n%s", p)
	}
	for _, s := range refineRequiredSections {
		if s == "## Alternativas" {
			t.Error("a seção não pode ser obrigatória")
		}
	}
}
