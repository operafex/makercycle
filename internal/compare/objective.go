package compare

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	critCorrectness = "correcao"
	critSecurity    = "seguranca"
	critScope       = "escopo"
	critCost        = "custo"
	critMaintain    = "manutenibilidade"
	critRisk        = "risco"
	critSims        = "simulacoes"

	simsWeight = 15
)

// DefaultCriteria é a tabela padrão; com simulações, elas entram com 15 e os demais são reescalados.
func DefaultCriteria(withSimulations bool) []Criterion {
	cs := []Criterion{
		{ID: critCorrectness, Name: "Correção e testes", Weight: 30},
		{ID: critSecurity, Name: "Segurança", Weight: 15},
		{ID: critScope, Name: "Aderência ao escopo e às regras", Weight: 15},
		{ID: critCost, Name: "Custo do ciclo", Weight: 10},
		{ID: critMaintain, Name: "Manutenibilidade e simplicidade", Weight: 20, Judged: true},
		{ID: critRisk, Name: "Risco e reversibilidade", Weight: 10, Judged: true},
	}
	if withSimulations {
		for i := range cs {
			cs[i].Weight = round2(cs[i].Weight * (100 - simsWeight) / 100)
		}
		cs = append(cs, Criterion{ID: critSims, Name: "Simulações e desempenho", Weight: simsWeight})
	}
	return cs
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// normalizeWeights leva a soma a 100, com o resíduo do arredondamento no maior peso.
func normalizeWeights(cs []Criterion) error {
	sum := 0.0
	for _, c := range cs {
		sum += c.Weight
	}
	if sum <= 0 {
		return errors.New("a soma dos pesos precisa ser maior que zero")
	}
	rounded, largest := 0.0, 0
	for i := range cs {
		cs[i].Weight = round2(cs[i].Weight * 100 / sum)
		rounded += cs[i].Weight
		if cs[i].Weight > cs[largest].Weight {
			largest = i
		}
	}
	cs[largest].Weight = round2(cs[largest].Weight + 100 - rounded)
	return nil
}

var accentFold = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")

func fold(s string) string {
	return accentFold.Replace(strings.ToLower(strings.Trim(strings.TrimSpace(s), "*` ")))
}

func findCriterion(cs []Criterion, name string) int {
	want := fold(name)
	for i, c := range cs {
		if fold(c.ID) == want || fold(c.Name) == want {
			return i
		}
	}
	return -1
}

var weightSepRe = regexp.MustCompile(`[,;\n]`)

// ExplicitWeights lê pesos do usuário ("k=v,..." ou itens "- nome: n"); critério omitido mantém o peso.
func ExplicitWeights(raw string, base []Criterion) ([]Criterion, error) {
	var entries []string
	for _, line := range strings.Split(raw, "\n") {
		if m := listItemRe.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			entries = append(entries, m[1])
		}
	}
	if len(entries) == 0 {
		entries = weightSepRe.Split(raw, -1)
	}
	out := append([]Criterion{}, base...)
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		i := strings.LastIndexAny(e, "=:")
		if i < 0 {
			return nil, fmt.Errorf("critério %q: use nome=peso", e)
		}
		name := strings.TrimSpace(e[:i])
		v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(e[i+1:]), "%"), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return nil, fmt.Errorf("peso inválido para %q", name)
		}
		j := findCriterion(out, name)
		if j < 0 {
			if findCriterion(DefaultCriteria(true), name) >= 0 {
				continue // simulações sem simulações declaradas
			}
			return nil, fmt.Errorf("critério desconhecido: %q", name)
		}
		out[j].Weight = v
	}
	if err := normalizeWeights(out); err != nil {
		return nil, err
	}
	return out, nil
}

var extraIDRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// pipeFields divide uma linha "a | b | c" em até n campos; barras externas são opcionais.
func pipeFields(line string, n int) []string {
	line = strings.TrimSpace(line)
	if m := listItemRe.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	if strings.HasPrefix(line, "|") {
		line = strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
	}
	parts := strings.SplitN(line, "|", n)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// ParseWeightsReply valida a resposta do COMPARATOR no modo pesos.
func ParseWeightsReply(content string, base []Criterion) ([]Criterion, string, error) {
	out := append([]Criterion{}, base...)
	given := map[string]bool{}
	objective, extras := "", 0
	weight := func(id, raw string) (float64, error) {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || !(v >= 5 && v <= 40) {
			return 0, fmt.Errorf("peso de %s fora da faixa de 5 a 40: %q", id, raw)
		}
		return v, nil
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "OBJETIVO:"); ok {
			objective = strings.TrimSpace(rest)
			continue
		}
		f := pipeFields(line, 4)
		switch {
		case len(f) == 4 && f[0] == "PESO":
			id := fold(f[1])
			i := findCriterion(base, id)
			if i < 0 || given[base[i].ID] {
				return nil, "", fmt.Errorf("PESO desconhecido ou repetido: %q", f[1])
			}
			v, err := weight(id, f[2])
			if err != nil {
				return nil, "", err
			}
			given[base[i].ID] = true
			out[i].Weight, out[i].Justification = v, f[3]
		case len(f) == 4 && f[0] == "EXTRA":
			e := pipeFields(line, 5)
			if len(e) != 5 {
				return nil, "", fmt.Errorf("EXTRA incompleto: %q", line)
			}
			id := fold(e[1])
			if extras++; extras > 2 || !extraIDRe.MatchString(id) || findCriterion(out, id) >= 0 || e[2] == "" {
				return nil, "", fmt.Errorf("critério EXTRA inválido ou além de 2: %q", e[1])
			}
			v, err := weight(id, e[3])
			if err != nil {
				return nil, "", err
			}
			out = append(out, Criterion{ID: id, Name: e[2], Description: e[2], Weight: v, Judged: true, Justification: e[4]})
		}
	}
	if objective == "" {
		return nil, "", errors.New("campo OBJETIVO ausente")
	}
	for _, c := range base {
		if !given[c.ID] {
			return nil, "", fmt.Errorf("PESO ausente: %s", c.ID)
		}
	}
	sum := 0.0
	for _, c := range out {
		sum += c.Weight
	}
	if math.Abs(sum-100) > 10 {
		return nil, "", fmt.Errorf("a soma dos PESO é %g; deve ser 100", sum)
	}
	if err := normalizeWeights(out); err != nil {
		return nil, "", err
	}
	return out, objective, nil
}

// ObjectiveText junta as seções de objetivo das fontes e a visão geral do PROJECT_CONTEXT.md.
func ObjectiveText(sources []Source, projectContext string) string {
	var parts []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			parts = append(parts, s)
		}
	}
	for _, s := range sources {
		body, _ := Section(s.Text, "Objetivo", "Objetivos")
		add(body)
	}
	lines := parseLines(projectContext)
	for i, l := range lines {
		if l.level > 0 && strings.Contains(fold(l.title), "visao geral") {
			add(joinLines(lines[i+1 : sectionEnd(lines, i)]))
			break
		}
	}
	return strings.Join(parts, "\n\n")
}
