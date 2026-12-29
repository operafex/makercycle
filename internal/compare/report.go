package compare

import (
	"encoding/csv"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// cell neutraliza quebras de linha e barras para uso em Markdown.
func cell(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	return strings.ReplaceAll(s, "|", `\|`)
}

func clip(s string, max int) string {
	s = cell(s)
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

func number(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

func two(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

func shortTokens(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1_000_000:
		return fmt.Sprintf("%dk", int(math.Round(float64(n)/1000)))
	}
	return strings.Replace(fmt.Sprintf("%.1fM", float64(n)/1_000_000), ".", ",", 1)
}

func duration(seconds float64) string {
	s := int(math.Round(seconds))
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}

func situation(a AltState) string {
	switch a.Status {
	case AltApproved:
		return "aprovada"
	case AltRejected:
		return "reprovada"
	}
	return "não concluída"
}

func weightsOrigin(source string) string {
	switch source {
	case "explicit":
		return "explícitos, definidos pelo usuário"
	case "objective":
		return "derivados do objetivo"
	}
	return "padrão"
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// alerts lista os testes finais e as simulações que falharam.
func alerts(st State) []string {
	var out []string
	for _, a := range st.Alternatives {
		for kind, checks := range map[string][]CheckResult{"teste final": a.FinalChecks, "simulação": a.Simulations} {
			for _, c := range checks {
				if checkPassed(c) {
					continue
				}
				why := fmt.Sprintf("saiu com código %d", c.ExitCode)
				if c.TimedOut {
					why = "estourou o tempo limite"
				}
				out = append(out, fmt.Sprintf("ALERTA: alternativa %s: %s %s %s", a.Label, kind, cell(c.Name), why))
			}
		}
	}
	sort.Strings(out)
	return out
}

func findAlt(st State, label string) (AltState, bool) {
	for _, a := range st.Alternatives {
		if a.Label == label {
			return a, true
		}
	}
	return AltState{}, false
}

// recommendation descreve o veredito em uma frase.
func recommendation(st State) string {
	if st.Winner == "" {
		return "sem veredito: nenhuma alternativa aprovada"
	}
	w, _ := findAlt(st, st.Winner)
	s := fmt.Sprintf("%s (%s/100, margem %s)", st.Winner, number(w.Total), number(st.Margin))
	if st.Verdict.Kind == VerdictCombination {
		s = "combinação " + strings.Join(st.Verdict.Labels, "+") + "; primeira do ranking: " + s
	}
	return s
}

func bullets(b *strings.Builder, lines []string) {
	for _, l := range lines {
		b.WriteString("- " + l + "\n")
	}
}

// RenderMatrixMarkdown gera MATRIZ.md; os totais se refazem só com os pesos e as notas.
func RenderMatrixMarkdown(st State) string {
	var b strings.Builder
	b.WriteString("# Matriz de decisão\n\n")
	fmt.Fprintf(&b, "Pesos: %s. Total = Σ(peso × nota) / 5.\n\n| Critério | Peso |", weightsOrigin(st.WeightsSource))
	for _, a := range st.Alternatives {
		fmt.Fprintf(&b, " %s: %s |", cell(a.Label), cell(a.Name))
	}
	b.WriteString("\n|" + strings.Repeat(" :--- |", 2+len(st.Alternatives)) + "\n")
	for _, c := range st.Weights {
		fmt.Fprintf(&b, "| %s | %s |", cell(c.Name), two(c.Weight))
		for _, a := range st.Alternatives {
			v := "—"
			if s, ok := a.Scores[c.ID]; ok && a.Status == AltApproved {
				v = two(s.Value)
			}
			b.WriteString(" " + v + " |")
		}
		b.WriteString("\n")
	}
	b.WriteString("| **Total** | 100 |")
	for _, a := range st.Alternatives {
		v := "—"
		if a.Status == AltApproved {
			v = two(a.Total)
		}
		b.WriteString(" " + v + " |")
	}
	b.WriteString("\n| Situação | |")
	for _, a := range st.Alternatives {
		b.WriteString(" " + situation(a) + " |")
	}
	b.WriteString("\n\n## Ranking\n\n")
	for i, r := range st.Ranking.Order {
		fmt.Fprintf(&b, "%d. %s (%s)\n", i+1, cell(r.Label), two(r.Total))
	}
	if st.Tiebreak != "" {
		fmt.Fprintf(&b, "\n%s\n", cell(st.Tiebreak))
	}
	b.WriteString("\n## Justificativa dos pesos\n\n")
	for _, c := range st.Weights {
		fmt.Fprintf(&b, "- %s (%s): %s\n", cell(c.Name), two(c.Weight), cell(orDefault(c.Justification, "peso "+weightsOrigin(st.WeightsSource))))
	}
	if a := alerts(st); len(a) > 0 {
		b.WriteString("\n## Alertas\n\n")
		bullets(&b, a)
	}
	return b.String()
}

// RenderMatrixCSV gera MATRIZ.csv.
func RenderMatrixCSV(st State) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	header := []string{"criterio", "peso"}
	for _, a := range st.Alternatives {
		header = append(header, a.Label)
	}
	rows := [][]string{header}
	for _, c := range st.Weights {
		row := []string{c.ID, two(c.Weight)}
		for _, a := range st.Alternatives {
			v := ""
			if s, ok := a.Scores[c.ID]; ok && a.Status == AltApproved {
				v = strconv.FormatFloat(s.Value, 'f', 4, 64)
			}
			row = append(row, v)
		}
		rows = append(rows, row)
	}
	total, status := []string{"total", ""}, []string{"situacao", ""}
	for _, a := range st.Alternatives {
		v := ""
		if a.Status == AltApproved {
			v = two(a.Total)
		}
		total, status = append(total, v), append(status, situation(a))
	}
	if err := w.WriteAll(append(rows, total, status)); err != nil {
		return "", err
	}
	return b.String(), nil
}

// RenderSummary gera RESUMO.md.
func RenderSummary(st State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Resumo da comparação %s\n\n", st.CompareID)
	fmt.Fprintf(&b, "Objetivo do projeto: %s\n\n", cell(orDefault(st.Objective, "não declarado")))
	fmt.Fprintf(&b, "Objetivo da comparação: %s\n\n", cell(orDefault(st.ComparisonGoal, "não declarado")))
	heavy := append([]Criterion{}, st.Weights...)
	sort.SliceStable(heavy, func(i, j int) bool { return heavy[i].Weight > heavy[j].Weight })
	var top []string
	for _, c := range heavy[:min(3, len(heavy))] {
		top = append(top, fmt.Sprintf("%s (%s)", cell(c.Name), two(c.Weight)))
	}
	fmt.Fprintf(&b, "Critérios que mais pesaram: %s. Pesos: %s.\n\n", strings.Join(top, ", "), weightsOrigin(st.WeightsSource))
	fmt.Fprintf(&b, "## Recomendação\n\n%s\n\n", recommendation(st))
	if st.Reason != "" {
		fmt.Fprintf(&b, "Por quê: %s\n\n", cell(st.Reason))
	}
	for _, t := range st.Verdict.Take {
		fmt.Fprintf(&b, "- levar de %s: %s (evidência: %s)\n", t.Label, cell(t.What), cell(t.Evidence))
	}
	for _, c := range st.Verdict.Conflicts {
		fmt.Fprintf(&b, "- conflito esperado: %s\n", cell(c))
	}
	b.WriteString("\n## Alternativas\n\n")
	for _, a := range st.Alternatives {
		line := fmt.Sprintf("- %s: %s — %s", a.Label, cell(a.Name), situation(a))
		if a.Status == AltApproved {
			line += fmt.Sprintf(", %s/100", number(a.Total))
		} else if a.Reason != "" {
			line += ": " + cell(a.Reason)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n## Trade-offs e riscos\n\n")
	for _, a := range st.Alternatives {
		for _, c := range st.Weights {
			if s, ok := a.Scores[c.ID]; ok && c.Judged {
				fmt.Fprintf(&b, "- %s, %s: %s. %s\n", a.Label, cell(c.Name), two(s.Value), clip(s.Evidence, 160))
			}
		}
	}
	if len(st.Ranking.Order) > 1 {
		first, _ := findAlt(st, st.Ranking.Order[0].Label)
		second, _ := findAlt(st, st.Ranking.Order[1].Label)
		var better []string
		for _, c := range st.Weights {
			if second.Scores[c.ID].Value > first.Scores[c.ID].Value {
				better = append(better, cell(c.Name))
			}
		}
		fmt.Fprintf(&b, "\n## Quando %s seria melhor\n\n", second.Label)
		if len(better) == 0 {
			b.WriteString("Não superou a primeira colocada em nenhum critério.\n")
		} else {
			fmt.Fprintf(&b, "Se %s pesassem mais, porque nesses critérios ela se saiu melhor.\n", strings.Join(better, ", "))
		}
	}
	if a := alerts(st); len(a) > 0 {
		b.WriteString("\n## Alertas\n\n")
		bullets(&b, a)
	}
	return b.String()
}

func checkLine(c CheckResult) string {
	s := fmt.Sprintf("%s (`%s`): código %d em %.1f s", cell(c.Name), cell(c.Command), c.ExitCode, c.Seconds)
	if c.TimedOut {
		s += " (tempo esgotado)"
	}
	names := make([]string, 0, len(c.Metrics))
	for n := range c.Metrics {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s += fmt.Sprintf(", %s=%s", cell(n), two(c.Metrics[n]))
	}
	return s
}

// RenderReport gera RELATORIO.md.
func RenderReport(st State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Relatório da comparação %s\n\n", st.CompareID)
	fmt.Fprintf(&b, "- Demanda: %s\n- Commit base: %s\n- Fonte das alternativas: %s\n- Modo: %s\n- Objetivo da comparação: %s\n",
		cell(st.Demand), st.BaseCommit, cell(st.DetectedFrom), st.Mode, cell(orDefault(st.ComparisonGoal, "não declarado")))
	if len(st.Simulations) == 0 {
		b.WriteString("- Simulações: nenhuma simulação declarada\n")
	}
	for _, s := range st.Simulations {
		fmt.Fprintf(&b, "- Simulação %s: `%s` %s\n", s.Name, cell(s.Command), s.Better)
	}
	for _, a := range st.Alternatives {
		m := a.Metrics
		fmt.Fprintf(&b, "\n## Alternativa %s: %s\n\n%s\n\n", a.Label, cell(a.Name), cell(a.Description))
		fmt.Fprintf(&b, "- Situação: %s\n", situation(a))
		if a.Reason != "" {
			fmt.Fprintf(&b, "- Motivo: %s\n", cell(a.Reason))
		}
		fmt.Fprintf(&b, "- Abordagem e artefatos: [PLAN.md](%s/PLAN.md), [alt.patch](%s/alt.patch), [ciclo.log](%s/ciclo.log)\n", a.Label, a.Label, a.Label)
		fmt.Fprintf(&b, "- Execuções: %s\n", strings.Join(a.RunIDs, ", "))
		fmt.Fprintf(&b, "- Veredito do GATE: %s (código %d), %d tentativa(s), %d rodada(s) de plano\n", orDefault(m.Verdict, "—"), m.ExitCode, m.Attempts, m.SpecRounds)
		fmt.Fprintf(&b, "- Diff: %d arquivo(s), +%d −%d, %d teste(s) novo(s), %d fora do escopo\n", m.FilesChanged, m.LinesAdded, m.LinesRemoved, m.TestsAdded, m.OutOfScope)
		fmt.Fprintf(&b, "- Verificação: ALL_CHECKS_PASSED=%v, caminhos proibidos tocados=%v\n", m.ChecksPassed, m.ForbiddenTouched)
		var sevs []string
		for s, n := range m.Findings {
			sevs = append(sevs, fmt.Sprintf("%s=%d", s, n))
		}
		sort.Strings(sevs)
		fmt.Fprintf(&b, "- Segurança: %s\n", orDefault(strings.Join(sevs, ", "), "nenhum achado"))
		fmt.Fprintf(&b, "- Custo: %d tokens (entrada %d, saída %d) em %s\n", m.Tokens, m.TokensIn, m.TokensOut, duration(m.Seconds))
		stages := make([]string, 0, len(m.StageSeconds))
		for s := range m.StageSeconds {
			stages = append(stages, s)
		}
		sort.Strings(stages)
		for _, s := range stages {
			fmt.Fprintf(&b, "  - %s: %s\n", s, duration(m.StageSeconds[s]))
		}
		for _, c := range a.FinalChecks {
			b.WriteString("- Teste final: " + checkLine(c) + "\n")
		}
		for _, c := range a.Simulations {
			b.WriteString("- Simulação: " + checkLine(c) + "\n")
		}
	}
	if len(st.Warnings) > 0 {
		b.WriteString("\n## Avisos\n\n")
		for _, w := range st.Warnings {
			b.WriteString("- " + cell(w) + "\n")
		}
	}
	b.WriteString("\n## Metodologia e limitações\n\n" +
		"- Notas de 0 a 5. Correção, segurança, escopo, custo e simulações são calculadas pelo programa; manutenibilidade, risco e critérios extras vêm do COMPARATOR, com evidência.\n" +
		"- Total = Σ(peso × nota) / 5. Só alternativas aprovadas concorrem.\n" +
		"- As alternativas rodam uma de cada vez, do mesmo commit e com a mesma configuração.\n" +
		"- Testes finais e simulações rodam na sua máquina, uma vez, com os comandos declarados.\n")
	return b.String()
}

// TerminalSummary é o resumo curto impresso ao fim da comparação.
func TerminalSummary(st State) string {
	lines := []string{"[COMPARAR] Resultado de " + st.CompareID, "alternativa | situação | total | tokens | tempo"}
	for i, a := range st.Alternatives {
		if i == 4 {
			lines = append(lines, fmt.Sprintf("… mais %d (ver MATRIZ.md)", len(st.Alternatives)-i))
			break
		}
		total := "—"
		if a.Status == AltApproved {
			total = number(a.Total)
		}
		lines = append(lines, fmt.Sprintf("%s %s | %s | %s | %s | %s", a.Label, clip(a.Name, 30), situation(a), total, shortTokens(a.Metrics.Tokens), duration(a.Metrics.Seconds)))
	}
	lines = append(lines, "Objetivo: "+clip(orDefault(st.ComparisonGoal, orDefault(st.Objective, "não declarado")), 100),
		"Recomendação: "+recommendation(st))
	if st.Reason != "" {
		lines = append(lines, "Motivo: "+clip(st.Reason, 120))
	}
	if a := alerts(st); len(a) > 0 {
		lines = append(lines, fmt.Sprintf("%s (%d alerta(s) no RESUMO.md)", clip(a[0], 100), len(a)))
	}
	return strings.Join(append(lines, "Pasta: "+st.Dir), "\n") + "\n"
}

// writeReports grava os arquivos de saída da pasta da comparação, sempre redigidos.
func (s *session) writeReports() error {
	csv, err := RenderMatrixCSV(s.st)
	if err != nil {
		return err
	}
	report := RenderReport(s.st)
	files := map[string]string{"RESUMO.md": RenderSummary(s.st), "MATRIZ.md": RenderMatrixMarkdown(s.st), "MATRIZ.csv": csv}
	if diagnosis, err := core.ReadFile(under(s.d.MainDir, ComparisonPath)); err == nil && len(s.eligible()) > 0 {
		report += "\n## Diagnóstico do COMPARATOR\n\n" + diagnosis
		files["COMPARISON.md"] = diagnosis
	}
	files["RELATORIO.md"] = report
	for name, content := range files {
		if err := writeFile(under(s.d.MainDir, s.st.Dir+"/"+name), s.redact([]byte(content))); err != nil {
			return fmt.Errorf("gravando %s: %w", name, err)
		}
	}
	return nil
}
