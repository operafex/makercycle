package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Parser de Tasks/Arquivos do PLAN.md e métricas estruturais do plano (telemetria).
// O Go só mede; o escopo de escrita é verificado pelos agentes (MAKER/AUDITOR/GATEKEEPER).
// Referência: docs/references/prd-1-makercycle-v2.2.md (P2, P3, P5)

type planTask struct {
	Title        string   // texto do heading sem os '#' (ex.: "Task 1: Parser")
	Files        []string // nil quando não há arquivos
	HasFilesList bool     // rótulo Arquivos: presente (mesmo vazio)
}

type planTelemetry struct {
	Effort                            planEffort // "" = execução sem plano (ex.: -setup)
	Tasks, TasksOverLimit, SpecRounds int
}

var (
	planTaskHeadingRe = regexp.MustCompile(`^(#{2,4})\s+(Task\s+\d+\b.*)$`)
	planAnyHeadingRe  = regexp.MustCompile(`^(#{1,6})\s`)
	planFilesLabelRe  = regexp.MustCompile(`^\s*(?:[-*+]\s+)?(?:\*\*|__)?Arquivos(?:\*\*|__)?\s*:\s*(?:\*\*|__)?\s*(.*)$`)
	planFileItemRe    = regexp.MustCompile(`^\s*[-*+]\s+(.+)$`)
	planBackticksRe   = regexp.MustCompile("`([^`]*)`")
)

// firstPathToken extrai o caminho de um item: 1º trecho entre crases, senão o 1º campo.
func firstPathToken(s string) string {
	if m := planBackticksRe.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1])
	}
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

// inlinePaths extrai os caminhos do resto de uma linha "Arquivos: ...".
func inlinePaths(rest string) []string {
	if strings.Contains(rest, "`") {
		var out []string
		for _, m := range planBackticksRe.FindAllStringSubmatch(rest, -1) {
			out = append(out, strings.TrimSpace(m[1]))
		}
		return out
	}
	var out []string
	for _, piece := range strings.Split(rest, ",") {
		if f := strings.Fields(piece); len(f) > 0 {
			out = append(out, f[0])
		}
	}
	return out
}

// isCheckboxItem informa se o item de lista é um checkbox ([ ], [x], [X]), e não um arquivo.
func isCheckboxItem(item string) bool {
	return strings.HasPrefix(item, "[ ]") || strings.HasPrefix(item, "[x]") || strings.HasPrefix(item, "[X]")
}

// addPlanFile normaliza (remove "./", descarta vazios) e deduplica preservando a ordem.
func addPlanFile(files []string, path string) []string {
	path = strings.TrimPrefix(strings.TrimSpace(path), "./")
	if path == "" {
		return files
	}
	for _, f := range files {
		if f == path {
			return files
		}
	}
	return append(files, path)
}

// parsePlanTasks lê as Tasks (headings "## Task N", "### Task N" ou "#### Task N") do PLAN.md e a lista
// Arquivos: de cada uma. Sem nenhuma Task devolve nil.
func parsePlanTasks(content string) []planTask {
	content = strings.TrimPrefix(content, "\uFEFF")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")

	var tasks []planTask
	inTask, collecting, labelSeen := false, false, false
	level := 0

	for _, line := range strings.Split(content, "\n") {
		if m := planTaskHeadingRe.FindStringSubmatch(line); m != nil {
			tasks = append(tasks, planTask{Title: strings.TrimSpace(m[2])})
			inTask, collecting, labelSeen, level = true, false, false, len(m[1])
			continue
		}
		if m := planAnyHeadingRe.FindStringSubmatch(line); m != nil {
			if inTask && len(m[1]) <= level {
				inTask, collecting = false, false
			}
			continue
		}
		if !inTask {
			continue
		}
		cur := &tasks[len(tasks)-1]

		if m := planFilesLabelRe.FindStringSubmatch(line); m != nil {
			collecting = false
			if labelSeen {
				continue
			}
			labelSeen = true
			cur.HasFilesList = true
			if rest := strings.TrimSpace(m[1]); rest != "" {
				for _, p := range inlinePaths(rest) {
					cur.Files = addPlanFile(cur.Files, p)
				}
			}
			collecting = true
			continue
		}
		if !collecting {
			continue
		}
		m := planFileItemRe.FindStringSubmatch(line)
		if m == nil || isCheckboxItem(strings.TrimSpace(m[1])) {
			collecting = false
			continue
		}
		cur.Files = addPlanFile(cur.Files, firstPathToken(m[1]))
	}
	return tasks
}

// countTasksOverLimit conta as Tasks com mais de maxFiles arquivos; maxFiles <= 0 = sem limite rígido.
func countTasksOverLimit(tasks []planTask, maxFiles int) int {
	if maxFiles <= 0 {
		return 0
	}
	n := 0
	for _, t := range tasks {
		if len(t.Files) > maxFiles {
			n++
		}
	}
	return n
}

// collectPlanTelemetry consolida as métricas estruturais do plano.
func collectPlanTelemetry(planContent string, effort planEffort, maxFiles, specRounds int) planTelemetry {
	tasks := parsePlanTasks(planContent)
	return planTelemetry{
		Effort:         effort,
		Tasks:          len(tasks),
		TasksOverLimit: countTasksOverLimit(tasks, maxFiles),
		SpecRounds:     specRounds,
	}
}

// collectPlanTelemetryAt lê o PLAN.md em path; qualquer erro de leitura equivale a plano vazio.
func collectPlanTelemetryAt(path string, effort planEffort, maxFiles, specRounds int) planTelemetry {
	data, err := os.ReadFile(path)
	if err != nil {
		data = nil
	}
	return collectPlanTelemetry(string(data), effort, maxFiles, specRounds)
}

// csvFields devolve as 4 colunas de runs.csv (PlanEffort, PlanTasks, PlanTasksOverLimit, SpecRounds);
// sem nível (execução sem plano) as quatro ficam vazias.
func (p planTelemetry) csvFields() []string {
	if p.Effort == "" {
		return []string{"", "", "", ""}
	}
	return []string{string(p.Effort), strconv.Itoa(p.Tasks), strconv.Itoa(p.TasksOverLimit), strconv.Itoa(p.SpecRounds)}
}
