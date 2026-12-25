package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// Grafo de impacto (PRD 2 v2.1, L1/L2/L4): ativação opt-in, contrato genérico de CLI externa,
// parser da saída JSON e extração de alvos da demanda. Sem dependências além da stdlib.

const (
	graphEnabledEnvKey     = "MC_GRAPH_ENABLED"
	graphBinEnvKey         = "MC_GRAPH_BIN"
	graphArgsEnvKey        = "MC_GRAPH_ARGS"
	graphIndexCmdEnvKey    = "MC_GRAPH_INDEX_CMD"
	graphTargetPlaceholder = "{{TARGET}}"
	defaultGraphArgs       = "impact --json {{TARGET}}"
	graphQueryTimeout      = 60 * time.Second // orçamento total das consultas (PRD: < 60 s)
	graphIndexStampPath    = ".makercycle/state/GRAPH_INDEX_HEAD"
	impactReportPath       = ".makercycle/state/IMPACT.md"
	impactTargetsPath      = ".makercycle/state/IMPACT_TARGETS.md"
	minImpactTargets       = 2
	maxImpactTargets       = 5
)

type graphConfig struct {
	Enabled   bool
	Bin       string // MC_GRAPH_BIN (trim)
	Args      string // MC_GRAPH_ARGS (trim; vazio → defaultGraphArgs)
	IndexCmd  string // MC_GRAPH_INDEX_CMD (trim)
	StampPath string // sempre graphIndexStampPath
}

type graphResult struct{ Callers, Dependents, Tests, Files []string }

var (
	graphLineSuffixRe  = regexp.MustCompile(`:\d+(?::\d+)?$`)
	impactSymbolRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:(?:::|#|\.)[A-Za-z_][A-Za-z0-9_]*[?!]?)*[?!]?$`)
	targetListPrefixRe = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+`)
)

const targetPunctuation = `.,;:!?()[]{}"'<>`

func parseGraphEnabled(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "no", "off":
		return false, nil
	case "true", "1", "yes", "on":
		return true, nil
	}
	return false, fmt.Errorf("%s inválido: %q (use true ou false)", graphEnabledEnvKey, raw)
}

// resolveGraphEnabled aplica a precedência: a flag -graph, quando informada, vence o ambiente.
func resolveGraphEnabled(flagSet, flagValue bool, getenv func(string) string) (bool, error) {
	if flagSet {
		return flagValue, nil
	}
	return parseGraphEnabled(getenv(graphEnabledEnvKey))
}

func resolveGraphConfig(getenv func(string) string, enabled bool) graphConfig {
	args := strings.TrimSpace(getenv(graphArgsEnvKey))
	if args == "" {
		args = defaultGraphArgs
	}
	return graphConfig{
		Enabled:   enabled,
		Bin:       strings.TrimSpace(getenv(graphBinEnvKey)),
		Args:      args,
		IndexCmd:  strings.TrimSpace(getenv(graphIndexCmdEnvKey)),
		StampPath: graphIndexStampPath,
	}
}

// graphQueryArgs quebra o template em campos ANTES de trocar {{TARGET}}: um alvo com espaço
// continua sendo um único argumento. Sem placeholder, o alvo é anexado ao fim.
func graphQueryArgs(argsTemplate, target string) []string {
	fields := strings.Fields(argsTemplate)
	out := make([]string, 0, len(fields)+1)
	replaced := false
	for _, f := range fields {
		if strings.Contains(f, graphTargetPlaceholder) {
			replaced = true
			f = strings.ReplaceAll(f, graphTargetPlaceholder, target)
		}
		out = append(out, f)
	}
	if !replaced {
		out = append(out, target)
	}
	return out
}

// isTestFilePath classifica caminhos de teste (Go, Ruby, PHP, JS) pelo nome do arquivo ou por pastas de teste.
func isTestFilePath(p string) bool {
	p = strings.ReplaceAll(p, `\`, "/")
	segs := strings.Split(p, "/")
	base := segs[len(segs)-1]
	for _, suffix := range []string{"_test.go", "_test.rb", "_spec.rb", "Test.php"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	for _, d := range segs[:len(segs)-1] {
		switch d {
		case "test", "tests", "spec", "__tests__":
			return true
		}
	}
	return false
}

const (
	catNone = iota
	catCallers
	catDependents
	catTests
	catFiles
)

func graphCategory(key string) int {
	switch key {
	case "callers", "called_by":
		return catCallers
	case "dependents", "affected", "impacted", "direct", "transitive":
		return catDependents
	case "tests", "test_files", "affected_tests":
		return catTests
	case "files", "candidates":
		return catFiles
	}
	return catNone
}

func isGraphPathKey(key string) bool {
	switch key {
	case "file", "path", "filepath", "file_path":
		return true
	}
	return false
}

// Caminhos absolutos ou com segmento ".." vêm de dado não confiável e são descartados (devolve "").
func normalizeGraphPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "./")
	p = graphLineSuffixRe.ReplaceAllString(p, "")
	if !isSafeRelativePath(p) {
		return ""
	}
	return p
}

// isSafeRelativePath aceita só caminhos relativos à raiz do projeto, sem "..", sem "/" ou "\" inicial
// e sem prefixo de unidade (C:).
func isSafeRelativePath(p string) bool {
	norm := strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(norm, "/") || (len(norm) >= 2 && norm[1] == ':') {
		return false
	}
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// parseGraphOutput lê a saída JSON da CLI do grafo: reconhece chaves usuais (callers, dependents,
// affected, tests...) em objetos aninhados e devolve caminhos deduplicados e ordenados.
func parseGraphOutput(raw []byte) (graphResult, error) {
	var top any
	if err := json.Unmarshal(raw, &top); err != nil {
		return graphResult{}, fmt.Errorf("saída do grafo não é JSON estruturado: %w", err)
	}
	switch top.(type) {
	case map[string]any, []any:
	default:
		return graphResult{}, errors.New("saída do grafo não é JSON estruturado: esperado objeto ou array no topo")
	}

	sets := map[int]map[string]bool{catCallers: {}, catDependents: {}, catTests: {}, catFiles: {}}
	add := func(cat int, p string) {
		p = normalizeGraphPath(p)
		if p == "" {
			return
		}
		if isTestFilePath(p) {
			cat = catTests
		}
		sets[cat][p] = true
	}
	var walk func(v any, cat int)
	walk = func(v any, cat int) {
		switch t := v.(type) {
		case string:
			if cat != catNone {
				add(cat, t)
			}
		case []any:
			for _, e := range t {
				walk(e, cat)
			}
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				nk := strings.ReplaceAll(strings.ToLower(k), "-", "_")
				val := t[k]
				if c := graphCategory(nk); c != catNone {
					walk(val, c)
					continue
				}
				if s, ok := val.(string); ok && isGraphPathKey(nk) {
					if cat != catNone {
						add(cat, s)
					}
					continue
				}
				switch val.(type) {
				case map[string]any, []any:
					walk(val, cat)
				}
			}
		}
	}
	walk(top, catNone)

	list := func(cat int) []string {
		out := make([]string, 0, len(sets[cat]))
		for p := range sets[cat] {
			out = append(out, p)
		}
		sort.Strings(out)
		return out
	}
	return graphResult{Callers: list(catCallers), Dependents: list(catDependents), Tests: list(catTests), Files: list(catFiles)}, nil
}

func isPathCandidate(w string) bool {
	if strings.Contains(w, "/") {
		return true
	}
	ext := filepath.Ext(w)
	for _, e := range projectsetup.CodeFileExtensions {
		if ext == e {
			return true
		}
	}
	return false
}

// extractImpactTargets extrai alvos de forma determinística: trechos entre crases (caminho existente
// ou símbolo) e, depois, palavras soltas que sejam caminhos existentes. Máximo de maxImpactTargets.
func extractImpactTargets(text string, fileExists func(string) bool) []string {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		// Alvos que começam com "-" nunca entram: viram flag da CLI do grafo (argument injection),
		// espelhando a proteção de parseImpactTargets.
		// Arquivos .md/.log/.csv pertencem ao Graphify (PRD 3, G1): o CodeGraph nunca os recebe.
		if t != "" && !strings.HasPrefix(t, "-") && !isKnowledgeOnlyPath(t) && !seen[t] && len(out) < maxImpactTargets {
			seen[t] = true
			out = append(out, t)
		}
	}
	for _, m := range planning.BackticksRe.FindAllStringSubmatch(text, -1) {
		snippet := strings.TrimSpace(m[1])
		switch {
		case snippet == "":
		case isPathCandidate(snippet):
			if p := strings.TrimPrefix(snippet, "./"); fileExists(p) {
				add(p)
			}
		case len(snippet) >= 3 && impactSymbolRe.MatchString(snippet):
			add(snippet)
		}
	}
	rest := planning.BackticksRe.ReplaceAllString(text, " ")
	for _, w := range strings.Fields(rest) {
		w = strings.Trim(w, targetPunctuation)
		if w == "" || !isPathCandidate(w) {
			continue
		}
		if p := strings.TrimPrefix(w, "./"); fileExists(p) {
			add(p)
		}
	}
	return out
}

// parseImpactTargets lê o IMPACT_TARGETS.md gravado pelo passo inicial do PLANNER.
func parseImpactTargets(content string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<!--") {
			continue
		}
		line = targetListPrefixRe.ReplaceAllString(line, "")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		t := strings.TrimPrefix(strings.ReplaceAll(f[0], "`", ""), "./")
		// Alvos vindos do LLM nunca podem virar flag da CLI do grafo (argument injection).
		if t == "" || strings.HasPrefix(t, "-") || isKnowledgeOnlyPath(t) || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == maxImpactTargets {
			break
		}
	}
	return out
}

// buildImpactTargetsPrompt monta o prompt curto do passo inicial (sem o contrato completo do PLANNER).
func buildImpactTargetsPrompt(task, docsDir string) string {
	return fmt.Sprintf("Passo inicial do mapa de impacto (Etapa 1, sem planejar). Demanda: %s. "+
		"Consulte %s/PROJECT_CONTEXT.md se existir e liste de 2 a 5 arquivos (caminhos relativos à raiz) ou símbolos "+
		"(ex.: Classe#metodo) mais prováveis de mudar, um por linha, em %s. Não altere nenhum outro arquivo.",
		task, docsDir, impactTargetsPath)
}
