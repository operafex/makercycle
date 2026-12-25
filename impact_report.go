package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

// Markdown do mapa de impacto (.makercycle/state/IMPACT.md), leitura e instruções de prompt
// para o PLANNER e o CRITIC (PRD 2 v2.1, L4.3/L5/L6).

const impactStaticAnalysisDisclaimer = "Este mapa é uma dica estrutural, não prova absoluta: a análise estática não enxerga reflexão, metaprogramação (Ruby: send, define_method, method_missing, callbacks), injeção de dependência nem templates (PHP: views .twig/.tpl, eventos e carregamento dinâmico de controllers). Confirme dependentes críticos lendo o código e os testes."

var impactItemRe = regexp.MustCompile("^-\\s+`([^`]+)`\\s*$")

func renderImpactMarkdown(r impactReport) string {
	var b strings.Builder
	b.WriteString("# Mapa de Impacto (grafo de código)\n\n")
	fmt.Fprintf(&b, "HEAD: %s\n", r.Head)
	if r.GraphVersion != "" {
		fmt.Fprintf(&b, "Grafo: %s (%s)\n", r.GraphBin, r.GraphVersion)
	} else {
		fmt.Fprintf(&b, "Grafo: %s\n", r.GraphBin)
	}
	fmt.Fprintf(&b, "Gerado em: %s\n", r.GeneratedAt.Format(time.RFC3339))

	section := func(title string, items []string) {
		fmt.Fprintf(&b, "\n## %s\n\n", title)
		if len(items) == 0 {
			b.WriteString("- (nenhum)\n")
			return
		}
		for _, it := range items {
			fmt.Fprintf(&b, "- `%s`\n", it)
		}
	}
	section("Alvos consultados", r.Targets)
	section("Arquivos candidatos", r.Candidates)
	section("Chamadores", r.Callers)
	section("Dependentes", r.Dependents)
	section("Testes relacionados", r.Tests)

	if len(r.Warnings) > 0 {
		b.WriteString("\n## Avisos\n\n")
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
	}
	b.WriteString("\n## Limites da análise estática\n\n")
	b.WriteString(impactStaticAnalysisDisclaimer)
	b.WriteString("\n")
	return b.String()
}

// parseImpactFiles lê os itens (entre crases) das seções de arquivos do IMPACT.md,
// deduplicados e em ordem de aparição. Os alvos (que podem ser símbolos) ficam de fora.
func parseImpactFiles(content string) []string {
	wanted := map[string]bool{
		"## Arquivos candidatos": true,
		"## Chamadores":          true,
		"## Dependentes":         true,
		"## Testes relacionados": true,
	}
	var out []string
	seen := map[string]bool{}
	in := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if strings.HasPrefix(line, "## ") {
			in = wanted[line]
			continue
		}
		if !in {
			continue
		}
		if m := impactItemRe.FindStringSubmatch(line); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

func writeImpactReport(path string, r impactReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, []byte(renderImpactMarkdown(r)), 0o644)
}

// impactAvailable informa se há um IMPACT.md utilizável (arquivo regular não vazio).
func impactAvailable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
}

// clearImpactState remove artefatos de impacto de execuções anteriores (ausência não é erro).
func clearImpactState(paths ...string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

func impactPlannerInstruction(available bool) string {
	if !available {
		return ""
	}
	return " Mapa de impacto determinístico (dica estrutural, não prova): @" + impactReportPath +
		". Use-o para preencher a lista Arquivos: de cada Task e a seção ## Impacto de Regressão; " +
		"todo dependente listado no mapa que o plano não cobrir com teste deve ter justificativa explícita nessa seção."
}

func criticImpactInstruction(available bool) string {
	if !available {
		return ""
	}
	return " Mapa de impacto presente: @" + impactReportPath +
		". Emita SPEC_STATUS: REVISION_REQUIRED se o plano ignorar algum dependente listado no mapa " +
		"sem cobertura de teste nem justificativa explícita na seção ## Impacto de Regressão."
}
