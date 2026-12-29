package setupflow

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/runlog/runlogtest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R3.8 a R3.11, R1.3 e R4.1 — roteiro único do -setup e do -init (ST6-*)
// ---------------------------------------------------------------------------

const (
	stKeysQuestion = "[CHAVES] Salvar as chaves ("
	stSecretA      = "sk-test-AAAA"
	stSecretB      = "sk-test-BBBB"
)

type stRun struct {
	res  StepsResult
	out  string
	env  map[string]string
	home string
}

// stSteps roda o roteiro no diretório atual, com PATH e HOME falsos.
func stSteps(t *testing.T, input, home string, greenfield bool, opts StepOptions) stRun {
	t.Helper()
	opts.Home = home
	var out strings.Builder
	res, err := RunSetupSteps(bufio.NewReader(strings.NewReader(input)), &out,
		StepsInput{DocsDir: "docs", Greenfield: greenfield, Options: opts, Deps: newFakeGraphHost("go").deps()})
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out.String())
	}
	env := map[string]string{}
	if b, readErr := os.ReadFile(projectsetup.ProjectEnvPath); readErr == nil {
		env = projectsetup.ParseEnvContent(string(b))
	}
	return stRun{res, out.String(), env, home}
}

func (r stRun) globalSecrets() string {
	b, _ := os.ReadFile(filepath.Join(r.home, ".makercycle/config/secrets.env"))
	return string(b)
}

func stInOrder(t *testing.T, text string, needles ...string) {
	t.Helper()
	pos := 0
	for _, n := range needles {
		i := strings.Index(text[pos:], n)
		if i < 0 {
			t.Fatalf("falta %q nesta ordem %q:\n%s", n, needles, text)
		}
		pos += i + len(n)
	}
}

var stHeaders = []string{"[1/5] Stack", "[2/5] Banco de dados", "[3/5] Git e execução", "[4/5] Chaves globais", "[5/5] Resumo"}

// ST6-H1 (critérios 25 e 15): -yes em projeto Go pequeno, sem entrada, faz o roteiro inteiro e nunca exporta chaves.
func TestSetupStepsYesOnSmallProject(t *testing.T) {
	gfDir(t, true)
	if err := os.Remove(projectsetup.ProjectEnvPath); err != nil {
		t.Fatal(err)
	}
	writeGoMod(t)
	r := stSteps(t, "", t.TempDir(), false, StepOptions{AssumeYes: true})
	stInOrder(t, r.out, stHeaders...)
	assertEnv(t, r.env, map[string]string{"MC_STACK_NAME": "Go", "MC_ISOLATE_WORKTREE": "false", "MC_GRAPH_ENABLED": "false", "MC_KNOWLEDGE_GRAPH_ENABLED": "false"})
	if r.env["MC_DATABASE"] == "" || !r.res.StackOK || r.res.Stack.Name != "Go" || r.res.Database != r.env["MC_DATABASE"] {
		t.Errorf("res=%+v env=%v", r.res, r.env)
	}
	if r.globalSecrets() != "" || strings.Contains(r.out, stKeysQuestion) || !strings.Contains(r.out, "-save-global-keys") {
		t.Errorf("-yes só dá a dica das chaves:\n%s", r.out)
	}
	if projectsetup.IsDir(".git") || strings.Contains(r.out, gfQuestion) {
		t.Errorf("o git só é criado em projeto novo:\n%s", r.out)
	}
	if strings.Contains(r.out, stSecretA) {
		t.Error("valor de chave na saída")
	}
}

// ST6-H2 (critério 24): segunda execução com stdin vazio não repete perguntas e deixa o project.env idêntico.
func TestSetupStepsAreIdempotent(t *testing.T) {
	testutil.ChdirTemp(t)
	runlogtest.CloseGlobal(t)
	writeGoMod(t)
	home := t.TempDir()
	stSteps(t, "", home, false, StepOptions{AssumeYes: true})
	before := testutil.ReadString(t, projectsetup.ProjectEnvPath) + "# do usuário\nMINHA=1\n"
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: before})
	r := stSteps(t, "", home, false, StepOptions{})
	if got := testutil.ReadString(t, projectsetup.ProjectEnvPath); got != before {
		t.Errorf("project.env mudou:\n%s\nantes:\n%s", got, before)
	}
	if !strings.Contains(r.out, "atual: Go") || strings.Contains(r.out, projectsetup.DatabaseMenuTitle) || strings.Contains(r.out, "Confirmar esta stack") || len(r.res.Changed) != 0 {
		t.Errorf("changed=%v\n%s", r.res.Changed, r.out)
	}
}

// ST6-H3 (critério 27): projeto novo faz três perguntas, sem tabela de opções, e termina com o primeiro comando.
func TestSetupStepsGreenfield(t *testing.T) {
	gfDir(t, true)
	if err := os.RemoveAll(".makercycle/config"); err != nil {
		t.Fatal(err)
	}
	r := stSteps(t, "1\n2\n\n", t.TempDir(), true, StepOptions{})
	stInOrder(t, r.out, stHeaders[0], projectsetup.StackPresetMenuTitle, stHeaders[1], projectsetup.DatabaseMenuTitle, stHeaders[2], gfQuestion,
		"[EXECUÇÃO] Projeto novo:", stHeaders[3], stHeaders[4],
		`makercycle -task "Criar a estrutura inicial em Go com SQLite: um exemplo funcional e um teste de fumaça"`)
	for _, s := range []string{eoQuestion, "Worktree isolado", "[GRAFOS]", stKeysQuestion} {
		if strings.Contains(r.out, s) {
			t.Errorf("projeto novo não mostra %q:\n%s", s, r.out)
		}
	}
	if !HasInitialContext("docs") || !InspectGit(".").HasHead || gfCommitted(t) != gfWantFiles {
		t.Error("faltou o contexto inicial ou o commit com exatamente os arquivos previstos")
	}
	if c := cycletest.Git(t, ".", "show", "HEAD:"+projectsetup.ProjectEnvPath); !strings.Contains(c, `MC_DATABASE="SQLite"`) || !strings.Contains(c, `MC_STACK_NAME="Go"`) {
		t.Errorf("o commit deve ter o project.env já respondido:\n%s", c)
	}
}

// ST6-H4 (critério 31): flags -stack/-db respondem sem perguntar; o banco é gravado como digitado na flag.
func TestSetupStepsStackAndDatabaseFlags(t *testing.T) {
	gfDir(t, true)
	r := stSteps(t, "", t.TempDir(), true, StepOptions{AssumeYes: true, Stack: "go", Database: "sqlite"})
	assertEnv(t, r.env, map[string]string{"MC_STACK_NAME": "Go", "MC_DATABASE": "sqlite"})
	if strings.Contains(r.out, projectsetup.StackPresetMenuTitle) || strings.Contains(r.out, projectsetup.DatabaseMenuTitle) || !strings.Contains(r.out, "em Go com SQLite:") {
		t.Errorf("saída:\n%s", r.out)
	}
	// Flags também vencem o que já estava gravado.
	r = stSteps(t, "", t.TempDir(), true, StepOptions{AssumeYes: true, Stack: "python", Database: "none"})
	assertEnv(t, r.env, map[string]string{"MC_STACK_NAME": "Python", "MC_DATABASE": projectsetup.DatabaseNone})
}

// ST6-E1 (critério 31): -yes sem -stack em diretório vazio adia a stack e mostra a flag exata.
func TestSetupStepsYesWithoutStack(t *testing.T) {
	gfDir(t, true)
	if err := os.RemoveAll(".makercycle/config"); err != nil {
		t.Fatal(err)
	}
	r := stSteps(t, "", t.TempDir(), true, StepOptions{AssumeYes: true})
	if r.res.StackOK || r.env["MC_STACK_NAME"] != "" || r.env["MC_DATABASE"] == "" || !strings.Contains(r.out, "-stack go") || !strings.Contains(r.out, "-select-stack") {
		t.Errorf("res=%+v env=%v\n%s", r.res, r.env, r.out)
	}
}

// [REGRESSÃO JUSTIFICADA] ST6-X1 (critério 21): `zzz` em todas as perguntas não devolve erro; vale o padrão, com aviso.
// Na proposta de execução (EO-X1), três inválidas valem como `n`: nenhuma opção é gravada (antes, ela era aceita).
func TestSetupStepsInvalidAnswersNeverFail(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	r := stSteps(t, strings.Repeat("zzz\n", 12), t.TempDir(), false, StepOptions{})
	assertEnv(t, r.env, map[string]string{"MC_STACK_NAME": "Go"})
	for _, k := range eoAllKeys {
		if v, ok := r.env[k]; ok {
			t.Errorf("%s = %q gravada sem aceite", k, v)
		}
	}
	if !strings.Contains(r.out, "[AVISO] Sem resposta válida: nada foi gravado nem instalado") {
		t.Errorf("faltou o aviso:\n%s", r.out)
	}
}

// stKeysProject é um projeto todo configurado: sobra só a pergunta das chaves.
func stKeysProject(t *testing.T, home, homeSecrets string) {
	t.Helper()
	testutil.ChdirTemp(t)
	writeGoMod(t)
	testutil.WriteFiles(t, ".", map[string]string{
		projectsetup.ProjectEnvPath: "MC_STACK_NAME=\"Go\"\nMC_TEST_CMD=\"go test ./...\"\nMC_DATABASE=\"SQLite\"\n" + eoConfigured,
		projectsetup.SecretsEnvPath: "ANTHROPIC_API_KEY=" + stSecretA + "\nOPENAI_API_KEY=" + stSecretB + "\n",
	})
	if homeSecrets != "" {
		testutil.WriteFiles(t, home, map[string]string{".makercycle/config/secrets.env": homeSecrets})
	}
}

// ST6-H5 (critério 6): Enter, EOF e `n` não exportam; `s` exporta. Só nomes na tela.
func TestSetupStepsGlobalKeysQuestion(t *testing.T) {
	for _, tc := range []struct {
		answer string
		saved  bool
	}{{"\n", false}, {"", false}, {"n\n", false}, {"zzz\nzzz\nzzz\n", false}, {"s\n", true}, {"S\n", true}} {
		home := t.TempDir()
		stKeysProject(t, home, "")
		r := stSteps(t, "\n"+tc.answer, home, false, StepOptions{}) // primeira linha: `Alterar? [s/N]` da execução
		if got := r.globalSecrets() != ""; got != tc.saved {
			t.Errorf("resposta %q: exportou=%v; want %v\n%s", tc.answer, got, tc.saved, r.out)
		}
		if !strings.Contains(r.out, stKeysQuestion+"ANTHROPIC_API_KEY, OPENAI_API_KEY) em ~/.makercycle/config/secrets.env para reutilizar em outros projetos? [s/N]:") {
			t.Errorf("pergunta das chaves ausente:\n%s", r.out)
		}
		if tc.saved && !strings.Contains(r.out, "adicionadas: ANTHROPIC_API_KEY, OPENAI_API_KEY") {
			t.Errorf("faltou o resumo da exportação:\n%s", r.out)
		}
		if strings.Contains(r.out, stSecretA) || strings.Contains(r.out, stSecretB) {
			t.Errorf("valor de chave na saída:\n%s", r.out)
		}
	}
}

// ST6-E2: home completa não gera pergunta; valor diferente gera, e o `s` preserva a home.
func TestSetupStepsGlobalKeysAlreadyThere(t *testing.T) {
	same := "ANTHROPIC_API_KEY=" + stSecretA + "\nOPENAI_API_KEY=" + stSecretB + "\n"
	home := t.TempDir()
	stKeysProject(t, home, same)
	if r := stSteps(t, "\n", home, false, StepOptions{}); strings.Contains(r.out, stKeysQuestion) {
		t.Errorf("nada a exportar, nada a perguntar:\n%s", r.out)
	}
	home = t.TempDir()
	other := "ANTHROPIC_API_KEY=" + stSecretA + "\nOPENAI_API_KEY=da-home\n"
	stKeysProject(t, home, other)
	r := stSteps(t, "\ns\n", home, false, StepOptions{})
	if !strings.Contains(r.out, "conflito (home preservada): OPENAI_API_KEY") || r.globalSecrets() != other || strings.Contains(r.out, "da-home") {
		t.Errorf("home=%q\n%s", r.globalSecrets(), r.out)
	}
}

// ST6-X2: falha ao exportar (HOME vazio) é aviso, nunca erro do setup, e nada é criado.
func TestSetupStepsGlobalKeysWithoutHome(t *testing.T) {
	stKeysProject(t, t.TempDir(), "")
	r := stSteps(t, "\ns\n", "", false, StepOptions{})
	if projectsetup.IsFile(".makercycle/config/secrets.env.tmp") || !strings.Contains(r.out, "[AVISO]") || strings.Contains(r.out, stSecretA) {
		t.Errorf("saída:\n%s", r.out)
	}
}

// ST6-H6 (R3.10): o resumo lista chaves gravadas, chaves de API só por nome, pendências e o próximo comando, também no log.
func TestSetupStepsSummaryGoesToLog(t *testing.T) {
	testutil.ChdirTemp(t)
	runlogtest.CloseGlobal(t)
	writeGoMod(t)
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: "OPENAI_API_KEY=" + stSecretB + "\n"})
	runlog.StartRunLog("docs", "teste")
	r := stSteps(t, "", t.TempDir(), false, StepOptions{AssumeYes: true})
	_, summary, _ := strings.Cut(r.out, stHeaders[4])
	logs, _ := filepath.Glob("docs/logs/*")
	if len(logs) != 1 {
		t.Fatalf("logs = %v", logs)
	}
	log := testutil.ReadString(t, logs[0])
	for _, s := range []string{`MC_STACK_NAME="Go"`, `MC_ISOLATE_WORKTREE="false"`, `makercycle -task "..."`} {
		if !strings.Contains(summary, s) || !strings.Contains(log, s) {
			t.Errorf("resumo ou log sem %q:\n%s", s, summary)
		}
	}
	if strings.Contains(r.out+log, stSecretB) {
		t.Error("valor de chave no resumo ou no log")
	}
	changed := "," + strings.Join(r.res.Changed, ",") + ","
	if !strings.Contains(changed, ",MC_STACK_NAME,") || !strings.Contains(changed, ",MC_ISOLATE_WORKTREE,") || strings.Contains(changed, "OPENAI_API_KEY") {
		t.Errorf("changed = %v", r.res.Changed)
	}
}

// ST6-R1: só falha real de gravação vira erro.
func TestSetupStepsWriteError(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/config": "arquivo no lugar da pasta"})
	var out strings.Builder
	if _, err := RunSetupSteps(bufio.NewReader(strings.NewReader("")), &out,
		StepsInput{DocsDir: "docs", Options: StepOptions{AssumeYes: true, Home: t.TempDir()}, Deps: newFakeGraphHost().deps()}); err == nil {
		t.Errorf("gravação impossível deve devolver erro:\n%s", out.String())
	}
}
