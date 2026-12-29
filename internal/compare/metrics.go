package compare

import (
	"encoding/csv"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/planning"
)

var hunkRe = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+\d+(?:,(\d+))? @@`)

func diffPath(header string) string {
	if i := strings.LastIndex(header, ` "b/`); i >= 0 {
		if p, err := strconv.Unquote(header[i+1:]); err == nil {
			return strings.TrimPrefix(p, "b/")
		}
	}
	if i := strings.LastIndex(header, " b/"); i >= 0 {
		return header[i+3:]
	}
	return ""
}

// PatchStats conta arquivos, linhas e arquivos de teste novos de um patch do git.
func PatchStats(patch string) (files []string, added, removed, tests int) {
	oldLeft, newLeft := 0, 0
	current := ""
	for _, line := range strings.Split(patch, "\n") {
		// "diff --git" nunca é conteúdo de hunk: encerra um hunk que declarou mais linhas do que tem.
		if (oldLeft > 0 || newLeft > 0) && !strings.HasPrefix(line, "diff --git ") {
			switch {
			case strings.HasPrefix(line, "+"):
				added++
				newLeft--
			case strings.HasPrefix(line, "-"):
				removed++
				oldLeft--
			case strings.HasPrefix(line, `\`):
			default:
				oldLeft--
				newLeft--
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			oldLeft, newLeft = 0, 0
			current = diffPath(rest)
			files = append(files, current)
		} else if strings.HasPrefix(line, "new file mode") && knowledge.IsTestFilePath(current) {
			tests++
		} else if m := hunkRe.FindStringSubmatch(line); m != nil {
			oldLeft, newLeft = 1, 1
			if m[1] != "" {
				oldLeft, _ = strconv.Atoi(m[1])
			}
			if m[2] != "" {
				newLeft, _ = strconv.Atoi(m[2])
			}
		}
	}
	return files, added, removed, tests
}

var findingRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+\.)\s+(?:\[(CRITICAL|HIGH|MEDIUM|LOW)\]|\*\*(CRITICAL|HIGH|MEDIUM|LOW)\*\*)`)

// FindingsBySeverity conta os itens "- [SEVERIDADE] ..." do SECURITY_REPORT.md.
func FindingsBySeverity(report string) map[string]int {
	out := map[string]int{}
	for _, line := range strings.Split(report, "\n") {
		if m := findingRe.FindStringSubmatch(line); m != nil {
			out[m[1]+m[2]]++
		}
	}
	if len(out) == 0 && strings.Contains(report, "SEC_STATUS: VULNERABILITY_FOUND") {
		out["UNSPECIFIED"] = 1
	}
	return out
}

// OutOfScope conta os arquivos alterados fora das listas "Arquivos:" do plano; false = plano sem lista.
func OutOfScope(changed []string, plan, docsDir string) (int, bool) {
	var allowed []string
	for _, t := range planning.ParseTasks(plan) {
		allowed = append(allowed, t.Files...)
	}
	if len(allowed) == 0 {
		return 0, false
	}
	docs := strings.Trim(strings.ReplaceAll(docsDir, `\`, "/"), "/") + "/"
	n := 0
next:
	for _, f := range changed {
		if knowledge.IsTestFilePath(f) || strings.HasPrefix(f, docs) || strings.HasPrefix(f, ".makercycle/") {
			continue
		}
		for _, a := range allowed {
			if f == a || (strings.HasSuffix(a, "/") && strings.HasPrefix(f, a)) {
				continue next
			}
		}
		n++
	}
	return n, true
}

// csvByRun lê um CSV e agrupa as linhas por RunID, como mapas coluna → valor.
func csvByRun(path string) (map[string][]map[string]string, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	out := map[string][]map[string]string{}
	for _, row := range rows[1:] {
		m := map[string]string{}
		for i, name := range rows[0] {
			if i < len(row) {
				m[name] = row[i]
			}
		}
		out[m["RunID"]] = append(out[m["RunID"]], m)
	}
	return out, nil
}

// CollectRuns junta as execuções de uma alternativa: soma tokens, durações e rodadas; o desfecho é o da última.
func CollectRuns(runsCSV, eventsCSV string, runIDs []string) (Metrics, error) {
	var m Metrics
	runs, err := csvByRun(runsCSV)
	if err != nil {
		return m, err
	}
	events, err := csvByRun(eventsCSV)
	if err != nil {
		return m, err
	}
	num := func(row map[string]string, col string) int {
		n, _ := strconv.Atoi(strings.TrimSpace(row[col]))
		return n
	}
	for _, id := range runIDs {
		for _, e := range events[id] {
			d, err := strconv.ParseFloat(e["DurationSeconds"], 64)
			if err != nil {
				continue
			}
			m.Seconds += d
			if m.StageSeconds == nil {
				m.StageSeconds = map[string]float64{}
			}
			m.StageSeconds[e["Stage"]] += d
		}
		rows := runs[id]
		for _, row := range rows {
			m.TokensIn += num(row, "TotalTokensIn")
			m.TokensOut += num(row, "TotalTokensOut")
			m.Tokens += num(row, "TotalTokens")
			m.SpecRounds += num(row, "SpecRounds")
			m.Verdict, m.Attempts = row["FinalStatus"], num(row, "TotalAttempts")
		}
		if len(rows) == 0 {
			for _, e := range events[id] {
				m.TokensIn += num(e, "TokensIn")
				m.TokensOut += num(e, "TokensOut")
				m.Tokens += num(e, "TotalTokens")
			}
		}
	}
	return m, nil
}
