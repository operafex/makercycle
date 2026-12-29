package compare

import (
	"math"
	"testing"
)

// ---------------------------------------------------------------------------
// Notas objetivas, pesos e ranking (R2.6, R3.2, R3.4, R3.5). Ver TEST_CASES.md: SC-*, WG-*, RK-*
// ---------------------------------------------------------------------------

func near(a, b float64) bool { return math.Abs(a-b) < 0.011 }

func nearAll(got, want []float64) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !near(got[i], want[i]) {
			return false
		}
	}
	return true
}

// SC-H1: Correção = 5 × (0,5 Etapa 4 + 0,3 fração dos testes finais + 0,2 tentativas).
func TestScoreCorrectness(t *testing.T) {
	ok, bad := CheckResult{}, CheckResult{ExitCode: 1}
	for name, c := range map[string]struct {
		m     Metrics
		final []CheckResult
		max   int
		want  float64
	}{
		"tudo certo na 1ª":        {Metrics{ChecksPassed: true, Attempts: 1}, []CheckResult{ok, ok}, 3, 5},
		"um teste final falhou":   {Metrics{ChecksPassed: true, Attempts: 1}, []CheckResult{ok, bad}, 3, 4.25},
		"timeout conta como erro": {Metrics{ChecksPassed: true, Attempts: 1}, []CheckResult{{TimedOut: true}}, 3, 3.5},
		"2ª de 3 tentativas":      {Metrics{ChecksPassed: true, Attempts: 2}, []CheckResult{ok}, 3, 4.5},
		"última tentativa":        {Metrics{ChecksPassed: true, Attempts: 3}, []CheckResult{ok}, 3, 4},
		"máximo de 1 tentativa":   {Metrics{ChecksPassed: true, Attempts: 1}, nil, 1, 5},
		"Etapa 4 vermelha":        {Metrics{Attempts: 1}, []CheckResult{ok}, 3, 2.5},
	} {
		if got := ScoreCorrectness(c.m, c.final, c.max); !near(got, c.want) {
			t.Errorf("%s = %v; want %v", name, got, c.want)
		}
	}
}

// SC-H2: Segurança desconta por severidade e nunca fica negativa.
func TestScoreSecurity(t *testing.T) {
	for _, c := range []struct {
		f    map[string]int
		want float64
	}{{nil, 5}, {map[string]int{"CRITICAL": 1}, 2.5}, {map[string]int{"HIGH": 1, "MEDIUM": 2}, 2}, {map[string]int{"LOW": 2}, 4.5},
		{map[string]int{"UNSPECIFIED": 1}, 3.5}, {map[string]int{"CRITICAL": 9}, 0}} {
		if got := ScoreSecurity(c.f); !near(got, c.want) {
			t.Errorf("%v = %v; want %v", c.f, got, c.want)
		}
	}
}

// SC-H3: Aderência perde 1 ponto por arquivo fora do escopo; caminho proibido zera; plano sem lista não pune.
func TestScoreScope(t *testing.T) {
	for _, c := range []struct {
		m    Metrics
		want float64
	}{{Metrics{ScopeKnown: true}, 5}, {Metrics{ScopeKnown: true, OutOfScope: 2}, 3}, {Metrics{ScopeKnown: true, OutOfScope: 9}, 0},
		{Metrics{OutOfScope: 4}, 5}, {Metrics{ScopeKnown: true, ForbiddenTouched: true}, 0}} {
		if got := ScoreScope(c.m); !near(got, c.want) {
			t.Errorf("%+v = %v; want %v", c.m, got, c.want)
		}
	}
}

// SC-H4: Custo é a média das posições mín-máx de tokens, tempo e tentativas; valores iguais valem a nota cheia.
func TestScoreCost(t *testing.T) {
	got := ScoreCost([]Metrics{{Tokens: 100, Seconds: 10, Attempts: 1}, {Tokens: 200, Seconds: 20, Attempts: 1}, {Tokens: 150, Seconds: 15, Attempts: 1}})
	if !nearAll(got, []float64{5, 1.67, 3.33}) {
		t.Errorf("custo = %v", got)
	}
	if got := ScoreCost([]Metrics{{Tokens: 7, Seconds: 1, Attempts: 2}}); !nearAll(got, []float64{5}) {
		t.Errorf("única alternativa = %v", got)
	}
}

// SC-H5: Simulações = 70% da fração com saída 0 + 30% da posição nas métricas com direção (critério 34).
func TestScoreSimulations(t *testing.T) {
	lat := func(exit int, v float64) CheckResult {
		return CheckResult{ExitCode: exit, Metrics: map[string]float64{"ms": v}}
	}
	carga := func(exit int) CheckResult { return CheckResult{ExitCode: exit} }
	results := [][]CheckResult{{carga(0), lat(0, 10)}, {carga(0), lat(0, 20)}, {carga(1), lat(0, 15)}}
	sims := []Simulation{{Name: "carga"}, {Name: "lat", Better: "menor"}}
	if got := ScoreSimulations(sims, results); !nearAll(got, []float64{5, 3.5, 2.5}) {
		t.Errorf("menor = %v", got)
	}
	sims[1].Better = "maior"
	if got := ScoreSimulations(sims, results); !nearAll(got, []float64{3.5, 5, 2.5}) {
		t.Errorf("maior = %v", got)
	}
	sims[1].Better = ""
	if got := ScoreSimulations(sims, results); !nearAll(got, []float64{5, 5, 2.5}) {
		t.Errorf("sem direção só a fração conta: %v", got)
	}
	// A simulação falhou antes de imprimir a métrica: posição zero, não a melhor.
	sims[1].Better = "menor"
	missing := [][]CheckResult{{carga(0), lat(0, 10)}, {carga(0), {ExitCode: 1}}}
	if got := ScoreSimulations(sims, missing); !nearAll(got, []float64{5, 1.75}) {
		t.Errorf("métrica ausente = %v", got)
	}
}

func weightOf(cs []Criterion, id string) float64 {
	for _, c := range cs {
		if c.ID == id {
			return c.Weight
		}
	}
	return -1
}

func sumWeights(cs []Criterion) (s float64) {
	for _, c := range cs {
		s += c.Weight
	}
	return s
}

// WG-H1: tabela de R3.2 e reescala com simulações (critério 35).
func TestDefaultCriteria(t *testing.T) {
	for with, want := range map[bool]map[string]float64{
		false: {"correcao": 30, "seguranca": 15, "escopo": 15, "custo": 10, "manutenibilidade": 20, "risco": 10, "simulacoes": -1},
		true:  {"correcao": 25.5, "seguranca": 12.75, "escopo": 12.75, "custo": 8.5, "manutenibilidade": 17, "risco": 8.5, "simulacoes": 15},
	} {
		cs := DefaultCriteria(with)
		for id, w := range want {
			if got := weightOf(cs, id); !near(got, w) {
				t.Errorf("simulações=%v: %s = %v; want %v", with, id, got, w)
			}
		}
		if !near(sumWeights(cs), 100) {
			t.Errorf("soma = %v", sumWeights(cs))
		}
		for _, c := range cs {
			if c.Judged != (c.ID == "manutenibilidade" || c.ID == "risco") {
				t.Errorf("%s: Judged = %v", c.ID, c.Judged)
			}
		}
	}
}

// WG-H2: pesos explícitos por chave ou seção, com acento ou nome completo, normalizados para 100 (critério 10).
func TestExplicitWeights(t *testing.T) {
	base := DefaultCriteria(false)
	for name, raw := range map[string]string{
		"chave": "correção=60, segurança=0,escopo=0,custo=0,manutenibilidade=40,risco=0",
		"seção": "Texto.\n\n- Correção e testes: 60\n- seguranca: 0\n- escopo: 0\n- custo: 0\n- Manutenibilidade e simplicidade: 40\n- risco: 0\n",
	} {
		cs, err := ExplicitWeights(raw, base)
		if err != nil || weightOf(cs, "correcao") != 60 || weightOf(cs, "manutenibilidade") != 40 || weightOf(cs, "risco") != 0 {
			t.Errorf("%s = %+v, %v", name, cs, err)
		}
	}
	cs, err := ExplicitWeights("correcao=45", base) // 45 + 70 dos demais padrões = 115
	if err != nil || !near(sumWeights(cs), 100) || !near(weightOf(cs, "correcao"), 39.13) || !near(weightOf(cs, "risco"), 8.7) {
		t.Errorf("normalização = %+v, %v", cs, err)
	}
	if weightOf(base, "correcao") != 30 {
		t.Error("a lista de entrada não pode ser alterada")
	}
	if _, err := ExplicitWeights("correcao=50,simulacoes=50", base); err != nil {
		t.Errorf("peso de simulações sem simulações declaradas é ignorado: %v", err)
	}
	for _, raw := range []string{"velocidade=10", "correcao=-1", "correcao=abc", "correcao=NaN", "correcao=0,seguranca=0,escopo=0,custo=0,manutenibilidade=0,risco=0"} {
		if _, err := ExplicitWeights(raw, base); err == nil {
			t.Errorf("%q: esperava erro", raw)
		}
	}
}

const weightsOK = "OBJETIVO: Plataforma de pagamentos; escolher o cache mais seguro.\n" +
	"PESO | correcao | 25 | dinheiro não pode errar\nPESO | seguranca | 30 | dados sensíveis\nPESO | escopo | 10 | ok\n" +
	"PESO | custo | 5 | ok\nPESO | manutenibilidade | 15 | ok\nPESO | risco | 15 | ok\n"

// WG-H3: resposta do COMPARATOR em modo pesos: objetivo, justificativas e até 2 critérios extras (critérios 28 e 29).
func TestParseWeightsReply(t *testing.T) {
	base := DefaultCriteria(false)
	cs, obj, err := ParseWeightsReply(weightsOK, base)
	if err != nil || weightOf(cs, "seguranca") != 30 || !near(sumWeights(cs), 100) || obj != "Plataforma de pagamentos; escolher o cache mais seguro." {
		t.Fatalf("= %+v, %q, %v", cs, obj, err)
	}
	for _, c := range cs {
		if c.Justification == "" {
			t.Errorf("%s sem justificativa", c.ID)
		}
	}
	cs, _, err = ParseWeightsReply(weightsOK+"EXTRA | legado | Compatibilidade com o legado | 8 | clientes antigos\n", base)
	if err != nil || !near(sumWeights(cs), 100) || !near(weightOf(cs, "legado"), 7.41) || !cs[len(cs)-1].Judged || cs[len(cs)-1].Description != "Compatibilidade com o legado" {
		t.Errorf("critério extra com soma 108 = %+v, %v", cs, err)
	}
	extra := func(id, w string) string { return "EXTRA | " + id + " | d | " + w + " | j\n" }
	for name, reply := range map[string]string{
		"soma 111":         weightsOK + extra("legado", "11"),
		"três extras":      weightsOK + extra("x1", "5") + extra("x2", "5") + extra("x3", "5"),
		"extra repetido":   weightsOK + extra("custo", "5"),
		"abaixo de 5":      replaceOnce(weightsOK, "| 5 |", "| 4 |"),
		"acima de 40":      replaceOnce(weightsOK, "| 30 |", "| 41 |"),
		"critério ausente": replaceOnce(weightsOK, "PESO | custo | 5 | ok\n", ""),
		"sem objetivo":     replaceOnce(weightsOK, "OBJETIVO:", "OBJ:"),
		"vazia":            "",
	} {
		if _, _, err := ParseWeightsReply(reply, base); err == nil {
			t.Errorf("%s: esperava erro", name)
		}
	}
}

func replaceOnce(s, old, new string) string {
	for i := 0; i+len(old) <= len(s); i++ {
		if s[i:i+len(old)] == old {
			return s[:i] + new + s[i+len(old):]
		}
	}
	panic("trecho ausente: " + old)
}

// WG-E1: sem seção de objetivo nem visão geral não há texto para derivar pesos; o plano da tarefa não conta.
func TestObjectiveText(t *testing.T) {
	if got := ObjectiveText([]Source{{Name: "-task", Text: "criar cache"}}, "# Contexto\n\n## 2. Pastas\n\nx\n"); got != "" {
		t.Errorf("sem objetivo declarado = %q", got)
	}
	got := ObjectiveText([]Source{{Name: "r.md", Text: refABC}}, "## 1. Visão Geral & Stack\n\nPagamentos com dados sensíveis.\n")
	if !containsAll(got, "Reduzir latência.", "Pagamentos com dados sensíveis.") {
		t.Errorf("objetivo = %q", got)
	}
}

func rankAlt(label, status string, tokens int, correcao, manut float64) AltState {
	return AltState{Alternative: Alternative{Label: label}, Status: status, Metrics: Metrics{Tokens: tokens},
		Scores: map[string]Score{"correcao": {Value: correcao}, "manutenibilidade": {Value: manut}}}
}

func twoCriteria(correcao, manut float64) []Criterion {
	return []Criterion{{ID: "correcao", Weight: correcao}, {ID: "manutenibilidade", Weight: manut, Judged: true}}
}

// RK-H1: total ponderado em 100 pontos, só com pesos e notas.
func TestTotal(t *testing.T) {
	if got := Total(twoCriteria(60, 40), map[string]Score{"correcao": {Value: 5}, "manutenibilidade": {Value: 2.5}}); !near(got, 80) {
		t.Errorf("total = %v; want 80", got)
	}
}

// RK-H2: vence o maior total; a reprovada nunca concorre (critério 11).
func TestRankEligibility(t *testing.T) {
	alts := []AltState{rankAlt("A", AltApproved, 10, 3, 3), rankAlt("B", AltApproved, 10, 5, 4), rankAlt("C", AltRejected, 1, 5, 5)}
	r := Rank(twoCriteria(60, 40), alts, 5, true)
	if r.Winner != "B" || r.Tie || r.Tiebreak != "" || !near(r.Margin, 32) || len(r.Order) != 2 || r.Order[0].Label != "B" {
		t.Errorf("ranking = %+v", r)
	}
	if r := Rank(twoCriteria(60, 40), alts[2:], 5, true); r.Winner != "" || len(r.Order) != 0 {
		t.Errorf("nenhuma aprovada = %+v", r)
	}
	if r := Rank(twoCriteria(60, 40), alts[:1], 5, true); r.Winner != "A" || r.Tie {
		t.Errorf("única aprovada = %+v", r)
	}
}

// RK-E1: empate técnico no automático: critério de maior peso, depois Correção, depois tokens (critérios 11 e 31).
func TestRankTiebreak(t *testing.T) {
	alts := []AltState{rankAlt("A", AltApproved, 10, 4, 5), rankAlt("B", AltApproved, 10, 5, 4)}
	if r := Rank(twoCriteria(55, 45), alts, 5, true); r.Winner != "B" || !r.Tie || r.Tiebreak == "" { // 89 × 91
		t.Errorf("Correção pesa mais = %+v", r)
	}
	if r := Rank(twoCriteria(45, 55), alts, 5, true); r.Winner != "A" || !r.Tie || r.Tiebreak == "" { // 91 × 89
		t.Errorf("Manutenibilidade pesa mais = %+v", r)
	}
	// O critério de maior peso decide mesmo contra o total ligeiramente maior.
	three := append(twoCriteria(40, 30), Criterion{ID: "custo", Weight: 30})
	x, y := rankAlt("A", AltApproved, 10, 4, 5), rankAlt("B", AltApproved, 10, 4.5, 4)
	x.Scores["custo"], y.Scores["custo"] = Score{Value: 4}, Score{Value: 4}
	if r := Rank(three, []AltState{x, y}, 5, true); r.Winner != "B" { // 86 × 84
		t.Errorf("desempate pelo maior peso = %+v", r)
	}
	if r := Rank(three, []AltState{x, y}, 5, false); r.Winner != "A" || !r.Tie || r.Tiebreak != "" {
		t.Errorf("no manual o empate só é informado = %+v", r)
	}
	same := []AltState{rankAlt("A", AltApproved, 20, 4, 4), rankAlt("B", AltApproved, 10, 4, 4)}
	if r := Rank(twoCriteria(60, 40), same, 5, true); r.Winner != "B" {
		t.Errorf("notas iguais: menos tokens = %+v", r)
	}
	if r := Rank(twoCriteria(50, 50), []AltState{rankAlt("A", AltApproved, 1, 4, 4), rankAlt("B", AltApproved, 9, 4.5, 4)}, 5, true); !near(r.Margin, 5) || r.Tie {
		t.Errorf("diferença igual à margem não é empate = %+v", r)
	}
}
