package cycle

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

const (
	RefineMaxQuestions = 3
	RefineNoQuestions  = "NO_QUESTIONS"
	refineMaxBytes     = 64 * 1024
	// refineMaxQuestionRunes limita cada pergunta exibida no terminal.
	refineMaxQuestionRunes = 300
	// refineMaxSuffix é quantos sufixos -2..-N uniqueReferencePath tenta antes de usar um carimbo de tempo.
	refineMaxSuffix = 99
)

// refineRequiredSections são os títulos que toda referência gerada pelo -refine precisa ter.
var refineRequiredSections = []string{"## Objetivo", "## Escopo / Arquivos prováveis", "## Fora de escopo", "## Critérios de aceite"}

var refineQuestionRe = regexp.MustCompile(`^\s*Q[1-9]\s*[:.)\-]\s*(.*)$`)

type refineQA struct{ Question, Answer string }

type RefineDeps struct {
	Run         func(prompt string) (output string, stats core.TokenStats, err error)
	In          *bufio.Reader
	Out         io.Writer
	Timeout     time.Duration // por pergunta; <= 0 → defaultPromptTimeout
	ContextPath string        // <docs>/PROJECT_CONTEXT.md (citado só se for arquivo regular)
}

type refineResult struct {
	Path    string // <docs>/references/<slug>.md
	RefName string // <slug>.md (argumento do -ref)
	Start   bool
	Tokens  core.TokenStats
}

// buildRefineQuestionsPrompt pede ao agente até 3 perguntas objetivas (ou NO_QUESTIONS).
func buildRefineQuestionsPrompt(task, contextPath string, hasContext bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Você ajuda a refinar uma ideia de demanda de software antes do planejamento.\n\nIdeia: %s\n\n", task)
	if hasContext {
		fmt.Fprintf(&b, "Contexto do projeto: @%s\n\n", contextPath)
	}
	fmt.Fprintf(&b, "Faça no máximo %d perguntas objetivas que removam as dúvidas que impediriam de escrever o escopo e os critérios de aceite. "+
		"Escreva uma pergunta por linha, no formato:\nQ1: <pergunta>\nQ2: <pergunta>\n\n"+
		"Se não houver dúvidas relevantes, responda apenas %s.\n"+
		"Não grave arquivos e não escreva mais nada além das perguntas.", RefineMaxQuestions, RefineNoQuestions)
	return b.String()
}

// parseRefineQuestions extrai as linhas "Qn: ..." (até 3), higienizadas e truncadas. NO_QUESTIONS → nenhuma.
func parseRefineQuestions(output string) []string {
	var qs []string
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == RefineNoQuestions {
			return nil
		}
		m := refineQuestionRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		q := truncateWithEllipsis(cleanControlText(m[1]), refineMaxQuestionRunes)
		if q == "" {
			continue
		}
		qs = append(qs, q)
		if len(qs) == RefineMaxQuestions {
			break
		}
	}
	return qs
}

// askRefineQuestions faz as perguntas no terminal. O primeiro timeout ou EOF encerra a entrevista:
// as perguntas restantes não são feitas e voltam sem resposta.
func askRefineQuestions(qs []string, in *bufio.Reader, out io.Writer, timeout time.Duration) []refineQA {
	qa := make([]refineQA, len(qs))
	stopped := false
	for i, q := range qs {
		qa[i].Question = q
		if stopped {
			continue
		}
		ans, ok := projectsetup.PromptWithTimeoutFrom(in, out, fmt.Sprintf("[REFINE] Pergunta %d/%d: %s\n> ", i+1, len(qs), q), timeout)
		if !ok {
			stopped = true
			continue
		}
		qa[i].Answer = ans
	}
	return qa
}

// buildRefineSpecPrompt pede o Markdown final da referência, com as respostas da entrevista.
func buildRefineSpecPrompt(task, contextPath string, hasContext bool, qa []refineQA) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Transforme a ideia abaixo numa referência técnica para o planejamento de uma demanda.\n\nIdeia: %s\n\n", task)
	if hasContext {
		fmt.Fprintf(&b, "Contexto do projeto: @%s\n\n", contextPath)
	}
	if len(qa) > 0 {
		b.WriteString("Perguntas e respostas da entrevista:\n")
		for i, x := range qa {
			ans := x.Answer
			if strings.TrimSpace(ans) == "" {
				ans = "(sem resposta: decida e registre como premissa)"
			}
			fmt.Fprintf(&b, "%d. %s\n   Resposta: %s\n", i+1, x.Question, ans)
		}
		b.WriteString("\n")
	}
	b.WriteString("Formato obrigatório: um título \"# <título curto>\" seguido exatamente destas seções:\n")
	for _, s := range refineRequiredSections {
		b.WriteString(s + "\n")
	}
	b.WriteString("\nOpcional: só quando houver caminhos realmente diferentes, acrescente a seção ## Alternativas, com uma subseção por caminho (### A: nome, ### B: nome).\n")
	b.WriteString("\nResponda apenas com o Markdown, sem comentários antes ou depois. Não grave arquivos.")
	return b.String()
}

// extractRefineMarkdown valida a resposta do agente (título, 4 seções, tamanho) e a normaliza.
func ExtractRefineMarkdown(output string) (string, error) {
	s := strings.TrimSpace(output)
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 && len(s)-3 > nl {
			s = strings.TrimSpace(s[nl+1 : len(s)-3])
		}
	}
	if s == "" {
		return "", errors.New("o agente devolveu uma referência vazia")
	}
	if len(s) > refineMaxBytes {
		return "", fmt.Errorf("referência acima de %d bytes", refineMaxBytes)
	}
	if !strings.HasPrefix(s, "# ") {
		return "", errors.New("a referência deve começar com um título \"# \"")
	}
	lines := map[string]bool{}
	for _, l := range strings.Split(s, "\n") {
		lines[strings.TrimRight(l, " \t\r")] = true
	}
	for _, sec := range refineRequiredSections {
		if !lines[sec] {
			return "", fmt.Errorf("seção ausente: %s", sec)
		}
	}
	return s + "\n", nil
}

// UniqueReferencePath devolve o primeiro nome livre em refDir para uma referência nova.
func UniqueReferencePath(refDir, slug string) (path, name string) {
	return uniqueReferencePath(refDir, slug)
}

// uniqueReferencePath devolve o primeiro nome livre entre <slug>.md, <slug>-2.md ... <slug>-99.md.
func uniqueReferencePath(refDir, slug string) (path, name string) {
	taken := func(n string) bool {
		_, err := os.Lstat(filepath.Join(refDir, n))
		return err == nil
	}
	name = slug + ".md"
	for i := 2; taken(name) && i <= refineMaxSuffix; i++ {
		name = fmt.Sprintf("%s-%d.md", slug, i)
	}
	if taken(name) {
		name = fmt.Sprintf("%s-%d.md", slug, time.Now().UnixNano())
	}
	return filepath.Join(refDir, name), name
}

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// runRefine conduz o -refine: perguntas ao agente, entrevista no terminal, especificação e gravação
// de <docs>/references/<slug>.md. O arquivo é gravado pelo Go (caminho controlado, sem permissão de escrita ao agente).
func RunRefine(task, docsDir string, deps RefineDeps) (refineResult, error) {
	var res refineResult
	task = strings.TrimSpace(task)
	if task == "" {
		return res, errors.New("a ideia do -refine não pode estar vazia")
	}
	in := deps.In
	if in == nil {
		in = bufio.NewReader(strings.NewReader(""))
	}
	out := deps.Out
	if out == nil {
		out = io.Discard
	}
	timeout := deps.Timeout
	if timeout <= 0 {
		timeout = projectsetup.DefaultPromptTimeout
	}
	hasContext := deps.ContextPath != "" && isRegularFile(deps.ContextPath)

	qOut, qStats, err := deps.Run(buildRefineQuestionsPrompt(task, deps.ContextPath, hasContext))
	res.Tokens.Add(qStats)
	if err != nil {
		return res, fmt.Errorf("Falha no -refine (perguntas): %w", err)
	}
	qa := askRefineQuestions(parseRefineQuestions(qOut), in, out, timeout)

	sOut, sStats, err := deps.Run(buildRefineSpecPrompt(task, deps.ContextPath, hasContext, qa))
	res.Tokens.Add(sStats)
	if err != nil {
		return res, fmt.Errorf("Falha no -refine (especificação): %w", err)
	}
	md, err := ExtractRefineMarkdown(sOut)
	if err != nil {
		return res, fmt.Errorf("Falha no -refine (especificação): %w", err)
	}

	refDir := filepath.Join(docsDir, "references")
	if err := os.MkdirAll(refDir, 0o755); err != nil {
		return res, fmt.Errorf("Falha no -refine: %w", err)
	}
	res.Path, res.RefName = uniqueReferencePath(refDir, core.Slugify(task))
	if err := core.WriteFileAtomic(res.Path, []byte(md), 0o644); err != nil {
		return res, fmt.Errorf("Falha no -refine: %w", err)
	}
	fmt.Fprintf(out, "[REFINE] Referência gravada em %s\n", res.Path)

	ans, ok := projectsetup.PromptWithTimeoutFrom(in, out, fmt.Sprintf("Iniciar agora o ciclo completo com -ref %s? [s/N]: ", res.RefName), timeout)
	if ok {
		switch strings.ToLower(ans) {
		case "s", "sim", "y", "yes":
			res.Start = true
		}
	}
	if !res.Start {
		fmt.Fprintf(out, "\nPara iniciar depois: makercycle -task %q -ref %s\n", task, res.RefName)
	}
	return res, nil
}

// resolveRefineBinding herda o binding do PLANNER (sem skill) e aceita MC_REFINE_BIN/MODEL/ARGS.
func ResolveRefineBinding(planner core.AgentBinding, getenv func(string) string) core.AgentBinding {
	b := planner
	b.Label, b.Stage, b.Alias, b.Skill = "ETAPA 1 (PRÉ)", "REFINE", "REFINE", ""
	if v := strings.TrimSpace(getenv("MC_REFINE_BIN")); v != "" {
		b.Bin = v
	}
	if v := strings.TrimSpace(getenv("MC_REFINE_MODEL")); v != "" {
		b.Model = v
	}
	if v := strings.TrimSpace(getenv("MC_REFINE_ARGS")); v != "" {
		b.Args = v
	}
	return b
}

// validateRefineFlags recusa -refine combinado com -demand, -resume ou -stage diferente de 1.
func ValidateRefineFlags(refine bool, demand string, resume bool, stage int, stageSet bool) error {
	if refine && (demand != "" || resume || (stageSet && stage != 1)) {
		return errors.New("a flag -refine não pode ser combinada com -demand, -resume ou -stage diferente de 1")
	}
	return nil
}
