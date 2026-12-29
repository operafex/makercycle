package setupflow

import (
	"bufio"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R2.2 a R2.7 — passo "Execução" (EO-*). Substitui a pergunta [GRAFOS] do -setup.
// Nenhum teste instala nada: fakeGraphHost simula o PATH e os comandos.
// ---------------------------------------------------------------------------

const (
	eoQuestion  = "Aceitar? [S/n/e]"
	eoExhausted = "[AVISO] Sem resposta válida: nada foi gravado nem instalado"
)

var eoAllKeys = []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_APPLY_ON_APPROVE", "MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED", "MC_FORBIDDEN_PATHS"}

// eoConfig é um projeto grande, com git e com vendor/ entre os caminhos proibidos.
func eoConfig(host *fakeGraphHost) ExecOptionsConfig {
	return ExecOptionsConfig{EnvPath: projectsetup.ProjectEnvPath, ModelsEnvPath: projectsetup.ModelsEnvPath,
		Metrics: epLarge, Git: epGitOK, ForbiddenDirs: []string{"vendor/"}, Deps: host.deps(), Timeout: time.Second}
}

type eoRun struct {
	res ExecOptionsResult
	out string
	raw string            // project.env depois da execução ("" se não existir)
	env map[string]string // o mesmo, já lido
}

func eoExec(t *testing.T, input, initial string, cfg ExecOptionsConfig) eoRun {
	t.Helper()
	testutil.ChdirTemp(t)
	if initial != "" {
		testutil.WriteFiles(t, ".", map[string]string{projectsetup.ProjectEnvPath: initial})
	}
	var out strings.Builder
	res, err := RunExecOptions(bufio.NewReader(strings.NewReader(input)), &out, cfg)
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, out.String())
	}
	raw, _ := os.ReadFile(projectsetup.ProjectEnvPath)
	return eoRun{res, out.String(), string(raw), projectsetup.ParseEnvContent(string(raw))}
}

// EO-H1 (critério 9): Enter instala só o que a proposta marcou "sim" e grava só as chaves das opções.
func TestExecOptionsEnterAcceptsProposal(t *testing.T) {
	for _, input := range []string{"\n", "S\n", "s\n"} {
		host := newFakeGraphHost("npm")
		host.provides[cgNpmInstall] = "codegraph"
		r := eoExec(t, input, "# nota\nMC_STACK_NAME=\"Go\"\nMC_PLAN_EFFORT=\"medium\"\n", eoConfig(host))
		assertEnv(t, r.env, map[string]string{"MC_STACK_NAME": "Go", "MC_PLAN_EFFORT": "medium", "MC_ISOLATE_WORKTREE": "true",
			"MC_WORKTREE_APPLY_ON_APPROVE": "true", "MC_KNOWLEDGE_GRAPH_ENABLED": "false", "MC_FORBIDDEN_PATHS": "vendor/"})
		assertEnv(t, r.env, wantCodeGraphEnv)
		if len(r.env) != 2+5+3 {
			t.Errorf("chaves inesperadas em project.env: %v", r.env)
		}
		if !strings.HasPrefix(r.raw, "# nota\n") {
			t.Errorf("comentário perdido:\n%s", r.raw)
		}
		if got := strings.Join(host.calls, "|"); got != cgNpmInstall+"|"+cgIndex {
			t.Errorf("comandos = %q", got)
		}
		if q, i := strings.Index(r.out, eoQuestion), strings.Index(r.out, cgNpmInstall); q < 0 || i < 0 || i > q {
			t.Errorf("a instalação deve aparecer antes da pergunta:\n%s", r.out)
		}
		if !r.res.Saved {
			t.Errorf("resultado = %+v", r.res)
		}
	}
}

// EO-H2: com as duas ferramentas disponíveis, grava as 8 chaves dos grafos e só reindexa.
func TestExecOptionsAcceptWithBinariesInstalled(t *testing.T) {
	host := newFakeGraphHost("codegraph", "graphify")
	r := eoExec(t, "\n", "", eoConfig(host))
	assertEnv(t, r.env, wantCodeGraphEnv)
	assertEnv(t, r.env, wantGraphifyEnv)
	if got := strings.Join(host.calls, "|"); got != cgIndex+"|"+gfIndex {
		t.Errorf("comandos = %q", got)
	}
}

// EO-E1 (critério 10): `n` e EOF não gravam nem instalam, e dizem como voltar.
func TestExecOptionsDeclineOrNoAnswer(t *testing.T) {
	const initial = "MC_STACK_NAME=Go\n"
	for _, input := range []string{"n\n", "N\n", ""} {
		host := newFakeGraphHost("codegraph", "npm", "uv")
		r := eoExec(t, input, initial, eoConfig(host))
		if r.raw != initial || len(host.calls) != 0 || r.res.Saved || !strings.Contains(r.out, "makercycle -setup") {
			t.Errorf("entrada %q: env=%q comandos=%v\n%s", input, r.raw, host.calls, r.out)
		}
	}
}

// EO-E2 (critério 10): timeout é como EOF.
func TestExecOptionsTimeout(t *testing.T) {
	testutil.ChdirTemp(t)
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close(); _ = pr.Close() })
	host := newFakeGraphHost("codegraph")
	cfg := eoConfig(host)
	cfg.Timeout = 30 * time.Millisecond
	res, err := RunExecOptions(bufio.NewReader(pr), io.Discard, cfg)
	if err != nil || res.Saved || len(host.calls) != 0 || projectsetup.IsFile(projectsetup.ProjectEnvPath) {
		t.Errorf("res=%+v err=%v comandos=%v", res, err, host.calls)
	}
}

// [REGRESSÃO JUSTIFICADA] EO-X1: resposta inválida repete; três inválidas valem como `n`, porque a proposta pode
// instalar pacotes globais e isso exige um aceite explícito (antes, a proposta era aceita).
func TestExecOptionsInvalidAnswers(t *testing.T) {
	r := eoExec(t, "zzz\nn\n", "", eoConfig(newFakeGraphHost("codegraph")))
	if r.res.Saved || strings.Count(r.out, eoQuestion) != 2 {
		t.Errorf("a resposta válida deve valer: %+v\n%s", r.res, r.out)
	}
	// Um "S" depois da terceira inválida não é lido: a pergunta já terminou.
	for _, initial := range []string{"", "MC_STACK_NAME=Go\n"} {
		host := newFakeGraphHost("npm", "uv")
		host.provides[cgNpmInstall] = "codegraph"
		r = eoExec(t, "zzz\nzzz\nzzz\nS\n", initial, eoConfig(host))
		if r.res.Saved || r.raw != initial || len(host.calls) != 0 || strings.Count(r.out, eoQuestion) != 3 {
			t.Errorf("três inválidas valem como n: %+v env=%q comandos=%v\n%s", r.res, r.raw, host.calls, r.out)
		}
		for _, s := range []string{"[AVISO] Sem resposta válida: nada foi gravado nem instalado\n", execDeclined} {
			if !strings.Contains(r.out, s) {
				t.Errorf("saída sem %q:\n%s", s, r.out)
			}
		}
		if strings.Contains(r.out, "proposta aceita") {
			t.Errorf("a saída não pode dizer que a proposta foi aceita:\n%s", r.out)
		}
	}
}

// EO-H3 (critério 11): a edição troca item a item; "não" grava false sobre true e não chama o instalador.
func TestExecOptionsEdit(t *testing.T) {
	host := newFakeGraphHost("codegraph", "graphify")
	// worktree mantém; aplicar mantém; CodeGraph n; Graphify mantém; proibidos: lista nova.
	r := eoExec(t, "e\n\n\nn\n\nlegado/,db/schema.rb\n", "MC_GRAPH_ENABLED=\"true\"\nMC_GRAPH_BIN=\"codegraph\"\n", eoConfig(host))
	assertEnv(t, r.env, map[string]string{"MC_ISOLATE_WORKTREE": "true", "MC_WORKTREE_APPLY_ON_APPROVE": "true", "MC_GRAPH_ENABLED": "false",
		"MC_KNOWLEDGE_GRAPH_ENABLED": "true", "MC_FORBIDDEN_PATHS": "legado/,db/schema.rb"})
	if got := strings.Join(host.calls, "|"); got != gfIndex {
		t.Errorf("comandos = %q; o CodeGraph recusado não roda nada", got)
	}
	if !strings.Contains(r.out, "Aplicar entrega aprovada") {
		t.Errorf("com worktree ligado a edição pergunta se aplica:\n%s", r.out)
	}
}

// EO-H4 (critério 11): com o worktree desligado, "aplicar" não é perguntado e fica false; `-` limpa os proibidos.
func TestExecOptionsEditWithoutWorktreeSkipsApply(t *testing.T) {
	r := eoExec(t, "e\nn\nn\nn\n-\n", "", eoConfig(newFakeGraphHost("codegraph", "graphify")))
	assertEnv(t, r.env, map[string]string{"MC_ISOLATE_WORKTREE": "false", "MC_WORKTREE_APPLY_ON_APPROVE": "false", "MC_GRAPH_ENABLED": "false",
		"MC_KNOWLEDGE_GRAPH_ENABLED": "false", "MC_FORBIDDEN_PATHS": ""})
	if len(r.env) != 5 {
		t.Errorf("project.env = %v", r.env)
	}
}

// EO-X2: na edição, lista de proibidos inválida repete a pergunta; EOF no meio não grava nada.
func TestExecOptionsEditInvalidPathsAndEOF(t *testing.T) {
	r := eoExec(t, "e\nn\nn\nn\n/etc\n.\nlegado/\n", "", eoConfig(newFakeGraphHost()))
	if r.env["MC_FORBIDDEN_PATHS"] != "legado/" {
		t.Errorf("proibidos = %q\n%s", r.env["MC_FORBIDDEN_PATHS"], r.out)
	}
	host := newFakeGraphHost("codegraph")
	if r = eoExec(t, "e\ns\n", "", eoConfig(host)); r.raw != "" || r.res.Saved || len(host.calls) != 0 {
		t.Errorf("EOF durante a edição não grava nem instala: %q %v", r.raw, host.calls)
	}
}

// EO-X3: na edição, três respostas inválidas valem como recusa, igual à pergunta principal: nada é gravado nem
// instalado, inclusive o que já tinha sido respondido, e as perguntas seguintes não são feitas.
func TestExecOptionsEditExhaustedDeclines(t *testing.T) {
	const invalid = "zzz\nzzz\nzzz\n"
	for name, tc := range map[string]struct{ input, question string }{
		"worktree":  {"e\n" + invalid + "s\n\n\n\n\n", "s ou n]: "},
		"aplicar":   {"e\ns\n" + invalid + "s\n\n\n\n", "Aplicar entrega aprovada"},
		"CodeGraph": {"e\ns\ns\n" + invalid + "s\n\n\n", "CodeGraph"},
		"Graphify":  {"e\ns\ns\ns\n" + invalid + "s\n\n", "Graphify"},
		"proibidos": {"e\ns\ns\ns\ns\n/etc\n../fora\n.\nlegado/\n", "lista separada por vírgulas]: "},
	} {
		for _, initial := range []string{"", "MC_STACK_NAME=Go\nMC_GRAPH_ENABLED=\"false\"\n"} {
			t.Run(name, func(t *testing.T) {
				host := newFakeGraphHost("npm", "uv")
				host.provides[cgNpmInstall] = "codegraph"
				r := eoExec(t, tc.input, initial, eoConfig(host))
				if r.res.Saved || r.raw != initial || len(host.calls) != 0 {
					t.Errorf("três inválidas valem como recusa: %+v env=%q comandos=%v", r.res, r.raw, host.calls)
				}
				if !strings.Contains(r.out, eoExhausted+"\n"+execDeclined+"\n") {
					t.Errorf("saída sem o aviso seguido de %q:\n%s", execDeclined, r.out)
				}
				if n := strings.Count(r.out, "[AVISO] Resposta inválida"); n != 3 {
					t.Errorf("%d respostas inválidas; want 3\n%s", n, r.out)
				}
				if i := strings.LastIndex(r.out, "[Enter = mantém"); i < 0 || !strings.Contains(r.out[strings.LastIndex(r.out[:i], "\n")+1:], tc.question) {
					t.Errorf("a última pergunta deveria ser a que esgotou (%q):\n%s", tc.question, r.out)
				}
			})
		}
	}
}

// EO-E5: duas inválidas e uma válida seguem valendo; EOF e timeout na edição recusam sem o aviso de resposta inválida.
func TestExecOptionsEditOtherOutcomesUnchanged(t *testing.T) {
	r := eoExec(t, "e\nzzz\nzzz\nn\nn\nn\n/etc\n.\nlegado/\n", "", eoConfig(newFakeGraphHost()))
	if !r.res.Saved || r.env["MC_ISOLATE_WORKTREE"] != "false" || r.env["MC_FORBIDDEN_PATHS"] != "legado/" {
		t.Errorf("a terceira resposta é válida: %+v %v\n%s", r.res, r.env, r.out)
	}
	for name, input := range map[string]string{"EOF na opção": "e\ns\nzzz\nzzz\n", "EOF nos proibidos": "e\ns\ns\ns\ns\n/etc\n"} {
		host := newFakeGraphHost("npm", "uv")
		r := eoExec(t, input, "", eoConfig(host))
		if r.res.Saved || r.raw != "" || len(host.calls) != 0 || strings.Contains(r.out, eoExhausted) || !strings.Contains(r.out, execDeclined) {
			t.Errorf("%s: %+v env=%q comandos=%v\n%s", name, r.res, r.raw, host.calls, r.out)
		}
	}

	testutil.ChdirTemp(t)
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close(); _ = pr.Close() })
	go func() { _, _ = io.WriteString(pw, "e\n") }()
	host := newFakeGraphHost("npm", "uv")
	cfg := eoConfig(host)
	cfg.Timeout = 300 * time.Millisecond
	var out strings.Builder
	res, err := RunExecOptions(bufio.NewReader(pr), &out, cfg)
	if err != nil || res.Saved || len(host.calls) != 0 || projectsetup.IsFile(projectsetup.ProjectEnvPath) ||
		!strings.Contains(out.String(), "[Enter = mantém") || strings.Contains(out.String(), eoExhausted) {
		t.Errorf("timeout na edição: res=%+v err=%v comandos=%v\n%s", res, err, host.calls, out.String())
	}
}

// EO-R1 (critério 12): falha de instalação desliga a opção com o link manual; falha só na indexação a mantém.
func TestExecOptionsInstallFailures(t *testing.T) {
	host := newFakeGraphHost("npm", "graphify")
	host.fail[cgNpmInstall] = true
	host.fail[gfIndex] = true
	r := eoExec(t, "\n", "MC_GRAPH_ENABLED=\"true\"\n", eoConfig(host))
	assertEnv(t, r.env, map[string]string{"MC_GRAPH_ENABLED": "false", "MC_KNOWLEDGE_GRAPH_ENABLED": "true"})
	if _, ok := r.env["MC_GRAPH_BIN"]; ok {
		t.Errorf("sem CodeGraph não grava MC_GRAPH_BIN: %v", r.env)
	}
	for _, s := range []string{"[AVISO]", CodeGraphManualURL, "makercycle -setup"} {
		if !strings.Contains(r.out, s) {
			t.Errorf("saída sem %q:\n%s", s, r.out)
		}
	}
	if len(r.res.Warnings) == 0 {
		t.Error("a falha deve ir para os avisos do resumo")
	}
}

// EO-E3: um grafo já ligado com binário próprio do usuário é mantido como está.
func TestExecOptionsKeepsCustomGraphBinary(t *testing.T) {
	host := newFakeGraphHost("meu-grafo", "npm")
	r := eoExec(t, "\n", "MC_GRAPH_ENABLED=\"true\"\nMC_GRAPH_BIN=\"meu-grafo\"\nMC_GRAPH_ARGS=\"x {{TARGET}}\"\n", eoConfig(host))
	assertEnv(t, r.env, map[string]string{"MC_GRAPH_ENABLED": "true", "MC_GRAPH_BIN": "meu-grafo", "MC_GRAPH_ARGS": "x {{TARGET}}"})
	if host.called(cgNpmInstall) {
		t.Errorf("não deve instalar o CodeGraph por cima: %v", host.calls)
	}
}

// EO-H5 (critério 15): flags gravam a opção; -yes aceita tudo sem ler a entrada e lista as instalações.
func TestExecOptionsFlagsAndYes(t *testing.T) {
	host := newFakeGraphHost("npm", "graphify")
	host.provides[cgNpmInstall] = "codegraph"
	cfg := eoConfig(host)
	cfg.AssumeYes = true
	cfg.Flags = map[string]bool{"MC_ISOLATE_WORKTREE": false, "MC_KNOWLEDGE_GRAPH_ENABLED": false}
	r := eoExec(t, "", "MC_KNOWLEDGE_GRAPH_ENABLED=\"true\"\n", cfg)
	assertEnv(t, r.env, map[string]string{"MC_ISOLATE_WORKTREE": "false", "MC_WORKTREE_APPLY_ON_APPROVE": "false", "MC_GRAPH_ENABLED": "true", "MC_KNOWLEDGE_GRAPH_ENABLED": "false"})
	if strings.Contains(r.out, eoQuestion) || !strings.Contains(r.out, cgNpmInstall) || !strings.Contains(r.out, "(definida por flag)") {
		t.Errorf("saída do -yes:\n%s", r.out)
	}
}

const eoConfigured = "MC_ISOLATE_WORKTREE=\"true\"\nMC_WORKTREE_APPLY_ON_APPROVE=\"true\"\nMC_GRAPH_ENABLED=\"true\"\nMC_GRAPH_BIN=\"codegraph\"\nMC_KNOWLEDGE_GRAPH_ENABLED=\"false\"\nMC_FORBIDDEN_PATHS=\"vendor/\"\n"

// EO-H6 (critério 16): tudo configurado vira uma linha; Enter, EOF e -yes não alteram o arquivo; `s` mostra a proposta.
func TestExecOptionsRerun(t *testing.T) {
	line := "[EXECUÇÃO] atual: worktree=sim | aplicar=sim | CodeGraph=sim | Graphify=não | proibidos=vendor/"
	for _, input := range []string{"\n", "", "n\n"} {
		host := newFakeGraphHost("codegraph")
		r := eoExec(t, input, eoConfigured, eoConfig(host))
		if r.raw != eoConfigured || len(host.calls) != 0 || !strings.Contains(r.out, line) || !strings.Contains(r.out, "Alterar? [s/N]") || strings.Contains(r.out, eoQuestion) {
			t.Errorf("entrada %q: comandos=%v\n%s", input, host.calls, r.out)
		}
	}
	host := newFakeGraphHost("codegraph")
	cfg := eoConfig(host)
	cfg.AssumeYes = true
	if r := eoExec(t, "", eoConfigured, cfg); r.raw != eoConfigured || strings.Contains(r.out, "Alterar?") || len(host.calls) != 0 {
		t.Errorf("-yes com tudo configurado: %v\n%s", host.calls, r.out)
	}
	r := eoExec(t, "s\nn\n", eoConfigured, eoConfig(newFakeGraphHost("codegraph")))
	if r.raw != eoConfigured || !strings.Contains(r.out, "(atual)") || !strings.Contains(r.out, eoQuestion) {
		t.Errorf("`s` deve mostrar a proposta com os valores atuais:\n%s", r.out)
	}
}

// EO-H7 (critério 8d): projeto novo só imprime a linha de adiamento; flags explícitas ainda são gravadas.
func TestExecOptionsGreenfield(t *testing.T) {
	cfg := eoConfig(newFakeGraphHost("npm", "uv"))
	cfg.Greenfield, cfg.Metrics = true, ProjectMetrics{}
	r := eoExec(t, "", "", cfg)
	if strings.TrimSpace(r.out) != "[EXECUÇÃO] Projeto novo: grafos e worktree ficam para depois (uma dica aparece quando o projeto crescer)" || r.raw != "" {
		t.Errorf("env=%q saída:\n%s", r.raw, r.out)
	}
	cfg.Flags = map[string]bool{"MC_ISOLATE_WORKTREE": true}
	if r = eoExec(t, "", "", cfg); r.env["MC_ISOLATE_WORKTREE"] != "true" || len(r.env) != 1 {
		t.Errorf("só a opção pedida por flag é gravada: %v", r.env)
	}
}

// EO-E4: o models.env vence o project.env; se ele anula o que foi aceito, o passo avisa em vez de prometer.
func TestExecOptionsWarnsWhenModelsEnvOverrides(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{projectsetup.ModelsEnvPath: "MC_ISOLATE_WORKTREE=\"false\"\nMC_FORBIDDEN_PATHS=\"\"\n"})
	var out strings.Builder
	res, err := RunExecOptions(bufio.NewReader(strings.NewReader("\n")), &out, eoConfig(newFakeGraphHost("codegraph")))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "MC_ISOLATE_WORKTREE") || !strings.Contains(res.Warnings[0], projectsetup.ModelsEnvPath) {
		t.Errorf("avisos = %q", res.Warnings)
	}
	if !strings.Contains(out.String(), "[AVISO] MC_ISOLATE_WORKTREE") {
		t.Errorf("o aviso deve aparecer na tela:\n%s", out.String())
	}
}

// EO-R2: erro real de gravação é devolvido; os caminhos propostos são aceitos pela validação do ciclo.
func TestExecOptionsWriteErrorAndValidPaths(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll("pasta", 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := eoConfig(newFakeGraphHost())
	cfg.EnvPath = "pasta"
	if _, err := RunExecOptions(bufio.NewReader(strings.NewReader("\n")), io.Discard, cfg); err == nil {
		t.Error("gravar em uma pasta deve devolver erro")
	}
	r := eoExec(t, "\n", "", eoConfig(newFakeGraphHost()))
	paths, err := knowledge.ResolveForbiddenPaths(testutil.FakeGetenv(r.env))
	if err != nil || len(paths) != 1 || paths[0] != "vendor/" {
		t.Errorf("paths=%v err=%v", paths, err)
	}
	for _, k := range eoAllKeys {
		if _, ok := r.env[k]; !ok {
			t.Errorf("%s apareceu na proposta e deve ser gravada", k)
		}
	}
}
