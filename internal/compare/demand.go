package compare

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
)

func (s *session) demandsDir() string { return path.Join(filepath.ToSlash(s.d.DocsDir), "demands") }

func (s *session) alternativeDemandPath(label string) string {
	return path.Join(s.demandsDir(), s.st.CompareID+"--alt-"+label+".md")
}

// plainBlock tira os marcadores de título, que cortariam a seção da demanda.
func plainBlock(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if m := headingRe.FindStringSubmatch(l); m != nil {
			lines[i] = m[2]
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// ChosenSection é a seção que o ciclo normal recebe quando o usuário escolhe implementar só uma.
func ChosenSection(a Alternative) string {
	return fmt.Sprintf("\n## %s\n\nImplemente apenas a alternativa %s:\n\n%s\n", sectionChosen, a.Label, plainBlock(a.Description))
}

// writeDemand grava a demanda gerada pela comparação e a linha dela no INDEX.md.
func (s *session) writeDemand(rel, title, description, section, body string, refs []string) error {
	quoted := make([]string, len(refs))
	for i, r := range refs {
		quoted[i] = "`" + r + "`"
	}
	content := fmt.Sprintf("# Demanda: %s\n\nCOMPARE_ID: %s\n\n- **Data:** %s\n- **Stack:** %s\n- **Status:** `IN_PROGRESS`\n- **Tentativas:** `0`\n- **Tokens Totais:** `0`\n",
		title, s.st.CompareID, s.d.Now().Format("2006-01-02 15:04"), s.st.Config["MC_STACK_NAME"])
	if len(quoted) > 0 {
		content += "- **Referências:** " + strings.Join(quoted, ", ") + "\n"
	}
	content += fmt.Sprintf("\n## Descrição Original\n\n%s\n\n## %s\n\n%s\n\n## Plano & Critérios de Aceite\n\n*(Será preenchido automaticamente pelo PLANNER na Etapa 1)*\n",
		description, section, body)
	full := under(s.d.MainDir, rel)
	indexed := projectsetup.IsFile(full)
	if err := writeFile(full, s.redact([]byte(content))); err != nil {
		return fmt.Errorf("gravando a demanda %s: %w", rel, err)
	}
	if !indexed {
		cycle.AppendDemandIndex(filepath.Dir(full), s.st.Config["MC_STACK_NAME"], title, filepath.Base(full))
	}
	return nil
}

func titleLine(task string) string { return shortName(plainBlock(task)) }

func (s *session) writeAlternativeDemand(i int) error {
	a := &s.st.Alternatives[i]
	var others []string
	for j, o := range s.st.Alternatives {
		if j != i {
			others = append(others, o.Label+" ("+o.Name+")")
		}
	}
	body := fmt.Sprintf("Implemente **apenas** a abordagem \"%s: %s\":\n\n%s\n\nNão implemente as outras: %s. As referências descrevem todas elas, mas só a desta seção vale.",
		a.Label, a.Name, plainBlock(a.Description), strings.Join(others, ", "))
	a.Demand = s.alternativeDemandPath(a.Label)
	return s.writeDemand(a.Demand, fmt.Sprintf("%s (alternativa %s)", titleLine(s.st.Task), a.Label), s.st.Task, sectionImplement, body, s.st.Refs)
}

// writeFinalDemand grava a demanda do ciclo final e devolve as referências dele.
func (s *session) writeFinalDemand() ([]string, error) {
	labels := s.st.Chosen
	refs := append(append([]string{}, s.st.Refs...), s.st.Dir+"/RESUMO.md")
	var parts []string
	for _, l := range labels {
		a, _ := findAlt(s.st, l)
		parts = append(parts, fmt.Sprintf("Alternativa %s: %s\n\n%s", a.Label, a.Name, plainBlock(a.Description)))
		if plan := s.st.Dir + "/" + l + "/PLAN.md"; projectsetup.IsFile(under(s.d.MainDir, plan)) {
			refs = append(refs, plan)
		}
	}
	title, section := "", sectionChosen
	body := strings.Join(parts, "\n\n")
	if len(labels) > 1 {
		title, section = "Implementar a combinação "+strings.Join(labels, "+"), sectionCombination
		for _, t := range s.st.Verdict.Take {
			body += fmt.Sprintf("\n\n- levar de %s: %s (evidência: %s)", t.Label, t.What, t.Evidence)
		}
		for _, c := range s.st.Verdict.Conflicts {
			body += "\n- conflito esperado: " + c
		}
	} else {
		a, _ := findAlt(s.st, labels[0])
		title = fmt.Sprintf("Implementar a alternativa %s: %s", a.Label, a.Name)
	}
	s.st.FinalDemand = path.Join(s.demandsDir(), s.st.CompareID+"--final-"+strings.Join(labels, "+")+".md")
	return refs, s.writeDemand(s.st.FinalDemand, title, s.st.Task, section, body, refs)
}

// returnDemand traz para a main a demanda preenchida no worktree e atualiza o índice.
func (s *session) returnDemand(rel, workDir string) error {
	content, err := core.ReadFile(under(workDir, rel))
	if err != nil {
		return nil // o ciclo não deixou a demanda: a da main continua valendo
	}
	dst := under(s.d.MainDir, rel)
	if err := writeFile(dst, s.redact([]byte(content))); err != nil {
		return err
	}
	if _, rest, ok := strings.Cut(content, "- **Status:** `"); ok {
		if status, _, ok := strings.Cut(rest, "`"); ok && status != "IN_PROGRESS" {
			cycle.UpdateIndexStatus(dst, status)
		}
	}
	return nil
}
