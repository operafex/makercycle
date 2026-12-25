package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/operafex/makercycle/internal/core"
)

// Zonas proibidas (PRD 2 v2.1, L7): MC_FORBIDDEN_PATHS lista caminhos que nenhuma etapa pode alterar.
// A checagem é feita pelos contratos (LLM) e, de forma determinística, na Etapa 4A.

const forbiddenPathsEnvKey = "MC_FORBIDDEN_PATHS"

type forbiddenViolation struct{ File, Rule string }

var windowsDriveRe = regexp.MustCompile(`^[A-Za-z]:`)

func normalizeForbiddenPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	return p
}

// parseForbiddenPaths lê a lista separada por vírgulas. A "/" final marca pasta e é preservada.
func parseForbiddenPaths(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		if strings.TrimSpace(item) == "" {
			continue
		}
		p := normalizeForbiddenPath(item)
		switch {
		case p == "" || p == ".":
			return nil, fmt.Errorf("%s inválido: %q (não pode bloquear a raiz)", forbiddenPathsEnvKey, item)
		case strings.HasPrefix(p, "/") || windowsDriveRe.MatchString(p):
			return nil, fmt.Errorf("%s inválido: %q (use caminhos relativos à raiz do repositório)", forbiddenPathsEnvKey, item)
		case strings.ContainsAny(p, "*?["):
			return nil, fmt.Errorf("%s inválido: %q (globs não são suportados)", forbiddenPathsEnvKey, item)
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("%s inválido: %q (não use .. no caminho)", forbiddenPathsEnvKey, item)
			}
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func resolveForbiddenPaths(getenv func(string) string) ([]string, error) {
	return parseForbiddenPaths(getenv(forbiddenPathsEnvKey))
}

// matchForbiddenPath devolve a 1ª regra que cobre o arquivo. Regra com "/" final casa por prefixo de pasta;
// sem "/" casa o arquivo exato ou a pasta de mesmo nome. Comparação case-sensitive.
func matchForbiddenPath(file string, forbidden []string) (string, bool) {
	file = normalizeForbiddenPath(file)
	for _, rule := range forbidden {
		if strings.HasSuffix(rule, "/") {
			if strings.HasPrefix(file, rule) {
				return rule, true
			}
		} else if file == rule || strings.HasPrefix(file, rule+"/") {
			return rule, true
		}
	}
	return "", false
}

func forbiddenPathViolations(changed, forbidden []string) []forbiddenViolation {
	var out []forbiddenViolation
	for _, f := range changed {
		if rule, ok := matchForbiddenPath(f, forbidden); ok {
			out = append(out, forbiddenViolation{File: f, Rule: rule})
		}
	}
	return out
}

// forbiddenPathsInstruction é o sufixo de prompt de cada papel; vazio sem caminhos ou com papel desconhecido.
func forbiddenPathsInstruction(role string, forbidden []string) string {
	if len(forbidden) == 0 {
		return ""
	}
	var rule string
	switch role {
	case "PLANNER":
		rule = "Nunca inclua esses caminhos (nem arquivos dentro deles) na lista Arquivos: de nenhuma Task nem planeje alterá-los."
	case "CRITIC":
		rule = "Emita SPEC_STATUS: REVISION_REQUIRED se alguma Task listar em Arquivos: ou planejar alterar um caminho proibido."
	case "MAKER":
		rule = "Você pode lê-los, mas é PROIBIDO criar, modificar ou apagar arquivos nesses caminhos; se a Task exigir, pare e registre o motivo no handoff."
	case "AUDITOR":
		rule = "Rode git diff --name-only: todo arquivo alterado em caminho proibido é achado HIGH e exige SEC_STATUS: VULNERABILITY_FOUND."
	case "GATEKEEPER":
		rule = "Rode git diff --name-only: arquivo alterado em caminho proibido exige DECISION: RETRY_EXECUTION imediato (ou DECISION: ESCALATE_PLANNER se ATTEMPT >= max_attempts)."
	default:
		return ""
	}
	quoted := make([]string, len(forbidden))
	for i, p := range forbidden {
		quoted[i] = "`" + p + "`"
	}
	return fmt.Sprintf(" Caminhos proibidos (%s): %s. %s", forbiddenPathsEnvKey, strings.Join(quoted, ", "), rule)
}

// applyForbiddenPathsCheck acrescenta ao VERIFY_REPORT.md o resultado da checagem determinística.
// Com violações, troca ALL_CHECKS_PASSED: true por false. Sem regras, não toca no arquivo.
func applyForbiddenPathsCheck(reportPath string, forbidden, changed []string) (bool, error) {
	if len(forbidden) == 0 {
		return true, nil
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return false, err
	}
	content := string(data)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	violations := forbiddenPathViolations(changed, forbidden)
	var b strings.Builder
	if len(violations) > 0 {
		content = strings.Replace(content, "ALL_CHECKS_PASSED: true", "ALL_CHECKS_PASSED: false", 1)
		b.WriteString("\n## Caminhos Proibidos (MC_FORBIDDEN_PATHS) — FAILED\n\nFORBIDDEN_PATHS_TOUCHED: true\n")
		for _, v := range violations {
			fmt.Fprintf(&b, "- `%s` (regra: `%s`)\n", v.File, v.Rule)
		}
	} else {
		b.WriteString("\n## Caminhos Proibidos (MC_FORBIDDEN_PATHS) — PASSED\n\nFORBIDDEN_PATHS_TOUCHED: false\n")
	}
	if err := core.WriteFileAtomic(reportPath, []byte(content+b.String()), 0o644); err != nil {
		return false, err
	}
	return len(violations) == 0, nil
}

// unquoteGitPath desfaz o C-quoting que o git aplica a nomes com espaços de controle, aspas, barra
// invertida ou bytes não ASCII (core.quotepath): "caf\303\251.php" vira café.php. Sem isso, a regra
// de MC_FORBIDDEN_PATHS não casaria com o caminho entre aspas e a proteção seria contornada.
// Os escapes do git (\a \b \t \n \v \f \r \" \\ e octais) são todos válidos em strconv.Unquote.
func unquoteGitPath(line string) string {
	if len(line) >= 2 && line[0] == '"' && line[len(line)-1] == '"' {
		if u, err := strconv.Unquote(line); err == nil {
			return u
		}
	}
	return strings.TrimSpace(line)
}

// gitChangedFilesWith lista os arquivos alterados contra o HEAD mais os não rastreados (ordenados, sem duplicatas).
func gitChangedFilesWith(run func(args ...string) (string, error)) ([]string, error) {
	set := map[string]bool{}
	for _, args := range [][]string{{"diff", "--name-only", "HEAD"}, {"ls-files", "--others", "--exclude-standard"}} {
		out, err := run(args...)
		if err != nil {
			return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		for _, line := range strings.Split(out, "\n") {
			if line = unquoteGitPath(strings.TrimRight(line, "\r")); line != "" {
				set[line] = true
			}
		}
	}
	files := make([]string, 0, len(set))
	for f := range set {
		files = append(files, f)
	}
	sort.Strings(files)
	return files, nil
}

func gitChangedFiles() ([]string, error) {
	return gitChangedFilesWith(func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).Output()
		return string(out), err
	})
}
