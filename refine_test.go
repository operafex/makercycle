package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 7: modo de refinamento nativo makercycle -refine (entrevista curta + referência em docs/references/)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: RF-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A4; critério 4)
// ---------------------------------------------------------------------------

const refineValidMD = "# Exportar relatório CSV\n\n## Objetivo\nX.\n\n## Escopo / Arquivos prováveis\n- report.go\n\n" +
	"## Fora de escopo\n- PDF\n\n## Critérios de aceite\n1. Gera CSV.\n"

// fakeRefineRunner devolve as saídas em ordem e registra os prompts recebidos.
type fakeRefineRunner struct {
	outs    []string
	errs    []error
	prompts []string
}

func (f *fakeRefineRunner) run(prompt string) (string, core.TokenStats, error) {
	i := len(f.prompts)
	f.prompts = append(f.prompts, prompt)
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	out := ""
	if i < len(f.outs) {
		out = f.outs[i]
	}
	return out, core.TokenStats{Input: 100, Output: 10, Total: 110}, err
}

func refineDepsFor(f *fakeRefineRunner, stdin string, out *bytes.Buffer, ctxPath string) refineDeps {
	return refineDeps{Run: f.run, In: bufio.NewReader(strings.NewReader(stdin)), Out: out, Timeout: time.Second, ContextPath: ctxPath}
}

// RF-H1: o prompt de perguntas é enxuto, pede no máximo 3 perguntas no formato Qn: e cita o PROJECT_CONTEXT só se existir.
func TestBuildRefineQuestionsPrompt(t *testing.T) {
	p := buildRefineQuestionsPrompt("exportar relatório", "docs/PROJECT_CONTEXT.md", true)
	for _, want := range []string{"exportar relatório", "Q1:", refineNoQuestions, "no máximo 3", "@docs/PROJECT_CONTEXT.md", "Não grave arquivos"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt de perguntas sem %q:\n%s", want, p)
		}
	}
	if strings.Contains(buildRefineQuestionsPrompt("x", "docs/PROJECT_CONTEXT.md", false), "@docs/PROJECT_CONTEXT.md") {
		t.Error("sem PROJECT_CONTEXT.md o prompt não deve referenciá-lo")
	}
	if refineMaxQuestions != 3 || refineNoQuestions != "NO_QUESTIONS" {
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

// RF-H5/RF-X2: extrai o Markdown (com ou sem cerca), exige título e as 4 seções, e limita o tamanho.
func TestExtractRefineMarkdown(t *testing.T) {
	got, err := extractRefineMarkdown("```markdown\n" + refineValidMD + "```\n")
	if err != nil || got != refineValidMD {
		t.Fatalf("com cerca = %q, %v", got, err)
	}
	if got, err := extractRefineMarkdown("\n\n" + strings.TrimSuffix(refineValidMD, "\n")); err != nil || got != refineValidMD {
		t.Errorf("sem cerca = %q, %v (deve terminar com uma \\n)", got, err)
	}
	_, err = extractRefineMarkdown(strings.Replace(refineValidMD, "## Fora de escopo", "## Outro", 1))
	if err == nil || !strings.Contains(err.Error(), "## Fora de escopo") {
		t.Errorf("seção ausente: err = %v; want citando a seção", err)
	}
	if _, err := extractRefineMarkdown("texto solto\n" + refineValidMD); err == nil {
		t.Error("sem título '# ' na 1ª linha: esperado erro")
	}
	if _, err := extractRefineMarkdown(refineValidMD + strings.Repeat("a", 65*1024)); err == nil {
		t.Error("acima de 64 KiB: esperado erro")
	}
	if _, err := extractRefineMarkdown("   "); err == nil {
		t.Error("vazio: esperado erro")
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

// RF-H6: fluxo completo: 2 perguntas, respostas no 2º prompt, arquivo gravado e início confirmado.
func TestRunRefineHappyPath(t *testing.T) {
	docs := filepath.Join(t.TempDir(), "docs")
	ctxPath := filepath.Join(docs, "PROJECT_CONTEXT.md")
	testutil.WriteTestFile(t, ctxPath, "# ctx\n")
	f := &fakeRefineRunner{outs: []string{"Q1: Qual CLI?\nQ2: Precisa de testes?", "```md\n" + refineValidMD + "```"}}
	var out bytes.Buffer
	res, err := runRefine("Exportar relatório CSV", docs, refineDepsFor(f, "claude\nsim\ns\n", &out, ctxPath))
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(docs, "references", core.Slugify("Exportar relatório CSV")+".md")
	if res.Path != wantPath || res.RefName != core.Slugify("Exportar relatório CSV")+".md" || !res.Start {
		t.Errorf("resultado = %+v; want %s, Start=true", res, wantPath)
	}
	if got := testutil.ReadString(t, wantPath); got != refineValidMD {
		t.Errorf("referência gravada = %q", got)
	}
	if res.Tokens.Total != 220 {
		t.Errorf("tokens = %d; want soma das 2 chamadas (220)", res.Tokens.Total)
	}
	if len(f.prompts) != 2 || !strings.Contains(f.prompts[0], "@"+ctxPath) ||
		!strings.Contains(f.prompts[1], "claude") || !strings.Contains(f.prompts[1], "Precisa de testes?") {
		t.Errorf("prompts = %q", f.prompts)
	}
	if !strings.Contains(out.String(), wantPath) || !strings.Contains(out.String(), "-ref "+res.RefName) {
		t.Errorf("saída deve mostrar o caminho e oferecer -ref:\n%s", out.String())
	}
}

// RF-E4: usuário recusa o início (ou não responde): arquivo fica, Start=false.
func TestRunRefineDeclineStart(t *testing.T) {
	for name, stdin := range map[string]string{"n": "n\n", "vazio": "\n", "eof": ""} {
		docs := filepath.Join(t.TempDir(), "docs")
		f := &fakeRefineRunner{outs: []string{refineNoQuestions, refineValidMD}}
		var out bytes.Buffer
		res, err := runRefine("Exportar", docs, refineDepsFor(f, stdin, &out, filepath.Join(docs, "PROJECT_CONTEXT.md")))
		if err != nil || res.Start || !isFile(res.Path) {
			t.Errorf("%s: %+v, %v; want arquivo gravado e Start=false", name, res, err)
		}
		if len(f.prompts) == 0 || strings.Contains(f.prompts[0], "@"+filepath.Join(docs, "PROJECT_CONTEXT.md")) {
			t.Errorf("%s: PROJECT_CONTEXT.md inexistente não deve ser citado", name)
		}
	}
}

// RF-H7: confirmação aceita s/sim/y/yes sem diferenciar maiúsculas.
func TestRunRefineConfirmVariants(t *testing.T) {
	for _, ans := range []string{"s", "SIM", "y", "Yes"} {
		docs := filepath.Join(t.TempDir(), "docs")
		f := &fakeRefineRunner{outs: []string{refineNoQuestions, refineValidMD}}
		var out bytes.Buffer
		res, err := runRefine("Exportar", docs, refineDepsFor(f, ans+"\n", &out, ""))
		if err != nil || !res.Start {
			t.Errorf("%q: Start=%v, %v; want true", ans, res.Start, err)
		}
	}
}

// RF-X3: falhas do agente ou Markdown inválido não gravam nada; demanda vazia é recusada.
func TestRunRefineErrors(t *testing.T) {
	docs := filepath.Join(t.TempDir(), "docs")
	var out bytes.Buffer
	f := &fakeRefineRunner{errs: []error{errors.New("cli caiu")}}
	if _, err := runRefine("Exportar", docs, refineDepsFor(f, "", &out, "")); err == nil {
		t.Error("erro na 1ª chamada: esperado erro")
	}
	f = &fakeRefineRunner{outs: []string{refineNoQuestions, "sem as seções"}}
	if _, err := runRefine("Exportar", docs, refineDepsFor(f, "s\n", &out, "")); err == nil {
		t.Error("Markdown inválido: esperado erro")
	}
	f = &fakeRefineRunner{outs: []string{refineNoQuestions}, errs: []error{nil, errors.New("cota")}}
	if _, err := runRefine("Exportar", docs, refineDepsFor(f, "", &out, "")); err == nil {
		t.Error("erro na 2ª chamada: esperado erro")
	}
	if entries, _ := os.ReadDir(filepath.Join(docs, "references")); len(entries) != 0 {
		t.Errorf("nada pode ser gravado em falha: %v", entries)
	}
	if _, err := runRefine("   ", docs, refineDepsFor(&fakeRefineRunner{}, "", &out, "")); err == nil {
		t.Error("demanda vazia: esperado erro")
	}
}

// RF-H8: binding econômico: herda o PLANNER e aceita MC_REFINE_BIN/MODEL/ARGS.
func TestResolveRefineBinding(t *testing.T) {
	planner := core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: "claude", Model: "opus", Skill: "obra/superpowers", Args: "--x"}
	b := resolveRefineBinding(planner, func(string) string { return "" })
	if b.Bin != "claude" || b.Model != "opus" || b.Args != "--x" || b.Skill != "" || b.Alias != "REFINE" {
		t.Errorf("sem env = %+v", b)
	}
	env := map[string]string{"MC_REFINE_BIN": " gemini ", "MC_REFINE_MODEL": "haiku", "MC_REFINE_ARGS": "--yolo"}
	b = resolveRefineBinding(planner, func(k string) string { return env[k] })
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
		err := validateRefineFlags(c.refine, c.demand, c.resume, c.stage, c.stageSet)
		if (err != nil) != c.fail {
			t.Errorf("%+v: err = %v; want falha=%v", c, err, c.fail)
		}
		if err != nil && !strings.Contains(err.Error(), "-refine") {
			t.Errorf("erro deve citar -refine: %v", err)
		}
	}
}

// RF-H9: models.env declara as chaves do binding econômico (vazias = herda o PLANNER).
func TestModelsEnvDeclaresRefineKeys(t *testing.T) {
	env := parseEnvContent(testutil.ReadRepoFile(t, ".makercycle/config/models.env"))
	for _, k := range []string{"MC_REFINE_BIN", "MC_REFINE_MODEL", "MC_REFINE_ARGS"} {
		if _, ok := env[k]; !ok {
			t.Errorf("models.env deve declarar %s", k)
		}
	}
}
