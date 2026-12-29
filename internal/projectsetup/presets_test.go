package projectsetup

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/projectsetup/projecttest"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// GF-H1/E1..E6/R1: projeto novo = sem código-fonte e sem manifesto de linguagem fora das áreas ignoradas.
func TestIsGreenfieldProject(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"vazio", nil, true},
		{"só arquivos ignorados", map[string]string{
			"README.md": "# x\n", "README.pt-BR.md": "# x\n", ".gitignore": "bin/\n", "LICENSE": "Apache\n",
			".git/HEAD": "ref: refs/heads/main\n", ".makercycle/config/project.env": "MC_DOCS_DIR=\"docs\"\n",
			"docs/PROJECT_CONTEXT.md": "# ctx\n", "docs/demands/INDEX.md": "| a |\n",
		}, true},
		{"código dentro de docs/ é ignorado", map[string]string{"docs/exemplo.go": "package x\n"}, true},
		{"código dentro de .makercycle/ é ignorado", map[string]string{".makercycle/agents/x.py": "print()\n"}, true},
		{"arquivo que não é código nem manifesto", map[string]string{"notas.txt": "ideias\n"}, true},
		{"código na raiz", map[string]string{"main.go": "package main\n"}, false},
		{"código em subpasta", map[string]string{"cmd/app/main.go": "package main\n"}, false},
		{"código python", map[string]string{"app/server.py": "print()\n"}, false},
		{"manifesto go.mod", map[string]string{"go.mod": "module x\n"}, false},
		{"manifesto package.json", map[string]string{"package.json": "{}\n"}, false},
		{"manifesto Cargo.toml", map[string]string{"Cargo.toml": "[package]\n"}, false},
		{"manifesto pyproject.toml", map[string]string{"pyproject.toml": "[project]\n"}, false},
		{"manifesto requirements.txt", map[string]string{"requirements.txt": "flask\n"}, false},
		{"manifesto Gemfile", map[string]string{"Gemfile": "source 'x'\n"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, c.files)
			if got := IsGreenfieldProject(root); got != c.want {
				t.Errorf("isGreenfieldProject = %v, want %v (arquivos: %v)", got, c.want, c.files)
			}
		})
	}
}

// GF-E7: diretório inexistente não tem código => novo (não falha nem entra em pânico).
func TestIsGreenfieldProjectMissingDir(t *testing.T) {
	if !IsGreenfieldProject(filepath.Join(t.TempDir(), "nao-existe")) {
		t.Error("diretório inexistente deve ser tratado como projeto novo")
	}
}

// PR-H1: os 5 presets prontos, na ordem e com os comandos exatos da referência.
func TestStackPresetsContract(t *testing.T) {
	want := []StackPreset{
		{Name: "Go", BuildCmd: "go build ./...", TestCmd: "go test -race ./...", LintCmd: "go vet ./..."},
		{Name: "Node.js / TypeScript (Backend API)", BuildCmd: "npm run build", TestCmd: "npm test", LintCmd: "npm run lint"},
		{Name: "Node.js / TypeScript (Frontend)", BuildCmd: "npm run build", TestCmd: "npm test", LintCmd: "npm run lint"},
		{Name: "Python", BuildCmd: "python -m py_compile .", TestCmd: "pytest", LintCmd: "ruff check ."},
		{Name: "Rust", BuildCmd: "cargo build", TestCmd: "cargo test", LintCmd: "cargo clippy"},
	}
	if len(StackPresets) != len(want) {
		t.Fatalf("stackPresets tem %d itens, want %d", len(StackPresets), len(want))
	}
	for i := range want {
		if StackPresets[i] != want[i] {
			t.Errorf("preset %d = %+v, want %+v", i+1, StackPresets[i], want[i])
		}
	}
}

// PR-H3: chaves gravadas em project.env (MC_STACK_NAME = MC_STACK da referência).
func TestPresetEnvValues(t *testing.T) {
	got := presetEnvValues(StackPresets[0])
	want := map[string]string{
		"MC_STACK_NAME": "Go",
		"MC_BUILD_CMD":  "go build ./...",
		"MC_TYPE_CMD":   "go build ./...",
		"MC_TEST_CMD":   "go test -race ./...",
		"MC_LINT_CMD":   "go vet ./...",
	}
	if len(got) != len(want) {
		t.Fatalf("presetEnvValues = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 1 — isGreenfieldProject(dir) (presets.go)
// Referência: docs/references/setup-ux-and-db-prompt.md §2
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 2 — stackPresets, presetEnvValues, selectStackPreset (presets.go)
// ---------------------------------------------------------------------------

// PR-H2: o preset vira StackConfig com MC_BUILD_CMD no papel de MC_TYPE_CMD (executado na Etapa 4A).
func TestStackPresetToStackConfig(t *testing.T) {
	p := StackPreset{Name: "Rust", BuildCmd: "cargo build", TestCmd: "cargo test", LintCmd: "cargo clippy"}
	projecttest.AssertStack(t, p.StackConfig(), core.StackConfig{Name: "Rust", TestCmd: "cargo test", TypeCmd: "cargo build", LintCmd: "cargo clippy"})
}

func runPresetMenu(t *testing.T, input string) (StackPreset, bool, string, error) {
	t.Helper()
	var out bytes.Buffer
	p, ok, err := SelectStackPreset(bufio.NewReader(strings.NewReader(input)), &out)
	return p, ok, out.String(), err
}

// PR-H4: menu com as 6 opções exatas e escolha de cada preset pronto.
func TestSelectStackPresetMenuAndChoices(t *testing.T) {
	for i, want := range StackPresets {
		input := string(rune('1'+i)) + "\n"
		p, ok, out, err := runPresetMenu(t, input)
		if err != nil || !ok {
			t.Fatalf("opção %q: ok=%v err=%v", input, ok, err)
		}
		if p != want {
			t.Errorf("opção %q = %+v, want %+v", input, p, want)
		}
		for _, s := range []string{
			StackPresetMenuTitle,
			"[1] Go", "[2] Node.js / TypeScript (Backend API)", "[3] Node.js / TypeScript (Frontend)",
			"[4] Python", "[5] Rust", "[6] Personalizada", "(1-6)",
		} {
			if !strings.Contains(out, s) {
				t.Fatalf("menu de presets sem %q:\n%s", s, out)
			}
		}
	}
}

// PR-H5: Personalizado pergunta MC_STACK, MC_BUILD_CMD, MC_TEST_CMD e MC_LINT_CMD, nessa ordem.
func TestSelectStackPresetCustom(t *testing.T) {
	p, ok, out, err := runPresetMenu(t, "6\nElixir\nmix compile\nmix test\nmix credo\n")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	want := StackPreset{Name: "Elixir", BuildCmd: "mix compile", TestCmd: "mix test", LintCmd: "mix credo"}
	if p != want {
		t.Errorf("personalizado = %+v, want %+v", p, want)
	}
	for _, s := range []string{"MC_STACK", "MC_BUILD_CMD", "MC_TEST_CMD", "MC_LINT_CMD"} {
		if !strings.Contains(out, s) {
			t.Errorf("pergunta do personalizado sem %q:\n%s", s, out)
		}
	}
}

// PR-E1: Personalizada sem nome vira "Personalizada" (rótulo único, PRD 6 R3.7); build e lint são opcionais.
func TestSelectStackPresetCustomDefaults(t *testing.T) {
	p, ok, _, err := runPresetMenu(t, "6\n\n\nmake test\n\n")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	want := StackPreset{Name: "Personalizada", TestCmd: "make test"}
	if p != want {
		t.Errorf("personalizado = %+v, want %+v", p, want)
	}
}

// [REGRESSÃO JUSTIFICADA] PRD 6 R3.6 (PR-R1): sem comando de testes a pergunta se repete; esgotadas as
// tentativas, nenhum preset é escolhido e não há erro.
func TestSelectStackPresetCustomRequiresTestCmd(t *testing.T) {
	p, ok, _, err := runPresetMenu(t, "6\nX\nb\n\nmake test\n\n")
	if err != nil || !ok || p.TestCmd != "make test" {
		t.Fatalf("p=%+v ok=%v err=%v", p, ok, err)
	}
	if p, ok, _, err = runPresetMenu(t, "6\nX\nb\n\n\n\n"); err != nil || ok || p != (StackPreset{}) {
		t.Fatalf("sem MC_TEST_CMD nada é escolhido: p=%+v ok=%v err=%v", p, ok, err)
	}
}

// PR-E2: Enter, espaços ou EOF = nenhum preset escolhido (sem erro), preservando o -setup não-interativo.
func TestSelectStackPresetEnterOrEOFSkips(t *testing.T) {
	for name, input := range map[string]string{"enter": "\n", "eof": "", "espaços": "   \n"} {
		t.Run(name, func(t *testing.T) {
			p, ok, _, err := runPresetMenu(t, input)
			if err != nil || ok || p != (StackPreset{}) {
				t.Errorf("entrada %q: p=%+v ok=%v err=%v", input, p, ok, err)
			}
		})
	}
}

// [REGRESSÃO JUSTIFICADA] PRD 6 R3.6 (PR-R2): opção fora de 1..6 avisa a faixa válida e repete o menu.
func TestSelectStackPresetInvalid(t *testing.T) {
	for _, input := range []string{"0\n", "7\n", "go\n"} {
		p, ok, out, err := runPresetMenu(t, input+"5\n")
		if err != nil || !ok || p.Name != "Rust" || !strings.Contains(out, "1 a 6") {
			t.Errorf("entrada %q: p=%+v ok=%v err=%v\n%s", input, p, ok, err, out)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 3 — confirmSetupStack com presets (stack.go)
// ---------------------------------------------------------------------------

// PR-H6: sem stack detectada (projeto novo) o menu de presets é exibido e a escolha vai para project.env.
func TestConfirmSetupStackGreenfieldShowsPresets(t *testing.T) {
	root := t.TempDir()
	envPath := filepath.Join(root, ".makercycle", "config", "project.env")
	s, ok, out, err := runConfirm(t, root, envPath, "1\n")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v\n%s", ok, err, out)
	}
	projecttest.AssertStack(t, s, core.StackConfig{Name: "Go", TestCmd: "go test -race ./...", TypeCmd: "go build ./...", LintCmd: "go vet ./..."})
	if !strings.Contains(out, StackPresetMenuTitle) {
		t.Errorf("menu de presets não exibido:\n%s", out)
	}
	if strings.Contains(out, setupConfirmPrompt) {
		t.Errorf("sem stack detectada não há o que confirmar:\n%s", out)
	}
	env := ParseEnvContent(testutil.ReadString(t, envPath))
	for k, v := range map[string]string{
		"MC_DOCS_DIR": "docs", "MC_STACK_NAME": "Go", "MC_BUILD_CMD": "go build ./...",
		"MC_TYPE_CMD": "go build ./...", "MC_TEST_CMD": "go test -race ./...", "MC_LINT_CMD": "go vet ./...",
	} {
		if env[k] != v {
			t.Errorf("project.env %s = %q, want %q", k, env[k], v)
		}
	}
	if saved, err := LoadProjectStack(envPath); err != nil || saved.Name != "Go" {
		t.Errorf("stack do preset deve ser carregável: %+v err=%v", saved, err)
	}
}

// PR-H7: stack detectada + 'p' abre o menu de presets (não mais o menu de execução).
func TestConfirmSetupStackDetectedCustomizeUsesPresets(t *testing.T) {
	root, envPath := goProjectRoot(t)
	s, ok, out, err := runConfirm(t, root, envPath, "p\n5\n")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if s.Name != "Rust" || s.TypeCmd != "cargo build" {
		t.Errorf("stack = %+v, want preset Rust", s)
	}
	if !strings.Contains(out, StackPresetMenuTitle) {
		t.Errorf("'p' deve abrir o menu de presets:\n%s", out)
	}
	if env := ParseEnvContent(testutil.ReadString(t, envPath)); env["MC_BUILD_CMD"] != "cargo build" || env["MC_STACK_NAME"] != "Rust" {
		t.Errorf("preset Rust não gravado: %v", env)
	}
}

// PR-E3: stack detectada + 'p' + Enter no menu de presets mantém a stack detectada.
func TestConfirmSetupStackDetectedCustomizeEnterKeepsDetected(t *testing.T) {
	root, envPath := goProjectRoot(t)
	s, ok, _, err := runConfirm(t, root, envPath, "p\n\n")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	projecttest.AssertStack(t, s, projecttest.WantGo)
	if saved, _ := LoadProjectStack(envPath); saved.Name != "Go" {
		t.Errorf("stack detectada deve ser gravada: %+v", saved)
	}
}

// [REGRESSÃO JUSTIFICADA] PRD 6 R3.6 (PR-R3): preset inválido três vezes equivale a pular: só as chaves de docs são gravadas.
func TestConfirmSetupStackGreenfieldInvalidPresetSkips(t *testing.T) {
	root := t.TempDir()
	envPath := filepath.Join(root, ".makercycle", "config", "project.env")
	if _, ok, _, err := runConfirm(t, root, envPath, "9\n9\n9\n"); err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if env := ParseEnvContent(testutil.ReadString(t, envPath)); env["MC_DOCS_DIR"] != "docs" || env["MC_STACK_NAME"] != "" {
		t.Errorf("project.env = %v", env)
	}
}

// PR-E4: projeto sem manifesto detectável mas com código (ex.: Python) também recebe o menu de presets.
func TestConfirmSetupStackUndetectedWithCodeShowsPresets(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{"app.py": "print()\n"})
	envPath := filepath.Join(root, ".makercycle", "config", "project.env")
	s, ok, out, err := runConfirm(t, root, envPath, "4\n")
	if err != nil || !ok || s.Name != "Python" || s.TestCmd != "pytest" {
		t.Fatalf("s=%+v ok=%v err=%v\n%s", s, ok, err, out)
	}
}
