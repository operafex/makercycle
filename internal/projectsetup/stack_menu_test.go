package projectsetup

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup/projecttest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 5 — selectStack(reader, out, envPath)
// ---------------------------------------------------------------------------

const nestEnv = "MC_STACK_NAME=\"NestJS + Jest\"\nMC_TEST_CMD=\"npm run test\"\nMC_LINT_CMD=\"npm run lint\"\n"

var wantNest = core.StackConfig{Name: "NestJS + Jest", TestCmd: "npm run test", LintCmd: "npm run lint"}

func runSelect(t *testing.T, envPath, input string) (core.StackConfig, string, error) {
	t.Helper()
	var out bytes.Buffer
	got, err := SelectStack(bufio.NewReader(strings.NewReader(input)), &out, envPath)
	return got, out.String(), err
}

// [REGRESSÃO JUSTIFICADA] PRD 6 R3.7: o menu do -task passa a listar os presets do -setup/-init.
func TestSelectStackDetectedMenu(t *testing.T) {
	testutil.ChdirTemp(t)
	got, out, err := runSelect(t, testutil.WriteEnv(t, nestEnv), "1\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, wantNest)
	for _, s := range []string{
		"[1] Projeto Atual (Auto-detectado): NestJS + Jest",
		"[2] Go", "[3] Node.js / TypeScript (Backend API)", "[4] Node.js / TypeScript (Frontend)", "[5] Python", "[6] Rust", "[7] Personalizada",
		"(1-7)",
	} {
		if !strings.Contains(out, s) {
			t.Fatalf("menu sem %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "[AVISO]") {
		t.Fatalf("não deve haver aviso com stack válida:\n%s", out)
	}
}

func TestSelectStackDetectedEnterAndEOFDefaultToOption1(t *testing.T) {
	for name, input := range map[string]string{"enter": "\n", "eof": "", "espaços": "  \n"} {
		t.Run(name, func(t *testing.T) {
			testutil.ChdirTemp(t)
			got, _, err := runSelect(t, testutil.WriteEnv(t, nestEnv), input)
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			projecttest.AssertStack(t, got, wantNest)
		})
	}
}

func TestSelectStackDetectedShiftedPresets(t *testing.T) {
	cases := map[string]string{"2\n": "Go", "5\n": "Python", "6\n": "Rust"}
	for input, name := range cases {
		t.Run(name, func(t *testing.T) {
			testutil.ChdirTemp(t)
			got, _, err := runSelect(t, testutil.WriteEnv(t, nestEnv), input)
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if got.Name != name {
				t.Fatalf("opção %q deveria escolher %q, veio %q", strings.TrimSpace(input), name, got.Name)
			}
		})
	}
}

func TestSelectStackPresetGoMatchesPreset(t *testing.T) {
	testutil.ChdirTemp(t)
	got, _, err := runSelect(t, testutil.WriteEnv(t, nestEnv), "2\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, StackPresets[0].StackConfig())
}

func TestSelectStackDetectedCustom(t *testing.T) {
	testutil.ChdirTemp(t)
	got, _, err := runSelect(t, testutil.WriteEnv(t, nestEnv), "7\nElixir\nmix compile\nmix test\nmix credo\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, core.StackConfig{Name: "Elixir", TestCmd: "mix test", TypeCmd: "mix compile", LintCmd: "mix credo"})
}

// Opção inválida repete a pergunta com a faixa válida (PRD 6, R3.6).
func TestSelectStackDetectedInvalidOption(t *testing.T) {
	for _, input := range []string{"9\n", "0\n", "abc\n", "8\n"} {
		testutil.ChdirTemp(t)
		got, out, err := runSelect(t, testutil.WriteEnv(t, nestEnv), input+"6\n")
		if err != nil || got.Name != "Rust" || !strings.Contains(out, "1 a 7") {
			t.Fatalf("opção %q: got=%+v err=%v\n%s", strings.TrimSpace(input), got, err, out)
		}
	}
}

func TestSelectStackWithoutEnvShowsWarningAndManualMenu(t *testing.T) {
	testutil.ChdirTemp(t)
	got, out, err := runSelect(t, "nao-existe.env", "1\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	projecttest.AssertStack(t, got, StackPresets[0].StackConfig())
	for _, s := range []string{
		"[AVISO] Não foi possível carregar a stack do projeto (motivo:",
		"Por favor, selecione manualmente:",
		"[1] Go", "[4] Python", "[5] Rust", "[6] Personalizada", "(1-6)",
	} {
		if !strings.Contains(out, s) {
			t.Fatalf("saída sem %q:\n%s", s, out)
		}
	}
	if strings.Contains(out, "Auto-detectado") || strings.Contains(out, "[7]") {
		t.Fatalf("sem stack do projeto não há opção auto-detectada:\n%s", out)
	}
}

func TestSelectStackIncompleteEnvWarningShowsReason(t *testing.T) {
	testutil.ChdirTemp(t)
	_, out, err := runSelect(t, testutil.WriteEnv(t, "MC_DOCS_DIR=docs\n"), "2\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, "MC_STACK_NAME") {
		t.Fatalf("aviso deve conter o motivo (chaves ausentes):\n%s", out)
	}
}

// Comando de testes obrigatório: sem ele a stack personalizada não é aceita, e não há outra para usar.
func TestSelectStackCustomRequiresTestCommand(t *testing.T) {
	testutil.ChdirTemp(t)
	if got, _, err := runSelect(t, "nao-existe.env", "6\nX\n\n\n\n\n"); err == nil || got.TestCmd != "" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

// ---------------------------------------------------------------------------
// Tasks 6 e 7 — contrato do SCOUT, READMEs e dica de build multi-arquivo
// ---------------------------------------------------------------------------

func TestScoutContractDocumentsStackKeys(t *testing.T) {
	c := testutil.ReadRepoFile(t, "internal/assets/agents/00_SCOUT.md")
	for _, s := range []string{".makercycle/config/project.env", "MC_STACK_NAME", "MC_TEST_CMD", "MC_TYPE_CMD", "MC_LINT_CMD"} {
		if !strings.Contains(c, s) {
			t.Fatalf("00_SCOUT.md deve mencionar %q", s)
		}
	}
	if !strings.Contains(c, "MC_0_DONE") {
		t.Fatal("handoff MC_0_DONE não pode ser removido")
	}
}

func TestReadmesDocumentAutoStack(t *testing.T) {
	cases := map[string]string{
		"README.md":       "### Auto-Detected & Custom Stacks",
		"README.pt-BR.md": "### Detecção Automática e Personalização de Stack",
	}
	for file, heading := range cases {
		t.Run(file, func(t *testing.T) {
			c := testutil.ReadDocs(t, file)
			for _, s := range []string{heading, "MC_STACK_NAME", "MC_TEST_CMD", "MC_TYPE_CMD", "MC_LINT_CMD",
				"Auto-detectado", "go build -o makercycle ."} {
				if !strings.Contains(c, s) {
					t.Fatalf("%s deve conter %q", file, s)
				}
			}
			setupIdx := strings.Index(c, "-setup` (")
			headIdx := strings.Index(c, heading)
			taskIdx := strings.Index(c, "-task` (")
			if setupIdx < 0 || taskIdx < 0 || !(setupIdx < headIdx && headIdx < taskIdx) {
				t.Fatalf("%s: a seção deve ficar entre a seção -setup e a seção -task", file)
			}
		})
	}
}

func TestNoSingleFileGoCommands(t *testing.T) {
	for _, file := range []string{"README.md", "README.pt-BR.md", "cmd/makercycle/main.go"} {
		c := testutil.ReadRepoFile(t, file)
		if strings.HasPrefix(file, "README") {
			c = testutil.ReadDocs(t, file)
		}
		for _, s := range []string{"go run makercycle.go", "go build -o makercycle makercycle.go"} {
			if strings.Contains(c, s) {
				t.Fatalf("%s ainda usa %q, que não compila stack.go/version.go; use `go run .` / `go build -o makercycle .`", file, s)
			}
		}
	}
}
