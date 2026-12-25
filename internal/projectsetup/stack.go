package projectsetup

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

const ProjectEnvPath = ".makercycle/config/project.env"

var (
	ErrProjectStackIncomplete = errors.New("project.env sem MC_STACK_NAME/MC_TEST_CMD preenchidos")
	railsGemRegex             = regexp.MustCompile(`(?m)^\s*gem\s+["']rails["']`)
	validEnvKey               = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
)

func IsFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func IsDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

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
	return core.StackConfig{Name: "PHP", TestCmd: testCmd, TypeCmd: "", LintCmd: lintCmd}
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
	_ = json.Unmarshal(data, &pkg)
	return pkg
}

func TsStack(root string) core.StackConfig {
	pkg := readPackageJSON(root)
	lintCmd := ""
	if _, ok := pkg.Scripts["lint"]; ok {
		lintCmd = "npm run lint"
	}
	return core.StackConfig{
		Name:    "TypeScript + Node.js",
		TestCmd: "npm test",
		TypeCmd: "npx tsc --noEmit",
		LintCmd: lintCmd,
	}
}

func NodeStack(root string) core.StackConfig {
	pkg := readPackageJSON(root)
	lintCmd := ""
	if _, ok := pkg.Scripts["lint"]; ok {
		lintCmd = "npm run lint"
	}
	hasTSDep := false
	if _, ok := pkg.Dependencies["typescript"]; ok {
		hasTSDep = true
	}
	if _, ok := pkg.DevDependencies["typescript"]; ok {
		hasTSDep = true
	}
	if IsFile(filepath.Join(root, "tsconfig.json")) || hasTSDep {
		return core.StackConfig{
			Name:    "TypeScript + Node.js",
			TestCmd: "npm test",
			TypeCmd: "npx tsc --noEmit",
			LintCmd: lintCmd,
		}
	}
	return core.StackConfig{
		Name:    "Node.js",
		TestCmd: "npm test",
		TypeCmd: "",
		LintCmd: lintCmd,
	}
}

func DetectStack(root string) (core.StackConfig, bool) {
	if IsFile(filepath.Join(root, "go.mod")) {
		return GoStack(root), true
	}
	if IsFile(filepath.Join(root, "Gemfile")) {
		if data, err := os.ReadFile(filepath.Join(root, "Gemfile")); err == nil {
			if railsGemRegex.Match(data) {
				return RailsStack(root), true
			}
		}
	}
	if IsFile(filepath.Join(root, "composer.json")) {
		return phpStack(root), true
	}
	if IsFile(filepath.Join(root, "package.json")) {
		return NodeStack(root), true
	}
	return core.StackConfig{}, false
}

func ParseEnvContent(content string) map[string]string {
	env := make(map[string]string)
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.Contains(line, "=") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		key := strings.TrimSpace(parts[0])
		if key == "" {
			continue
		}
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, "\"'")
		val = strings.TrimSpace(val)
		env[key] = val
	}
	return env
}

func LoadProjectStack(path string) (core.StackConfig, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return core.StackConfig{}, fmt.Errorf("lendo %s: %w", path, err)
	}
	if fi.IsDir() {
		return core.StackConfig{}, fmt.Errorf("lendo %s: caminho é um diretório", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return core.StackConfig{}, fmt.Errorf("lendo %s: %w", path, err)
	}
	env := ParseEnvContent(string(data))
	name := env["MC_STACK_NAME"]
	testCmd := env["MC_TEST_CMD"]
	if strings.TrimSpace(name) == "" || strings.TrimSpace(testCmd) == "" {
		return core.StackConfig{}, ErrProjectStackIncomplete
	}
	return core.StackConfig{
		Name:    name,
		TestCmd: testCmd,
		TypeCmd: env["MC_TYPE_CMD"],
		LintCmd: env["MC_LINT_CMD"],
	}, nil
}

func StackEnvValues(s core.StackConfig) map[string]string {
	return map[string]string{
		"MC_STACK_NAME": s.Name,
		"MC_TEST_CMD":   s.TestCmd,
		"MC_TYPE_CMD":   s.TypeCmd,
		"MC_LINT_CMD":   s.LintCmd,
	}
}

func WriteProjectEnv(path string, updates map[string]string) error {
	for k, v := range updates {
		if !validEnvKey.MatchString(k) {
			return fmt.Errorf("chave inválida %q: deve casar com ^[A-Z][A-Z0-9_]*$", k)
		}
		if strings.ContainsAny(v, "\n\r\"") {
			return fmt.Errorf("valor inseguro para %s: não pode conter quebra de linha ou aspas", k)
		}
	}

	var existingLines []string
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return fmt.Errorf("caminho %s é um diretório", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("lendo %s: %w", path, err)
		}
	} else {
		content := string(data)
		lines := strings.Split(content, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		existingLines = lines
	}

	seen := make(map[string]bool)
	var newLines []string

	for _, line := range existingLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.Contains(trimmed, "=") {
			newLines = append(newLines, line)
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		k := strings.TrimSpace(parts[0])
		if k == "" {
			newLines = append(newLines, line)
			continue
		}
		if newVal, exists := updates[k]; exists {
			if !seen[k] {
				seen[k] = true
				newLines = append(newLines, fmt.Sprintf("%s=\"%s\"", k, newVal))
			}
		} else {
			newLines = append(newLines, line)
		}
	}

	var unadded []string
	for k := range updates {
		if !seen[k] {
			unadded = append(unadded, k)
		}
	}
	sort.Strings(unadded)
	for _, k := range unadded {
		newLines = append(newLines, fmt.Sprintf("%s=\"%s\"", k, updates[k]))
	}

	var buf bytes.Buffer
	for _, l := range newLines {
		buf.WriteString(l)
		buf.WriteByte('\n')
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("criando diretório pai de %s: %w", path, err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("gravando %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("ajustando permissão de %s: %w", path, err)
	}
	return nil
}

func SetupProjectEnv(envPath, root, docsDir, existingDocs string) (core.StackConfig, bool, error) {
	updates := map[string]string{
		"MC_DOCS_DIR":      docsDir,
		"MC_EXISTING_DOCS": existingDocs,
	}
	detected, ok := DetectStack(root)
	if ok {
		for k, v := range StackEnvValues(detected) {
			updates[k] = v
		}
	}
	if err := WriteProjectEnv(envPath, updates); err != nil {
		return core.StackConfig{}, false, err
	}
	if ok {
		return detected, true, nil
	}
	return core.StackConfig{}, false, nil
}

// confirmSetupStack pede confirmação da stack detectada no -setup e grava a escolha em project.env.
// Sem stack detectada abre o menu de presets (Enter/EOF = pular: só as chaves de documentação são gravadas).
func ConfirmSetupStack(reader *bufio.Reader, out io.Writer, envPath, root, docsDir, existingDocs string) (core.StackConfig, bool, error) {
	updates := map[string]string{
		"MC_DOCS_DIR":      docsDir,
		"MC_EXISTING_DOCS": existingDocs,
	}
	detected, ok := DetectStack(root)
	if !ok {
		preset, chosen, err := SelectStackPreset(reader, out)
		if err != nil {
			return core.StackConfig{}, false, err
		}
		if !chosen {
			return core.StackConfig{}, false, WriteProjectEnv(envPath, updates)
		}
		for k, v := range presetEnvValues(preset) {
			updates[k] = v
		}
		if err := WriteProjectEnv(envPath, updates); err != nil {
			return core.StackConfig{}, false, err
		}
		fmt.Fprintf(out, "[STACK] Stack salva como padrão do projeto: %s\n", preset.Name)
		return preset.StackConfig(), true, nil
	}

	fmt.Fprintf(out, "[STACK] Detectada: %s (testes: %s)\n", detected.Name, detected.TestCmd)
	fmt.Fprint(out, "Confirmar esta stack como padrão do projeto? [S/n] (ou digite 'p' para personalizar): ")
	answer, _ := reader.ReadString('\n')
	answer = strings.TrimSpace(answer)

	chosen := detected
	switch answer {
	case "", "S", "s":
	case "p", "P", "n", "N":
		preset, picked, err := SelectStackPreset(reader, out)
		if err != nil {
			return core.StackConfig{}, false, err
		}
		if picked {
			chosen = preset.StackConfig()
			updates["MC_BUILD_CMD"] = preset.BuildCmd
		}
	default:
		return core.StackConfig{}, false, fmt.Errorf("opção inválida %q: responda S, n ou p", answer)
	}

	for k, v := range StackEnvValues(chosen) {
		updates[k] = v
	}
	if err := WriteProjectEnv(envPath, updates); err != nil {
		return core.StackConfig{}, false, err
	}
	fmt.Fprintf(out, "[STACK] Stack salva como padrão do projeto: %s\n", chosen.Name)
	return chosen, true, nil
}

// resolveRunStack resolve a stack de uma rodada do MakerCycle: usa project.env em silêncio quando válido
// (e forceSelect é falso); caso contrário abre o menu e salva a escolha.
func ResolveRunStack(reader *bufio.Reader, out io.Writer, envPath string, forceSelect bool) (core.StackConfig, error) {
	if !forceSelect {
		if s, err := LoadProjectStack(envPath); err == nil {
			fmt.Fprintf(out, "[INFO] Stack do projeto: %s (via project.env)\n", s.Name)
			return s, nil
		}
	}
	s, err := SelectStack(reader, out, envPath)
	if err != nil {
		return core.StackConfig{}, err
	}
	if err := WriteProjectEnv(envPath, StackEnvValues(s)); err != nil {
		fmt.Fprintf(out, "[AVISO] Não foi possível salvar a stack em %s: %v\n", envPath, err)
	}
	return s, nil
}

func SelectStack(reader *bufio.Reader, out io.Writer, envPath string) (core.StackConfig, error) {
	loaded, err := LoadProjectStack(envPath)
	if err == nil {
		fmt.Fprintln(out, "\nQual stack deve ser utilizada nesta execução?")
		fmt.Fprintf(out, "  [1] Projeto Atual (Auto-detectado): %s\n", loaded.Name)
		fmt.Fprintln(out, "  [2] Ruby on Rails")
		fmt.Fprintln(out, "  [3] Go")
		fmt.Fprintln(out, "  [4] TypeScript + Node.js")
		fmt.Fprintln(out, "  [5] Personalizada")
		fmt.Fprint(out, "Escolha uma opção (1-5) [Enter = 1]: ")

		choice, _ := reader.ReadString('\n')
		switch strings.TrimSpace(choice) {
		case "", "1":
			return loaded, nil
		case "2":
			return RailsStack("."), nil
		case "3":
			return GoStack("."), nil
		case "4":
			return TsStack("."), nil
		case "5":
			return promptCustomStack(reader, out)
		default:
			return core.StackConfig{}, fmt.Errorf("opção inválida %q: escolha entre 1 e 5", strings.TrimSpace(choice))
		}
	}

	fmt.Fprintf(out, "[AVISO] Não foi possível carregar a stack do projeto (motivo: %v). Por favor, selecione manualmente:\n", err)
	fmt.Fprintln(out, "\nQual stack deve ser utilizada nesta execução?")
	fmt.Fprintln(out, "  [1] Ruby on Rails")
	fmt.Fprintln(out, "  [2] Go")
	fmt.Fprintln(out, "  [3] TypeScript + Node.js")
	fmt.Fprintln(out, "  [4] Personalizada")
	fmt.Fprint(out, "Escolha uma opção (1-4): ")

	choice, _ := reader.ReadString('\n')
	switch strings.TrimSpace(choice) {
	case "1":
		return RailsStack("."), nil
	case "2":
		return GoStack("."), nil
	case "3":
		return TsStack("."), nil
	case "4":
		return promptCustomStack(reader, out)
	default:
		return core.StackConfig{}, fmt.Errorf("opção inválida %q: escolha entre 1 e 4", strings.TrimSpace(choice))
	}
}

func promptCustomStack(reader *bufio.Reader, out io.Writer) (core.StackConfig, error) {
	fmt.Fprint(out, "Comando de Testes (ex: pytest): ")
	tCmd, _ := reader.ReadString('\n')
	testCmd := strings.TrimSpace(tCmd)
	if testCmd == "" {
		return core.StackConfig{}, fmt.Errorf("comando de testes obrigatório para stack personalizada")
	}
	fmt.Fprint(out, "Comando de Tipos/Compilação (opcional, Enter para pular): ")
	typeCmd, _ := reader.ReadString('\n')
	fmt.Fprint(out, "Comando de Linter (opcional, Enter para pular): ")
	lCmd, _ := reader.ReadString('\n')

	return core.StackConfig{
		Name:    "Personalizada",
		TestCmd: testCmd,
		TypeCmd: strings.TrimSpace(typeCmd),
		LintCmd: strings.TrimSpace(lCmd),
	}, nil
}
