package cycle

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// RF-H1: o prompt de perguntas é enxuto, pede no máximo 3 perguntas no formato Qn: e cita o PROJECT_CONTEXT só se existir.
func TestBuildRefineQuestionsPrompt(t *testing.T) {
	p := buildRefineQuestionsPrompt("exportar relatório", "docs/PROJECT_CONTEXT.md", true)
	for _, want := range []string{"exportar relatório", "Q1:", RefineNoQuestions, "no máximo 3", "@docs/PROJECT_CONTEXT.md", "Não grave arquivos"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt de perguntas sem %q:\n%s", want, p)
		}
	}
	if strings.Contains(buildRefineQuestionsPrompt("x", "docs/PROJECT_CONTEXT.md", false), "@docs/PROJECT_CONTEXT.md") {
		t.Error("sem PROJECT_CONTEXT.md o prompt não deve referenciá-lo")
	}
	if RefineMaxQuestions != 3 || RefineNoQuestions != "NO_QUESTIONS" {
		t.Error("constantes do -refine divergem do PRD (até 3 perguntas)")
	}
}

// RF-H2/RF-E1/RF-X1: parser das perguntas (formatos Qn, limite 3, NO_QUESTIONS, higienização e tamanho).
func TestParseRefineQuestions(t *testing.T) {
	got := parseRefineQuestions("Intro\nQ1: Qual CLI?\n  Q2) Precisa de testes?\nlixo\nQ3 - Qual banco?\nQ4: Extra?\n")
	if strings.Join(got, "|") != "Qual CLI?|Precisa de testes?|Qual banco?" {
		t.Errorf("perguntas = %q", got)
	}
	if got := parseRefineQuestions("NO_QUESTIONS"); len(got) != 0 {
		t.Errorf("NO_QUESTIONS = %q; want vazio", got)
	}
	if got := parseRefineQuestions("Q1:   \nQ2: a\x1b[31mb"); len(got) != 1 || strings.Contains(got[0], "\x1b") {
		t.Errorf("vazia descartada e controle removido: %q", got)
	}
	long := parseRefineQuestions("Q1: " + strings.Repeat("x", 500))
	if len(long) != 1 || utf8.RuneCountInString(long[0]) > 300 {
		t.Errorf("pergunta longa não truncada em 300 runas")
	}
}

// RF-H3/RF-E2: pergunta no terminal; EOF/timeout encerra a entrevista e as restantes ficam sem resposta.
func TestAskRefineQuestions(t *testing.T) {
	var out bytes.Buffer
	qa := askRefineQuestions([]string{"A?", "B?"}, bufio.NewReader(strings.NewReader("r1\nr2\n")), &out, time.Second)
	if len(qa) != 2 || qa[0] != (refineQA{"A?", "r1"}) || qa[1] != (refineQA{"B?", "r2"}) {
		t.Errorf("qa = %+v", qa)
	}
	if !strings.Contains(out.String(), "Pergunta 1/2") || !strings.Contains(out.String(), "B?") {
		t.Errorf("saída = %q", out.String())
	}
	qa = askRefineQuestions([]string{"A?", "B?", "C?"}, bufio.NewReader(strings.NewReader("r1\n")), &out, time.Second)
	if len(qa) != 3 || qa[0].Answer != "r1" || qa[1].Answer != "" || qa[2].Answer != "" {
		t.Errorf("após EOF = %+v", qa)
	}
}

// RF-H4: o prompt de especificação traz as respostas, as 4 seções e pede só o Markdown.
func TestBuildRefineSpecPrompt(t *testing.T) {
	p := buildRefineSpecPrompt("exportar relatório", "docs/PROJECT_CONTEXT.md", true, []refineQA{{"Qual CLI?", "claude"}, {"Banco?", ""}})
	for _, want := range append([]string{"exportar relatório", "Qual CLI?", "claude", "Banco?", "(sem resposta", "Responda apenas com o Markdown",
		"Não grave arquivos", "@docs/PROJECT_CONTEXT.md"}, refineRequiredSections...) {
		if !strings.Contains(p, want) {
			t.Errorf("prompt de especificação sem %q", want)
		}
	}
	want := []string{"## Objetivo", "## Escopo / Arquivos prováveis", "## Fora de escopo", "## Critérios de aceite"}
	if strings.Join(refineRequiredSections, "|") != strings.Join(want, "|") {
		t.Errorf("refineRequiredSections = %q; want %q", refineRequiredSections, want)
	}
}

// RF-E3: nome único em docs/references/.
func TestUniqueReferencePath(t *testing.T) {
	dir := t.TempDir()
	p, n := uniqueReferencePath(dir, "exportar")
	if p != filepath.Join(dir, "exportar.md") || n != "exportar.md" {
		t.Errorf("livre = %s, %s", p, n)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "exportar.md"), "x")
	testutil.WriteTestFile(t, filepath.Join(dir, "exportar-2.md"), "x")
	if p, n := uniqueReferencePath(dir, "exportar"); p != filepath.Join(dir, "exportar-3.md") || n != "exportar-3.md" {
		t.Errorf("ocupado = %s, %s; want exportar-3.md", p, n)
	}
}

// RF-H8: binding econômico: herda o PLANNER e aceita MC_REFINE_BIN/MODEL/ARGS.
func TestResolveRefineBinding(t *testing.T) {
	planner := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: "claude", Model: "opus", Skill: "obra/superpowers", Args: "--x"}
	b := ResolveRefineBinding(planner, func(string) string { return "" })
	if b.Bin != "claude" || b.Model != "opus" || b.Args != "--x" || b.Skill != "" || b.Alias != "REFINE" {
		t.Errorf("sem env = %+v", b)
	}
	env := map[string]string{"MC_REFINE_BIN": " gemini ", "MC_REFINE_MODEL": "haiku", "MC_REFINE_ARGS": "--yolo"}
	b = ResolveRefineBinding(planner, func(k string) string { return env[k] })
	if b.Bin != "gemini" || b.Model != "haiku" || b.Args != "--yolo" {
		t.Errorf("com env = %+v", b)
	}
}

// RF-X4: -refine não combina com -demand, -resume nem -stage diferente de 1.
func TestValidateRefineFlags(t *testing.T) {
	cases := []struct {
		refine         bool
		demand         string
		resume         bool
		stage          int
		stageSet, fail bool
	}{
		{true, "", false, 1, false, false},
		{true, "", false, 1, true, false},
		{false, "x.md", true, 3, true, false},
		{true, "x.md", false, 1, false, true},
		{true, "", true, 1, false, true},
		{true, "", false, 2, true, true},
	}
	for _, c := range cases {
		err := ValidateRefineFlags(c.refine, c.demand, c.resume, c.stage, c.stageSet)
		if (err != nil) != c.fail {
			t.Errorf("%+v: err = %v; want falha=%v", c, err, c.fail)
		}
		if err != nil && !strings.Contains(err.Error(), "-refine") {
			t.Errorf("erro deve citar -refine: %v", err)
		}
	}
}
