package telemetry

import (
	"fmt"
	"strconv"
	"strings"
)

// compareRoleDiagnosis é a linha de runs.csv da própria comparação: tem tokens, mas não é um ciclo.
const compareRoleDiagnosis = "compare"

// cycleRuns tira as linhas que não são ciclos, para as contagens dos KPIs.
func cycleRuns(runs []telemetryRun) []telemetryRun {
	out := make([]telemetryRun, 0, len(runs))
	for _, r := range runs {
		if r.CompareRole != compareRoleDiagnosis {
			out = append(out, r)
		}
	}
	return out
}

type comparisonRow struct {
	date, id, winner, margin, mode string
	alternatives                   []string
	tokens                         int
}

// noteValue lê "chave=valor" da nota da linha de comparação ("vencedor=B; margem=9.0; modo=auto").
func noteValue(note, key string) string {
	for _, part := range strings.Split(note, ";") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok && k == key {
			return v
		}
	}
	return ""
}

// comparisonsSection resume uma linha por comparação; vazia quando não há nenhuma. sorted vem do mais recente.
func comparisonsSection(sorted []telemetryRun) string {
	byID := map[string]*comparisonRow{}
	var order []*comparisonRow
	// Do mais antigo para o mais recente: a última decisão registrada é a que vale.
	for i := len(sorted) - 1; i >= 0; i-- {
		r := sorted[i]
		if r.CompareID == "" {
			continue
		}
		row := byID[r.CompareID]
		if row == nil {
			row = &comparisonRow{id: r.CompareID, date: telemetryDateCell(r.Timestamp)}
			byID[r.CompareID] = row
			order = append(order, row)
		}
		row.tokens += r.Tokens
		if r.CompareRole == "alt" && !strings.Contains(", "+strings.Join(row.alternatives, ", ")+", ", ", "+r.Alternative+", ") {
			row.alternatives = append(row.alternatives, r.Alternative)
		}
		for dst, key := range map[*string]string{&row.winner: "vencedor", &row.margin: "margem", &row.mode: "modo"} {
			if v := noteValue(r.Note, key); r.CompareRole == compareRoleDiagnosis && v != "" {
				*dst = v
			}
		}
	}
	if len(order) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Comparações\n\n| Data | Comparação | Alternativas | Vencedora | Margem | Tokens Totais | Modo |\n")
	b.WriteString("|" + strings.Repeat(" :--- |", 7) + "\n")
	for i := len(order) - 1; i >= 0; i-- {
		r := order[i]
		cells := []string{mdCell(r.date), mdCell(r.id), mdCell(strings.Join(r.alternatives, ", ")), mdCell(orDash(r.winner)),
			mdCell(orDash(r.margin)), strconv.Itoa(r.tokens), mdCell(orDash(r.mode))}
		fmt.Fprintf(&b, "| %s |\n", strings.Join(cells, " | "))
	}
	b.WriteString("\n")
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
