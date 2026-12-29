package compare

// ScoreCorrectness = 5 × (0,5 Etapa 4 + 0,3 fração dos testes finais + 0,2 tentativas).
func ScoreCorrectness(m Metrics, final []CheckResult, maxAttempts int) float64 {
	checks := 0.0
	if m.ChecksPassed {
		checks = 1
	}
	tries := 1.0
	if maxAttempts > 1 {
		tries = clamp(float64(maxAttempts-m.Attempts)/float64(maxAttempts-1), 0, 1)
	}
	return 5 * (0.5*checks + 0.3*passedFraction(final) + 0.2*tries)
}

func checkPassed(r CheckResult) bool { return r.ExitCode == 0 && !r.TimedOut }

func passedFraction(rs []CheckResult) float64 {
	if len(rs) == 0 {
		return 1
	}
	n := 0
	for _, r := range rs {
		if checkPassed(r) {
			n++
		}
	}
	return float64(n) / float64(len(rs))
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

var severityPenalty = map[string]float64{"CRITICAL": 2.5, "HIGH": 1.5, "MEDIUM": 0.75, "LOW": 0.25, "UNSPECIFIED": 1.5}

// ScoreSecurity desconta por achado do AUDITOR.
func ScoreSecurity(findings map[string]int) float64 {
	v := 5.0
	for sev, n := range findings {
		v -= severityPenalty[sev] * float64(n)
	}
	return max(v, 0)
}

// ScoreScope perde 1 ponto por arquivo fora do plano; caminho proibido zera.
func ScoreScope(m Metrics) float64 {
	switch {
	case m.ForbiddenTouched:
		return 0
	case !m.ScopeKnown:
		return 5
	}
	return max(5-float64(m.OutOfScope), 0)
}

// positions devolve a posição mín-máx de cada valor presente (1 = melhor); ausente = 0, iguais = 1.
func positions(values []float64, present []bool, higherIsBetter bool) []float64 {
	lo, hi, found := 0.0, 0.0, false
	for i, v := range values {
		if !present[i] {
			continue
		}
		if !found {
			lo, hi, found = v, v, true
		}
		lo, hi = min(lo, v), max(hi, v)
	}
	out := make([]float64, len(values))
	for i, v := range values {
		switch {
		case !present[i]:
		case hi == lo:
			out[i] = 1
		case higherIsBetter:
			out[i] = (v - lo) / (hi - lo)
		default:
			out[i] = (hi - v) / (hi - lo)
		}
	}
	return out
}

// ScoreCost é a média das posições em tokens, tempo e tentativas entre as elegíveis.
func ScoreCost(ms []Metrics) []float64 {
	out := make([]float64, len(ms))
	present := make([]bool, len(ms))
	for i := range present {
		present[i] = true
	}
	for _, get := range []func(Metrics) float64{
		func(m Metrics) float64 { return float64(m.Tokens) },
		func(m Metrics) float64 { return m.Seconds },
		func(m Metrics) float64 { return float64(m.Attempts) },
	} {
		values := make([]float64, len(ms))
		for i, m := range ms {
			values[i] = get(m)
		}
		for i, p := range positions(values, present, false) {
			out[i] += 5 * p / 3
		}
	}
	return out
}

// ScoreSimulations = 70% da fração com saída 0 + 30% da posição nas métricas com direção.
// results[i][j] é o resultado da simulação j na alternativa i.
func ScoreSimulations(sims []Simulation, results [][]CheckResult) []float64 {
	sum := make([]float64, len(results))
	count := 0
	for j, sim := range sims {
		if sim.Better == "" {
			continue
		}
		names := map[string]bool{}
		for _, r := range results {
			if j < len(r) {
				for name := range r[j].Metrics {
					names[name] = true
				}
			}
		}
		for name := range names {
			values, present := make([]float64, len(results)), make([]bool, len(results))
			for i, r := range results {
				if j < len(r) {
					values[i], present[i] = r[j].Metrics[name]
				}
			}
			for i, p := range positions(values, present, sim.Better == "maior") {
				sum[i] += p
			}
			count++
		}
	}
	out := make([]float64, len(results))
	for i, r := range results {
		fraction := passedFraction(r)
		if count == 0 {
			out[i] = 5 * fraction
			continue
		}
		out[i] = 5 * (0.7*fraction + 0.3*sum[i]/float64(count))
	}
	return out
}

// score calcula as notas objetivas das aprovadas.
func (s *session) score() {
	var idx []int
	var ms []Metrics
	var sims [][]CheckResult
	for i, a := range s.st.Alternatives {
		if a.Status == AltApproved {
			idx = append(idx, i)
			ms = append(ms, a.Metrics)
			sims = append(sims, a.Simulations)
		}
	}
	cost, simScores := ScoreCost(ms), ScoreSimulations(s.st.Simulations, sims)
	for n, i := range idx {
		a := &s.st.Alternatives[i]
		a.Scores = map[string]Score{
			critCorrectness: {Value: ScoreCorrectness(a.Metrics, a.FinalChecks, s.maxAttempts())},
			critSecurity:    {Value: ScoreSecurity(a.Metrics.Findings)},
			critScope:       {Value: ScoreScope(a.Metrics)},
			critCost:        {Value: cost[n]},
		}
		if len(s.st.Simulations) > 0 {
			a.Scores[critSims] = Score{Value: simScores[n]}
		}
	}
}
