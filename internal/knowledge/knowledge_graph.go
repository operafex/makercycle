package knowledge

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/telemetry"
)

const (
	knowledgeEnabledEnvKey  = "MC_KNOWLEDGE_GRAPH_ENABLED"
	knowledgeBinEnvKey      = "MC_KNOWLEDGE_GRAPH_BIN"
	knowledgeArgsEnvKey     = "MC_KNOWLEDGE_GRAPH_ARGS"
	knowledgeIndexCmdEnvKey = "MC_KNOWLEDGE_GRAPH_INDEX_CMD"
	DefaultKnowledgeArgs    = "{{TARGET}}"
	knowledgeQueryTimeout   = 60 * time.Second
	KnowledgeIndexStampPath = ".makercycle/state/KNOWLEDGE_INDEX_STAMP"
	KnowledgeImpactPath     = ".makercycle/state/KNOWLEDGE_IMPACT.md"
	RecentFailuresPath      = ".makercycle/state/RECENT_FAILURES.md"
	maxKnowledgeTargets     = 5

	knowledgeTargetMinRunes   = 3
	knowledgeTargetMaxRunes   = 80  // trecho entre crases
	knowledgeFallbackMaxRunes = 160 // consulta pelo texto da demanda
	knowledgeSectionMaxRunes  = 200 // título de seção aceito do grafo
)

type KnowledgeConfig struct {
	Enabled   bool
	Bin       string // MC_KNOWLEDGE_GRAPH_BIN (trim)
	Args      string // MC_KNOWLEDGE_GRAPH_ARGS (trim; vazio → defaultKnowledgeArgs)
	IndexCmd  string // MC_KNOWLEDGE_GRAPH_INDEX_CMD (trim)
	StampPath string // sempre knowledgeIndexStampPath
}

type KnowledgeDoc struct {
	Path     string   // relativo à raiz, com barras "/"
	Sections []string // títulos (sem "#"), sem duplicatas, na ordem de aparição; vazio = documento inteiro
}

type knowledgeResult struct{ Docs []KnowledgeDoc }

type knowledgeCategory int

const (
	knowledgeCatNone      knowledgeCategory = iota
	knowledgeCatDocs                        // <docs>/PROJECT_CONTEXT.md, <docs>/references/*.md, README*.md
	knowledgeCatDemands                     // <docs>/demands/*.md, .makercycle/state/RECENT_FAILURES.md
	knowledgeCatTelemetry                   // .makercycle/telemetry/TELEMETRY.md
)

func parseKnowledgeEnabled(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "no", "off":
		return false, nil
	case "true", "1", "yes", "on":
		return true, nil
	}
	return false, fmt.Errorf("%s inválido: %q (use true ou false)", knowledgeEnabledEnvKey, raw)
}

// resolveKnowledgeEnabled aplica a precedência: a flag -knowledge-graph, quando informada, vence o ambiente.
func ResolveKnowledgeEnabled(flagSet, flagValue bool, getenv func(string) string) (bool, error) {
	if flagSet {
		return flagValue, nil
	}
	return parseKnowledgeEnabled(getenv(knowledgeEnabledEnvKey))
}

func ResolveKnowledgeConfig(getenv func(string) string, enabled bool) KnowledgeConfig {
	args := strings.TrimSpace(getenv(knowledgeArgsEnvKey))
	if args == "" {
		args = DefaultKnowledgeArgs
	}
	return KnowledgeConfig{
		Enabled:   enabled,
		Bin:       strings.TrimSpace(getenv(knowledgeBinEnvKey)),
		Args:      args,
		IndexCmd:  strings.TrimSpace(getenv(knowledgeIndexCmdEnvKey)),
		StampPath: KnowledgeIndexStampPath,
	}
}

func normalizeDocsDir(docsDir string) string {
	return strings.Trim(strings.TrimPrefix(docsDir, "./"), "/")
}

// isKnowledgeScopePath diz se p é um Markdown do escopo documental monitorado pelo Graphify (G1).
func isKnowledgeScopePath(p, docsDir string) bool {
	if p == "" || strings.HasPrefix(p, "-") || !isSafeRelativePath(p) ||
		strings.ContainsAny(p, "\\`") || !strings.EqualFold(path.Ext(p), ".md") {
		return false
	}
	docs := normalizeDocsDir(docsDir)
	switch p {
	case docs + "/PROJECT_CONTEXT.md", telemetry.MDPath, RecentFailuresPath:
		return true
	}
	if !strings.Contains(p, "/") {
		return strings.HasPrefix(p, "README")
	}
	for _, dir := range []string{docs + "/references/", docs + "/demands/"} {
		if rest, ok := strings.CutPrefix(p, dir); ok {
			return rest != "" && !strings.Contains(rest, "/")
		}
	}
	return false
}

func knowledgeCategoryOf(p, docsDir string) knowledgeCategory {
	if !isKnowledgeScopePath(p, docsDir) {
		return knowledgeCatNone
	}
	docs := normalizeDocsDir(docsDir)
	switch {
	case p == telemetry.MDPath:
		return knowledgeCatTelemetry
	case p == RecentFailuresPath, strings.HasPrefix(p, docs+"/demands/"):
		return knowledgeCatDemands
	}
	return knowledgeCatDocs
}

// cleanKnowledgeSection normaliza um título vindo do grafo; "" significa descartar.
func cleanKnowledgeSection(s, docPath string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSpace(strings.TrimLeft(s, "#"))
	if s == "" || strings.ContainsAny(s, "\r\n") || utf8.RuneCountInString(s) > knowledgeSectionMaxRunes ||
		s == path.Base(docPath) {
		return ""
	}
	return s
}

// parseKnowledgeOutput lê o JSON do adaptador do Graphify. Tudo que vem do grafo é dado não confiável:
// só entram caminhos seguros do escopo documental e seções de uma linha.
func parseKnowledgeOutput(raw []byte, docsDir string) (knowledgeResult, error) {
	var top any
	if err := json.Unmarshal(raw, &top); err != nil {
		return knowledgeResult{}, fmt.Errorf("saída do grafo de conhecimento não é JSON estruturado: %w", err)
	}
	var entries []any
	switch t := top.(type) {
	case []any:
		entries = t
	case map[string]any:
		entries, _ = t["documents"].([]any)
	default:
		return knowledgeResult{}, errors.New("saída do grafo de conhecimento não é JSON estruturado: esperado objeto ou array no topo")
	}

	var docs []KnowledgeDoc
	index := map[string]int{}
	for _, e := range entries {
		obj, ok := e.(map[string]any)
		if !ok {
			continue
		}
		p, anchor := knowledgeEntryPath(obj)
		if !isKnowledgeScopePath(p, docsDir) {
			continue
		}
		i, seen := index[p]
		if !seen {
			i = len(docs)
			index[p] = i
			docs = append(docs, KnowledgeDoc{Path: p})
		}
		candidates := []string{anchor}
		for _, key := range []string{"sections", "headings"} {
			if arr, ok := obj[key].([]any); ok {
				for _, v := range arr {
					if s, ok := v.(string); ok {
						candidates = append(candidates, s)
					}
				}
			}
		}
		for _, key := range []string{"section", "heading", "label"} {
			if s, ok := obj[key].(string); ok {
				candidates = append(candidates, s)
			}
		}
		for _, c := range candidates {
			s := cleanKnowledgeSection(c, p)
			if s == "" || containsString(docs[i].Sections, s) {
				continue
			}
			docs[i].Sections = append(docs[i].Sections, s)
		}
	}
	return knowledgeResult{Docs: docs}, nil
}

// knowledgeEntryPath devolve o caminho (sem "./" e sem âncora) e a âncora "#seção", se houver.
func knowledgeEntryPath(obj map[string]any) (p, anchor string) {
	for _, key := range []string{"path", "file", "source_file"} {
		if s, ok := obj[key].(string); ok {
			p = strings.TrimPrefix(strings.TrimSpace(s), "./")
			break
		}
	}
	if i := strings.Index(p, "#"); i >= 0 {
		p, anchor = p[:i], p[i+1:]
	}
	return p, anchor
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// extractKnowledgeTargets monta os alvos de consulta: trechos entre crases da demanda e alvos do CodeGraph
// (sem "-" inicial, sem duplicatas, no máximo maxKnowledgeTargets). Sem nenhum, usa o texto da demanda.
func extractKnowledgeTargets(task string, codeTargets []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(t string) {
		t = strings.TrimSpace(t)
		n := utf8.RuneCountInString(t)
		if n < knowledgeTargetMinRunes || n > knowledgeTargetMaxRunes || strings.ContainsAny(t, "\r\n") ||
			strings.HasPrefix(t, "-") || seen[t] || len(out) >= maxKnowledgeTargets {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, m := range planning.BackticksRe.FindAllStringSubmatch(task, -1) {
		add(m[1])
	}
	for _, t := range codeTargets {
		add(t)
	}
	if len(out) > 0 {
		return out
	}
	text := strings.TrimLeft(strings.Join(strings.Fields(task), " "), "- ")
	if r := []rune(text); len(r) > knowledgeFallbackMaxRunes {
		text = strings.TrimSpace(string(r[:knowledgeFallbackMaxRunes]))
	}
	if text == "" {
		return nil
	}
	return []string{text}
}

// isKnowledgeOnlyPath marca arquivos que pertencem só à camada documental/histórica (nunca vão ao CodeGraph).
func isKnowledgeOnlyPath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".md", ".markdown", ".log", ".csv":
		return true
	}
	return false
}
