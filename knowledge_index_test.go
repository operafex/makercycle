package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 3: carimbo do índice de conhecimento (SHA-256 dos .md monitorados) e cache por escopo
// (knowledge_index.go; gitDirtyArgs em impact.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KI-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G3, critério de aceite 4)
// ---------------------------------------------------------------------------

// kgKnowledgeTree monta, no diretório corrente, arquivos dentro e fora do escopo documental.
func kgKnowledgeTree(t *testing.T, dir string) {
	t.Helper()
	for path, content := range map[string]string{
		"docs/PROJECT_CONTEXT.md":              "# Contexto\n\n## Decisão\nstdlib\n",
		"docs/references/a.md":                 "# A\n",
		"docs/references/sub/b.md":             "# B\n",
		"docs/demands/d.md":                    "# D\n",
		"docs/logs/x.log":                      "DECISION: RETRY_EXECUTION\n",
		"README.md":                            "# R\n",
		"README.pt-BR.md":                      "# R pt\n",
		"CLAUDE.md":                            "# contrato\n",
		"main.go":                              "package main\n",
		".makercycle/state/PLAN.md":            "UI_SKILL: NONE\n",
		".makercycle/state/RECENT_FAILURES.md": "# Falhas\n",
		".makercycle/telemetry/TELEMETRY.md":   "# KPIs\n",
		".makercycle/telemetry/runs.csv":       "RunID\n",
	} {
		testutil.WriteTestFile(t, filepath.Join(dir, path), content)
	}
}

// KI-H1/KI-X1: lista ordenada e restrita ao escopo documental (sem symlinks, código, logs ou estado interno).
func TestKnowledgeMonitoredFiles(t *testing.T) {
	dir := testutil.ChdirTemp(t)
	kgKnowledgeTree(t, dir)
	if err := os.Symlink(filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "docs", "references", "link.md")); err != nil {
		t.Skipf("symlink indisponível: %v", err)
	}
	got, err := knowledgeMonitoredFiles("docs")
	if err != nil {
		t.Fatalf("knowledgeMonitoredFiles: %v", err)
	}
	want := []string{
		".makercycle/state/RECENT_FAILURES.md", ".makercycle/telemetry/TELEMETRY.md", "README.md", "README.pt-BR.md",
		"docs/PROJECT_CONTEXT.md", "docs/demands/d.md", "docs/references/a.md",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("knowledgeMonitoredFiles = %q\nwant %q", got, want)
	}
}

// KI-E1: projeto sem docs/ nem .makercycle/ não é erro.
func TestKnowledgeMonitoredFilesEmptyProject(t *testing.T) {
	testutil.ChdirTemp(t)
	got, err := knowledgeMonitoredFiles("docs")
	if err != nil || len(got) != 0 {
		t.Errorf("projeto vazio: %q, %v", got, err)
	}
}

// KI-H2/KI-H3 (critério de aceite 4): o carimbo muda só quando um .md monitorado muda.
func TestComputeKnowledgeStamp(t *testing.T) {
	dir := testutil.ChdirTemp(t)
	kgKnowledgeTree(t, dir)
	stamp := func() string {
		t.Helper()
		files, err := knowledgeMonitoredFiles("docs")
		if err != nil {
			t.Fatal(err)
		}
		s, err := computeKnowledgeStamp(files)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s0 := stamp()
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(s0) || s0 != stamp() {
		t.Fatalf("carimbo inválido ou instável: %q", s0)
	}

	for _, p := range []string{"main.go", "CLAUDE.md", "docs/logs/x.log", ".makercycle/telemetry/runs.csv", ".makercycle/state/PLAN.md", "docs/references/sub/b.md"} {
		testutil.WriteTestFile(t, filepath.Join(dir, p), "alterado\n")
		if s := stamp(); s != s0 {
			t.Errorf("alterar %s (fora do escopo) não pode invalidar o índice de conhecimento", p)
		}
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "PROJECT_CONTEXT.md"), "# Contexto\n\n## Decisão\nmudou\n")
	s1 := stamp()
	if s1 == s0 {
		t.Error("alterar um .md monitorado deve invalidar o carimbo")
	}
	testutil.WriteTestFile(t, filepath.Join(dir, ".makercycle", "state", "RECENT_FAILURES.md"), "# Falhas\n\n## nova falha\n")
	if stamp() == s1 {
		t.Error("um novo log de falha (RECENT_FAILURES.md) deve invalidar o carimbo")
	}

	a, _ := computeKnowledgeStamp([]string{"README.md", "docs/demands/d.md"})
	b, _ := computeKnowledgeStamp([]string{"docs/demands/d.md", "README.md"})
	if a != b {
		t.Error("o carimbo independe da ordem da lista")
	}
	if _, err := computeKnowledgeStamp([]string{"docs/nao-existe.md"}); err == nil {
		t.Error("arquivo ilegível deve gerar erro")
	}
}

// KI-H4: leitura/gravação do carimbo e frescor.
func TestKnowledgeStampRoundTripAndFreshness(t *testing.T) {
	dir := testutil.ChdirTemp(t)
	if got := readKnowledgeStamp(knowledgeIndexStampPath); got != "" {
		t.Errorf("carimbo ausente = %q", got)
	}
	if err := writeKnowledgeStamp(knowledgeIndexStampPath, "sha256:abc"); err != nil {
		t.Fatal(err)
	}
	if got := readKnowledgeStamp(filepath.Join(dir, knowledgeIndexStampPath)); got != "sha256:abc" {
		t.Errorf("round-trip = %q", got)
	}
	for _, c := range []struct {
		stored, current string
		want            bool
	}{
		{"sha256:a\n", "sha256:a", true}, {"", "sha256:a", false}, {"sha256:a", "sha256:b", false}, {"", "", false},
	} {
		if got := knowledgeIndexFresh(c.stored, c.current); got != c.want {
			t.Errorf("knowledgeIndexFresh(%q, %q) = %v; want %v", c.stored, c.current, got, c.want)
		}
	}
}

// KI-H5 (critério de aceite 4): o git status do CodeGraph ignora .md, então editar só documentação
// não força a reindexação do grafo de código. (Atualiza o contrato de TestGitDirtyArgs.)
func TestCodeGraphDirtyIgnoresMarkdown(t *testing.T) {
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
	testutil.WriteTestFile(t, filepath.Join(dir, "README.md"), "# R\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "sub", "guia.md"), "# G\n")
	git("add", ".")
	git("commit", "-q", "-m", "init")

	testutil.WriteTestFile(t, filepath.Join(dir, "README.md"), "# R\nmudou\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "sub", "guia.md"), "# G\nmudou\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "NOVO.md"), "# novo\n")
	if dirty, err := gitWorkspaceDirty("docs"); err != nil || dirty {
		t.Errorf("só .md alterados não sujam o índice de código: dirty=%v err=%v", dirty, err)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "a.go"), "package a\n// mudou\n")
	if dirty, err := gitWorkspaceDirty("docs"); err != nil || !dirty {
		t.Errorf("código alterado continua sujando a árvore: dirty=%v err=%v", dirty, err)
	}
}
