package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/telemetry"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Isolamento via Git worktree — configuração, ciclo de vida, entrega e RESUME.env
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: WT1-*, WT2-*, WT3-*, WT4-*)
// ---------------------------------------------------------------------------

const wtDemand = "docs/demands/2026-01-01-x.md"

func wtGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v em %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// wtIsolateGit ignora a configuração global/sistema do git de quem roda os testes.
func wtIsolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git ausente no PATH")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// wtRepo cria um repositório com um commit. docs/, state/, telemetry/ e secrets.env são ignorados
// pelo git, como num projeto provisionado pelo -init.
func wtRepo(t *testing.T) string {
	t.Helper()
	wtIsolateGit(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	testutil.WriteFiles(t, repo, map[string]string{
		".gitignore":                     "docs/\nnode_modules/\n.makercycle/state/\n.makercycle/telemetry/\n.makercycle/config/secrets.env\n",
		"app.txt":                        "v1\n",
		"old.txt":                        "remover\n",
		".makercycle/agents/03_MAKER.md": "maker\n",
		".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\n",
	})
	wtGit(t, repo, "init", "-q")
	wtCommit(t, repo)
	testutil.WriteFiles(t, repo, map[string]string{
		"docs/PROJECT_CONTEXT.md":            "contexto\n",
		"docs/references/spec.md":            "spec\n",
		"docs/logs/antigo.log":               "log antigo\n",
		wtDemand:                             "# Demanda: x\n\n- **Status:** `IN_PROGRESS`\n",
		"docs/demands/INDEX.md":              indexHeader + indexRow("2026-01-01-x.md", "IN_PROGRESS"),
		".makercycle/config/secrets.env":     "ANTHROPIC_API_KEY=sk-segredo\n",
		".makercycle/state/PLAN.md":          "plano da main\n",
		".makercycle/state/RESUME.env":       "MC_RESUME_STAGE=\"3\"\n",
		".makercycle/state/PROGRESS.json":    "{}\n",
		".makercycle/telemetry/TELEMETRY.md": "telemetria\n",
	})
	return repo
}

func wtCommit(t *testing.T, dir string) {
	t.Helper()
	wtGit(t, dir, "add", "-A")
	wtGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "c")
}

// wtChdir entra em dir e devolve o processo ao diretório e ao PWD originais ao fim do teste.
func wtChdir(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PWD", dir)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

// wtEntered planeja e entra num worktree novo de repo (cwd = repo).
func wtEntered(t *testing.T, repo string, cfg cycle.WorktreeConfig) *cycle.WorktreeSession {
	t.Helper()
	wtChdir(t, repo)
	cfg.Enabled = true
	if cfg.Dir == "" {
		cfg.Dir = t.TempDir()
	}
	s, err := cycle.PlanWorktree(cfg, repo, t.TempDir(), "docs", "42")
	if err != nil {
		t.Fatalf("planWorktree: %v", err)
	}
	if _, err := s.Enter(wtDemand, nil); err != nil {
		t.Fatalf("Enter: %v", err)
	}
	return s
}

func wtCount(t *testing.T, repo string) int {
	t.Helper()
	return strings.Count(wtGit(t, repo, "worktree", "list", "--porcelain"), "worktree ")
}

func wtSameDir(t *testing.T, a, b string) bool {
	t.Helper()
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

// wtEditCode simula o MAKER: altera, cria e remove arquivos de código no diretório atual.
func wtEditCode(t *testing.T) {
	t.Helper()
	testutil.WriteFiles(t, ".", map[string]string{"app.txt": "v2\n", "pkg/novo.txt": "novo\n", "logo.bin": "\x00\x01\xff"})
	if err := os.Remove("old.txt"); err != nil {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// Task 1 — resolveWorktreeConfig
// ---------------------------------------------------------------------------

// WT1-H1/H2/E1: padrões, ambiente e precedência da flag.
func TestResolveWorktreeConfig(t *testing.T) {
	cases := []struct {
		name          string
		flagSet, flag bool
		dir           string
		env           map[string]string
		want          cycle.WorktreeConfig
	}{
		{"padrão desligado", false, false, "", nil, cycle.WorktreeConfig{}},
		{"flag liga", true, true, "", nil, cycle.WorktreeConfig{Enabled: true}},
		{"ambiente liga tudo", false, false, "", map[string]string{"MC_ISOLATE_WORKTREE": "true", "MC_WORKTREE_KEEP_ON_FAILURE": "1", "MC_WORKTREE_APPLY_ON_APPROVE": " ON "},
			cycle.WorktreeConfig{Enabled: true, KeepOnFailure: true, ApplyOnApprove: true}},
		{"flag false vence o ambiente", true, false, "", map[string]string{"MC_ISOLATE_WORKTREE": "true"}, cycle.WorktreeConfig{}},
		{"valores falsos", false, false, "", map[string]string{"MC_ISOLATE_WORKTREE": "off", "MC_WORKTREE_KEEP_ON_FAILURE": "no", "MC_WORKTREE_APPLY_ON_APPROVE": "0"}, cycle.WorktreeConfig{}},
		{"diretório com a flag", true, true, " /tmp/wt ", nil, cycle.WorktreeConfig{Enabled: true, Dir: "/tmp/wt"}},
		{"diretório com o ambiente", false, false, "/tmp/wt", map[string]string{"MC_ISOLATE_WORKTREE": "yes"}, cycle.WorktreeConfig{Enabled: true, Dir: "/tmp/wt"}},
	}
	for _, c := range cases {
		got, err := cycle.ResolveWorktreeConfig(c.flagSet, c.flag, c.dir, false, envMap(c.env))
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

// WT1-X1/X2/X3: valor inválido cita a chave; -worktree-dir exige isolamento e não combina com -resume.
func TestResolveWorktreeConfigErrors(t *testing.T) {
	for _, key := range []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_KEEP_ON_FAILURE", "MC_WORKTREE_APPLY_ON_APPROVE"} {
		if _, err := cycle.ResolveWorktreeConfig(false, false, "", false, envMap(map[string]string{key: "talvez"})); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s inválido: erro = %v; deve citar a chave", key, err)
		}
	}
	if _, err := cycle.ResolveWorktreeConfig(false, false, "/tmp/wt", false, envMap(nil)); err == nil || !strings.Contains(err.Error(), "-worktree-dir") {
		t.Errorf("-worktree-dir sem isolamento: %v", err)
	}
	if _, err := cycle.ResolveWorktreeConfig(true, true, "/tmp/wt", true, envMap(nil)); err == nil || !strings.Contains(err.Error(), "-resume") {
		t.Errorf("-worktree-dir com -resume: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Task 2 — planWorktree / Enter
// ---------------------------------------------------------------------------

// WT2-H1: o plano só valida: calcula o caminho e não cria nada.
func TestPlanWorktreePathsWithoutSideEffects(t *testing.T) {
	repo, home := wtRepo(t), t.TempDir()
	s, err := cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true}, repo, home, "docs", "42")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".makercycle", "worktrees", knowledge.SanitizeRepoName(filepath.Base(repo))+"-42"); s.Path != want {
		t.Errorf("Path padrão = %q; want %q", s.Path, want)
	}
	if projectsetup.IsDir(filepath.Join(home, ".makercycle")) || wtCount(t, repo) != 1 {
		t.Error("planWorktree não pode criar pastas nem worktrees")
	}
	s, err = cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true, Dir: "~/wts"}, repo, home, "docs", "42")
	if err != nil || filepath.Dir(s.Path) != filepath.Join(home, "wts") {
		t.Errorf("~ não expandido: %+v, %v", s, err)
	}
}

// WT2-X1..X4: fora de um repositório, sem commits, pasta dentro do repositório (inclusive via symlink) e docs fora da raiz.
func TestPlanWorktreeRejectsInvalidSetups(t *testing.T) {
	repo, home := wtRepo(t), t.TempDir()
	cfg := cycle.WorktreeConfig{Enabled: true}
	if _, err := cycle.PlanWorktree(cfg, t.TempDir(), home, "docs", "1"); err == nil {
		t.Error("fora de um repositório git deve falhar")
	}
	empty := t.TempDir()
	wtGit(t, empty, "init", "-q")
	if _, err := cycle.PlanWorktree(cfg, empty, home, "docs", "1"); err == nil || !strings.Contains(err.Error(), "commit") {
		t.Errorf("repositório sem commits: %v; deve citar a falta de commit", err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Skip("symlink indisponível")
	}
	for _, dir := range []string{repo, filepath.Join(repo, "wt"), filepath.Join(link, "a", "b")} {
		if _, err := cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true, Dir: dir}, repo, home, "docs", "1"); err == nil || !strings.Contains(err.Error(), "fora do repositório") {
			t.Errorf("-worktree-dir %s: %v; deve exigir pasta fora do repositório", dir, err)
		}
	}
	if _, err := cycle.PlanWorktree(cfg, repo, home, "../docs", "1"); err == nil {
		t.Error("docs fora do repositório deve falhar")
	}
}

// WT2-H2: Enter cria o worktree destacado no HEAD, troca o diretório e semeia só o necessário.
func TestWorktreeEnterSeedsAndIsolates(t *testing.T) {
	repo := wtRepo(t)
	testutil.WriteFiles(t, repo, map[string]string{
		"app.txt":                        "edição não commitada\n",
		".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\nMC_DATABASE=\"Nenhum\"\n",
	})
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	cwd, _ := os.Getwd()
	if !wtSameDir(t, cwd, s.WorkDir) || os.Getenv("PWD") != s.WorkDir {
		t.Errorf("cwd = %q, PWD = %q; want %q", cwd, os.Getenv("PWD"), s.WorkDir)
	}
	if got, want := wtGit(t, ".", "rev-parse", "HEAD"), wtGit(t, repo, "rev-parse", "HEAD"); got != want {
		t.Errorf("HEAD do worktree = %s; want %s", got, want)
	}
	if got := wtGit(t, ".", "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Errorf("worktree deve ficar em detached HEAD (sem branch nova), veio %q", got)
	}
	if got := testutil.ReadString(t, "app.txt"); got != "v1\n" {
		t.Errorf("app.txt = %q; o código parte do HEAD, não do workspace sujo", got)
	}
	for path, want := range map[string]string{
		"docs/PROJECT_CONTEXT.md": "contexto\n", "docs/references/spec.md": "spec\n",
		".makercycle/state/PLAN.md":      "plano da main\n",
		".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\nMC_DATABASE=\"Nenhum\"\n",
	} {
		if got := testutil.ReadString(t, path); got != want {
			t.Errorf("%s = %q; want %q", path, got, want)
		}
	}
	for _, p := range []string{".makercycle/config/secrets.env", ".makercycle/state/RESUME.env", ".makercycle/state/PROGRESS.json",
		".makercycle/telemetry/TELEMETRY.md", "docs/logs/antigo.log"} {
		if projectsetup.IsFile(p) {
			t.Errorf("%s não deve ser copiado para o worktree", p)
		}
	}
	if s.BaseTree == "" {
		t.Error("BaseTree deve registrar o ponto de partida")
	}
}

// WT2-E1: referências fora de docs/ continuam legíveis pelo PLANNER dentro do worktree.
func TestWorktreeEnterKeepsReferencesReadable(t *testing.T) {
	repo := wtRepo(t)
	outside := filepath.Join(t.TempDir(), "externa.md")
	testutil.WriteTestFile(t, outside, "externa\n")
	testutil.WriteTestFile(t, filepath.Join(filepath.Dir(repo), "vizinha.md"), "vizinha\n")
	testutil.WriteTestFile(t, filepath.Join(repo, "notas", "ref.md"), "nota\n")
	wtChdir(t, repo)
	s, err := cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true, Dir: t.TempDir()}, repo, "", "docs", "42")
	if err != nil {
		t.Fatal(err)
	}
	refs, err := s.Enter("", []string{"docs/references/spec.md", "notas/ref.md", "../vizinha.md", outside})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 4 || refs[0] != "docs/references/spec.md" || refs[1] != "notas/ref.md" || refs[3] != filepath.ToSlash(outside) {
		t.Fatalf("refs = %q", refs)
	}
	for i, want := range []string{"spec\n", "nota\n", "vizinha\n", "externa\n"} {
		if got := testutil.ReadString(t, refs[i]); got != want {
			t.Errorf("%s = %q; want %q", refs[i], got, want)
		}
	}
}

// WT2-E2: rodar numa subpasta do repositório mantém a subpasta dentro do worktree e na entrega.
func TestWorktreeFromSubdirectory(t *testing.T) {
	repo := wtRepo(t)
	sub := filepath.Join(repo, "servico")
	testutil.WriteFiles(t, sub, map[string]string{"main.txt": "a\n"})
	wtCommit(t, repo)
	testutil.WriteFiles(t, sub, map[string]string{".makercycle/state/PLAN.md": "p\n"})
	wtChdir(t, sub)
	s, err := cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true, ApplyOnApprove: true, Dir: t.TempDir()}, sub, "", "docs", "42")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("", nil); err != nil {
		t.Fatal(err)
	}
	if s.WorkDir != filepath.Join(s.Path, "servico") {
		t.Fatalf("WorkDir = %q", s.WorkDir)
	}
	testutil.WriteFiles(t, ".", map[string]string{"main.txt": "b\n", ".makercycle/state/DECISION.md": "ok\n"})
	s.SetOutcome(cycle.WorktreeApproved)
	s.Close(io.Discard)
	if got := testutil.ReadString(t, filepath.Join(sub, "main.txt")); got != "b\n" {
		t.Errorf("servico/main.txt = %q; o patch deve ser aplicado a partir da raiz do repositório", got)
	}
}

// WT2-X5: falha ao entrar não deixa worktree órfão nem troca o diretório.
func TestWorktreeEnterFailureCleansUp(t *testing.T) {
	repo := wtRepo(t)
	wtChdir(t, repo)
	s, err := cycle.PlanWorktree(cycle.WorktreeConfig{Enabled: true, Dir: t.TempDir()}, repo, "", "docs", "42")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enter("", []string{"notas/inexistente.md"}); err == nil {
		t.Fatal("referência ausente deve falhar")
	}
	cwd, _ := os.Getwd()
	if wtCount(t, repo) != 1 || projectsetup.IsDir(s.Path) || !wtSameDir(t, cwd, repo) {
		t.Errorf("worktree órfão ou cwd trocado: cwd=%s\n%s", cwd, wtGit(t, repo, "worktree", "list"))
	}
}

// ---------------------------------------------------------------------------
// Task 3 — Close: preservação, entrega e limpeza
// ---------------------------------------------------------------------------

// WT3-H1: reprovado com KEEP_ON_FAILURE=false: main intacta, artefatos preservados, worktree removido e trabalho salvo em patch.
func TestWorktreeCloseFailedRemovesAndPreservesArtifacts(t *testing.T) {
	repo := wtRepo(t)
	before := wtGit(t, repo, "status", "--porcelain")
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	wtEditCode(t)
	testutil.WriteFiles(t, ".", map[string]string{
		".makercycle/state/PLAN.md":     "plano novo\n",
		".makercycle/state/DECISION.md": "DECISION: ESCALATE_PLANNER\n",
		wtDemand:                        "# Demanda: x\n\n- **Status:** `ESCALATE_PLANNER`\n\nplano anexado\n",
	})
	// Outra execução registrou uma linha no INDEX da main enquanto esta rodava.
	index := filepath.Join(repo, "docs", "demands", "INDEX.md")
	testutil.WriteTestFile(t, index, testutil.ReadString(t, index)+indexRow("outra.md", "IN_PROGRESS"))

	var out bytes.Buffer
	s.Close(&out)

	cwd, _ := os.Getwd()
	if !wtSameDir(t, cwd, repo) || os.Getenv("PWD") != repo {
		t.Errorf("Close deve voltar para a main: cwd=%q PWD=%q", cwd, os.Getenv("PWD"))
	}
	if wtCount(t, repo) != 1 || projectsetup.IsDir(s.Path) {
		t.Errorf("worktree deveria ter sido removido:\n%s", wtGit(t, repo, "worktree", "list"))
	}
	if got := wtGit(t, repo, "status", "--porcelain"); got != before {
		t.Errorf("a main recebeu edições: %q; antes %q", got, before)
	}
	for path, want := range map[string]string{
		".makercycle/state/PLAN.md":     "plano novo\n",
		".makercycle/state/DECISION.md": "DECISION: ESCALATE_PLANNER\n",
		wtDemand:                        "# Demanda: x\n\n- **Status:** `ESCALATE_PLANNER`\n\nplano anexado\n",
	} {
		if got := testutil.ReadString(t, filepath.Join(repo, path)); got != want {
			t.Errorf("%s = %q; want %q", path, got, want)
		}
	}
	gotIndex := testutil.ReadString(t, index)
	if !strings.Contains(gotIndex, indexRow("2026-01-01-x.md", "ESCALATE_PLANNER")) || !strings.Contains(gotIndex, indexRow("outra.md", "IN_PROGRESS")) {
		t.Errorf("INDEX deve atualizar só a linha da demanda e manter as demais:\n%s", gotIndex)
	}
	patch := filepath.Join(repo, cycle.WorktreePatchPath)
	wtGit(t, repo, "apply", "--check", patch)
	if !strings.Contains(out.String(), cycle.WorktreePatchPath) {
		t.Errorf("a saída deve citar o patch salvo:\n%s", out.String())
	}
}

// WT3-H2: KEEP_ON_FAILURE=true mantém o worktree e informa o caminho.
func TestWorktreeCloseFailedKeeps(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{KeepOnFailure: true})
	wtEditCode(t)
	var out bytes.Buffer
	s.Close(&out)
	if wtCount(t, repo) != 2 || testutil.ReadString(t, filepath.Join(s.Path, "app.txt")) != "v2\n" {
		t.Error("worktree deveria ser mantido com o código")
	}
	if !strings.Contains(out.String(), s.Path) {
		t.Errorf("a saída deve citar o caminho:\n%s", out.String())
	}
}

// WT3-H3: aprovado + APPLY_ON_APPROVE aplica alterações, arquivos novos, binários, remoções e commits do agente.
func TestWorktreeCloseApprovedApplies(t *testing.T) {
	repo := wtRepo(t)
	testutil.WriteFiles(t, repo, map[string]string{".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\nLOCAL=\"1\"\n", "local.txt": "meu\n"})
	head := wtGit(t, repo, "rev-parse", "HEAD")
	s := wtEntered(t, repo, cycle.WorktreeConfig{ApplyOnApprove: true})
	wtEditCode(t)
	wtCommit(t, ".") // um agente pode commitar dentro do worktree
	testutil.WriteFiles(t, ".", map[string]string{"depois.txt": "pós-commit\n"})
	s.SetOutcome(cycle.WorktreeApproved)
	var out bytes.Buffer
	s.Close(&out)

	for path, want := range map[string]string{"app.txt": "v2\n", "pkg/novo.txt": "novo\n", "logo.bin": "\x00\x01\xff", "depois.txt": "pós-commit\n",
		"local.txt": "meu\n", ".makercycle/config/project.env": "MC_STACK_NAME=\"Go\"\nLOCAL=\"1\"\n"} {
		if got := testutil.ReadString(t, filepath.Join(repo, path)); got != want {
			t.Errorf("%s = %q; want %q\n%s", path, got, want, out.String())
		}
	}
	if projectsetup.IsFile(filepath.Join(repo, "old.txt")) {
		t.Error("a remoção de old.txt deveria ter sido aplicada")
	}
	if got := wtGit(t, repo, "rev-parse", "HEAD"); got != head {
		t.Error("a entrega não pode criar commits na main")
	}
	if wtGit(t, repo, "diff", "--cached", "--name-only") != "" {
		t.Error("a entrega não pode mexer no índice da main")
	}
	if wtCount(t, repo) != 1 || projectsetup.IsFile(filepath.Join(repo, cycle.WorktreePatchPath)) {
		t.Error("após aplicar, o worktree é removido e nenhum patch fica pendente")
	}
}

// WT3-H4: aprovado sem APPLY_ON_APPROVE: nada é aplicado e o worktree fica disponível para revisão.
func TestWorktreeCloseApprovedWithoutApplyKeeps(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	wtEditCode(t)
	s.SetOutcome(cycle.WorktreeApproved)
	var out bytes.Buffer
	s.Close(&out)
	if testutil.ReadString(t, filepath.Join(repo, "app.txt")) != "v1\n" || wtCount(t, repo) != 2 {
		t.Error("sem APPLY_ON_APPROVE a main fica intacta e o worktree é mantido")
	}
	if !strings.Contains(out.String(), s.Path) || !strings.Contains(out.String(), "git -C") || !strings.Contains(out.String(), cycle.WorktreePatchPath) {
		t.Errorf("a saída deve ensinar a aplicar o patch:\n%s", out.String())
	}
	wtGit(t, repo, "apply", "--check", filepath.Join(repo, cycle.WorktreePatchPath))
}

// WT3-X1: conflito com edição local: nada é aplicado pela metade, a edição sobrevive e o worktree é mantido.
func TestWorktreeCloseApplyConflictKeepsEverything(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{ApplyOnApprove: true})
	wtEditCode(t)
	testutil.WriteTestFile(t, filepath.Join(repo, "app.txt"), "edição humana\n")
	s.SetOutcome(cycle.WorktreeApproved)
	var out bytes.Buffer
	s.Close(&out)
	if got := testutil.ReadString(t, filepath.Join(repo, "app.txt")); got != "edição humana\n" {
		t.Errorf("app.txt = %q; a edição local não pode ser perdida", got)
	}
	if projectsetup.IsFile(filepath.Join(repo, "pkg", "novo.txt")) || !projectsetup.IsFile(filepath.Join(repo, "old.txt")) {
		t.Error("a aplicação deve ser atômica")
	}
	if wtCount(t, repo) != 2 || !projectsetup.IsFile(filepath.Join(repo, cycle.WorktreePatchPath)) || !strings.Contains(out.String(), "[AVISO]") {
		t.Errorf("conflito deve manter worktree e patch, com [AVISO]:\n%s", out.String())
	}
}

// WT3-E1: sem mudança de código, o worktree aprovado é removido (artefatos de execução não contam como entrega).
func TestWorktreeCloseApprovedWithoutChangesRemoves(t *testing.T) {
	repo := wtRepo(t)
	// Neste projeto docs/ e state/ são versionados: ainda assim não entram no patch.
	testutil.WriteTestFile(t, filepath.Join(repo, ".gitignore"), ".makercycle/config/secrets.env\n")
	wtCommit(t, repo)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/state/DECISION.md": "ok\n", wtDemand: "- **Status:** `APPROVED`\n", ".makercycle/telemetry/x.csv": "x\n"})
	s.SetOutcome(cycle.WorktreeApproved)
	s.Close(io.Discard)
	if wtCount(t, repo) != 1 || projectsetup.IsFile(filepath.Join(repo, cycle.WorktreePatchPath)) {
		t.Error("sem mudanças de código o worktree é removido e não há patch")
	}
}

// WT3-X2: se os artefatos não puderem ser preservados, o worktree não é apagado.
func TestWorktreeCloseKeepsWhenSyncFails(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/state/DECISION.md": "x\n"})
	if err := os.MkdirAll(filepath.Join(repo, ".makercycle", "state", "DECISION.md", "bloqueio"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s.Close(&out)
	if wtCount(t, repo) != 2 || !strings.Contains(out.String(), "[AVISO]") || !strings.Contains(out.String(), s.Path) {
		t.Errorf("falha na cópia deve manter o worktree e avisar:\n%s", out.String())
	}
}

// WT3-E2: Close é idempotente (finish pode ser chamado de novo pelo tratamento de sinal).
func TestWorktreeCloseTwice(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	s.Close(io.Discard)
	var out bytes.Buffer
	s.Close(&out)
	if out.Len() != 0 {
		t.Errorf("segundo Close deve ser no-op: %q", out.String())
	}
}

// WT3-H5: telemetria e log vão direto para o repositório principal durante a execução.
func TestWorktreeTelemetryAndLogGoToMain(t *testing.T) {
	repo := wtRepo(t)
	wtChdir(t, repo)
	closeGlobalRunLog(t)
	runlog.StartRunLog("docs", "x")
	if runlog.Current == nil {
		t.Fatal("log não iniciado")
	}
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	oldPath := telemetry.ResolvePath
	telemetry.ResolvePath = s.MainPath
	t.Cleanup(func() { telemetry.ResolvePath = oldPath })
	telemetry.RecordEvent("42", "S1", "PLANNER", "m", 1, core.TokenStats{}, 1)
	telemetry.RecordRun("42", "Go", wtDemand, 3, 1, core.TokenStats{}, "APPROVED", "ok")
	for _, name := range []string{"runs.csv", "events.csv"} {
		if rows := testutil.ReadCSV(t, filepath.Join(repo, ".makercycle", "telemetry", name)); len(rows) != 2 || rows[1][0] != "42" {
			t.Errorf("%s na main = %v", name, rows)
		}
		if projectsetup.IsFile(filepath.Join(".makercycle", "telemetry", name)) {
			t.Errorf("%s não deve ser gravado no worktree", name)
		}
	}
	if !strings.Contains(testutil.ReadString(t, filepath.Join(repo, ".makercycle", "telemetry", "TELEMETRY.md")), "42") {
		t.Error("TELEMETRY.md da main não foi regenerado")
	}
	if !filepath.IsAbs(runlog.Current.Path) || !projectsetup.IsFile(runlog.Current.Path) || !knowledge.IsPathInside(runlog.Current.Path, repo) {
		t.Errorf("runLog.Path = %q; deve apontar para o log na main de qualquer diretório", runlog.Current.Path)
	}
}

// ---------------------------------------------------------------------------
// Task 4 — pausa e retomada
// ---------------------------------------------------------------------------

// WT4-H1: os campos do worktree fazem ida e volta no RESUME.env e uma pausa sem isolamento os limpa.
func TestResumeStateWorktreeRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RESUME.env")
	want := cycle.ResumeState{Stage: 3, Demand: wtDemand, Stack: "Go", Attempt: 2, Worktree: "/tmp/w t/x-42", WorktreeBase: "abc123"}
	if err := cycle.WriteResumeState(p, want); err != nil {
		t.Fatal(err)
	}
	if c := testutil.ReadString(t, p); !strings.Contains(c, `MC_RESUME_WORKTREE="/tmp/w t/x-42"`) || !strings.Contains(c, `MC_RESUME_WORKTREE_BASE="abc123"`) {
		t.Fatalf("RESUME.env:\n%s", c)
	}
	if got, err := cycle.LoadResumeState(p); err != nil || got != want {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
	if err := cycle.WriteResumeState(p, cycle.ResumeState{Stage: 1, Stack: "Go", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if got, err := cycle.LoadResumeState(p); err != nil || got.Worktree != "" || got.WorktreeBase != "" {
		t.Fatalf("pausa sem isolamento manteve o worktree antigo: %+v, %v", got, err)
	}
	if err := cycle.WriteResumeState(p, cycle.ResumeState{Stage: 1, Stack: "Go", Attempt: 1, Worktree: "a\"b"}); err == nil {
		t.Error("aspas no caminho do worktree devem ser rejeitadas")
	}
}

// WT4-H2: o relatório de cota não sugere -stage/-demand numa execução isolada (rodaria fora do worktree).
func TestQuotaReportOmitsStageCommandWhenIsolated(t *testing.T) {
	r := cycle.QuotaInterruptionReport(cycle.ResumeState{Stage: 3, Demand: wtDemand, Attempt: 1, Worktree: "/tmp/x-42"}, "ETAPA 3", "1h")
	if !strings.Contains(r, "./makercycle -resume") || strings.Contains(r, "-stage 3") || !strings.Contains(r, "/tmp/x-42") {
		t.Errorf("relatório:\n%s", r)
	}
}

// WT4-H3: pausa mantém o worktree; attach reaproveita o código e a base; a aprovação entrega tudo.
func TestWorktreePauseAttachAndApprove(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	wtEditCode(t)
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/state/PLAN.md": "plano pausado\n"})
	st := s.WithResume(cycle.ResumeState{Stage: 3, Demand: wtDemand, Stack: "Go", Attempt: 1})
	if st.Worktree != s.Path || st.WorktreeBase != s.BaseTree || st.Stage != 3 {
		t.Fatalf("WithResume = %+v", st)
	}
	if err := cycle.WriteResumeState(s.MainPath(cycle.ResumeEnvPath), st); err != nil {
		t.Fatal(err)
	}
	s.SetOutcome(cycle.WorktreePaused)
	s.Close(io.Discard)
	if wtCount(t, repo) != 2 {
		t.Fatal("a pausa deve manter o worktree")
	}
	if got := testutil.ReadString(t, filepath.Join(repo, ".makercycle/state/PLAN.md")); got != "plano pausado\n" {
		t.Errorf("PLAN.md na main = %q", got)
	}

	// Mapa regenerado pelo orquestrador na main antes de reentrar.
	testutil.WriteTestFile(t, filepath.Join(repo, knowledge.ImpactReportPath), "mapa novo\n")
	loaded, err := cycle.LoadResumeState(filepath.Join(repo, cycle.ResumeEnvPath))
	if err != nil {
		t.Fatal(err)
	}
	r, err := cycle.AttachWorktree(cycle.WorktreeConfig{Enabled: true, ApplyOnApprove: true}, repo, "docs", loaded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Enter(wtDemand, nil); err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadString(t, "app.txt"); got != "v2\n" {
		t.Errorf("app.txt = %q; a retomada deve reaproveitar o código", got)
	}
	if got := testutil.ReadString(t, knowledge.ImpactReportPath); got != "mapa novo\n" {
		t.Errorf("IMPACT.md = %q; os mapas do orquestrador vêm da main", got)
	}
	r.SetOutcome(cycle.WorktreeApproved)
	r.Close(io.Discard)
	if testutil.ReadString(t, filepath.Join(repo, "app.txt")) != "v2\n" || wtCount(t, repo) != 1 {
		t.Error("a aprovação após a retomada deve entregar o código e remover o worktree")
	}
	if projectsetup.IsFile(filepath.Join(repo, cycle.ResumeEnvPath)) {
		t.Error("RESUME.env que apontava para o worktree removido deve ser apagado")
	}
}

// WT4-E1: remover um worktree não apaga o RESUME.env de outra execução pausada.
func TestWorktreeCloseKeepsForeignResume(t *testing.T) {
	repo := wtRepo(t)
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	s.Close(io.Discard)
	if !projectsetup.IsFile(filepath.Join(repo, cycle.ResumeEnvPath)) {
		t.Error("RESUME.env de outra execução foi apagado")
	}
}

// WT4-X1: worktree salvo ausente, sem base ou não registrado no git gera erro claro.
func TestAttachWorktreeErrors(t *testing.T) {
	repo := wtRepo(t)
	base := wtGit(t, repo, "rev-parse", "HEAD^{tree}")
	missing := filepath.Join(t.TempDir(), "sumiu")
	for name, st := range map[string]cycle.ResumeState{
		"ausente":               {Worktree: missing, WorktreeBase: base},
		"não registrado":        {Worktree: t.TempDir(), WorktreeBase: base},
		"repositório principal": {Worktree: repo, WorktreeBase: base},
	} {
		if _, err := cycle.AttachWorktree(cycle.WorktreeConfig{Enabled: true}, repo, "docs", st); err == nil || !strings.Contains(err.Error(), st.Worktree) {
			t.Errorf("%s: erro = %v; deve citar %s", name, err, st.Worktree)
		}
	}
	s := wtEntered(t, repo, cycle.WorktreeConfig{})
	if _, err := cycle.AttachWorktree(cycle.WorktreeConfig{Enabled: true}, repo, "docs", cycle.ResumeState{Worktree: s.Path}); err == nil || !strings.Contains(err.Error(), "MC_RESUME_WORKTREE_BASE") {
		t.Errorf("sem base: %v", err)
	}
}
