package projectsetup

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup/projecttest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// PRD 6, R3.1 a R3.5 — detecção ampliada, evidência e checagem do binário (SD-*)
// ---------------------------------------------------------------------------

// SD-H1: cada sinal novo devolve a stack e os comandos da tabela de R3.1.
func TestDetectStackNewLanguages(t *testing.T) {
	cases := []struct {
		name   string
		files  map[string]string
		want   core.StackConfig
		source string
	}{
		{"pyproject", map[string]string{"pyproject.toml": "[project]\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest"}, "pyproject.toml"},
		{"pyproject com ruff", map[string]string{"pyproject.toml": "[tool.ruff]\nline-length = 100\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest", LintCmd: "ruff check ."}, "pyproject.toml"},
		{"requirements", map[string]string{"requirements.txt": "flask\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest"}, "requirements.txt"},
		{"requirements e ruff.toml", map[string]string{"requirements.txt": "flask\n", "ruff.toml": "line-length = 100\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest", LintCmd: "ruff check ."}, "requirements.txt"},
		{"setup.py", map[string]string{"setup.py": "\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest"}, "setup.py"},
		{"pytest.ini", map[string]string{"pytest.ini": "[pytest]\n"}, core.StackConfig{Name: "Python", TestCmd: "pytest"}, "pytest.ini"},
		{"cargo", map[string]string{"Cargo.toml": "[package]\n"}, core.StackConfig{Name: "Rust", TestCmd: "cargo test", TypeCmd: "cargo build", LintCmd: "cargo clippy"}, "Cargo.toml"},
		{"maven", map[string]string{"pom.xml": "<project/>\n"}, core.StackConfig{Name: "Java (Maven)", TestCmd: "mvn test"}, "pom.xml"},
		{"gradle", map[string]string{"build.gradle": "\n"}, core.StackConfig{Name: "Java/Kotlin (Gradle)", TestCmd: "gradle test"}, "build.gradle"},
		{"gradle kts com wrapper", map[string]string{"build.gradle.kts": "\n", "gradlew": "#!/bin/sh\n"}, core.StackConfig{Name: "Java/Kotlin (Gradle)", TestCmd: "./gradlew test"}, "build.gradle.kts"},
		{"dotnet sln", map[string]string{"Loja.sln": "\n"}, core.StackConfig{Name: ".NET", TestCmd: "dotnet test", TypeCmd: "dotnet build"}, "Loja.sln"},
		{"dotnet csproj", map[string]string{"Loja.csproj": "\n"}, core.StackConfig{Name: ".NET", TestCmd: "dotnet test", TypeCmd: "dotnet build"}, "Loja.csproj"},
		{"ruby com spec", map[string]string{"Gemfile": "gem 'sinatra'\n", "spec/a_spec.rb": "\n"}, core.StackConfig{Name: "Ruby", TestCmd: "bundle exec rspec"}, "Gemfile"},
		{"ruby sem spec", map[string]string{"Gemfile": "gem 'sinatra'\n"}, core.StackConfig{Name: "Ruby", TestCmd: "bundle exec rake test"}, "Gemfile"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, tc.files)
			got, ok := DetectStack(root)
			if !ok {
				t.Fatal("stack não detectada")
			}
			projecttest.AssertStack(t, got, tc.want)
			cands := DetectStackCandidates(root)
			if len(cands) != 1 || cands[0].Source != tc.source || cands[0].Stack != tc.want {
				t.Errorf("candidatos = %+v; want 1 com origem %s", cands, tc.source)
			}
		})
	}
}

// SD-H2: o gerenciador de pacotes vem do lockfile e os comandos só existem quando o script existe.
func TestDetectNodePackageManagerAndScripts(t *testing.T) {
	const scripts = `{"scripts":{"test":"vitest run","lint":"eslint ."}}`
	cases := []struct {
		name, pkg, lock, test, lint string
	}{
		{"npm", scripts, "", "npm test", "npm run lint"},
		{"pnpm", scripts, "pnpm-lock.yaml", "pnpm test", "pnpm run lint"},
		{"yarn", scripts, "yarn.lock", "yarn test", "yarn run lint"},
		{"bun binário", scripts, "bun.lockb", "bun run test", "bun run lint"}, // `bun test` ignoraria o script do projeto
		{"bun texto", scripts, "bun.lock", "bun run test", "bun run lint"},
		{"sem scripts", `{"name":"x"}`, "", "", ""},
		{"placeholder do npm init", `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`, "pnpm-lock.yaml", "", ""},
		{"scripts em branco", `{"scripts":{"test":"  ","lint":" "}}`, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, map[string]string{"package.json": tc.pkg})
			if tc.lock != "" {
				testutil.WriteFiles(t, root, map[string]string{tc.lock: "x\n"})
			}
			got, ok := DetectStack(root)
			if !ok || got.Name != "Node.js" || got.TestCmd != tc.test || got.LintCmd != tc.lint {
				t.Errorf("stack = %+v (ok=%v); want testes %q e lint %q", got, ok, tc.test, tc.lint)
			}
		})
	}
}

// SD-H3: repositório poliglota devolve todos os candidatos, na prioridade atual e com a origem.
func TestDetectStackCandidatesOrder(t *testing.T) {
	root := t.TempDir()
	testutil.WriteFiles(t, root, map[string]string{
		"requirements.txt": "x\n", "package.json": `{"scripts":{"test":"jest"}}`, "composer.json": "{}", "go.mod": "module x\n", "Gemfile": "gem 'rails'\n",
	})
	var got []string
	for _, c := range DetectStackCandidates(root) {
		got = append(got, c.Stack.Name+"="+c.Source)
	}
	want := "Go=go.mod|Ruby on Rails=Gemfile|PHP=composer.json|Node.js=package.json|Python=requirements.txt"
	if strings.Join(got, "|") != want {
		t.Errorf("candidatos = %v; want %s", got, want)
	}
	if len(DetectStackCandidates(t.TempDir())) != 0 {
		t.Error("diretório vazio não tem candidatos")
	}
}

// SD-H4: o framework vira só sufixo do nome; dependência desconhecida não gera sufixo.
func TestDetectStackFrameworkSuffix(t *testing.T) {
	cases := map[string]struct{ file, content, name string }{
		"next":         {"package.json", `{"dependencies":{"react":"18","next":"14"},"devDependencies":{"typescript":"5"}}`, "TypeScript + Node.js (Next.js)"},
		"vite":         {"package.json", `{"dependencies":{"react":"18"},"devDependencies":{"vite":"5"}}`, "Node.js (Vite)"},
		"nest":         {"package.json", `{"dependencies":{"@nestjs/core":"10"}}`, "Node.js (NestJS)"},
		"react":        {"package.json", `{"dependencies":{"react":"18"}}`, "Node.js (React)"},
		"desconhecida": {"package.json", `{"dependencies":{"left-pad":"1"}}`, "Node.js"},
		"laravel":      {"composer.json", `{"require":{"laravel/framework":"^11"}}`, "PHP (Laravel)"},
		"php puro":     {"composer.json", `{"require":{"monolog/monolog":"3"}}`, "PHP"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			testutil.WriteFiles(t, root, map[string]string{tc.file: tc.content})
			if got, _ := DetectStack(root); got.Name != tc.name {
				t.Errorf("nome = %q; want %q", got.Name, tc.name)
			}
		})
	}
}

// SD-H5/E1: binário ausente gera um aviso por programa; construções de shell, git e caminhos do projeto não.
func TestCheckStackBinaries(t *testing.T) {
	only := func(bins ...string) func(string) (string, error) {
		return func(f string) (string, error) {
			for _, b := range bins {
				if b == f {
					return "/bin/" + f, nil
				}
			}
			return "", exec.ErrNotFound
		}
	}
	got := CheckStackBinaries(core.StackConfig{TestCmd: "pytest -q", TypeCmd: "pytest --collect-only", LintCmd: "ruff check ."}, only("ruff"))
	want := `[AVISO] "pytest" não está no PATH; a Etapa 4 vai falhar até você instalá-lo`
	if len(got) != 1 || got[0] != want {
		t.Errorf("avisos = %q; want só %q", got, want)
	}
	for _, cmd := range []string{phpSyntaxCheckCmd, "git diff --check", "sh -c 'x'", "vendor/bin/phpunit", "./gradlew test", "CI=1 npm test", ""} {
		if got := CheckStackBinaries(core.StackConfig{TestCmd: cmd}, only()); len(got) != 0 {
			t.Errorf("%q não deve gerar aviso: %q", cmd, got)
		}
	}
}
