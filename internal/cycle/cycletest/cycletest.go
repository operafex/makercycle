// Package cycletest oferece fixtures de teste (repositório git, demandas e índice) para o ciclo.
package cycletest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v em %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// IsolateGit ignora a configuração global/sistema do git de quem roda os testes.
func IsolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git ausente no PATH")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// NewRepo cria um repositório com um commit. docs/, state/, telemetry/ e secrets.env são ignorados
// pelo git, como num projeto provisionado pelo -init.
func NewRepo(t *testing.T) string {
	t.Helper()
	IsolateGit(t)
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
	Git(t, repo, "init", "-q")
	Commit(t, repo)
	testutil.WriteFiles(t, repo, map[string]string{
		"docs/PROJECT_CONTEXT.md":            "contexto\n",
		"docs/references/spec.md":            "spec\n",
		"docs/logs/antigo.log":               "log antigo\n",
		Demand:                               "# Demanda: x\n\n- **Status:** `IN_PROGRESS`\n",
		"docs/demands/INDEX.md":              IndexHeader + IndexRow("2026-01-01-x.md", "IN_PROGRESS"),
		".makercycle/config/secrets.env":     "ANTHROPIC_API_KEY=sk-segredo\n",
		".makercycle/state/PLAN.md":          "plano da main\n",
		".makercycle/state/RESUME.env":       "MC_RESUME_STAGE=\"3\"\n",
		".makercycle/state/PROGRESS.json":    "{}\n",
		".makercycle/telemetry/TELEMETRY.md": "telemetria\n",
	})
	return repo
}

func Commit(t *testing.T, dir string) {
	t.Helper()
	Git(t, dir, "add", "-A")
	Git(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "c")
}

func WorktreeCount(t *testing.T, repo string) int {
	t.Helper()
	return strings.Count(Git(t, repo, "worktree", "list", "--porcelain"), "worktree ")
}

func SameDir(t *testing.T, a, b string) bool {
	t.Helper()
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}

const Demand = "docs/demands/2026-01-01-x.md"

const IndexHeader = "# Índice\n\n| Data | Stack | Demanda | Arquivo | Status |\n| :--- | :--- | :--- | :--- | :--- |\n"

func IndexRow(file, status string) string {
	return "| 2026-01-01 | Go | d | [`" + file + "`](" + file + ") | `" + status + "` |\n"
}
