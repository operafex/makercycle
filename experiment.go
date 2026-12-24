package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Modo de experimento A/B (PRD 2 v2.1, L8): configuração e métricas. Os registros são gravados
// FORA do repositório alvo, para que o experimento não contamine o `git diff` medido.

var experimentScoresHeader = []string{"RunID", "Timestamp", "Repo", "Arm", "Demand", "HeadCommit", "PlanEffort",
	"GraphEnabled", "ImpactFiles", "ExpectedFiles", "ImpactRecall", "ImpactPrecision", "TokensIn", "TokensOut",
	"TotalTokens", "DurationSeconds", "GraphSeconds", "SpecRounds", "FilesOutOfScope", "ForbiddenTouched", "FinalStatus",
	// PRD 3 v1.1 (G6): colunas documentais no fim, para que o cabeçalho do PRD 2 continue sendo prefixo.
	"KnowledgeEnabled", "KnowledgeFiles", "ExpectedDocs", "KnowledgeRelevant", "KnowledgeRecall", "KnowledgePrecision", "KnowledgeSeconds"}

// experimentHook é definido pelo main no modo A/B e chamado por recordRunTelemetryPlan.
var experimentHook func(status string, tokens TokenStats, plan planTelemetry)

var experimentArmRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type experimentConfig struct {
	Enabled  bool
	Dir      string // absoluto, fora do repositório
	Arm      string
	Repo     string
	Expected []string
}

type experimentRun struct {
	RunID, Demand, Head, PlanEffort, GraphBin, GraphVersion, Version, DocsDir string
	KnowledgeBin                                                              string
	GraphEnabled, WorkspaceClean, KnowledgeEnabled                            bool
	Models                                                                    map[string]string // "PLANNER" → "bin/modelo"
	StartedAt                                                                 time.Time
}

type experimentResult struct {
	Status                          string
	Tokens                          TokenStats
	Plan                            planTelemetry
	Duration, GraphDuration         time.Duration
	ImpactAvailable                 bool
	ImpactFiles, Changed, Forbidden []string
	KnowledgeAvailable              bool
	KnowledgeFiles                  []string
	KnowledgeDuration               time.Duration
	Tasks                           []planTask
	Diff                            string
	FinishedAt                      time.Time
}

type impactScore struct {
	Recall, Precision       float64
	HasRecall, HasPrecision bool
	Hits                    int
}

func validateExperimentArm(arm string) error {
	if !experimentArmRe.MatchString(arm) {
		return fmt.Errorf("-ab-arm inválido: %q (use letras, números, '.', '_' ou '-', até 64 caracteres, começando por letra ou número)", arm)
	}
	return nil
}

func sanitizeRepoName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "repo"
	}
	return out
}

func defaultExperimentDir(home, repo string, now time.Time) string {
	return filepath.Join(home, ".makercycle", "experiments", repo, now.Format("2006-01-02"))
}

// normalizeUniqueFiles normaliza (./, \) e deduplica preservando a ordem; descarta vazios.
func normalizeUniqueFiles(files []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range files {
		f = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(f), `\`, "/"), "./")
		if f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

func parseExpectedFiles(raw string) []string {
	return normalizeUniqueFiles(strings.Split(raw, ","))
}

func resolveExperimentConfig(abDir, abArm, abExpected, home, repoRoot string, now time.Time) (experimentConfig, error) {
	abDir, abArm, abExpected = strings.TrimSpace(abDir), strings.TrimSpace(abArm), strings.TrimSpace(abExpected)
	if abDir == "" && abArm == "" && abExpected == "" {
		return experimentConfig{}, nil
	}
	if abArm == "" {
		return experimentConfig{}, errors.New("-ab-arm é obrigatório com -ab-dir/-ab-expected")
	}
	if err := validateExperimentArm(abArm); err != nil {
		return experimentConfig{}, err
	}
	repo := sanitizeRepoName(filepath.Base(repoRoot))

	var dir string
	switch {
	case abDir == "":
		if home == "" {
			return experimentConfig{}, errors.New("não foi possível determinar a pasta home para a pasta padrão do experimento; informe -ab-dir")
		}
		dir = defaultExperimentDir(home, repo, now)
	case abDir == "~" || strings.HasPrefix(abDir, "~/"):
		if home == "" {
			return experimentConfig{}, errors.New("não foi possível expandir ~ em -ab-dir: pasta home indisponível")
		}
		dir = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(abDir, "~"), "/"))
	default:
		dir = abDir
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return experimentConfig{}, fmt.Errorf("resolvendo -ab-dir: %w", err)
	}
	if isPathInside(dir, repoRoot) {
		return experimentConfig{}, fmt.Errorf("a pasta do experimento (-ab-dir) deve ficar fora do repositório alvo: %s", dir)
	}
	return experimentConfig{Enabled: true, Dir: dir, Arm: abArm, Repo: repo, Expected: parseExpectedFiles(abExpected)}, nil
}

// isPathInside informa se p é igual a root ou está dentro dele. Os dois caminhos são resolvidos pelos symlinks
// antes da comparação (veja resolveExistingPath): vale onde o caminho realmente aponta, e não como foi escrito.
func isPathInside(p, root string) bool {
	rp, err := resolveExistingPath(p)
	if err != nil {
		return false
	}
	rr, err := resolveExistingPath(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(rr, rp)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveExistingPath devolve o caminho absoluto de p com os symlinks resolvidos. O trecho que ainda não existe
// (como a pasta do experimento, criada só depois) é mantido como está, anexado ao ancestral existente mais próximo.
func resolveExistingPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	existing, rest := abs, ""
	for {
		resolved, err := filepath.EvalSymlinks(existing)
		if err == nil {
			return filepath.Join(resolved, rest), nil
		}
		parent := filepath.Dir(existing)
		if parent == existing { // chegou à raiz sem achar nada resolvível: usa o caminho léxico
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// splitExpectedFiles separa o gabarito em código e documentação (.md): o recall do CodeGraph só mede o código
// e o do Graphify só mede a documentação.
func splitExpectedFiles(expected []string) (code, docs []string) {
	for _, f := range normalizeUniqueFiles(expected) {
		if strings.EqualFold(filepath.Ext(f), ".md") {
			docs = append(docs, f)
		} else {
			code = append(code, f)
		}
	}
	return code, docs
}

func scoreImpact(impactFiles, expected []string) impactScore {
	impact, want := normalizeUniqueFiles(impactFiles), normalizeUniqueFiles(expected)
	inImpact := map[string]bool{}
	for _, f := range impact {
		inImpact[f] = true
	}
	var s impactScore
	for _, f := range want {
		if inImpact[f] {
			s.Hits++
		}
	}
	if len(want) > 0 {
		s.HasRecall = true
		s.Recall = float64(s.Hits) / float64(len(want))
	}
	if len(impact) > 0 {
		s.HasPrecision = true
		s.Precision = float64(s.Hits) / float64(len(impact))
	}
	return s
}

func formatRatio(v float64, ok bool) string {
	if !ok {
		return ""
	}
	return fmt.Sprintf("%.2f", v)
}

// countFilesOutOfScope conta os arquivos alterados fora da união das listas Arquivos: das Tasks.
// Sem nenhuma Task com lista (plano de nível low), o escopo não é mensurável (ok=false).
func countFilesOutOfScope(changed []string, tasks []planTask, ignorePrefixes []string) (int, bool) {
	inScope := map[string]bool{}
	measurable := false
	for _, t := range tasks {
		if t.HasFilesList {
			measurable = true
		}
		for _, f := range t.Files {
			inScope[strings.TrimPrefix(f, "./")] = true
		}
	}
	if !measurable {
		return 0, false
	}
	n := 0
outer:
	for _, c := range normalizeUniqueFiles(changed) {
		if inScope[c] {
			continue
		}
		for _, pre := range ignorePrefixes {
			if strings.HasPrefix(c, pre) {
				continue outer
			}
		}
		n++
	}
	return n, true
}

func experimentScoreRow(cfg experimentConfig, run experimentRun, res experimentResult) []string {
	codeExpected, docExpected := splitExpectedFiles(cfg.Expected)
	impactFiles, recall, precision := "", "", ""
	if res.ImpactAvailable {
		s := scoreImpact(res.ImpactFiles, codeExpected)
		impactFiles = strconv.Itoa(len(normalizeUniqueFiles(res.ImpactFiles)))
		recall = formatRatio(s.Recall, s.HasRecall)
		precision = formatRatio(s.Precision, s.HasPrecision)
	}
	graphSeconds := ""
	if run.GraphEnabled {
		graphSeconds = fmt.Sprintf("%.1f", res.GraphDuration.Seconds())
	}
	knowledgeFiles, knowledgeRelevant, knowledgeRecall, knowledgePrecision, knowledgeSeconds := "", "", "", "", ""
	if res.KnowledgeAvailable {
		s := scoreImpact(res.KnowledgeFiles, docExpected)
		knowledgeFiles = strconv.Itoa(len(normalizeUniqueFiles(res.KnowledgeFiles)))
		knowledgeRelevant = strconv.Itoa(s.Hits)
		knowledgeRecall = formatRatio(s.Recall, s.HasRecall)
		knowledgePrecision = formatRatio(s.Precision, s.HasPrecision)
	}
	if run.KnowledgeEnabled {
		knowledgeSeconds = fmt.Sprintf("%.1f", res.KnowledgeDuration.Seconds())
	}
	outOfScope := ""
	if n, ok := countFilesOutOfScope(res.Changed, res.Tasks, []string{".makercycle/", run.DocsDir + "/"}); ok {
		outOfScope = strconv.Itoa(n)
	}
	return []string{
		run.RunID, res.FinishedAt.Format(time.RFC3339), cfg.Repo, cfg.Arm, run.Demand, run.Head, run.PlanEffort,
		strconv.FormatBool(run.GraphEnabled), impactFiles, strconv.Itoa(len(cfg.Expected)), recall, precision,
		strconv.Itoa(res.Tokens.Input), strconv.Itoa(res.Tokens.Output), strconv.Itoa(res.Tokens.Total),
		fmt.Sprintf("%.1f", res.Duration.Seconds()), graphSeconds, strconv.Itoa(res.Plan.SpecRounds),
		outOfScope, strconv.Itoa(len(forbiddenPathViolations(res.Changed, res.Forbidden))), res.Status,
		strconv.FormatBool(run.KnowledgeEnabled), knowledgeFiles, strconv.Itoa(len(docExpected)), knowledgeRelevant,
		knowledgeRecall, knowledgePrecision, knowledgeSeconds,
	}
}
