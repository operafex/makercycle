package projectsetup

import (
	"bytes"
	"errors"
	"fmt"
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
