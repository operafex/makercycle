package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/core"
)

// Ponte Go (PRD 3 v1.1, G1): o Graphify ignora .log e .csv, então os logs de execução com falha
// viram Markdown estruturado (RECENT_FAILURES.md) com títulos indexáveis. Só stdlib, sem relógio.

const (
	recentFailuresMaxRuns        = 10
	recentFailuresMaxLogsScanned = 200
	recentFailureReasonMaxRunes  = 280
	recentFailureDemandMaxRunes  = 120
	recentFailureReasonWindow    = 15      // linhas após o 1º veredito
	recentFailuresMaxLineBytes   = 1 << 20 // linha maior encerra a leitura do log, sem erro
	recentFailureNoReason        = "(motivo não registrado no log)"
	recentFailureNoDemand        = "(sem demanda)"
	suiteBlockStart              = "----- INÍCIO: ETAPA 4A"
	suiteBlockEnd                = "----- FIM: ETAPA 4A"
)

var (
	runLogNameRe       = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})_(\d{2})(\d{2})(\d{2})-(.+)\.log$`)
	failureVerdictRe   = regexp.MustCompile(`^(?:SPEC_STATUS|SEC_STATUS|DECISION):\s*(RETRY_EXECUTION|ESCALATE_PLANNER|VULNERABILITY_FOUND|REVISION_REQUIRED)$`)
	logTimestampLineRe = regexp.MustCompile(`^\[\d{2}:\d{2}:\d{2}\]`)
)

type recentFailure struct {
	Date     string   // "AAAA-MM-DD HH:MM" (do nome do arquivo)
	Demand   string   // 1ª linha "Demanda: "; "(sem demanda)"/ausente → slug do arquivo
	LogFile  string   // nome base do log
	Verdicts []string // distintos, na ordem da 1ª ocorrência
	Reason   string   // 1ª linha útil após o 1º veredito; senão "(motivo não registrado no log)"
}

func collapseSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncateRunes(s string, max int, suffix string) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + suffix
}

// parseRunLogFailure extrai vereditos de falha de um log de execução. Devolve ok=false para nome fora do
// padrão ou log sem falha. A saída da suíte de testes (ETAPA 4A) e menções no meio da frase não contam.
func parseRunLogFailure(name string, r io.Reader) (recentFailure, bool, error) {
	m := runLogNameRe.FindStringSubmatch(name)
	if m == nil {
		return recentFailure{}, false, nil
	}
	f := recentFailure{Date: fmt.Sprintf("%s %s:%s", m[1], m[2], m[3]), LogFile: name}
	slug := m[5]

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), recentFailuresMaxLineBytes)
	inSuite, haveDemand, firstVerdictLine := false, false, 0
	for line := 1; sc.Scan(); line++ {
		text := strings.Trim(strings.TrimSpace(sc.Text()), "`*")
		text = strings.TrimSpace(text)
		switch {
		case strings.Contains(text, suiteBlockStart):
			inSuite = true
			continue
		case strings.Contains(text, suiteBlockEnd):
			inSuite = false
			continue
		case inSuite:
			continue
		}
		if !haveDemand {
			if d, ok := strings.CutPrefix(text, "Demanda:"); ok {
				haveDemand = true
				f.Demand = collapseSpaces(d)
				continue
			}
		}
		if vm := failureVerdictRe.FindStringSubmatch(text); vm != nil {
			if firstVerdictLine == 0 {
				firstVerdictLine = line
			}
			if !containsString(f.Verdicts, vm[1]) {
				f.Verdicts = append(f.Verdicts, vm[1])
			}
			continue
		}
		if firstVerdictLine > 0 && f.Reason == "" && line-firstVerdictLine <= recentFailureReasonWindow &&
			text != "" && !logTimestampLineRe.MatchString(text) && !strings.HasPrefix(text, "#") {
			f.Reason = truncateRunes(collapseSpaces(text), recentFailureReasonMaxRunes, "…")
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, bufio.ErrTooLong) {
		return recentFailure{}, false, err
	}
	if len(f.Verdicts) == 0 {
		return recentFailure{}, false, nil
	}
	if f.Demand == "" || f.Demand == recentFailureNoDemand {
		f.Demand = slug
	}
	f.Demand = truncateRunes(f.Demand, recentFailureDemandMaxRunes, "…")
	if f.Reason == "" {
		f.Reason = recentFailureNoReason
	}
	return f, true, nil
}

// collectRecentFailures lê os logs mais recentes (por nome, que embute o timestamp) e devolve até limit
// execuções com falha. Pasta ausente não é erro; symlinks e o log da execução corrente (skipLog) ficam de fora.
func collectRecentFailures(logsDir, skipLog string, limit int) ([]recentFailure, error) {
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && e.Name() != skipLog && runLogNameRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	if len(names) > recentFailuresMaxLogsScanned {
		names = names[:recentFailuresMaxLogsScanned]
	}
	var out []recentFailure
	for _, name := range names {
		if len(out) >= limit {
			break
		}
		f, err := os.Open(filepath.Join(logsDir, name))
		if err != nil {
			return nil, err
		}
		fail, ok, perr := parseRunLogFailure(name, f)
		_ = f.Close()
		if perr != nil {
			return nil, perr
		}
		if ok {
			out = append(out, fail)
		}
	}
	return out, nil
}

// renderRecentFailuresMarkdown é determinístico (sem relógio): o conteúdo entra no carimbo do índice.
func renderRecentFailuresMarkdown(fails []recentFailure) string {
	oneLine := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
	var b strings.Builder
	b.WriteString("# Falhas Recentes do MakerCycle\n\n")
	b.WriteString("> Gerado pelo orquestrador a partir dos logs de execução. Não edite à mão.\n")
	b.WriteString("> Últimas execuções com falha ou retrabalho (RETRY_EXECUTION, ESCALATE_PLANNER, VULNERABILITY_FOUND, REVISION_REQUIRED).\n")
	if len(fails) == 0 {
		b.WriteString("\nNenhuma execução com falha ou retrabalho encontrada nos logs.\n")
		return b.String()
	}
	for _, f := range fails {
		fmt.Fprintf(&b, "\n## %s — %s (%s)\n\n", f.Date, oneLine(f.Demand), strings.Join(f.Verdicts, ", "))
		fmt.Fprintf(&b, "- **Log:** `%s`\n", f.LogFile)
		fmt.Fprintf(&b, "- **Motivo:** %s\n", oneLine(f.Reason))
	}
	return b.String()
}

// writeRecentFailures gera o RECENT_FAILURES.md a partir dos logs e devolve a quantidade de falhas.
func writeRecentFailures(path, logsDir, skipLog string) (int, error) {
	fails, err := collectRecentFailures(logsDir, skipLog, recentFailuresMaxRuns)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	if err := core.WriteFileAtomic(path, []byte(renderRecentFailuresMarkdown(fails)), 0o644); err != nil {
		return 0, err
	}
	return len(fails), nil
}
