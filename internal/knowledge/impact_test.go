package knowledge

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// IM-H3: argumentos do git status que ignoram .makercycle/, o diretório de docs e (PRD 3, G3/critério 4)
// os arquivos .md, que pertencem ao índice do Graphify e não ao do CodeGraph.
func TestGitDirtyArgs(t *testing.T) {
	want := []string{"status", "--porcelain", "--untracked-files=normal", "--", ".", ":(exclude).makercycle", ":(exclude)docs", ":(exclude)*.md"}
	if got := gitDirtyArgs("docs"); !reflect.DeepEqual(got, want) {
		t.Errorf("gitDirtyArgs = %q; want %q", got, want)
	}
}

// IM-H4: HEAD real e detecção de árvore suja num repositório git temporário.
func TestGitHeadAndDirtyInRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponível")
	}
	dir := testutil.ChdirTemp(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	testutil.WriteTestFile(t, filepath.Join(dir, "a.go"), "package a\n")
	git("add", ".")
	git("commit", "-q", "-m", "init")

	head, err := GitHeadCommit()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(head) {
		t.Fatalf("gitHeadCommit = %q, %v", head, err)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, ".makercycle", "state", "PLAN.md"), "x")
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "demands", "d.md"), "x")
	if dirty, err := GitWorkspaceDirty("docs"); err != nil || dirty {
		t.Errorf(".makercycle/ e docs/ não sujam a árvore: dirty=%v err=%v", dirty, err)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "a.go"), "package a\n// mudou\n")
	if dirty, err := GitWorkspaceDirty("docs"); err != nil || !dirty {
		t.Errorf("código alterado suja a árvore: dirty=%v err=%v", dirty, err)
	}
}

// IM-E6: limpeza do estado do impacto no início de uma nova execução (ausência não é erro).
func TestClearImpactState(t *testing.T) {
	dir := t.TempDir()
	rp, tp := filepath.Join(dir, "IMPACT.md"), filepath.Join(dir, "IMPACT_TARGETS.md")
	testutil.WriteTestFile(t, rp, "velho")
	ClearImpactState(rp, tp)
	if _, err := os.Stat(rp); !os.IsNotExist(err) {
		t.Error("IMPACT.md de execução anterior deve ser removido")
	}
}

// IM-H11/IM-E7: instruções do PLANNER (L5) e do CRITIC (L6); vazias sem IMPACT.md.
func TestImpactInstructions(t *testing.T) {
	if ImpactPlannerInstruction(false) != "" || CriticImpactInstruction(false) != "" {
		t.Error("sem IMPACT.md as instruções devem ser vazias (prompts idênticos aos atuais)")
	}
	p := ImpactPlannerInstruction(true)
	for _, want := range []string{"@.makercycle/state/IMPACT.md", "Arquivos:", "## Impacto de Regressão", "dica estrutural"} {
		if !strings.Contains(p, want) {
			t.Errorf("instrução do PLANNER deve conter %q: %s", want, p)
		}
	}
	c := CriticImpactInstruction(true)
	for _, want := range []string{"@.makercycle/state/IMPACT.md", "SPEC_STATUS: REVISION_REQUIRED", "## Impacto de Regressão", "dependente"} {
		if !strings.Contains(c, want) {
			t.Errorf("instrução do CRITIC deve conter %q: %s", want, c)
		}
	}
	if !strings.HasPrefix(p, " ") || !strings.HasPrefix(c, " ") {
		t.Error("instruções são sufixos de prompt e começam com espaço")
	}
}
