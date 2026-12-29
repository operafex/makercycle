package compare

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Resposta do COMPARATOR e veredito (R3.3, R3.6). Ver TEST_CASES.md: CP-*
// ---------------------------------------------------------------------------

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}

const comparisonOK = "# Diagnóstico\n\nTexto livre | com barra.\n\n" +
	"manutenibilidade | A | 4 | PLAN.md: \"um pacote novo\"\n| risco | A | 3.5 | DECISION.md: \"reversível | sem migração\" |\n" +
	"manutenibilidade | B | 2 | alt.patch: \"três camadas\"\nrisco | B | 5 | PLAN.md: \"flag\"\n\n" +
	"MOTIVO: A é mais simples.\nVEREDITO: vencedor A\n"

// CP-H1: notas de julgamento com evidência; barras dentro da evidência são preservadas.
func TestParseComparison(t *testing.T) {
	c, err := ParseComparison(comparisonOK, DefaultCriteria(false), []string{"A", "B"})
	if err != nil {
		t.Fatal(err)
	}
	if s := c.Scores["A"]["risco"]; s.Value != 3.5 || !strings.Contains(s.Evidence, "reversível | sem migração") {
		t.Errorf("risco de A = %+v", s)
	}
	if c.Scores["B"]["manutenibilidade"].Value != 2 || c.Kind != VerdictWinner || c.Reason != "A é mais simples." {
		t.Errorf("= %+v", c)
	}
	// Uma nota para critério objetivo é ignorada: só o Go calcula essas.
	c, err = ParseComparison(comparisonOK+"correcao | A | 0 | x\n", DefaultCriteria(false), []string{"A", "B"})
	if _, ok := c.Scores["A"]["correcao"]; err != nil || ok {
		t.Errorf("critério objetivo aceito do LLM: %+v, %v", c.Scores["A"], err)
	}
}

// CP-X1: nota ausente, fora da faixa ou sem evidência é erro que diz o campo (critério 9).
func TestParseComparisonErrors(t *testing.T) {
	for name, c := range map[string]struct{ old, new, field string }{
		"ausente":       {"risco | B | 5 | PLAN.md: \"flag\"\n", "", "risco"},
		"acima de 5":    {"| B | 5 |", "| B | 6 |", "risco"},
		"negativa":      {"manutenibilidade | A | 4 |", "manutenibilidade | A | -1 |", "manutenibilidade"},
		"não numérica":  {"manutenibilidade | A | 4 |", "manutenibilidade | A | alta |", "manutenibilidade"},
		"NaN":           {"manutenibilidade | A | 4 |", "manutenibilidade | A | NaN |", "manutenibilidade"},
		"sem evidência": {"PLAN.md: \"flag\"", " ", "risco"},
		"sem veredito":  {"VEREDITO: vencedor A\n", "", "VEREDITO"},
	} {
		_, err := ParseComparison(replaceOnce(comparisonOK, c.old, c.new), DefaultCriteria(false), []string{"A", "B"})
		if err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: erro = %v; want citando %q", name, err, c.field)
		}
	}
	extra := append(DefaultCriteria(false), Criterion{ID: "legado", Name: "legado", Weight: 5, Judged: true})
	if _, err := ParseComparison(comparisonOK, extra, []string{"A", "B"}); err == nil || !strings.Contains(err.Error(), "legado") {
		t.Errorf("critério adicional também exige nota: %v", err)
	}
	if _, err := ParseComparison(comparisonOK, DefaultCriteria(false), []string{"A"}); err != nil {
		t.Errorf("notas da reprovada B são opcionais: %v", err)
	}
}

const combination = "VEREDITO: combinação A+B\nlevar de A: o parser (evidência: PLAN.md: \"parser\")\nlevar de B: o cache (evidência: alt.patch: \"lru\")\nconflito: os dois mexem em app.go\n"

// CP-H2: a combinação só vale com alternativas aprovadas, evidência por item e a chave ligada (critérios 37 e 38).
func TestResolveVerdict(t *testing.T) {
	rank := Ranking{Winner: "A", Order: []RankEntry{{"A", 90}, {"B", 80}}}
	parse := func(tail string) Comparison {
		c, err := ParseComparison(replaceOnce(comparisonOK, "VEREDITO: vencedor A\n", tail), DefaultCriteria(false), []string{"A", "B"})
		if err != nil {
			t.Fatalf("%q: %v", tail, err)
		}
		return c
	}
	v, warn := ResolveVerdict(parse(combination), rank, []string{"A", "B"}, true)
	if v.Kind != VerdictCombination || strings.Join(v.Labels, "+") != "A+B" || len(v.Take) != 2 || v.Take[1].What != "o cache" || len(v.Conflicts) != 1 || warn != "" {
		t.Errorf("combinação = %+v, %q", v, warn)
	}
	for name, c := range map[string]struct {
		tail     string
		eligible []string
		allow    bool
	}{
		"desligada":           {combination, []string{"A", "B"}, false},
		"cita a reprovada":    {combination, []string{"A"}, true},
		"item sem evidência":  {replaceOnce(combination, " (evidência: alt.patch: \"lru\")", ""), []string{"A", "B"}, true},
		"rótulo sem item":     {replaceOnce(combination, "levar de B: o cache (evidência: alt.patch: \"lru\")\n", ""), []string{"A", "B"}, true},
		"uma alternativa só":  {"VEREDITO: combinação A\nlevar de A: x (evidência: y)\n", []string{"A", "B"}, true},
		"rótulo desconhecido": {"VEREDITO: combinação A+Z\nlevar de A: x (evidência: y)\nlevar de Z: x (evidência: y)\n", []string{"A", "B"}, true},
	} {
		v, warn := ResolveVerdict(parse(c.tail), rank, c.eligible, c.allow)
		if v.Kind != VerdictWinner || strings.Join(v.Labels, "+") != "A" || warn == "" {
			t.Errorf("%s = %+v, aviso %q; want vencedor A com aviso", name, v, warn)
		}
	}
	// O COMPARATOR não decide o vencedor: o ranking do Go prevalece.
	if v, _ := ResolveVerdict(parse("VEREDITO: vencedor B\n"), rank, []string{"A", "B"}, true); v.Labels == nil || v.Labels[0] != "A" {
		t.Errorf("vencedor = %+v; want A", v)
	}
	if v, _ := ResolveVerdict(Comparison{}, Ranking{}, nil, true); v.Kind != VerdictNone {
		t.Errorf("nenhuma aprovada = %+v", v)
	}
}
