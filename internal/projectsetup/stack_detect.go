package projectsetup

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

func GoStack(root string) core.StackConfig {
	lintCmd := ""
	if IsFile(filepath.Join(root, ".golangci.yml")) || IsFile(filepath.Join(root, ".golangci.yaml")) {
		lintCmd = "golangci-lint run"
	}
	return core.StackConfig{
		Name:    "Go",
		TestCmd: "go test -v -race ./...",
		TypeCmd: "go vet ./...",
		LintCmd: lintCmd,
	}
}

func RailsStack(root string) core.StackConfig {
	testCmd := "bin/rails test"
	if IsDir(filepath.Join(root, "spec")) {
		testCmd = "bundle exec rspec"
	}
	return core.StackConfig{
		Name:    "Ruby on Rails",
		TestCmd: testCmd,
		TypeCmd: "",
		LintCmd: "bundle exec rubocop",
	}
}

// phpSyntaxCheckCmd valida só a sintaxe dos PHP alterados (HEAD + não rastreados, sem removidos),
// para projetos PHP sem suíte unitária (ex.: OpenCart).
const phpSyntaxCheckCmd = "{ git diff --name-only --diff-filter=d HEAD -- '*.php'; git ls-files --others --exclude-standard -- '*.php'; } | sort -u | xargs -r -n1 php -l"

func phpStack(root string) core.StackConfig {
	testCmd := phpSyntaxCheckCmd
	if IsFile(filepath.Join(root, "phpunit.xml")) || IsFile(filepath.Join(root, "phpunit.xml.dist")) {
		testCmd = "vendor/bin/phpunit"
	}
	lintCmd := ""
	if IsFile(filepath.Join(root, "phpstan.neon")) || IsFile(filepath.Join(root, "phpstan.neon.dist")) {
		lintCmd = "vendor/bin/phpstan analyse --no-progress"
	}
	name := "PHP"
	var composer struct {
		Require    map[string]string `json:"require"`
		RequireDev map[string]string `json:"require-dev"`
	}
	if data, err := os.ReadFile(filepath.Join(root, "composer.json")); err == nil && json.Unmarshal(data, &composer) == nil {
		if composer.Require["laravel/framework"] != "" || composer.RequireDev["laravel/framework"] != "" {
			name = "PHP (Laravel)"
		}
	}
	return core.StackConfig{Name: name, TestCmd: testCmd, TypeCmd: "", LintCmd: lintCmd}
}

type packageJSON struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func readPackageJSON(root string) packageJSON {
	var pkg packageJSON
	data, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return pkg
	}
	if json.Unmarshal(data, &pkg) != nil {
		return packageJSON{}
	}
	return pkg
}

func (p packageJSON) has(dep string) bool {
	_, a := p.Dependencies[dep]
	_, b := p.DevDependencies[dep]
	return a || b
}

func packageManager(root string) string {
	switch {
	case IsFile(filepath.Join(root, "pnpm-lock.yaml")):
		return "pnpm"
	case IsFile(filepath.Join(root, "yarn.lock")):
		return "yarn"
	case IsFile(filepath.Join(root, "bun.lockb")), IsFile(filepath.Join(root, "bun.lock")):
		return "bun"
	}
	return "npm"
}

// nodeCommands devolve os comandos de teste e lint só quando os scripts existem de fato.
func nodeCommands(root string, pkg packageJSON) (test, lint string) {
	pm := packageManager(root)
	usable := func(name string) bool {
		s := strings.TrimSpace(pkg.Scripts[name])
		return s != "" && !strings.Contains(s, "Error: no test specified")
	}
	if usable("test") {
		test = pm + " test"
		if pm == "bun" {
			test = "bun run test" // `bun test` ignoraria o script do projeto
		}
	}
	if usable("lint") {
		lint = pm + " run lint"
	}
	return test, lint
}

var nodeFrameworks = []struct{ dep, label string }{
	{"next", "Next.js"}, {"vite", "Vite"}, {"@nestjs/core", "NestJS"}, {"react", "React"},
}

func nodeStackNamed(root, name, typeCmd string, pkg packageJSON) core.StackConfig {
	for _, f := range nodeFrameworks {
		if pkg.has(f.dep) {
			name += " (" + f.label + ")"
			break
		}
	}
	test, lint := nodeCommands(root, pkg)
	return core.StackConfig{Name: name, TestCmd: test, TypeCmd: typeCmd, LintCmd: lint}
}

func TsStack(root string) core.StackConfig {
	return nodeStackNamed(root, "TypeScript + Node.js", "npx tsc --noEmit", readPackageJSON(root))
}

func NodeStack(root string) core.StackConfig {
	pkg := readPackageJSON(root)
	if IsFile(filepath.Join(root, "tsconfig.json")) || pkg.has("typescript") {
		return nodeStackNamed(root, "TypeScript + Node.js", "npx tsc --noEmit", pkg)
	}
	return nodeStackNamed(root, "Node.js", "", pkg)
}

// StackCandidate é uma stack detectada e o arquivo que a evidencia.
type StackCandidate struct {
	Stack  core.StackConfig
	Source string
}

// firstFile devolve o primeiro dos nomes que existe em root ("" se nenhum).
func firstFile(root string, names ...string) string {
	for _, n := range names {
		if IsFile(filepath.Join(root, n)) {
			return n
		}
	}
	return ""
}

func pythonStack(root string) core.StackConfig {
	lint := ""
	pyproject, _ := os.ReadFile(filepath.Join(root, "pyproject.toml"))
	if strings.Contains(string(pyproject), "[tool.ruff") || firstFile(root, "ruff.toml", ".ruff.toml") != "" {
		lint = "ruff check ."
	}
	return core.StackConfig{Name: "Python", TestCmd: "pytest", LintCmd: lint}
}

func dotnetSource(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, ext := range []string{".sln", ".csproj"} {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ext) {
				return e.Name()
			}
		}
	}
	return ""
}

// DetectStackCandidates lista as stacks reconhecidas em root, em ordem de prioridade.
func DetectStackCandidates(root string) []StackCandidate {
	var out []StackCandidate
	add := func(source string, stack func() core.StackConfig) {
		if source != "" {
			out = append(out, StackCandidate{Stack: stack(), Source: source})
		}
	}
	fixed := func(s core.StackConfig) func() core.StackConfig { return func() core.StackConfig { return s } }

	gemfile := firstFile(root, "Gemfile")
	rails := false
	if gemfile != "" {
		data, err := os.ReadFile(filepath.Join(root, gemfile))
		rails = err == nil && railsGemRegex.Match(data)
	}

	add(firstFile(root, "go.mod"), func() core.StackConfig { return GoStack(root) })
	if rails {
		add(gemfile, func() core.StackConfig { return RailsStack(root) })
	}
	add(firstFile(root, "composer.json"), func() core.StackConfig { return phpStack(root) })
	add(firstFile(root, "package.json"), func() core.StackConfig { return NodeStack(root) })
	add(firstFile(root, "pyproject.toml", "requirements.txt", "setup.py", "pytest.ini"), func() core.StackConfig { return pythonStack(root) })
	add(firstFile(root, "Cargo.toml"), fixed(core.StackConfig{Name: "Rust", TestCmd: "cargo test", TypeCmd: "cargo build", LintCmd: "cargo clippy"}))
	add(firstFile(root, "pom.xml"), fixed(core.StackConfig{Name: "Java (Maven)", TestCmd: "mvn test"}))
	gradle := core.StackConfig{Name: "Java/Kotlin (Gradle)", TestCmd: "gradle test"}
	if firstFile(root, "gradlew") != "" {
		gradle.TestCmd = "./gradlew test"
	}
	add(firstFile(root, "build.gradle", "build.gradle.kts"), fixed(gradle))
	add(dotnetSource(root), fixed(core.StackConfig{Name: ".NET", TestCmd: "dotnet test", TypeCmd: "dotnet build"}))
	if !rails {
		ruby := core.StackConfig{Name: "Ruby", TestCmd: "bundle exec rake test"}
		if IsDir(filepath.Join(root, "spec")) {
			ruby.TestCmd = "bundle exec rspec"
		}
		add(gemfile, fixed(ruby))
	}
	return out
}

// DetectStack devolve o primeiro candidato.
func DetectStack(root string) (core.StackConfig, bool) {
	if c := DetectStackCandidates(root); len(c) > 0 {
		return c[0].Stack, true
	}
	return core.StackConfig{}, false
}

// CheckStackBinaries devolve um aviso por programa dos comandos da stack ausente do PATH.
// Construções de shell, git e caminhos do projeto não são conferidos.
func CheckStackBinaries(stack core.StackConfig, lookPath func(string) (string, error)) []string {
	var warnings []string
	seen := map[string]bool{}
	for _, cmd := range []string{stack.TestCmd, stack.TypeCmd, stack.LintCmd} {
		fields := strings.Fields(cmd)
		if len(fields) == 0 {
			continue
		}
		bin := fields[0]
		if seen[bin] || bin == "git" || bin == "sh" || strings.HasPrefix(bin, "{") || strings.ContainsAny(bin, "/=") {
			continue
		}
		seen[bin] = true
		if _, err := lookPath(bin); err != nil {
			warnings = append(warnings, fmt.Sprintf("[AVISO] %q não está no PATH; a Etapa 4 vai falhar até você instalá-lo", bin))
		}
	}
	return warnings
}
