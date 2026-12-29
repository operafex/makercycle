package setupflow

import (
	"bufio"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/runlog/runlogtest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// Integração do passo de execução (exec_options.go) no -setup e documentação nos READMEs.

// ---------------------------------------------------------------------------
// Task 6 — integração no -setup (setup_run.go)
// ---------------------------------------------------------------------------

func stubSetupGraphDeps(t *testing.T, host *fakeGraphHost) {
	t.Helper()
	orig := SetupGraphDeps
	SetupGraphDeps = host.deps()
	t.Cleanup(func() { SetupGraphDeps = orig })
}

// writeLargeProject deixa o projeto "grande" pelo sinal de arquivos longos (três com mais de 1.000 linhas).
func writeLargeProject(t *testing.T) {
	t.Helper()
	writeGoMod(t)
	big := strings.Repeat("x\n", 1001)
	testutil.WriteFiles(t, ".", map[string]string{"a.go": big, "b.go": big, "c.go": big})
}

// GS-W1: a proposta de execução vem depois do banco e antes do SCOUT; o aceite instala, indexa e grava as chaves.
func TestRunProjectSetupProposesExecutionAfterDatabase(t *testing.T) {
	testutil.ChdirTemp(t)
	writeLargeProject(t)
	host := newFakeGraphHost("codegraph", "graphify")
	stubSetupGraphDeps(t, host)
	callsBeforeScout := -1
	runScout := func(core.AgentBinding, string, string, string, bool) (core.TokenStats, error) {
		callsBeforeScout = len(host.calls)
		return core.TokenStats{Total: 1}, nil
	}
	out, stdout, err := runSetupFlowWithScout(t, "\n\n6\n\n", runScout) // docs; confirma Go; sem banco; aceita a proposta
	if err != nil || out.Status != "SETUP_OK" {
		t.Fatalf("-setup falhou: %+v err=%v\n%s", out, err, stdout)
	}
	stInOrder(t, stdout, projectsetup.DatabaseMenuTitle, eoQuestion, stHeaders[4])
	if strings.Contains(stdout, "[GRAFOS]") {
		t.Errorf("a pergunta antiga dos grafos não deve aparecer:\n%s", stdout)
	}
	if callsBeforeScout != 2 {
		t.Errorf("indexações devem rodar antes do SCOUT: %d comandos antes, calls=%v", callsBeforeScout, host.calls)
	}
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath))
	assertEnv(t, env, wantCodeGraphEnv)
	assertEnv(t, env, wantGraphifyEnv)
	assertEnv(t, env, map[string]string{"MC_STACK_NAME": "Go", "MC_ISOLATE_WORKTREE": "false"}) // sem git
}

// GS-W2: -setup não interativo (EOF na proposta) segue com SETUP_OK sem gravar opções nem instalar.
func TestRunProjectSetupExecutionNonInteractive(t *testing.T) {
	testutil.ChdirTemp(t)
	writeLargeProject(t)
	host := newFakeGraphHost("codegraph", "graphify")
	stubSetupGraphDeps(t, host)
	out, stdout, _, err := runSetupFlow(t, "\n\n6\n")
	if err != nil || out.Status != "SETUP_OK" {
		t.Fatalf("-setup falhou: %+v err=%v\n%s", out, err, stdout)
	}
	if !strings.Contains(stdout, eoQuestion) {
		t.Errorf("a proposta deve ser exibida:\n%s", stdout)
	}
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath))
	for _, k := range eoAllKeys {
		if _, ok := env[k]; ok {
			t.Errorf("sem resposta, %s não deve ser gravado: %v", k, env)
		}
	}
	if len(host.calls) != 0 {
		t.Errorf("sem resposta, nada é instalado/indexado: %v", host.calls)
	}
}

// runSetupFlowWithScout é runSetupFlow com um SCOUT injetado pelo teste.
func runSetupFlowWithScout(t *testing.T, input string, runScout manualreview.ScoutRunner) (SetupOutcome, string, error) {
	t.Helper()
	runlogtest.CloseGlobal(t)
	t.Setenv("MC_DATABASE", "")
	orig := projectsetup.DefaultPromptTimeout
	projectsetup.DefaultPromptTimeout = 200 * time.Millisecond
	t.Cleanup(func() { projectsetup.DefaultPromptTimeout = orig })
	now, _ := testutil.FakeClock(testutil.SetupT0)
	var out SetupOutcome
	var err error
	stdout := testutil.CaptureStdout(t, func() {
		out, err = RunProjectSetupWith(bufio.NewReader(strings.NewReader(input)), setupScout, "docs", false, runScout, now, StepOptions{Home: t.TempDir()})
	})
	return out, stdout, err
}

// ---------------------------------------------------------------------------
// Task 7 — READMEs: exemplos genéricos e passo guiado de grafos
// ---------------------------------------------------------------------------

func TestReadmesUseGenericStackExamples(t *testing.T) {
	want := map[string][]string{
		"README.md":       {"Rails project", "### Legacy PHP projects", "legacy PHP projects"},
		"README.pt-BR.md": {"projeto Rails", "### Projetos PHP legados", "projetos PHP legados"},
	}
	for file, needles := range want {
		t.Run(file, func(t *testing.T) {
			c := testutil.ReadDocs(t, file)
			for _, banned := range []string{"Redmine", "OpenCart"} {
				if strings.Contains(c, banned) {
					t.Errorf("%s ainda cita %q; use exemplos genéricos", file, banned)
				}
			}
			for _, n := range needles {
				if !strings.Contains(c, n) {
					t.Errorf("%s deve conter %q", file, n)
				}
			}
			if !strings.Contains(c, "MC_STACK_NAME=\"PHP\"\n") {
				t.Errorf("%s: o exemplo PHP deve usar MC_STACK_NAME=\"PHP\"", file)
			}
		})
	}
}

func TestReadmesDocumentGuidedExecutionSetup(t *testing.T) {
	sections := map[string][2]string{
		"README.md":       {"### 2. Onboard an existing project — `-setup` (Stage 0)", "### Auto-Detected & Custom Stacks"},
		"README.pt-BR.md": {"### 2. Onboarding de projeto existente — `-setup` (Etapa 0)", "### Detecção Automática e Personalização de Stack"},
	}
	needles := []string{
		"CodeGraph", "Graphify", "[S/n/e]",
		"npm install -g @colbymchenry/codegraph",
		"uv tool install graphify", "pipx install graphify", "pip install --user graphify",
		"codegraph index .", "graphify update .",
		"MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED",
		"https://github.com/colbymchenry/codegraph", "https://github.com/Graphify-Labs/graphify",
	}
	for file, bounds := range sections {
		t.Run(file, func(t *testing.T) {
			c := testutil.ReadDocs(t, file)
			i, j := strings.Index(c, bounds[0]), strings.Index(c, bounds[1])
			if i < 0 || j < i {
				t.Fatalf("%s: seção -setup não encontrada entre %q e %q", file, bounds[0], bounds[1])
			}
			section := c[i:j]
			for _, n := range needles {
				if !strings.Contains(section, n) {
					t.Errorf("%s: a seção -setup deve documentar %q", file, n)
				}
			}
		})
	}
}
