package main

import (
	"bufio"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/setupflow"
	"github.com/operafex/makercycle/internal/testutil"
)

// Orquestração (runGuidedGraphSetup), integração do setup guiado de grafos no -setup e documentação nos READMEs.
// Referência: docs/references/setup-guided-graphs.md (stubs em setup_graphs_test.go).

// ---------------------------------------------------------------------------
// Task 5 — runGuidedGraphSetup: orquestração e persistência em project.env
// ---------------------------------------------------------------------------

// GS-H4: aceite (Enter) com os dois binários já instalados grava as 8 chaves.
func TestRunGuidedGraphSetupAcceptWithBinaries(t *testing.T) {
	host := newFakeGraphHost("codegraph", "graphify")
	res, out, env, err := runGraphSetupT(t, "\n", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if !res.Answered || !res.Accepted || !res.CodeGraph || !res.Graphify {
		t.Errorf("resultado incorreto: %+v", res)
	}
	assertEnv(t, env, wantCodeGraphEnv)
	assertEnv(t, env, wantGraphifyEnv)
	if want := []string{cgIndex, gfIndex}; strings.Join(host.calls, "|") != strings.Join(want, "|") {
		t.Errorf("comandos = %v, want %v (CodeGraph antes do Graphify)", host.calls, want)
	}
}

// GS-H5: aceite com instalação automática dos dois via stubs (npm e uv).
func TestRunGuidedGraphSetupAcceptAutoInstalls(t *testing.T) {
	host := newFakeGraphHost("npm", "uv")
	host.provides[cgNpmInstall] = "codegraph"
	host.provides[gfUvInstall] = "graphify"
	res, out, env, err := runGraphSetupT(t, "S\n", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if !res.CodeGraph || !res.Graphify {
		t.Errorf("os dois devem ficar habilitados: %+v\n%s", res, out)
	}
	assertEnv(t, env, wantCodeGraphEnv)
	assertEnv(t, env, wantGraphifyEnv)
}

// GS-H6: recusa grava os dois flags como false e não executa nada.
func TestRunGuidedGraphSetupDecline(t *testing.T) {
	host := newFakeGraphHost("codegraph", "graphify", "npm", "uv")
	res, out, env, err := runGraphSetupT(t, "n\n", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if !res.Answered || res.Accepted || res.CodeGraph || res.Graphify {
		t.Errorf("resultado incorreto: %+v", res)
	}
	assertEnv(t, env, map[string]string{"MC_GRAPH_ENABLED": "false", "MC_KNOWLEDGE_GRAPH_ENABLED": "false"})
	if len(host.calls) != 0 {
		t.Errorf("recusa não pode instalar nem indexar: %v", host.calls)
	}
}

// GS-E2: recusa não sobrescreve flags já definidos e preserva o resto do arquivo.
func TestRunGuidedGraphSetupDeclinePreservesExistingKeys(t *testing.T) {
	initial := "MC_STACK_NAME=\"Go\"\nMC_GRAPH_ENABLED=\"true\"\nMC_GRAPH_BIN=\"mygraph\"\n"
	_, out, env, err := runGraphSetupT(t, "N\n", initial, newFakeGraphHost())
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	assertEnv(t, env, map[string]string{
		"MC_STACK_NAME": "Go", "MC_GRAPH_ENABLED": "true", "MC_GRAPH_BIN": "mygraph",
		"MC_KNOWLEDGE_GRAPH_ENABLED": "false",
	})
}

// GS-E3: EOF/timeout não grava nada nem executa comandos (fluxo não-interativo não muda project.env).
func TestRunGuidedGraphSetupNoAnswerWritesNothing(t *testing.T) {
	host := newFakeGraphHost("codegraph", "graphify")
	res, out, env, err := runGraphSetupT(t, "", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if res.Answered || res.Accepted {
		t.Errorf("sem resposta: %+v", res)
	}
	if len(env) != 0 {
		t.Errorf("sem resposta não deve criar/alterar project.env: %v", env)
	}
	if len(host.calls) != 0 {
		t.Errorf("sem resposta não executa comandos: %v", host.calls)
	}
}

// GS-R1: falha de instalação do CodeGraph não impede o Graphify (provisionamento independente).
func TestRunGuidedGraphSetupCodeGraphFailsGraphifyStillEnabled(t *testing.T) {
	host := newFakeGraphHost("npm", "graphify")
	host.fail[cgNpmInstall] = true
	res, out, env, err := runGraphSetupT(t, "\n", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if res.CodeGraph || !res.Graphify {
		t.Errorf("esperava só o Graphify habilitado: %+v", res)
	}
	if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, setupflow.CodeGraphManualURL) {
		t.Errorf("falha do CodeGraph deve apontar %s:\n%s", setupflow.CodeGraphManualURL, out)
	}
	assertEnv(t, env, map[string]string{"MC_GRAPH_ENABLED": "false"})
	assertEnv(t, env, wantGraphifyEnv)
	if _, ok := env["MC_GRAPH_BIN"]; ok {
		t.Errorf("sem CodeGraph não grava MC_GRAPH_BIN: %v", env)
	}
}

// GS-R2: falha do Graphify mantém MC_KNOWLEDGE_GRAPH_ENABLED=false e o CodeGraph segue habilitado.
func TestRunGuidedGraphSetupGraphifyFailsCodeGraphStillEnabled(t *testing.T) {
	host := newFakeGraphHost("codegraph")
	res, out, env, err := runGraphSetupT(t, "\n", "", host)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out)
	}
	if !res.CodeGraph || res.Graphify {
		t.Errorf("esperava só o CodeGraph habilitado: %+v", res)
	}
	if !strings.Contains(out, "[AVISO]") || !strings.Contains(out, setupflow.GraphifyManualURL) {
		t.Errorf("falha do Graphify deve apontar %s:\n%s", setupflow.GraphifyManualURL, out)
	}
	assertEnv(t, env, wantCodeGraphEnv)
	assertEnv(t, env, map[string]string{"MC_KNOWLEDGE_GRAPH_ENABLED": "false"})
}

// GS-E4: falha de instalação não sobrescreve um flag já definido pelo usuário.
func TestRunGuidedGraphSetupFailurePreservesExistingFlag(t *testing.T) {
	initial := "MC_GRAPH_ENABLED=\"true\"\nMC_GRAPH_BIN=\"mygraph\"\n"
	_, _, env, err := runGraphSetupT(t, "\n", initial, newFakeGraphHost("graphify"))
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	assertEnv(t, env, map[string]string{"MC_GRAPH_ENABLED": "true", "MC_GRAPH_BIN": "mygraph"})
}

// GS-R3: erro ao gravar project.env é devolvido ao chamador.
func TestRunGuidedGraphSetupWriteError(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll("envdir", 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := setupflow.RunGuidedGraphSetup(bufio.NewReader(strings.NewReader("n\n")), io.Discard, "envdir", newFakeGraphHost().deps(), time.Second)
	if err == nil {
		t.Fatal("gravar em um diretório deve devolver erro")
	}
}

// ---------------------------------------------------------------------------
// Task 6 — integração no -setup (setup_run.go)
// ---------------------------------------------------------------------------

func stubSetupGraphDeps(t *testing.T, host *fakeGraphHost) {
	t.Helper()
	orig := setupflow.SetupGraphDeps
	setupflow.SetupGraphDeps = host.deps()
	t.Cleanup(func() { setupflow.SetupGraphDeps = orig })
}

// GS-W1: a pergunta de grafos vem depois do banco e antes do SCOUT; o aceite grava as chaves.
func TestRunProjectSetupAsksGraphsAfterDatabase(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	host := newFakeGraphHost("codegraph", "graphify")
	stubSetupGraphDeps(t, host)
	callsBeforeScout := -1
	runScout := func(core.AgentBinding, string, string, string, bool) (core.TokenStats, error) {
		callsBeforeScout = len(host.calls)
		return core.TokenStats{Total: 1}, nil
	}
	out, stdout, err := runSetupFlowWithScout(t, "\n\n6\n\n", runScout) // docs; confirma Go; sem banco; aceita grafos
	if err != nil || out.Status != "SETUP_OK" {
		t.Fatalf("-setup falhou: %+v err=%v\n%s", out, err, stdout)
	}
	db, graphs := strings.Index(stdout, projectsetup.DatabaseMenuTitle), strings.Index(stdout, setupflow.GraphSetupPrompt)
	if db < 0 || graphs < 0 || graphs < db {
		t.Errorf("a pergunta de grafos deve vir após a de banco:\n%s", stdout)
	}
	if callsBeforeScout != 2 {
		t.Errorf("indexações devem rodar antes do SCOUT: %d comandos antes, calls=%v", callsBeforeScout, host.calls)
	}
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath))
	assertEnv(t, env, wantCodeGraphEnv)
	assertEnv(t, env, wantGraphifyEnv)
	assertEnv(t, env, map[string]string{"MC_STACK_NAME": "Go"})
}

// GS-W2: -setup não-interativo (EOF na pergunta de grafos) segue com SETUP_OK sem gravar flags de grafo.
func TestRunProjectSetupGraphsNonInteractive(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	host := newFakeGraphHost("codegraph", "graphify")
	stubSetupGraphDeps(t, host)
	out, stdout, _, err := runSetupFlow(t, "\n\n6\n")
	if err != nil || out.Status != "SETUP_OK" {
		t.Fatalf("-setup falhou: %+v err=%v\n%s", out, err, stdout)
	}
	if !strings.Contains(stdout, setupflow.GraphSetupPrompt) {
		t.Errorf("a pergunta de grafos deve ser exibida:\n%s", stdout)
	}
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath))
	for _, k := range []string{"MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED"} {
		if _, ok := env[k]; ok {
			t.Errorf("sem resposta, %s não deve ser gravado: %v", k, env)
		}
	}
	if len(host.calls) != 0 {
		t.Errorf("sem resposta, nada é instalado/indexado: %v", host.calls)
	}
}

// runSetupFlowWithScout é runSetupFlow com um SCOUT injetado pelo teste.
func runSetupFlowWithScout(t *testing.T, input string, runScout manualreview.ScoutRunner) (setupflow.SetupOutcome, string, error) {
	t.Helper()
	closeGlobalRunLog(t)
	t.Setenv("MC_DATABASE", "")
	orig := projectsetup.DefaultPromptTimeout
	projectsetup.DefaultPromptTimeout = 200 * time.Millisecond
	t.Cleanup(func() { projectsetup.DefaultPromptTimeout = orig })
	now, _ := fakeClock(setupT0)
	var out setupflow.SetupOutcome
	var err error
	stdout := testutil.CaptureStdout(t, func() {
		out, err = setupflow.RunProjectSetupWith(bufio.NewReader(strings.NewReader(input)), setupScout, "docs", false, runScout, now)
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
			c := testutil.ReadRepoFile(t, file)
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

func TestReadmesDocumentGuidedGraphSetup(t *testing.T) {
	sections := map[string][2]string{
		"README.md":       {"### 2. Onboard an existing project — `-setup` (Stage 0)", "### Auto-Detected & Custom Stacks"},
		"README.pt-BR.md": {"### 2. Onboarding de projeto existente — `-setup` (Etapa 0)", "### Detecção Automática e Personalização de Stack"},
	}
	needles := []string{
		"CodeGraph", "Graphify", "[S/n]",
		"npm install -g @colbymchenry/codegraph",
		"uv tool install graphify", "pipx install graphify", "pip install --user graphify",
		"codegraph index .", "graphify update .",
		"MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED",
		"https://github.com/colbymchenry/codegraph", "https://github.com/Graphify-Labs/graphify",
	}
	for file, bounds := range sections {
		t.Run(file, func(t *testing.T) {
			c := testutil.ReadRepoFile(t, file)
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
