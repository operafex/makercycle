package compare

import (
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const estimateRuns = 5

// EstimateTokens é a média de tokens das últimas 5 execuções de ciclo registradas.
func EstimateTokens(runsCSV string) (avg, runs int) {
	f, err := os.Open(runsCSV)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return 0, 0
	}
	col := map[string]int{}
	for i, n := range rows[0] {
		col[n] = i
	}
	get := func(row []string, name string) string {
		if i, ok := col[name]; ok && i < len(row) {
			return row[i]
		}
		return ""
	}
	sum := 0
	for i := len(rows) - 1; i > 0 && runs < estimateRuns; i-- {
		status := get(rows[i], "FinalStatus")
		tokens, _ := strconv.Atoi(get(rows[i], "TotalTokens"))
		if tokens <= 0 || strings.HasPrefix(status, "SETUP_") || status == "ABORTED" || status == "QUOTA_PAUSED" || get(rows[i], "CompareRole") == RoleCompare {
			continue
		}
		sum += tokens
		runs++
	}
	if runs == 0 {
		return 0, 0
	}
	return sum / runs, runs
}

// EstimateLine descreve o custo de comparar n alternativas.
func EstimateLine(n, avg, runs int) string {
	if runs == 0 {
		return fmt.Sprintf("[COMPARAR] %d alternativas: %d ciclos completos, mais a comparação e o ciclo final (sem histórico para estimar o custo)", n, n)
	}
	return fmt.Sprintf("[COMPARAR] %d alternativas × ~%s tokens (média das últimas %d execuções) ≈ %s tokens", n, shortTokens(avg), runs, shortTokens(n*avg))
}
