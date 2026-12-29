package compare

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

const (
	modeWeights = "MODO: pesos"
	modeCompare = "MODO: comparação"
)

func promptHeader(mode string) string {
	return "Siga estritamente as instruções de @" + ContractPath + ".\n" + mode + "\n"
}

func criteriaList(cs []Criterion, judgedOnly bool) string {
	var b strings.Builder
	for _, c := range cs {
		if !judgedOnly || c.Judged {
			fmt.Fprintf(&b, "- %s: %s (peso %s)\n", c.ID, c.Name, two(c.Weight))
		}
	}
	return b.String()
}

// weightsPrompt pede os pesos derivados do objetivo (só textos, antes dos ciclos).
func weightsPrompt(st State, objective string) string {
	var b strings.Builder
	b.WriteString(promptHeader(modeWeights))
	fmt.Fprintf(&b, "Grave a resposta em %s.\nTarefa: %s\n", WeightsPath, st.Task)
	fmt.Fprintf(&b, "Objetivo do projeto e da demanda:\n%s\nObjetivo da comparação: %s\n", orDefault(objective, "não declarado"), orDefault(st.ComparisonGoal, "não declarado"))
	b.WriteString("Alternativas:\n")
	for _, a := range st.Alternatives {
		fmt.Fprintf(&b, "- %s: %s\n", a.Label, a.Name)
	}
	b.WriteString("Critérios (todos precisam de uma linha PESO):\n" + criteriaList(st.Weights, false))
	return b.String()
}

// comparisonPrompt pede o diagnóstico comparativo.
func comparisonPrompt(st State, eligible []string, feedback string) string {
	var b strings.Builder
	b.WriteString(promptHeader(modeCompare))
	fmt.Fprintf(&b, "Grave a resposta em %s.\nALTERNATIVAS: %s\nTarefa: %s\n", ComparisonPath, strings.Join(eligible, ", "), st.Task)
	fmt.Fprintf(&b, "Objetivo do projeto: %s\nObjetivo da comparação: %s\n", orDefault(st.Objective, "não declarado"), orDefault(st.ComparisonGoal, "não declarado"))
	b.WriteString("Critérios que você julga (uma nota por alternativa aprovada):\n" + criteriaList(st.Weights, true))
	b.WriteString("Artefatos e métricas:\n")
	for _, a := range st.Alternatives {
		m := a.Metrics
		fmt.Fprintf(&b, "- %s (%s, %s): pasta %s/%s/ ; tokens %d, tentativas %d, arquivos %d, +%d −%d", a.Label, a.Name, situation(a), st.Dir, a.Label,
			m.Tokens, m.Attempts, m.FilesChanged, m.LinesAdded, m.LinesRemoved)
		for _, c := range append(append([]CheckResult{}, a.FinalChecks...), a.Simulations...) {
			b.WriteString("; " + checkLine(c))
		}
		b.WriteString("\n")
	}
	if feedback != "" {
		b.WriteString("Feedback do revisor humano: " + feedback + "\n")
	}
	return b.String()
}

// correctionPrompt pede de novo a resposta, citando o erro encontrado.
func correctionPrompt(prompt string, problem error) string {
	return prompt + "\nSua resposta anterior foi recusada: " + problem.Error() + ". Grave a resposta completa outra vez, corrigida."
}

// call chama o COMPARATOR e lê a resposta gravada em file; uma resposta antiga é apagada antes.
func (s *session) call(file, prompt string) (string, Reply) {
	p := under(s.d.MainDir, file)
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", Reply{Err: err}
	}
	reply := s.d.RunComparator(prompt)
	s.tokens.Add(reply.Stats)
	if reply.Quota || reply.Err != nil {
		return "", reply
	}
	content, err := core.ReadFile(p)
	if err != nil {
		reply.Err = fmt.Errorf("o COMPARATOR não gravou %s", file)
	}
	return content, reply
}

// askComparator faz a chamada e uma única correção. quota != nil = pausa; invalid = resposta recusada duas vezes.
func (s *session) askComparator(file, prompt string, parse func(string) error) (quota *Reply, invalid error) {
	current := prompt
	for attempt := 0; attempt < 2; attempt++ {
		content, reply := s.call(file, current)
		if reply.Quota {
			return &reply, nil
		}
		if s.ctx.Err() != nil {
			return nil, s.ctx.Err()
		}
		if invalid = reply.Err; invalid == nil {
			invalid = parse(content)
		}
		if invalid == nil {
			return nil, nil
		}
		current = correctionPrompt(prompt, invalid)
	}
	return nil, invalid
}
