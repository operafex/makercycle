package main

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/knowledge"
)

// ---------------------------------------------------------------------------
// Task 7: SCORES.csv/MANIFEST.json/RELATORIO.md com recall e precisão documental (experiment.go,
// experiment_store.go) — braços A (sem grafos), B (CodeGraph) e C (CodeGraph + Graphify)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KE-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G6)
// ---------------------------------------------------------------------------

// Cabeçalho do PRD 2 (21 colunas): precisa continuar sendo prefixo do novo (migrateCSVHeader).
var kgLegacyScoresHeader = []string{"RunID", "Timestamp", "Repo", "Arm", "Demand", "HeadCommit", "PlanEffort",
	"GraphEnabled", "ImpactFiles", "ExpectedFiles", "ImpactRecall", "ImpactPrecision", "TokensIn", "TokensOut",
	"TotalTokens", "DurationSeconds", "GraphSeconds", "SpecRounds", "FilesOutOfScope", "ForbiddenTouched", "FinalStatus"}

// KE-H1: colunas novas acrescentadas ao fim (compatível com SCORES.csv antigos).
func TestExperimentScoresHeaderAddsKnowledgeColumns(t *testing.T) {
	want := append(append([]string{}, kgLegacyScoresHeader...), "KnowledgeEnabled", "KnowledgeFiles", "ExpectedDocs",
		"KnowledgeRelevant", "KnowledgeRecall", "KnowledgePrecision", "KnowledgeSeconds")
	if !reflect.DeepEqual(knowledge.ExperimentScoresHeader, want) {
		t.Errorf("experimentScoresHeader = %q\nwant %q", knowledge.ExperimentScoresHeader, want)
	}
}

func kgHybridExperiment(t *testing.T) (knowledge.ExperimentConfig, knowledge.ExperimentRun, knowledge.ExperimentResult) {
	t.Helper()
	cfg, run, res := sampleExperiment(t)
	cfg.Arm = "C-high-hibrido"
	cfg.Expected = []string{"app/a.rb", "app/b.rb", "docs/references/prd.md", "docs/PROJECT_CONTEXT.md"}
	run.KnowledgeEnabled, run.KnowledgeBin = true, "makercycle"
	res.KnowledgeAvailable = true
	res.KnowledgeFiles = []string{"docs/PROJECT_CONTEXT.md", "README.md", "./docs/PROJECT_CONTEXT.md"}
	res.KnowledgeDuration = 2500 * time.Millisecond
	return cfg, run, res
}

func kgScoreCol(t *testing.T, row []string, col string) string {
	t.Helper()
	for i, h := range knowledge.ExperimentScoresHeader {
		if h == col {
			return row[i]
		}
	}
	t.Fatalf("coluna %q ausente", col)
	return ""
}

// KE-H3/KE-E1: recall/precisão documental só sobre os .md do gabarito; o recall de código ignora os .md.
func TestExperimentScoreRowKnowledge(t *testing.T) {
	cfg, run, res := kgHybridExperiment(t)
	row := knowledge.ExperimentScoreRow(cfg, run, res)
	if len(row) != len(knowledge.ExperimentScoresHeader) {
		t.Fatalf("len(row)=%d; header=%d", len(row), len(knowledge.ExperimentScoresHeader))
	}
	for col, want := range map[string]string{
		"ImpactRecall": "0.50", "ImpactPrecision": "0.50", "ExpectedFiles": "4", "ExpectedDocs": "2",
		"KnowledgeEnabled": "true", "KnowledgeFiles": "2", "KnowledgeRelevant": "1", "KnowledgeRecall": "0.50",
		"KnowledgePrecision": "0.50", "KnowledgeSeconds": "2.5",
	} {
		if got := kgScoreCol(t, row, col); got != want {
			t.Errorf("%s = %q; want %q", col, got, want)
		}
	}

	run.KnowledgeEnabled = false
	res.KnowledgeAvailable, res.KnowledgeFiles = false, nil
	row = knowledge.ExperimentScoreRow(cfg, run, res)
	if kgScoreCol(t, row, "KnowledgeEnabled") != "false" {
		t.Error("braço sem Graphify: KnowledgeEnabled=false")
	}
	for _, col := range []string{"KnowledgeFiles", "KnowledgeRelevant", "KnowledgeRecall", "KnowledgePrecision", "KnowledgeSeconds"} {
		if got := kgScoreCol(t, row, col); got != "" {
			t.Errorf("braço sem Graphify: %s = %q; want vazio", col, got)
		}
	}
}

// KE-H4/KE-E2: SCORES.csv antigo (21 colunas) é migrado antes do append; MANIFEST registra o Graphify.
func TestFinalizeExperimentMigratesScoresAndRecordsKnowledge(t *testing.T) {
	cfg, run, res := kgHybridExperiment(t)
	scores := filepath.Join(cfg.Dir, knowledge.ExperimentScoresFile)
	old := make([]string, len(kgLegacyScoresHeader))
	old[0], old[3], old[len(old)-1] = "1", "A-high-sem-grafo", "APPROVED"
	f, err := os.Create(scores)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(f)
	_ = w.WriteAll([][]string{kgLegacyScoresHeader, old})
	_ = f.Close()

	if err := knowledge.FinalizeExperiment(cfg, run, res, map[string]string{}); err != nil {
		t.Fatalf("finalizeExperiment: %v", err)
	}
	f, err = os.Open(scores)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	_ = f.Close()
	if err != nil || len(rows) != 3 || !reflect.DeepEqual(rows[0], knowledge.ExperimentScoresHeader) {
		t.Fatalf("SCORES.csv migrado = %v, %v", rows, err)
	}
	for i, row := range rows {
		if len(row) != len(knowledge.ExperimentScoresHeader) {
			t.Errorf("linha %d com %d colunas; want %d", i, len(row), len(knowledge.ExperimentScoresHeader))
		}
	}

	b, err := os.ReadFile(filepath.Join(knowledge.ExperimentRunDir(cfg, run.RunID), knowledge.ExperimentManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["knowledge_graph_enabled"] != true || m["knowledge_graph_bin"] != "makercycle" {
		t.Errorf("MANIFEST knowledge_graph_* = %v / %v", m["knowledge_graph_enabled"], m["knowledge_graph_bin"])
	}
	rep, _ := os.ReadFile(filepath.Join(cfg.Dir, knowledge.ExperimentReportFile))
	if !strings.Contains(string(rep), "C-high-hibrido") || !strings.Contains(string(rep), "A-high-sem-grafo") {
		t.Errorf("RELATORIO.md deve listar os dois braços:\n%s", rep)
	}
}

// KE-H6: RELATORIO.md compara recall/precisão documental por braço (A, B, C).
func TestBuildExperimentReportKnowledgeColumns(t *testing.T) {
	cfg, run, res := kgHybridExperiment(t)
	c1 := knowledge.ExperimentScoreRow(cfg, run, res)
	cfg.Arm, run.KnowledgeEnabled, run.RunID = "B-high-codegraph", false, "2"
	res.KnowledgeAvailable, res.KnowledgeFiles = false, nil
	b1 := knowledge.ExperimentScoreRow(cfg, run, res)
	cfg.Arm, run.GraphEnabled, run.RunID = "A-high-sem-grafo", false, "3"
	res.ImpactAvailable, res.ImpactFiles = false, nil
	a1 := knowledge.ExperimentScoreRow(cfg, run, res)

	md := knowledge.BuildExperimentReport([][]string{c1, b1, a1})
	for _, want := range []string{"Recall doc. médio", "Precisão doc. média", "| B-high-codegraph | 1 | 1 | 0.50 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("RELATORIO.md deve conter %q:\n%s", want, md)
		}
	}
	for _, line := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(line, "| C-high-hibrido |") && !strings.HasSuffix(line, "| 0.50 | 0.50 |"):
			t.Errorf("braço C deve terminar com recall/precisão documental 0.50: %q", line)
		case strings.HasPrefix(line, "| A-high-sem-grafo |") && !strings.HasSuffix(line, "| — | — |"):
			t.Errorf("braço A sem Graphify termina com — | —: %q", line)
		}
	}
}
