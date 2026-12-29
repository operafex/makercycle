package compare

import (
	"fmt"
	"math"
	"sort"
)

const epsilon = 1e-9

// Total é Σ(peso × nota) / 5, em pontos de 100.
func Total(criteria []Criterion, scores map[string]Score) float64 {
	t := 0.0
	for _, c := range criteria {
		t += c.Weight * scores[c.ID].Value / 5
	}
	return t
}

// Rank ordena as aprovadas. Diferença menor que minMargin é empate técnico; no automático ele é desfeito
// pelo critério de maior peso, depois Correção e depois menos tokens.
func Rank(criteria []Criterion, alts []AltState, minMargin float64, auto bool) Ranking {
	var r Ranking
	var eligible []AltState
	for _, a := range alts {
		if a.Status == AltApproved {
			a.Total = Total(criteria, a.Scores)
			eligible = append(eligible, a)
		}
	}
	if len(eligible) == 0 {
		return r
	}
	sort.SliceStable(eligible, func(i, j int) bool { return eligible[i].Total > eligible[j].Total+epsilon })
	if len(eligible) > 1 {
		r.Margin = math.Round((eligible[0].Total-eligible[1].Total)*100) / 100
		r.Tie = r.Margin < minMargin-epsilon
	}
	if r.Tie && auto {
		top := eligible[0].Total
		heaviest := criteria[0]
		for _, c := range criteria {
			if c.Weight > heaviest.Weight {
				heaviest = c
			}
		}
		keys := func(a AltState) []float64 {
			return []float64{a.Scores[heaviest.ID].Value, a.Scores[critCorrectness].Value, -float64(a.Metrics.Tokens)}
		}
		best := 0
		for i := 1; i < len(eligible) && top-eligible[i].Total < minMargin-epsilon; i++ {
			a, b := keys(eligible[i]), keys(eligible[best])
			for k := range a {
				if math.Abs(a[k]-b[k]) > epsilon {
					if a[k] > b[k] {
						best = i
					}
					break
				}
			}
		}
		chosen := eligible[best]
		eligible = append(eligible[:best], eligible[best+1:]...)
		eligible = append([]AltState{chosen}, eligible...)
		r.Tiebreak = fmt.Sprintf("empate técnico: %s vence pelo critério de maior peso (%s), depois Correção e menos tokens", chosen.Label, heaviest.ID)
	}
	for _, a := range eligible {
		r.Order = append(r.Order, RankEntry{Label: a.Label, Total: a.Total})
	}
	r.Winner = r.Order[0].Label
	return r
}
