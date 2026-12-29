package projectsetup

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup/projecttest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R3.2, R3.3, R3.6, R3.7 e R4.6 — perguntas de stack (SQ-*)
// ---------------------------------------------------------------------------

func sqRoot(t *testing.T, files map[string]string) (root, envPath string) {
	t.Helper()
	root = t.TempDir()
	testutil.WriteFiles(t, root, files)
	return root, filepath.Join(root, ".makercycle", "config", "project.env")
}

// SQ-H1: a detecção mostra o arquivo de origem.
func TestConfirmSetupStackShowsEvidence(t *testing.T) {
	root, envPath := goProjectRoot(t)
	_, _, out, err := runConfirm(t, root, envPath, "\n")
	if err != nil || !strings.Contains(out, "[STACK] Detectada: Go (go.mod) | testes: go test -v -race ./...") {
		t.Errorf("err=%v; evidência ausente:\n%s", err, out)
	}
	if _, ok := ParseEnvContent(testutil.ReadString(t, envPath))["MC_STACK_ALTERNATIVES"]; ok {
		t.Error("com um só candidato não há alternativas a gravar")
	}
}

// SQ-H2: com dois candidatos, Enter aceita o primeiro e o número escolhe outro; o preterido vai para MC_STACK_ALTERNATIVES.
func TestConfirmSetupStackMultipleCandidates(t *testing.T) {
	files := map[string]string{"go.mod": "module x\n", "package.json": `{"scripts":{"test":"jest"}}`}
	for input, want := range map[string][2]string{"\n": {"Go", "Node.js"}, "1\n": {"Go", "Node.js"}, "2\n": {"Node.js", "Go"}, "": {"Go", "Node.js"}, "9\nzzz\n2\n": {"Node.js", "Go"}} {
		root, envPath := sqRoot(t, files)
		s, ok, out, err := runConfirm(t, root, envPath, input)
		if err != nil || !ok || s.Name != want[0] {
			t.Fatalf("entrada %q: s=%+v ok=%v err=%v\n%s", input, s, ok, err, out)
		}
		if !strings.Contains(out, "[1] Go (go.mod)") || !strings.Contains(out, "[2] Node.js (package.json)") {
			t.Errorf("os dois candidatos devem aparecer com a origem:\n%s", out)
		}
		env := ParseEnvContent(testutil.ReadString(t, envPath))
		if env["MC_STACK_NAME"] != want[0] || env["MC_STACK_ALTERNATIVES"] != want[1] {
			t.Errorf("entrada %q: project.env = %v", input, env)
		}
	}
}

// SQ-H3: Node sem script de teste pergunta o comando, e nunca grava `npm test`.
func TestConfirmSetupStackAsksMissingTestCommand(t *testing.T) {
	root, envPath := sqRoot(t, map[string]string{"package.json": `{"name":"x"}`})
	s, ok, out, err := runConfirm(t, root, envPath, "\n\nnode --test\n")
	if err != nil || !ok || s.TestCmd != "node --test" {
		t.Fatalf("s=%+v ok=%v err=%v\n%s", s, ok, err, out)
	}
	if n := strings.Count(out, "MC_TEST_CMD"); n < 2 {
		t.Errorf("o comando é obrigatório: Enter deve repetir a pergunta\n%s", out)
	}
	if env := ParseEnvContent(testutil.ReadString(t, envPath)); env["MC_TEST_CMD"] != "node --test" || env["MC_STACK_NAME"] != "Node.js" {
		t.Errorf("project.env = %v", env)
	}
}

// SQ-X1: sem resposta para o comando obrigatório a stack fica para depois, sem erro e sem inventar comando.
func TestConfirmSetupStackDefersWithoutTestCommand(t *testing.T) {
	for _, input := range []string{"", "\n", "\n\n\n\n"} {
		root, envPath := sqRoot(t, map[string]string{"package.json": `{"name":"x"}`})
		_, ok, out, err := runConfirm(t, root, envPath, input)
		if err != nil || ok || !strings.Contains(out, "[AVISO]") || !strings.Contains(out, "-select-stack") {
			t.Errorf("entrada %q: ok=%v err=%v\n%s", input, ok, err, out)
		}
		env := ParseEnvContent(testutil.ReadString(t, envPath))
		if env["MC_TEST_CMD"] != "" || env["MC_STACK_NAME"] != "" || env["MC_DOCS_DIR"] != "docs" {
			t.Errorf("entrada %q: project.env = %v", input, env)
		}
	}
}

// SQ-X2: `zzz` três vezes assume o padrão e avisa; `zzz` e uma válida aceita a válida.
func TestStackQuestionsSurviveInvalidAnswers(t *testing.T) {
	root, envPath := goProjectRoot(t)
	s, ok, out, err := runConfirm(t, root, envPath, "zzz\nzzz\nzzz\n")
	if err != nil || !ok || s.Name != "Go" || !strings.Contains(out, "[AVISO]") {
		t.Errorf("confirmação: s=%+v ok=%v err=%v\n%s", s, ok, err, out)
	}
	root, envPath = goProjectRoot(t)
	if s, ok, _, err = runConfirm(t, root, envPath, "zzz\np\n5\n"); err != nil || !ok || s.Name != "Rust" {
		t.Errorf("inválida e válida: s=%+v ok=%v err=%v", s, ok, err)
	}

	p, ok, out, err := runPresetMenu(t, "zzz\n0\n7\n1\n")
	if err != nil || ok || p != (StackPreset{}) || !strings.Contains(out, "[AVISO]") {
		t.Errorf("menu de presets: três inválidas devem pular: p=%+v ok=%v err=%v\n%s", p, ok, err, out)
	}
	if p, ok, _, err = runPresetMenu(t, "zzz\n4\n"); err != nil || !ok || p.Name != "Python" {
		t.Errorf("menu de presets: p=%+v ok=%v err=%v", p, ok, err)
	}

	testutil.ChdirTemp(t)
	got, out, err := runSelect(t, testutil.WriteEnv(t, nestEnv), "zzz\nzzz\nzzz\n")
	if err != nil || !strings.Contains(out, "[AVISO]") {
		t.Errorf("SelectStack: err=%v\n%s", err, out)
	}
	projecttest.AssertStack(t, got, wantNest)
}

// SQ-H4: o menu do -task é o do -setup, precedido da stack do projeto.
func TestStackMenusOfferTheSameList(t *testing.T) {
	testutil.ChdirTemp(t)
	labels := func(out string) []string {
		var l []string
		for _, line := range strings.Split(out, "\n") {
			if n, label, ok := strings.Cut(strings.TrimSpace(line), "] "); ok && strings.HasPrefix(n, "[") && len(n) == 2 {
				l = append(l, label)
			}
		}
		return l
	}
	_, _, setupOut, _ := runPresetMenu(t, "\n")
	_, withProject, _ := runSelect(t, testutil.WriteEnv(t, nestEnv), "\n")
	_, without, _ := runSelect(t, "nao-existe.env", "1\n")
	setup, task, manual := labels(setupOut), labels(withProject), labels(without)
	if len(setup) != len(StackPresets)+1 || setup[len(setup)-1] != "Personalizada" {
		t.Fatalf("menu do -setup = %v", setup)
	}
	if len(task) == 0 || task[0] != "Projeto Atual (Auto-detectado): NestJS + Jest" || strings.Join(task[1:], "|") != strings.Join(setup, "|") {
		t.Errorf("menu do -task = %v; want a stack do projeto e depois %v", task, setup)
	}
	if strings.Join(manual, "|") != strings.Join(setup, "|") {
		t.Errorf("menu sem stack salva = %v; want %v", manual, setup)
	}
}

// SQ-E1: sem project.env, a stack detectada na pasta vira a opção [1] e o padrão.
func TestSelectStackUsesDetectedStackWithoutEnv(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteFiles(t, ".", map[string]string{"go.mod": "module x\n"})
	got, out, err := runSelect(t, "nao-existe.env", "\n")
	if err != nil || !strings.Contains(out, "[1] Projeto Atual (Auto-detectado): Go") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	projecttest.AssertStack(t, got, projecttest.WantGo)
}

// SQ-X3: sem stack nenhuma, o -task não pode seguir sem comando de testes: erro de configuração, com a saída.
func TestSelectStackWithoutAnyStackIsConfigurationError(t *testing.T) {
	testutil.ChdirTemp(t)
	for _, input := range []string{"", "\n", "zzz\nzzz\nzzz\n"} {
		if _, _, err := runSelect(t, "nao-existe.env", input); !errors.Is(err, ErrStackNotSelected) {
			t.Errorf("entrada %q: err = %v; want ErrStackNotSelected", input, err)
		}
	}
	if !strings.Contains(ErrStackNotSelected.Error(), "-select-stack") {
		t.Errorf("a mensagem deve dizer o que fazer: %v", ErrStackNotSelected)
	}
}

// SQ-H5: valores de -stack e -db.
func TestStackAndDatabaseFlags(t *testing.T) {
	if got := strings.Join(StackFlagNames(), ","); got != "go,node-api,node-front,python,rust" {
		t.Errorf("StackFlagNames = %s", got)
	}
	for i, name := range StackFlagNames() {
		if p, ok := StackPresetByFlag(name); !ok || p != StackPresets[i] {
			t.Errorf("StackPresetByFlag(%q) = %+v, %v", name, p, ok)
		}
	}
	if _, ok := StackPresetByFlag("cobol"); ok {
		t.Error("preset inexistente aceito")
	}
	if got := strings.Join(DatabaseFlagNames(), ","); got != "postgres,sqlite,mysql,mongodb,none" {
		t.Errorf("DatabaseFlagNames = %s", got)
	}
	// O valor da flag é gravado como o PRD define (MC_DATABASE="sqlite"); o rótulo é o que aparece em textos.
	for flag, want := range map[string][2]string{"postgres": {"postgres", "PostgreSQL"}, "sqlite": {"sqlite", "SQLite"}, "mysql": {"mysql", "MySQL/MariaDB"}, "mongodb": {"mongodb", "MongoDB"}, "none": {DatabaseNone, DatabaseNone}} {
		v, ok := DatabaseByFlag(flag)
		if !ok || v != want[0] || DatabaseLabel(v) != want[1] {
			t.Errorf("%s: valor=%q ok=%v rótulo=%q; want %v", flag, v, ok, DatabaseLabel(v), want)
		}
	}
	if _, ok := DatabaseByFlag("oracle"); ok {
		t.Error("banco inexistente aceito")
	}
	if DatabaseLabel("CockroachDB") != "CockroachDB" {
		t.Error("banco personalizado mantém o nome")
	}
}

// SQ-E2: pastas ocultas (skills e assistentes instalados pelo -init) não tornam o projeto "existente".
func TestIsGreenfieldIgnoresHiddenDirs(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{".agents/skills/x/run.py": "x\n", ".claude/helpers/a.js": "x\n"})
	if !IsGreenfieldProject(root) {
		t.Error("código só em pastas ocultas da raiz não é código do projeto")
	}
}

// customOptionsHint é o texto das opções válidas quando o comando é recusado, igual nas perguntas de stack.
const customOptionsHint = "um comando, sem aspas duplas"

// RP-H1: na stack personalizada, aspas duplas ou retorno de carro repetem só a pergunta afetada e o valor válido é aceito.
func TestCustomPresetReasksUnsafeCommands(t *testing.T) {
	want := StackPreset{Name: "X", BuildCmd: "b", TestCmd: "t", LintCmd: "l"}
	for name, tc := range map[string]struct{ input, key, bad string }{
		"testes com aspas": {"6\nX\nb\nsh -c \"t\"\nt\nl\n", "(MC_TEST_CMD", `sh -c "t"`},
		"build com aspas":  {"6\nX\nsh -c \"b\"\nb\nt\nl\n", "(MC_BUILD_CMD", `sh -c "b"`},
		"lint com aspas":   {"6\nX\nb\nt\nsh -c \"l\"\nl\n", "(MC_LINT_CMD", `sh -c "l"`},
		"testes com CR":    {"6\nX\nb\nt\rx\nt\nl\n", "(MC_TEST_CMD", "t\rx"},
		"build com CR":     {"6\nX\nb\rx\nb\nt\nl\n", "(MC_BUILD_CMD", "b\rx"},
		"lint com CR":      {"6\nX\nb\nt\nl\rx\nl\n", "(MC_LINT_CMD", "l\rx"},
	} {
		t.Run(name, func(t *testing.T) {
			p, ok, out, err := runPresetMenu(t, tc.input)
			if err != nil || !ok || p != want {
				t.Errorf("p=%+v ok=%v err=%v; want %+v", p, ok, err, want)
			}
			for _, key := range []string{"(MC_BUILD_CMD", "(MC_TEST_CMD", "(MC_LINT_CMD"} {
				n := 1
				if key == tc.key {
					n = 2
				}
				if got := strings.Count(out, key); got != n {
					t.Errorf("%s perguntado %d vez(es); want %d\n%s", key, got, n, out)
				}
			}
			if warn := fmt.Sprintf("[AVISO] Resposta inválida %q: opções válidas: %s\n", tc.bad, customOptionsHint); !strings.Contains(out, warn) {
				t.Errorf("saída sem %q:\n%s", warn, out)
			}
		})
	}
}

// RP-H2 (critério 1): o -setup/-init com aspas nos três comandos conclui sem erro e grava só os valores válidos.
func TestConfirmSetupStackCustomWithQuotesCompletes(t *testing.T) {
	root, envPath := sqRoot(t, nil)
	s, ok, out, err := runConfirm(t, root, envPath, "6\nX\n\"b\"\nb\n\"t\"\nt\n\"l\"\nl\n")
	if err != nil || !ok || s.TestCmd != "t" {
		t.Fatalf("s=%+v ok=%v err=%v\n%s", s, ok, err, out)
	}
	env := ParseEnvContent(testutil.ReadString(t, envPath))
	for k, want := range map[string]string{"MC_STACK_NAME": "X", "MC_BUILD_CMD": "b", "MC_TYPE_CMD": "b", "MC_TEST_CMD": "t", "MC_LINT_CMD": "l"} {
		if env[k] != want {
			t.Errorf("%s = %q; want %q", k, env[k], want)
		}
	}
}

// RP-X1: três respostas com aspas esgotam a pergunta. Opcional fica vazio e o fluxo segue; o de testes descarta a stack.
func TestCustomPresetExhaustedUnsafeCommands(t *testing.T) {
	const bad = "\"x\"\n\"x\"\n\"x\"\n"
	p, ok, out, err := runPresetMenu(t, "6\nX\n"+bad+"t\n"+bad)
	if want := (StackPreset{Name: "X", TestCmd: "t"}); err != nil || !ok || p != want {
		t.Errorf("opcionais: p=%+v ok=%v err=%v; want %+v\n%s", p, ok, err, want, out)
	}
	for _, key := range []string{"MC_BUILD_CMD", "MC_LINT_CMD"} {
		if warn := "[AVISO] Sem resposta válida: " + key + " fica vazio\n"; !strings.Contains(out, warn) {
			t.Errorf("saída sem %q:\n%s", warn, out)
		}
	}

	root, envPath := sqRoot(t, nil)
	_, ok, out, err = runConfirm(t, root, envPath, "6\nX\nb\n"+bad)
	if err != nil || ok || !strings.Contains(out, "a stack personalizada não foi salva") {
		t.Errorf("testes: ok=%v err=%v\n%s", ok, err, out)
	}
	if env := ParseEnvContent(testutil.ReadString(t, envPath)); env["MC_STACK_NAME"] != "" || env["MC_TEST_CMD"] != "" || env["MC_DOCS_DIR"] != "docs" {
		t.Errorf("project.env = %v", env)
	}
}

// RP-E1: a pergunta de comando de uma stack detectada segue a mesma regra, inclusive para retorno de carro.
func TestDetectedStackReasksUnsafeTestCommand(t *testing.T) {
	for _, bad := range []string{"sh -c \"t\"", "node\r--test"} {
		root, envPath := sqRoot(t, map[string]string{"package.json": `{"name":"x"}`})
		s, ok, out, err := runConfirm(t, root, envPath, "\n"+bad+"\nnode --test\n")
		if err != nil || !ok || s.TestCmd != "node --test" || !strings.Contains(out, customOptionsHint) {
			t.Errorf("entrada %q: s=%+v ok=%v err=%v\n%s", bad, s, ok, err, out)
		}
	}
}
