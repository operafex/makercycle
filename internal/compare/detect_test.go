package compare

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Entrada e detecção (R1.1, R1.2, R1.5). Ver .makercycle/state/TEST_CASES.md: DT-*
// ---------------------------------------------------------------------------

func labelsOf(alts []Alternative) string {
	var out []string
	for _, a := range alts {
		out = append(out, a.Label)
	}
	return strings.Join(out, ",")
}

const refABC = "# Cache\n\n## Objetivo\n\nReduzir latência.\n\n## Alternativas\n\n### A: Redis\n\nServidor dedicado com TTL.\n\n" +
	"### B: LRU em memória\n\nMapa com limite de itens.\n\n### C: SQLite\n\nTabela local com índice.\n\n## Fora de escopo\n\nNada.\n"

// DT-H1: cada forma rotulada devolve rótulos, nomes e descrições; a seção termina no próximo título do mesmo nível.
func TestDetectSectionForms(t *testing.T) {
	got := DetectSection(refABC, 4)
	if labelsOf(got) != "A,B,C" {
		t.Fatalf("rótulos = %q; want A,B,C", labelsOf(got))
	}
	if got[0].Name != "Redis" || !strings.Contains(got[0].Description, "Servidor dedicado com TTL.") {
		t.Errorf("A = %+v", got[0])
	}
	if strings.Contains(got[2].Description, "Fora de escopo") || strings.Contains(got[0].Description, "Mapa com limite") {
		t.Errorf("a descrição vazou para fora do item: %+v", got)
	}
	for name, md := range map[string]string{
		"título com a palavra":   "## Cenários\n\n### Alternativa A: Redis\n\nx\n\n### Alternativa B: LRU\n\ny\n",
		"lista com parêntese":    "## Opções\n\n- A) Redis\n- B) LRU\n",
		"lista em negrito":       "## Abordagens\n\n- **Opção A:** Redis\n- **Opção B:** LRU\n",
		"lista sem negrito":      "## Alternativas\n\n- Opção A: Redis\n- Opção B: LRU\n",
		"inglês":                 "## Options\n\n### A: Redis\n\n### B: LRU\n",
		"seção de nível 3, CRLF": "### Alternatives\r\n\r\n- A) Redis\r\n- B) LRU\r\n",
	} {
		alts := DetectSection(md, 4)
		if labelsOf(alts) != "A,B" || alts[0].Name != "Redis" || alts[1].Name != "LRU" {
			t.Errorf("%s: %+v", name, alts)
		}
	}
	if n := DetectSection("## Alternativas\n\n### 1: Redis\n\n### 2: LRU\n", 4); labelsOf(n) != "1,2" {
		t.Errorf("rótulos numéricos = %q", labelsOf(n))
	}
}

// DT-H2: texto da tarefa com alternativas rotuladas.
func TestDetectInlineText(t *testing.T) {
	got := DetectInline("Criar cache. Alternativa A: usar Redis. Alternativa B: LRU em memória.", 4)
	if labelsOf(got) != "A,B" || !strings.Contains(got[0].Description, "usar Redis") || strings.Contains(got[0].Description, "LRU") {
		t.Errorf("frases = %+v", got)
	}
	got = DetectInline("Criar cache\nOpção A - Redis\nOpção B - LRU\nOpção C - SQLite", 4)
	if labelsOf(got) != "A,B,C" || !strings.Contains(got[2].Description, "SQLite") {
		t.Errorf("linhas = %+v", got)
	}
	if b := BaseTask("Criar cache. Alternativa A: usar Redis. Alternativa B: LRU.", 4); strings.TrimRight(b, ". ") != "Criar cache" {
		t.Errorf("BaseTask = %q; want só o texto antes das alternativas", b)
	}
	if b := BaseTask("Criar cache", 4); b != "Criar cache" {
		t.Errorf("BaseTask sem alternativas = %q", b)
	}
}

// DT-E1: nada disso dispara a detecção (critério 25).
func TestDetectionIgnoresUnlabelledDoubt(t *testing.T) {
	if DetectSection(refABC, 4) == nil {
		t.Fatal("controle: a referência rotulada deveria ser detectada")
	}
	for name, md := range map[string]string{
		"um item só":         "## Alternativas\n\n### A: Redis\n",
		"itens sem rótulo":   "## Opções\n\n- timeout: 30s\n- retries: 3\n",
		"não consecutivos":   "## Alternativas\n\n### A: x\n\n### C: y\n",
		"não começa em A":    "## Alternativas\n\n### B: x\n\n### C: y\n",
		"acima do máximo":    "## Alternativas\n\n- A) a\n- B) b\n- C) c\n- D) d\n- E) e\n",
		"descrição vazia":    "## Alternativas\n\n### A:\n\n### B: y\n",
		"fora da seção":      "## Requisitos\n\n### A: x\n\n### B: y\n",
		"dentro de cerca":    "## Exemplo\n\n```md\n## Alternativas\n\n### A: x\n\n### B: y\n```\n",
		"rótulos misturados": "## Alternativas\n\n### A: x\n\n### 2: y\n",
	} {
		if got := DetectSection(md, 4); got != nil {
			t.Errorf("%s: detectou %+v", name, got)
		}
	}
	for _, task := range []string{"Redis ou LRU?", "Alternativa A: Redis", "comparar a opção atual com a nova", "Opção A: x. Opção C: y."} {
		if got := DetectInline(task, 4); got != nil {
			t.Errorf("%q: detectou %+v", task, got)
		}
	}
}

// DT-H3: precedência -alt > -task > -ref > -demand, com aviso só quando as listas divergem (critérios 1 e 24).
func TestResolveAlternativesPrecedence(t *testing.T) {
	flags := []Alternative{{"A", "x", "x"}, {"B", "y", "y"}}
	sources := []Source{
		{Name: "-task", Text: "t", Inline: "Alternativa A: um. Alternativa B: dois."},
		{Name: "docs/references/cache.md", Text: refABC},
	}
	d := ResolveAlternatives(flags, sources, 4)
	if d.Source != "-alt" || labelsOf(d.Alternatives) != "A,B" || !strings.Contains(d.Warning, "-alt") || !strings.Contains(d.Warning, "-task") {
		t.Errorf("com -alt: %+v", d)
	}
	if d = ResolveAlternatives(nil, sources, 4); d.Source != "-task" || !strings.Contains(d.Warning, "docs/references/cache.md") {
		t.Errorf("-task vence -ref: %+v", d)
	}
	if d = ResolveAlternatives(nil, sources[1:], 4); d.Source != "docs/references/cache.md" || len(d.Alternatives) != 3 || d.Warning != "" {
		t.Errorf("só a referência: %+v", d)
	}
	same := []Source{{Name: "a.md", Text: refABC}, {Name: "b.md", Text: refABC}}
	if d = ResolveAlternatives(nil, same, 4); d.Source != "a.md" || d.Warning != "" {
		t.Errorf("listas iguais não divergem: %+v", d)
	}
	if d = ResolveAlternatives(nil, []Source{{Name: "-task", Inline: "Redis ou LRU?"}}, 4); len(d.Alternatives) != 0 {
		t.Errorf("sem rótulos: %+v", d)
	}
}

// DT-X1: validação de -alt (critério 1). "." e "..", rótulos que só diferem na caixa e nomes dos arquivos de
// saída virariam pastas perigosas ou em conflito.
func TestParseAlternativesValidation(t *testing.T) {
	got, err := ParseAlternatives([]string{"A: cache em Redis", "b-2: LRU: com limite"}, 4)
	if err != nil || labelsOf(got) != "A,b-2" || got[0].Name != "cache em Redis" || got[1].Description != "LRU: com limite" {
		t.Fatalf("válidas = %+v, %v", got, err)
	}
	for name, v := range map[string][]string{
		"uma só":             {"A: x"},
		"acima do limite":    {"A: a", "B: b", "C: c", "D: d", "E: e"},
		"repetido":           {"A: x", "A: y"},
		"só muda a caixa":    {"A: x", "a: y"},
		"descrição vazia":    {"A: x", "B:  "},
		"sem dois-pontos":    {"A: x", "B"},
		"rótulo com barra":   {"A: x", "../B: y"},
		"rótulo ponto-ponto": {"A: x", "..: y"},
		"rótulo longo":       {"A: x", strings.Repeat("b", 17) + ": y"},
		"nome de saída":      {"A: x", "resumo.md: y"},
	} {
		if _, err := ParseAlternatives(v, 4); err == nil {
			t.Errorf("%s: esperava erro para %q", name, v)
		}
	}
	if _, err := ParseAlternatives([]string{"A: a", "B: b", "C: c"}, 2); err == nil || !strings.Contains(err.Error(), "2") {
		t.Errorf("o erro deve citar o limite: %v", err)
	}
}

// DT-E2: a demanda só contribui com a descrição original no texto corrido, e a derivada nunca dispara (critério 27).
func TestDemandSourceAndDerivedDemand(t *testing.T) {
	demand := "# Demanda: cache\n\n## Descrição Original\n\nAlternativa A: Redis. Alternativa B: LRU.\n\n## Plano & Critérios de Aceite\n\nAlternativa C: não vale\n"
	src := DemandSource("docs/demands/x.md", demand)
	if src.Name != "docs/demands/x.md" || strings.Contains(src.Inline, "não vale") || labelsOf(DetectInline(src.Inline, 4)) != "A,B" {
		t.Errorf("fonte = %+v", src)
	}
	if IsDerivedDemand(demand) {
		t.Error("demanda comum não é derivada")
	}
	derived := "# Demanda: cache (alternativa A)\n\nCOMPARE_ID: 2026-12-28-cache\n\n" + refABC
	if !IsDerivedDemand(derived) {
		t.Error("COMPARE_ID marca a demanda derivada")
	}
	if IsDerivedDemand("texto que cita COMPARE_ID: no meio da frase") {
		t.Error("só vale como linha própria")
	}
}

// DT-H4: Section devolve o corpo da primeira seção com um dos títulos.
func TestSection(t *testing.T) {
	body, ok := Section(refABC, "Objetivos", "Objetivo")
	if !ok || strings.TrimSpace(body) != "Reduzir latência." {
		t.Errorf("Section = %q, %v", body, ok)
	}
	if _, ok := Section(refABC, "Simulações"); ok {
		t.Error("seção ausente deveria devolver false")
	}
}
