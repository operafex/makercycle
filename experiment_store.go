package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/agentskills"
	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/telemetry"
)

// Gravação imutável dos registros do experimento A/B e geração do RELATORIO.md (PRD 2 v2.1, L8).

const (
	experimentScoresFile   = "SCORES.csv"
	experimentReportFile   = "RELATORIO.md"
	experimentManifestFile = "MANIFEST.json"
	experimentDiffFile     = "git.diff"
)

type experimentManifest struct {
	Repo                  string            `json:"repo"`
	HeadCommit            string            `json:"head_commit"`
	Demand                string            `json:"demand"`
	ExpectedFiles         []string          `json:"expected_files"`
	Arm                   string            `json:"arm"`
	MakerCycleVersion     string            `json:"makercycle_version"`
	GraphBin              string            `json:"graph_bin"`
	GraphVersion          string            `json:"graph_version"`
	GraphEnabled          bool              `json:"graph_enabled"`
	PlanEffort            string            `json:"plan_effort"`
	Models                map[string]string `json:"models"`
	RunID                 string            `json:"run_id"`
	Timestamp             string            `json:"timestamp"` // StartedAt RFC3339
	WorkspaceCleanAtStart bool              `json:"workspace_clean_at_start"`
	MissingArtifacts      []string          `json:"missing_artifacts"`
	KnowledgeGraphEnabled bool              `json:"knowledge_graph_enabled"`
	KnowledgeGraphBin     string            `json:"knowledge_graph_bin"`
}

func experimentRunDir(cfg experimentConfig, runID string) string {
	return filepath.Join(cfg.Dir, cfg.Arm, runID)
}

// experimentArtifacts mapeia o nome de destino para o arquivo de origem copiado ao final da execução.
func experimentArtifacts(logPath string) map[string]string {
	return map[string]string{
		"IMPACT.md":           impactReportPath,
		"KNOWLEDGE_IMPACT.md": knowledgeImpactPath,
		"RECENT_FAILURES.md":  recentFailuresPath,
		"PLAN.md":             agentskills.PlanFilePath,
		"TEST_CASES.md":       ".makercycle/state/TEST_CASES.md",
		"SPEC_REVIEW.md":      specReviewPath,
		"DECISION.md":         ".makercycle/state/DECISION.md",
		"execucao.log":        logPath,
	}
}

func writeReadOnly(path string, data []byte) error {
	if err := os.WriteFile(path, data, 0o444); err != nil {
		return err
	}
	return os.Chmod(path, 0o444)
}

// finalizeExperiment grava os artefatos da execução (somente leitura), o SCORES.csv e o RELATORIO.md.
// Uma execução já registrada nunca é sobrescrita.
func finalizeExperiment(cfg experimentConfig, run experimentRun, res experimentResult, artifacts map[string]string) error {
	runDir := experimentRunDir(cfg, run.RunID)
	manifestPath := filepath.Join(runDir, experimentManifestFile)
	if _, err := os.Stat(manifestPath); err == nil {
		return fmt.Errorf("registro imutável já existe: %s", manifestPath)
	}
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}

	names := make([]string, 0, len(artifacts))
	for name := range artifacts {
		names = append(names, name)
	}
	sort.Strings(names)
	missing := []string{}
	for _, name := range names {
		src := artifacts[name]
		if src == "" {
			missing = append(missing, name)
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			missing = append(missing, name)
			continue
		}
		dst := filepath.Join(runDir, name)
		if _, err := os.Stat(dst); err == nil {
			return fmt.Errorf("registro imutável já existe: %s", dst)
		}
		if err := writeReadOnly(dst, data); err != nil {
			return err
		}
	}

	diffPath := filepath.Join(runDir, experimentDiffFile)
	if _, err := os.Stat(diffPath); err == nil {
		return fmt.Errorf("registro imutável já existe: %s", diffPath)
	}
	if err := writeReadOnly(diffPath, []byte(res.Diff)); err != nil {
		return err
	}

	expected := cfg.Expected
	if expected == nil {
		expected = []string{}
	}
	models := run.Models
	if models == nil {
		models = map[string]string{}
	}
	manifest := experimentManifest{
		Repo: cfg.Repo, HeadCommit: run.Head, Demand: run.Demand, ExpectedFiles: expected, Arm: cfg.Arm,
		MakerCycleVersion: run.Version, GraphBin: run.GraphBin, GraphVersion: run.GraphVersion,
		GraphEnabled: run.GraphEnabled, PlanEffort: run.PlanEffort, Models: models, RunID: run.RunID,
		Timestamp: run.StartedAt.Format(time.RFC3339), WorkspaceCleanAtStart: run.WorkspaceClean,
		MissingArtifacts: missing, KnowledgeGraphEnabled: run.KnowledgeEnabled, KnowledgeGraphBin: run.KnowledgeBin,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := writeReadOnly(manifestPath, append(data, '\n')); err != nil {
		return err
	}

	scores := filepath.Join(cfg.Dir, experimentScoresFile)
	if err := telemetry.MigrateCSVHeader(scores, experimentScoresHeader); err != nil {
		return fmt.Errorf("gravando %s: %w", scores, err)
	}
	if err := telemetry.AppendCSVRecord(scores, experimentScoresHeader, experimentScoreRow(cfg, run, res)); err != nil {
		return fmt.Errorf("gravando %s: %w", scores, err)
	}
	return refreshExperimentReport(cfg.Dir)
}

// refreshExperimentReport regenera o RELATORIO.md a partir do SCORES.csv da pasta do experimento.
func refreshExperimentReport(dir string) error {
	f, err := os.Open(filepath.Join(dir, experimentScoresFile))
	if err != nil {
		return err
	}
	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1 // linhas de tamanho diferente são ignoradas pelo relatório
	records, err := reader.ReadAll()
	_ = f.Close()
	if err != nil {
		return err
	}
	var rows [][]string
	if len(records) > 1 {
		rows = records[1:]
	}
	return core.WriteFileAtomic(filepath.Join(dir, experimentReportFile), []byte(buildExperimentReport(rows)), 0o644)
}

// columnValue devolve o valor numérico de uma coluna (vazio = sem dado).
func columnValue(row []string, idx map[string]int, name string) (float64, bool) {
	cell := strings.TrimSpace(row[idx[name]])
	if cell == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(cell, 64)
	return v, err == nil
}

type armStats struct {
	runs, approved                             int
	recall, precision, tokens, duration, graph []float64
	docRecall, docPrecision                    []float64
	outOfScope                                 float64
	hasOutOfScope                              bool
}

func mean(vals []float64) (float64, bool) {
	if len(vals) == 0 {
		return 0, false
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals)), true
}

func fmtMean(vals []float64, format string) string {
	if m, ok := mean(vals); ok {
		return fmt.Sprintf(format, m)
	}
	return "—"
}

func verdict(ok, hasData bool) string {
	switch {
	case !hasData:
		return "sem dados"
	case ok:
		return "atende"
	}
	return "não atende"
}

func buildExperimentReport(rows [][]string) string {
	idx := map[string]int{}
	for i, h := range experimentScoresHeader {
		idx[h] = i
	}
	stats := map[string]*armStats{}
	valid := 0
	for _, row := range rows {
		if len(row) != len(experimentScoresHeader) {
			continue
		}
		valid++
		arm := row[idx["Arm"]]
		s := stats[arm]
		if s == nil {
			s = &armStats{}
			stats[arm] = s
		}
		s.runs++
		if row[idx["FinalStatus"]] == "APPROVED" {
			s.approved++
		}
		for name, dst := range map[string]*[]float64{"ImpactRecall": &s.recall, "ImpactPrecision": &s.precision,
			"TotalTokens": &s.tokens, "DurationSeconds": &s.duration, "GraphSeconds": &s.graph,
			"KnowledgeRecall": &s.docRecall, "KnowledgePrecision": &s.docPrecision} {
			if v, ok := columnValue(row, idx, name); ok {
				*dst = append(*dst, v)
			}
		}
		if v, ok := columnValue(row, idx, "FilesOutOfScope"); ok {
			s.outOfScope += v
			s.hasOutOfScope = true
		}
	}
	if valid == 0 {
		return "# Relatório do Experimento A/B\n\nNenhuma execução registrada.\n"
	}

	arms := make([]string, 0, len(stats))
	for a := range stats {
		arms = append(arms, a)
	}
	sort.Strings(arms)
	baseline := arms[0]

	var b strings.Builder
	b.WriteString("# Relatório do Experimento A/B\n\n")
	fmt.Fprintf(&b, "Execuções: %d | Braços: %d | Linha de base: %s\n\n", valid, len(arms), baseline)
	b.WriteString("| Braço | Execuções | Aprovadas | Recall médio | Precisão média | Tokens médios | Duração média (s) | Grafo médio (s) | Fora do escopo (total) | Recall doc. médio | Precisão doc. média |\n")
	b.WriteString("| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, a := range arms {
		s := stats[a]
		oos := "—"
		if s.hasOutOfScope {
			oos = strconv.FormatFloat(s.outOfScope, 'f', 0, 64)
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %s | %s | %s | %s | %s | %s | %s |\n", a, s.runs, s.approved,
			fmtMean(s.recall, "%.2f"), fmtMean(s.precision, "%.2f"), fmtMean(s.tokens, "%.0f"),
			fmtMean(s.duration, "%.1f"), fmtMean(s.graph, "%.1f"), oos,
			fmtMean(s.docRecall, "%.2f"), fmtMean(s.docPrecision, "%.2f"))
	}

	b.WriteString("\n## Critérios de sucesso (PRD 2 v2.1)\n\n")
	baseTokens, baseHasTokens := mean(stats[baseline].tokens)
	for _, a := range arms {
		s := stats[a]
		rec, hasRec := mean(s.recall)
		prec, hasPrec := mean(s.precision)
		gr, hasGr := mean(s.graph)
		tok, hasTok := mean(s.tokens)
		tokens := "sem dados"
		if hasTok && baseHasTokens && baseTokens > 0 {
			ratio := tok / baseTokens
			tokens = fmt.Sprintf("%s (%.2fx)", verdict(ratio <= 1.5, true), ratio)
		}
		fmt.Fprintf(&b, "- **%s**: Recall do IMPACT.md ≥ 80%%: %s; Precisão ≥ 50%%: %s; Consulta ao grafo < 60 s: %s; Tokens ≤ 1,5x a linha de base: %s\n",
			a, verdict(rec >= 0.80, hasRec), verdict(prec >= 0.50, hasPrec), verdict(gr < 60, hasGr), tokens)
	}
	return b.String()
}
