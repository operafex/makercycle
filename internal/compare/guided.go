package compare

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
)

const (
	detectionCompare = iota
	detectionOne
	detectionIgnore
	detectionAbort
)

// askDetection pergunta o que fazer com as alternativas detectadas, antes de qualquer agente.
func (s *session) askDetection(det Detection) (int, Alternative) {
	labels, choices := make([]string, len(det.Alternatives)), make([]string, len(det.Alternatives))
	for i, a := range det.Alternatives {
		labels[i], choices[i] = a.Label, fmt.Sprintf("[%d] %s", i+1, a.Label)
	}
	avg, runs := EstimateTokens(under(s.d.MainDir, ".makercycle/telemetry/runs.csv"))
	n := len(det.Alternatives)
	cost := fmt.Sprintf("≈ %d ciclos + comparação + ciclo final", n)
	if runs > 0 {
		cost += fmt.Sprintf(" (≈%s tokens, média das últimas %d execuções)", shortTokens(n*avg), runs)
	}
	s.say("[COMPARAR] Encontrei %d alternativas (%s) em %s. Comparar custa %s.", n, strings.Join(labels, ", "), det.Source, cost)
	for {
		a, ok := s.ask("[Enter]/c compara as %d | %s implementa só uma | [i] ignora e roda a demanda como está | [q] aborta: ", n, strings.Join(choices, "  "))
		if !ok {
			return detectionAbort, Alternative{}
		}
		switch strings.ToLower(a) {
		case "", "c":
			return detectionCompare, Alternative{}
		case "i":
			return detectionIgnore, Alternative{}
		case "q":
			return detectionAbort, Alternative{}
		}
		if k, err := strconv.Atoi(a); err == nil && k >= 1 && k <= n {
			return detectionOne, det.Alternatives[k-1]
		}
		s.say("[AVISO] Resposta inválida %q", a)
	}
}

// simulationsSection devolve a primeira seção de simulações e a fonte dela.
func simulationsSection(srcs []Source) (body, origin string) {
	for _, src := range srcs {
		if body = firstSection([]Source{src}, "Simulações", "Simulations"); body != "" {
			return body, src.Name
		}
	}
	return "", ""
}

// visible mostra escapado um comando com caracteres que o terminal esconderia ou reordenaria.
func visible(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) && r != '\t' }) >= 0 {
		return strconv.Quote(s)
	}
	return s
}

// confirmSimulations lista cada comando antes de qualquer gasto. Os que vêm de arquivo exigem aceite num terminal,
// mesmo com -yes; sem terminal, só valem os de -sim. ok=false = o usuário não aceitou.
func (s *session) confirmSimulations(sims []Simulation, origin string, fromFile bool) (ok bool, err error) {
	if len(sims) == 0 {
		return true, nil
	}
	s.say("[COMPARAR] Simulações que vão rodar na sua máquina (origem: %s):", origin)
	for _, sim := range sims {
		s.say("  %s: %s", sim.Name, visible(sim.Command))
	}
	if !fromFile {
		return true, nil
	}
	if !s.d.Interactive {
		return false, fmt.Errorf("as simulações vieram de %s e não há terminal para confirmar: declare-as com -sim \"<nome>: <comando>\"", origin)
	}
	a, _ := s.ask("Executar esses comandos? [s/N]: ")
	return isYes(a), nil
}

// readAlternatives pede uma alternativa por linha até um Enter vazio ou o limite.
func (s *session) readAlternatives() ([]Alternative, bool) {
	var out []Alternative
	for i := 0; i < s.set.MaxAlternatives; i++ {
		label := string(rune('A' + i))
		if i >= 26 {
			label = strconv.Itoa(i + 1)
		}
		line, ok := s.ask("Descreva a alternativa %s (uma linha; Enter vazio termina, mínimo 2, máximo %d): ", label, s.set.MaxAlternatives)
		if !ok {
			return nil, false
		}
		if line == "" {
			break
		}
		out = append(out, Alternative{Label: label, Name: shortName(line), Description: line})
	}
	return out, len(out) >= 2
}

// guidedEntry é a entrada curta de -compare sem alternativas. ok=false = o usuário não as informou.
func (s *session) guidedEntry(sims []Simulation) (alts []Alternative, _ []Simulation, ok bool, err error) {
	for {
		if alts, ok = s.readAlternatives(); !ok {
			return nil, sims, false, nil
		}
		for i, a := range alts {
			s.say("  [%d] %s: %s", i+1, a.Label, a.Description)
		}
		answer, answered := s.ask("Confirmar? [S/n/e = editar]: ")
		if !answered {
			return nil, sims, false, nil
		}
		switch strings.ToLower(answer) {
		case "", "s":
		case "e":
			continue
		default:
			return nil, sims, false, nil
		}
		break
	}

	save, _ := s.ask("Salvar a lista em %s/references para reutilizar? [s/N]: ", s.d.DocsDir)
	if len(sims) == 0 {
		if a, _ := s.ask("Declarar simulações (comandos que exercitam cada alternativa depois de pronto)? [s/N]: "); isYes(a) {
			sims = s.readSimulations()
		}
	}
	if !isYes(save) {
		return alts, sims, true, nil
	}
	task := orDefault(strings.TrimSpace(s.in.Task), "comparação de alternativas")
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n## Alternativas\n", titleLine(task))
	for _, a := range alts {
		fmt.Fprintf(&b, "\n### %s: %s\n", a.Label, a.Description)
	}
	if len(sims) > 0 {
		b.WriteString("\n## Simulações\n\n")
		for _, sim := range sims {
			fmt.Fprintf(&b, "- %s: %s", sim.Name, sim.Command)
			if sim.Better != "" {
				fmt.Fprintf(&b, " (melhor: %s)", sim.Better)
			}
			b.WriteString("\n")
		}
	}
	dir := under(s.d.MainDir, s.d.DocsDir+"/references")
	file, _ := cycle.UniqueReferencePath(dir, core.Slugify(BaseTask(task, s.set.MaxAlternatives)))
	if err := writeFile(file, s.redact([]byte(b.String()))); err != nil {
		return nil, sims, false, fmt.Errorf("salvando a referência: %w", err)
	}
	s.say("[COMPARAR] Lista salva em %s", file)
	return alts, sims, true, nil
}

func (s *session) readSimulations() []Simulation {
	var lines []string
	var sims []Simulation
	for len(lines) < s.set.MaxSimulations {
		line, ok := s.ask("Simulação \"nome: comando\" (Enter vazio termina): ")
		if !ok || line == "" {
			break
		}
		parsed, err := ParseSimulations(append(append([]string{}, lines...), line), "", s.set.MaxSimulations)
		if err != nil {
			s.say("[AVISO] %v", err)
			continue
		}
		lines, sims = append(lines, line), parsed
	}
	return sims
}

func (s *session) showWeights() {
	s.say("[COMPARAR] Objetivo: %s", cell(s.st.Objective))
	s.say("critério | peso | justificativa")
	for _, c := range s.st.Weights {
		s.say("%s | %s | %s", c.ID, two(c.Weight), cell(c.Justification))
	}
}

// reviewWeights mostra os pesos derivados antes do gasto e deixa editar os números.
func (s *session) reviewWeights(defaults []Criterion) {
	s.showWeights()
	for s.asks() {
		a, ok := s.ask("Usar estes pesos? [S/n/e = editar os números]: ")
		if ok {
			switch strings.ToLower(a) {
			case "", "s":
				return
			case "n":
			case "e":
				raw, _ := s.ask("Pesos (nome=peso, separados por vírgula): ")
				weights, err := ExplicitWeights(raw, s.st.Weights)
				if err != nil {
					s.say("[AVISO] %v", err)
					continue
				}
				s.st.Weights, s.st.WeightsSource = weights, sourceExplicit
				s.showWeights()
				continue
			default:
				s.say("[AVISO] Resposta inválida %q", a)
				continue
			}
		}
		s.say("[COMPARAR] Usando os pesos padrão")
		s.st.Weights, s.st.WeightsSource = defaults, sourceDefault
		return
	}
}
