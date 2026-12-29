package compare

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Comparison é o que o Go lê do COMPARISON.md.
type Comparison struct {
	Scores    map[string]map[string]Score // rótulo → critério → nota
	Kind      string
	Labels    []string
	Take      []TakeItem
	Conflicts []string
	Reason    string
}

var (
	takeRe     = regexp.MustCompile(`^(?i:levar de)\s+([A-Za-z0-9._-]+)\s*:\s*(.*)$`)
	evidenceRe = regexp.MustCompile(`\s*\((?i:evidência|evidencia):\s*(.*)\)\s*$`)
)

// ParseComparison lê as notas de julgamento e o veredito; o erro cita o campo que faltou.
func ParseComparison(content string, criteria []Criterion, eligible []string) (Comparison, error) {
	c := Comparison{Scores: map[string]map[string]Score{}}
	isEligible := map[string]bool{}
	for _, l := range eligible {
		isEligible[l] = true
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if f := pipeFields(line, 4); len(f) == 4 {
			i := findCriterion(criteria, f[0])
			if i < 0 || !criteria[i].Judged {
				continue
			}
			id, label := criteria[i].ID, strings.Trim(f[1], "*` ")
			v, err := strconv.ParseFloat(strings.Replace(f[2], ",", ".", 1), 64)
			valid := err == nil && v >= 0 && v <= 5 && !math.IsNaN(v)
			if !valid || f[3] == "" {
				if !isEligible[label] {
					continue
				}
				if !valid {
					return c, fmt.Errorf("nota inválida em %s da alternativa %s: %q (use 0 a 5)", id, label, f[2])
				}
				return c, fmt.Errorf("evidência vazia em %s da alternativa %s", id, label)
			}
			if c.Scores[label] == nil {
				c.Scores[label] = map[string]Score{}
			}
			c.Scores[label][id] = Score{Value: v, Evidence: f[3]}
			continue
		}
		plain := strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(line, "- "), "**", ""))
		if rest, ok := strings.CutPrefix(plain, "MOTIVO:"); ok {
			c.Reason = strings.TrimSpace(rest)
		} else if rest, ok := strings.CutPrefix(plain, "VEREDITO:"); ok {
			kind, labels, _ := strings.Cut(strings.TrimSpace(rest), " ")
			switch fold(kind) {
			case "vencedor":
				c.Kind, c.Labels = VerdictWinner, []string{strings.TrimRight(strings.TrimSpace(labels), ".")}
			case "combinacao":
				c.Kind, c.Labels = VerdictCombination, nil
				for _, l := range strings.Split(strings.TrimRight(strings.TrimSpace(labels), "."), "+") {
					c.Labels = append(c.Labels, strings.TrimSpace(l))
				}
			case "sem":
				c.Kind, c.Labels = VerdictNone, nil
			}
		} else if m := takeRe.FindStringSubmatch(plain); m != nil {
			t := TakeItem{Label: m[1], What: m[2]}
			if e := evidenceRe.FindStringSubmatch(t.What); e != nil {
				t.What, t.Evidence = strings.TrimSpace(t.What[:len(t.What)-len(e[0])]), strings.TrimSpace(e[1])
			}
			c.Take = append(c.Take, t)
		} else if rest, ok := strings.CutPrefix(plain, "conflito:"); ok {
			c.Conflicts = append(c.Conflicts, strings.TrimSpace(rest))
		}
	}
	for _, label := range eligible {
		for _, cr := range criteria {
			if _, ok := c.Scores[label][cr.ID]; cr.Judged && !ok {
				return c, fmt.Errorf("nota ausente: %s da alternativa %s", cr.ID, label)
			}
		}
	}
	if c.Kind == "" {
		return c, errors.New("linha VEREDITO ausente ou inválida")
	}
	return c, nil
}

// combinationProblem explica por que a combinação proposta não vale ("" = vale).
func combinationProblem(c Comparison, eligible []string, allow bool) string {
	if !allow {
		return "desligada por MC_COMPARE_ALLOW_COMBINATION"
	}
	ok := map[string]bool{}
	for _, l := range eligible {
		ok[l] = true
	}
	items := map[string]int{}
	cited := map[string]bool{}
	for _, l := range c.Labels {
		if !ok[l] || cited[l] {
			return "cita alternativa não aprovada ou repetida: " + l
		}
		cited[l] = true
	}
	if len(cited) < 2 {
		return "cita menos de duas alternativas"
	}
	for _, t := range c.Take {
		if !cited[t.Label] || t.What == "" || t.Evidence == "" {
			return "item sem evidência ou de alternativa fora da combinação"
		}
		items[t.Label]++
	}
	for _, l := range c.Labels {
		if items[l] == 0 {
			return "nada a levar de " + l
		}
	}
	return ""
}

// ResolveVerdict aplica as regras ao veredito do COMPARATOR: o vencedor é sempre o do ranking.
func ResolveVerdict(c Comparison, r Ranking, eligible []string, allowCombination bool) (Verdict, string) {
	if r.Winner == "" {
		return Verdict{Kind: VerdictNone}, ""
	}
	winner := Verdict{Kind: VerdictWinner, Labels: []string{r.Winner}}
	if c.Kind != VerdictCombination {
		return winner, ""
	}
	if why := combinationProblem(c, eligible, allowCombination); why != "" {
		return winner, "combinação ignorada: " + why
	}
	return Verdict{Kind: VerdictCombination, Labels: c.Labels, Take: c.Take, Conflicts: c.Conflicts}, ""
}
