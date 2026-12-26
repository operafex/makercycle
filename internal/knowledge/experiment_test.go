package knowledge

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// AB-H1: nomes de braço aceitos e rejeitados.
func TestValidateExperimentArm(t *testing.T) {
	for _, ok := range []string{"A-high-sem-grafo", "B-high-codegraph", "C_graphify.v1", "a"} {
		if err := validateExperimentArm(ok); err != nil {
			t.Errorf("validateExperimentArm(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-A", "../B", "A/B", "A B", strings.Repeat("x", 65)} {
		if err := validateExperimentArm(bad); err == nil {
			t.Errorf("validateExperimentArm(%q) deveria falhar", bad)
		}
	}
}

// AB-H3: lista de arquivos gabarito.
func TestParseExpectedFiles(t *testing.T) {
	got := parseExpectedFiles(" app/models/issue.rb, ./lib/a.rb ,,app/models/issue.rb ")
	if want := []string{"app/models/issue.rb", "lib/a.rb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("parseExpectedFiles = %q; want %q", got, want)
	}
	if got := parseExpectedFiles(""); len(got) != 0 {
		t.Errorf("vazio: %q", got)
	}
}

// AB-H5: caminho dentro/fora do repositório (irmão com prefixo de nome não conta como dentro).
func TestIsPathInside(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	cases := map[string]bool{
		root:                          true,
		filepath.Join(root, "a", "b"): true,
		filepath.Join(filepath.Dir(root), "repo2"): false,
		filepath.Dir(root):                         false,
	}
	for p, want := range cases {
		if got := IsPathInside(p, root); got != want {
			t.Errorf("isPathInside(%q) = %v; want %v", p, got, want)
		}
	}
}

// AB-H6/AB-E2: recall e precisão do IMPACT.md contra o gabarito.
func TestScoreImpact(t *testing.T) {
	s := scoreImpact([]string{"a.rb", "./b.rb", "x.rb", "y.rb"}, []string{"a.rb", "b.rb", "c.rb", "d.rb", "e.rb"})
	if s.Hits != 2 || !s.HasRecall || !s.HasPrecision {
		t.Fatalf("score = %+v", s)
	}
	if formatRatio(s.Recall, s.HasRecall) != "0.40" || formatRatio(s.Precision, s.HasPrecision) != "0.50" {
		t.Errorf("recall=%v precision=%v", s.Recall, s.Precision)
	}
	none := scoreImpact(nil, nil)
	if none.HasRecall || none.HasPrecision || formatRatio(none.Recall, none.HasRecall) != "" {
		t.Errorf("sem dados: %+v", none)
	}
}

// AB-H7/AB-E3: arquivos alterados fora das listas Arquivos: (ignorando .makercycle/ e docs/).
func TestCountFilesOutOfScope(t *testing.T) {
	tasks := []planning.Task{{Title: "Task 1", Files: []string{"app/a.rb"}, HasFilesList: true}, {Title: "Task 2", Files: []string{"test/a_test.rb"}, HasFilesList: true}}
	n, ok := countFilesOutOfScope([]string{"app/a.rb", "app/b.rb", "docs/demands/x.md", ".makercycle/state/PLAN.md", "test/a_test.rb", "lib/c.rb"},
		tasks, []string{".makercycle/", "docs/"})
	if !ok || n != 2 {
		t.Errorf("countFilesOutOfScope = %d, %v; want 2, true", n, ok)
	}
	if _, ok := countFilesOutOfScope([]string{"x"}, []planning.Task{{Title: "Task 1"}}, nil); ok {
		t.Error("plano sem Arquivos: (nível low) não permite medir o escopo")
	}
}

// ---------------------------------------------------------------------------
// Tasks 5 e 6: modo de experimento A/B isolado fora do repositório (experiment.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: AB-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L8)
// ---------------------------------------------------------------------------

var abNow = time.Date(2026, 12, 10, 15, 4, 5, 0, time.UTC)

// AB-H2: nome do repositório saneado e pasta padrão ~/.makercycle/experiments/<repo>/<AAAA-MM-DD>/.
func TestDefaultExperimentDirAndRepoName(t *testing.T) {
	if got := SanitizeRepoName("my repo:v2"); got != "my-repo-v2" {
		t.Errorf("sanitizeRepoName = %q", got)
	}
	if got := SanitizeRepoName("..."); got != "repo" {
		t.Errorf("sanitizeRepoName(\"...\") = %q; want repo", got)
	}
	want := filepath.Join("/home/u", ".makercycle", "experiments", "redmine", "2026-12-10")
	if got := DefaultExperimentDir("/home/u", "redmine", abNow); got != want {
		t.Errorf("defaultExperimentDir = %q; want %q", got, want)
	}
}

// AB-H4/AB-E1/AB-X1: resolução da configuração do experimento.
func TestResolveExperimentConfig(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(t.TempDir(), "redmine")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}

	off, err := ResolveExperimentConfig("", "", "", home, repo, abNow)
	if err != nil || off.Enabled {
		t.Errorf("sem flags o modo fica desligado: %+v, %v", off, err)
	}

	cfg, err := ResolveExperimentConfig("", "B-high-codegraph", "a.rb,b.rb", home, repo, abNow)
	if err != nil {
		t.Fatalf("resolveExperimentConfig: %v", err)
	}
	want := ExperimentConfig{Enabled: true, Dir: DefaultExperimentDir(home, "redmine", abNow), Arm: "B-high-codegraph",
		Repo: "redmine", Expected: []string{"a.rb", "b.rb"}}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("cfg = %+v; want %+v", cfg, want)
	}

	tilde, err := ResolveExperimentConfig("~/exp", "A", "", home, repo, abNow)
	if err != nil || tilde.Dir != filepath.Join(home, "exp") {
		t.Errorf("~ deve expandir para a home: %q, %v", tilde.Dir, err)
	}

	for name, args := range map[string][3]string{
		"-ab-dir sem -ab-arm":      {"/tmp/x", "", ""},
		"-ab-expected sem -ab-arm": {"", "", "a.rb"},
		"braço inválido":           {"", "../x", ""},
		"pasta dentro do repo":     {filepath.Join(repo, "exp"), "A", ""},
		"pasta = raiz do repo":     {repo, "A", ""},
	} {
		if _, err := ResolveExperimentConfig(args[0], args[1], args[2], home, repo, abNow); err == nil {
			t.Errorf("%s deveria falhar", name)
		}
	}
	if _, err := ResolveExperimentConfig(filepath.Join(repo, "exp"), "A", "", home, repo, abNow); err == nil ||
		!strings.Contains(err.Error(), "fora do repositório") {
		t.Errorf("erro deve explicar que a pasta fica fora do repositório: %v", err)
	}
	if _, err := ResolveExperimentConfig("", "A", "", "", repo, abNow); err == nil {
		t.Error("pasta padrão sem home deve falhar")
	}
}

// AB-H5b: symlinks não driblam a checagem: o que vale é onde o caminho realmente aponta, mesmo que a pasta
// do experimento ainda não exista.
func TestIsPathInsideFollowsSymlinks(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{repo, outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// alias -> repo (fora do repositório, mas aponta para dentro dele)
	alias := filepath.Join(outside, "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Skipf("symlinks indisponíveis: %v", err)
	}
	// escape -> outside (dentro do repositório, mas aponta para fora dele)
	escape := filepath.Join(repo, "escape")
	if err := os.Symlink(outside, escape); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		p    string
		want bool
	}{
		{"alias para o repo, pasta inexistente", filepath.Join(alias, "exp", "A"), true},
		{"alias para o repo, o próprio repo", alias, true},
		{"link dentro do repo apontando para fora", filepath.Join(escape, "exp"), false},
		{"pasta inexistente fora do repo", filepath.Join(outside, "novo", "exp"), false},
		{"pasta inexistente dentro do repo", filepath.Join(repo, "novo", "exp"), true},
	}
	for _, c := range cases {
		if got := IsPathInside(c.p, repo); got != c.want {
			t.Errorf("%s: isPathInside(%q) = %v; want %v", c.name, c.p, got, c.want)
		}
	}
	// A raiz também pode ser passada por um alias.
	if !IsPathInside(filepath.Join(repo, "exp"), alias) {
		t.Error("raiz via alias: o caminho real dentro do repo deve contar como dentro")
	}
	// resolveExperimentConfig recusa o -ab-dir que chega ao repo por um alias.
	if _, err := ResolveExperimentConfig(filepath.Join(alias, "exp"), "A", "", base, repo, abNow); err == nil ||
		!strings.Contains(err.Error(), "fora do repositório") {
		t.Errorf("-ab-dir via alias do repo deve ser recusado: %v", err)
	}
}

func sampleExperiment(t *testing.T) (ExperimentConfig, ExperimentRun, ExperimentResult) {
	t.Helper()
	cfg := ExperimentConfig{Enabled: true, Dir: t.TempDir(), Arm: "B-high-codegraph", Repo: "redmine", Expected: []string{"app/a.rb", "app/b.rb"}}
	run := ExperimentRun{
		RunID: "1765379045000000000", Demand: "docs/demands/2026-12-10-x.md", Head: testHead, PlanEffort: "high",
		GraphEnabled: true, GraphBin: "codegraph", GraphVersion: "codegraph 1.4.0", Version: "makercycle v0.1.0",
		Models: map[string]string{"PLANNER": "claude/opus", "CRITIC": "gemini/gemini-3.1-pro-preview"}, StartedAt: abNow,
		WorkspaceClean: true, DocsDir: "docs",
	}
	res := ExperimentResult{
		Status: "APPROVED", Tokens: core.TokenStats{Input: 1000, Output: 200, Total: 1200},
		Plan:     planning.Telemetry{Effort: planning.EffortHigh, Tasks: 3, SpecRounds: 2},
		Duration: 125 * time.Second, GraphDuration: 1500 * time.Millisecond,
		ImpactAvailable: true, ImpactFiles: []string{"app/a.rb", "app/c.rb"},
		Changed:    []string{"app/a.rb", "app/z.rb", "vendor/x.rb", "docs/demands/x.md", ".makercycle/state/PLAN.md"},
		Tasks:      []planning.Task{{Title: "Task 1", Files: []string{"app/a.rb"}, HasFilesList: true}},
		Forbidden:  []string{"vendor/"},
		Diff:       "diff --git a/app/a.rb b/app/a.rb\n",
		FinishedAt: abNow.Add(125 * time.Second),
	}
	return cfg, run, res
}

// AB-H8: linha do SCORES.csv alinhada ao cabeçalho.
func TestExperimentScoreRow(t *testing.T) {
	cfg, run, res := sampleExperiment(t)
	row := ExperimentScoreRow(cfg, run, res)
	if len(row) != len(ExperimentScoresHeader) {
		t.Fatalf("len(row)=%d; header=%d", len(row), len(ExperimentScoresHeader))
	}
	get := func(col string) string {
		for i, h := range ExperimentScoresHeader {
			if h == col {
				return row[i]
			}
		}
		t.Fatalf("coluna %q ausente do cabeçalho", col)
		return ""
	}
	want := map[string]string{
		"RunID": run.RunID, "Repo": "redmine", "Arm": "B-high-codegraph", "HeadCommit": testHead, "PlanEffort": "high",
		"GraphEnabled": "true", "ImpactFiles": "2", "ExpectedFiles": "2", "ImpactRecall": "0.50", "ImpactPrecision": "0.50",
		"TokensIn": "1000", "TokensOut": "200", "TotalTokens": "1200", "DurationSeconds": "125.0", "GraphSeconds": "1.5",
		"SpecRounds": "2", "FilesOutOfScope": "2", "ForbiddenTouched": "1", "FinalStatus": "APPROVED",
		"Timestamp": "2026-12-10T15:06:10Z", "Demand": run.Demand,
	}
	for col, v := range want {
		if got := get(col); got != v {
			t.Errorf("%s = %q; want %q", col, got, v)
		}
	}

	run.GraphEnabled = false
	res.ImpactAvailable, res.ImpactFiles, res.Tasks = false, nil, nil
	row = ExperimentScoreRow(cfg, run, res)
	for _, col := range []string{"ImpactFiles", "ImpactRecall", "ImpactPrecision", "GraphSeconds", "FilesOutOfScope"} {
		if got := get(col); got != "" {
			t.Errorf("braço sem grafo/escopo: %s = %q; want vazio", col, got)
		}
	}
	if get("GraphEnabled") != "false" || get("ExpectedFiles") != "2" {
		t.Errorf("GraphEnabled/ExpectedFiles: %q/%q", get("GraphEnabled"), get("ExpectedFiles"))
	}
}

// AB-H9: finalizeExperiment grava MANIFEST.json, artefatos imutáveis, diff, SCORES.csv e RELATORIO.md fora do repo.
func TestFinalizeExperimentWritesArtifacts(t *testing.T) {
	cfg, run, res := sampleExperiment(t)
	src := t.TempDir()
	plan := filepath.Join(src, "PLAN.md")
	testutil.WriteTestFile(t, plan, "UI_SKILL: NONE\n")
	logf := filepath.Join(src, "run.log")
	testutil.WriteTestFile(t, logf, "log completo\n")
	artifacts := map[string]string{"PLAN.md": plan, "execucao.log": logf, "IMPACT.md": filepath.Join(src, "ausente.md")}

	if err := FinalizeExperiment(cfg, run, res, artifacts); err != nil {
		t.Fatalf("finalizeExperiment: %v", err)
	}
	runDir := ExperimentRunDir(cfg, run.RunID)
	if runDir != filepath.Join(cfg.Dir, cfg.Arm, run.RunID) {
		t.Errorf("experimentRunDir = %q", runDir)
	}

	b, err := os.ReadFile(filepath.Join(runDir, ExperimentManifestFile))
	if err != nil {
		t.Fatalf("MANIFEST.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("MANIFEST.json inválido: %v", err)
	}
	for key, want := range map[string]any{
		"repo": "redmine", "head_commit": testHead, "demand": run.Demand, "arm": "B-high-codegraph",
		"makercycle_version": "makercycle v0.1.0", "graph_bin": "codegraph", "graph_version": "codegraph 1.4.0",
		"graph_enabled": true, "plan_effort": "high", "run_id": run.RunID, "timestamp": "2026-12-10T15:04:05Z",
		"workspace_clean_at_start": true,
	} {
		if !reflect.DeepEqual(m[key], want) {
			t.Errorf("MANIFEST[%s] = %v; want %v", key, m[key], want)
		}
	}
	if !reflect.DeepEqual(m["expected_files"], []any{"app/a.rb", "app/b.rb"}) {
		t.Errorf("expected_files = %v", m["expected_files"])
	}
	if models, _ := m["models"].(map[string]any); models["PLANNER"] != "claude/opus" {
		t.Errorf("models = %v", m["models"])
	}
	if !reflect.DeepEqual(m["missing_artifacts"], []any{"IMPACT.md"}) {
		t.Errorf("missing_artifacts = %v", m["missing_artifacts"])
	}

	for name, want := range map[string]string{"PLAN.md": "UI_SKILL: NONE\n", "execucao.log": "log completo\n", ExperimentDiffFile: res.Diff} {
		p := filepath.Join(runDir, name)
		got, err := os.ReadFile(p)
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
			continue
		}
		if fi, _ := os.Stat(p); fi.Mode().Perm()&0o222 != 0 {
			t.Errorf("%s deve ser somente leitura (cópia imutável): %v", name, fi.Mode().Perm())
		}
	}

	f, err := os.Open(filepath.Join(cfg.Dir, ExperimentScoresFile))
	if err != nil {
		t.Fatalf("SCORES.csv: %v", err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	_ = f.Close()
	if err != nil || len(rows) != 2 || !reflect.DeepEqual(rows[0], ExperimentScoresHeader) {
		t.Fatalf("SCORES.csv = %v, %v", rows, err)
	}
	rep, err := os.ReadFile(filepath.Join(cfg.Dir, ExperimentReportFile))
	if err != nil || !strings.Contains(string(rep), "B-high-codegraph") {
		t.Errorf("RELATORIO.md = %q, %v", rep, err)
	}
}

// AB-X2: a mesma execução não sobrescreve artefatos já gravados (imutabilidade).
func TestFinalizeExperimentRefusesOverwrite(t *testing.T) {
	cfg, run, res := sampleExperiment(t)
	if err := FinalizeExperiment(cfg, run, res, nil); err != nil {
		t.Fatal(err)
	}
	if err := FinalizeExperiment(cfg, run, res, nil); err == nil {
		t.Error("segunda finalização do mesmo RunID deve falhar")
	}
}

// AB-H10/AB-E4: RELATORIO.md compara os braços (médias ignoram células vazias).
func TestBuildExperimentReport(t *testing.T) {
	cfg, run, res := sampleExperiment(t)
	b1 := ExperimentScoreRow(cfg, run, res)
	res.ImpactFiles = []string{"app/a.rb", "app/b.rb"}
	res.Status = "RETRY_LIMIT"
	run.RunID = "2"
	b2 := ExperimentScoreRow(cfg, run, res)
	cfg.Arm = "A-high-sem-grafo"
	run.GraphEnabled, run.RunID = false, "3"
	res.ImpactAvailable, res.ImpactFiles, res.Status = false, nil, "APPROVED"
	a1 := ExperimentScoreRow(cfg, run, res)

	md := BuildExperimentReport([][]string{b1, b2, a1})
	for _, want := range []string{"# Relatório do Experimento A/B", "A-high-sem-grafo", "B-high-codegraph",
		"| B-high-codegraph | 2 | 1 | 0.75 |", "| A-high-sem-grafo | 1 | 1 | — |", "80%", "50%", "60 s", "1,5x"} {
		if !strings.Contains(md, want) {
			t.Errorf("RELATORIO.md deve conter %q:\n%s", want, md)
		}
	}
	if strings.Index(md, "| A-high-sem-grafo |") > strings.Index(md, "| B-high-codegraph |") {
		t.Error("braços em ordem alfabética (A é a linha de base)")
	}
	if got := BuildExperimentReport(nil); !strings.Contains(got, "Nenhuma execução") {
		t.Errorf("sem linhas: %q", got)
	}
}
