package projectsetup

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// greenfieldManifests são manifestos de linguagem que indicam projeto existente.
var greenfieldManifests = map[string]bool{"go.mod": true, "package.json": true, "Gemfile": true,
	"requirements.txt": true, "pytest.ini": true, "pyproject.toml": true, "setup.py": true, "Pipfile": true, "Cargo.toml": true,
	"pom.xml": true, "build.gradle": true, "build.gradle.kts": true, "composer.json": true, "mix.exs": true,
	"pubspec.yaml": true, "deno.json": true}

// greenfieldIgnoredDirs são pastas da RAIZ ignoradas na detecção.
var greenfieldIgnoredDirs = map[string]bool{"docs": true}

// isGreenfieldProject informa se dir é um projeto novo: sem manifestos de linguagem nem código-fonte.
// Erros de leitura são ignorados; diretório inexistente conta como projeto novo.
func IsGreenfieldProject(dir string) bool {
	greenfield := true
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			// pastas ocultas da raiz (skills e assistentes instalados pelo -init) não são código do projeto
			if path != dir && filepath.Dir(path) == filepath.Clean(dir) && (greenfieldIgnoredDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if ext := filepath.Ext(d.Name()); greenfieldManifests[d.Name()] || ext == ".sln" || ext == ".csproj" || isCodeFileName(d.Name()) {
			greenfield = false
			return fs.SkipAll
		}
		return nil
	})
	return greenfield
}

// isCodeFileName informa se o nome do arquivo tem extensão de código-fonte conhecida.
func isCodeFileName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range CodeFileExtensions {
		if ext == e {
			return true
		}
	}
	return false
}

const StackPresetMenuTitle = "Escolha um preset de stack para o projeto:"

// StackPreset é uma stack pré-configurada oferecida no -setup/-init.
type StackPreset struct {
	Name     string // MC_STACK_NAME
	BuildCmd string // MC_BUILD_CMD (também gravado como MC_TYPE_CMD)
	TestCmd  string // MC_TEST_CMD
	LintCmd  string // MC_LINT_CMD
}

var StackPresets = []StackPreset{
	{Name: "Go", BuildCmd: "go build ./...", TestCmd: "go test -race ./...", LintCmd: "go vet ./..."},
	{Name: "Node.js / TypeScript (Backend API)", BuildCmd: "npm run build", TestCmd: "npm test", LintCmd: "npm run lint"},
	{Name: "Node.js / TypeScript (Frontend)", BuildCmd: "npm run build", TestCmd: "npm test", LintCmd: "npm run lint"},
	{Name: "Python", BuildCmd: "python -m py_compile .", TestCmd: "pytest", LintCmd: "ruff check ."},
	{Name: "Rust", BuildCmd: "cargo build", TestCmd: "cargo test", LintCmd: "cargo clippy"},
}

// StackConfig converte o preset para a configuração usada pelo ciclo (a Etapa 4A executa TypeCmd).
func (p StackPreset) StackConfig() core.StackConfig {
	return core.StackConfig{Name: p.Name, TestCmd: p.TestCmd, TypeCmd: p.BuildCmd, LintCmd: p.LintCmd}
}

// presetEnvValues devolve as chaves de project.env do preset (as 4 de stack + MC_BUILD_CMD).
func presetEnvValues(p StackPreset) map[string]string {
	values := StackEnvValues(p.StackConfig())
	values["MC_BUILD_CMD"] = p.BuildCmd
	return values
}

// stackFlags são os valores de -stack, na mesma ordem de StackPresets.
var stackFlags = []string{"go", "node-api", "node-front", "python", "rust"}

// StackFlagNames devolve os valores aceitos por -stack.
func StackFlagNames() []string { return append([]string(nil), stackFlags...) }

// StackPresetByFlag devolve o preset correspondente a um valor de -stack.
func StackPresetByFlag(name string) (StackPreset, bool) {
	for i, f := range stackFlags {
		if f == name {
			return StackPresets[i], true
		}
	}
	return StackPreset{}, false
}

const customStackLabel = "Personalizada"

// printPresets lista os presets e a opção personalizada, numerados a partir de offset+1.
func printPresets(out io.Writer, offset int) {
	for i, p := range StackPresets {
		fmt.Fprintf(out, "  [%d] %s\n", offset+i+1, p.Name)
	}
	fmt.Fprintf(out, "  [%d] %s\n", offset+len(StackPresets)+1, customStackLabel)
}

// SelectStackPreset exibe o menu de presets. Enter/EOF e três respostas inválidas pulam (ok=false, sem erro).
func SelectStackPreset(reader *bufio.Reader, out io.Writer) (StackPreset, bool, error) {
	fmt.Fprintf(out, "\n%s\n", StackPresetMenuTitle)
	printPresets(out, 0)
	total := len(StackPresets) + 1
	choice, outcome := AskValid(reader, out,
		fmt.Sprintf("Escolha uma opção (1-%d) [Enter = pular; o SCOUT tentará identificar a stack]: ", total),
		fmt.Sprintf("1 a %d", total), DefaultPromptTimeout, func(a string) bool {
			if a == "" {
				return true
			}
			n, err := strconv.Atoi(a)
			return err == nil && n >= 1 && n <= total
		})
	if outcome == AskExhausted {
		fmt.Fprintln(out, "[AVISO] Sem resposta válida: nenhum preset escolhido")
	}
	if choice == "" {
		return StackPreset{}, false, nil
	}
	n, _ := strconv.Atoi(choice)
	if n == total {
		return promptCustomPreset(reader, out)
	}
	return StackPresets[n-1], true, nil
}

// promptCustomPreset pergunta os dados de uma stack personalizada. O comando de testes é obrigatório:
// sem ele, ok=false.
func promptCustomPreset(reader *bufio.Reader, out io.Writer) (StackPreset, bool, error) {
	// askOptional devolve "" em EOF, timeout ou três respostas inválidas; só o último caso avisa.
	askOptional := func(prompt, key string) string {
		cmd, outcome := AskValid(reader, out, prompt, commandOptions, DefaultPromptTimeout, safeCommand)
		if outcome == AskExhausted {
			fmt.Fprintf(out, "[AVISO] Sem resposta válida: %s fica vazio\n", key)
		}
		return cmd
	}
	name, _ := PromptWithTimeoutFrom(reader, out, "Nome da stack (MC_STACK) [Enter = Personalizada]: ", DefaultPromptTimeout)
	build := askOptional("Comando de build (MC_BUILD_CMD, opcional): ", "MC_BUILD_CMD")
	test, outcome := AskValid(reader, out, "Comando de testes (MC_TEST_CMD, obrigatório): ", commandOptions, DefaultPromptTimeout,
		func(a string) bool { return a != "" && safeCommand(a) })
	if outcome != AskAnswered {
		fmt.Fprintln(out, "[AVISO] Sem comando de testes, a stack personalizada não foi salva")
		return StackPreset{}, false, nil
	}
	lint := askOptional("Comando de lint (MC_LINT_CMD, opcional): ", "MC_LINT_CMD")

	if name == "" {
		name = customStackLabel
	}
	return StackPreset{Name: name, BuildCmd: build, TestCmd: test, LintCmd: lint}, true, nil
}
