package projectsetup

import (
	"path/filepath"
	"testing"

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
