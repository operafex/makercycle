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

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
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

func refineDepsFor(f *fakeRefineRunner, stdin string, out *bytes.Buffer, ctxPath string) cycle.RefineDeps {
	return cycle.RefineDeps{Run: f.run, In: bufio.NewReader(strings.NewReader(stdin)), Out: out, Timeout: time.Second, ContextPath: ctxPath}
}

// RF-H5/RF-X2: extrai o Markdown (com ou sem cerca), exige título e as 4 seções, e limita o tamanho.
func TestExtractRefineMarkdown(t *testing.T) {
	got, err := cycle.ExtractRefineMarkdown("```markdown\n" + refineValidMD + "```\n")
	if err != nil || got != refineValidMD {
		t.Fatalf("com cerca = %q, %v", got, err)
	}
	if got, err := cycle.ExtractRefineMarkdown("\n\n" + strings.TrimSuffix(refineValidMD, "\n")); err != nil || got != refineValidMD {
		t.Errorf("sem cerca = %q, %v (deve terminar com uma \\n)", got, err)
	}
	_, err = cycle.ExtractRefineMarkdown(strings.Replace(refineValidMD, "## Fora de escopo", "## Outro", 1))
	if err == nil || !strings.Contains(err.Error(), "## Fora de escopo") {
		t.Errorf("seção ausente: err = %v; want citando a seção", err)
	}
	if _, err := cycle.ExtractRefineMarkdown("texto solto\n" + refineValidMD); err == nil {
		t.Error("sem título '# ' na 1ª linha: esperado erro")
	}
	if _, err := cycle.ExtractRefineMarkdown(refineValidMD + strings.Repeat("a", 65*1024)); err == nil {
		t.Error("acima de 64 KiB: esperado erro")
	}
	if _, err := cycle.ExtractRefineMarkdown("   "); err == nil {
		t.Error("vazio: esperado erro")
	}
}

// RF-H6: fluxo completo: 2 perguntas, respostas no 2º prompt, arquivo gravado e início confirmado.
func TestRunRefineHappyPath(t *testing.T) {
	docs := filepath.Join(t.TempDir(), "docs")
	ctxPath := filepath.Join(docs, "PROJECT_CONTEXT.md")
	testutil.WriteTestFile(t, ctxPath, "# ctx\n")
	f := &fakeRefineRunner{outs: []string{"Q1: Qual CLI?\nQ2: Precisa de testes?", "```md\n" + refineValidMD + "```"}}
	var out bytes.Buffer
	res, err := cycle.RunRefine("Exportar relatório CSV", docs, refineDepsFor(f, "claude\nsim\ns\n", &out, ctxPath))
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
		f := &fakeRefineRunner{outs: []string{cycle.RefineNoQuestions, refineValidMD}}
		var out bytes.Buffer
		res, err := cycle.RunRefine("Exportar", docs, refineDepsFor(f, stdin, &out, filepath.Join(docs, "PROJECT_CONTEXT.md")))
		if err != nil || res.Start || !projectsetup.IsFile(res.Path) {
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
		f := &fakeRefineRunner{outs: []string{cycle.RefineNoQuestions, refineValidMD}}
		var out bytes.Buffer
		res, err := cycle.RunRefine("Exportar", docs, refineDepsFor(f, ans+"\n", &out, ""))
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
	if _, err := cycle.RunRefine("Exportar", docs, refineDepsFor(f, "", &out, "")); err == nil {
		t.Error("erro na 1ª chamada: esperado erro")
	}
	f = &fakeRefineRunner{outs: []string{cycle.RefineNoQuestions, "sem as seções"}}
	if _, err := cycle.RunRefine("Exportar", docs, refineDepsFor(f, "s\n", &out, "")); err == nil {
		t.Error("Markdown inválido: esperado erro")
	}
	f = &fakeRefineRunner{outs: []string{cycle.RefineNoQuestions}, errs: []error{nil, errors.New("cota")}}
	if _, err := cycle.RunRefine("Exportar", docs, refineDepsFor(f, "", &out, "")); err == nil {
		t.Error("erro na 2ª chamada: esperado erro")
	}
	if entries, _ := os.ReadDir(filepath.Join(docs, "references")); len(entries) != 0 {
		t.Errorf("nada pode ser gravado em falha: %v", entries)
	}
	if _, err := cycle.RunRefine("   ", docs, refineDepsFor(&fakeRefineRunner{}, "", &out, "")); err == nil {
		t.Error("demanda vazia: esperado erro")
	}
}
