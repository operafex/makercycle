package projectsetup

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Apoio do setup e da execução de agentes à comparação (PRD 7, R2.2, R4.1). Ver TEST_CASES.md: PS-*
// ---------------------------------------------------------------------------

// PS-H1: o texto da alternativa chega ao prompt de qualquer papel; vazio não muda nada.
func TestRunAgentStepAppendsPromptSuffix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script sh")
	}
	dir := t.TempDir()
	bin, got := filepath.Join(dir, "agente"), filepath.Join(dir, "prompt.txt")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" = -p ] && printf '%s' \"$2\" > '"+got+"'; shift; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := PromptSuffix
	t.Cleanup(func() { PromptSuffix = old })
	for suffix, want := range map[string]string{"": "base", " Implemente apenas B.": "base Implemente apenas B."} {
		PromptSuffix = suffix
		testutil.CaptureStdout(t, func() {
			if res := RunAgentStep(core.AgentBinding{Bin: bin}, "base", false, authModeAnother, OmniRouteConfig{}); res.Err != nil {
				t.Errorf("agente: %v", res.Err)
			}
		})
		if p := testutil.ReadString(t, got); p != want {
			t.Errorf("prompt = %q; want %q", p, want)
		}
	}
}

// PS-H2: o -init ignora o conteúdo de <docs>/comparisons e mantém o .gitkeep versionável, sem duplicar na 2ª vez
// nem quando EnsureProjectGitignore roda depois (é o que o projeto novo faz).
func TestProvisionInitIgnoresComparisons(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git ausente")
	}
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	p := InitPaths{Root: root, DocsDir: "wiki"}
	for i := 0; i < 2; i++ {
		if _, err := ProvisionInitAssets(p, fstest.MapFS{EmbeddedAgentsDir + "/00_SCOUT.md": {Data: []byte("x\n")}}, []byte("X=1\n"), false); err != nil {
			t.Fatal(err)
		}
		if err := EnsureProjectGitignore(root, p.DocsDir); err != nil {
			t.Fatal(err)
		}
	}
	gi := testutil.ReadString(t, filepath.Join(root, ".gitignore"))
	if strings.Count(gi, "\nwiki/comparisons/*\n") != 1 || strings.Count(gi, "!wiki/comparisons/.gitkeep") != 1 {
		t.Errorf(".gitignore:\n%s", gi)
	}
	ignored := func(rel string) bool { return exec.Command("git", "-C", root, "check-ignore", "-q", rel).Run() == nil }
	if !ignored("wiki/comparisons/2026-12-28-x/RESUMO.md") || ignored("wiki/comparisons/.gitkeep") {
		t.Error("o resultado deve ser ignorado e o .gitkeep não")
	}
	if !IsFile(filepath.Join(root, "wiki", "comparisons", ".gitkeep")) {
		t.Error(".gitkeep ausente")
	}
}
