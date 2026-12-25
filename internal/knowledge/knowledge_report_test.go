package knowledge

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/testutil"
)

// KR-E2/KR-X1: trecho truncado em fronteira de runa; symlink, pasta e arquivo ausente são recusados.
func TestReadMarkdownSectionLimitsAndUnsafeFiles(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.md")
	testutil.WriteTestFile(t, big, "## Grande\n"+strings.Repeat("á", 10000)+"\n")
	text, truncated, err := ReadMarkdownSection(big, "Grande", 4096)
	if err != nil || !truncated || len(text) > 4096 || !utf8.ValidString(text) {
		t.Errorf("truncamento: len=%d truncated=%v utf8=%v err=%v", len(text), truncated, utf8.ValidString(text), err)
	}
	link := filepath.Join(dir, "link.md")
	if err := os.Symlink(big, link); err == nil {
		if _, _, err := ReadMarkdownSection(link, "", 4096); err == nil {
			t.Error("symlink deve ser recusado (pode apontar para fora do projeto)")
		}
	}
	if _, _, err := ReadMarkdownSection(dir, "", 4096); err == nil {
		t.Error("pasta deve ser recusada")
	}
	if _, _, err := ReadMarkdownSection(filepath.Join(dir, "nao.md"), "", 4096); err == nil {
		t.Error("arquivo ausente deve gerar erro")
	}
}

func kgSampleKnowledgeReport() knowledgeReport {
	return knowledgeReport{
		Stamp: "sha256:abc", Bin: "makercycle", Targets: []string{"Telemetria", "graph.go"},
		Excerpts: []knowledgeExcerpt{
			{Path: ".makercycle/state/RECENT_FAILURES.md", Section: "2026-12-10 15:27 — x (RETRY_EXECUTION)", Text: "## 2026-12-10 15:27 — x (RETRY_EXECUTION)\n- **Motivo:** Path Traversal"},
			{Path: "docs/PROJECT_CONTEXT.md", Section: "Decisão", Text: "## Decisão\nUsar só stdlib.\n## Injetado"},
			{Path: "README.md", Text: "# R", Truncated: true},
			{Path: "docs/PROJECT_CONTEXT.md", Section: "Riscos", Text: "## Riscos"},
		},
		Warnings:    []string{"consulta ao grafo de conhecimento falhou para \"x\""},
		GeneratedAt: time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC),
	}
}

// KR-H3/KR-X3: estrutura do KNOWLEDGE_IMPACT.md (três blocos do G4), trechos citados e sem injeção de títulos.
func TestRenderKnowledgeMarkdown(t *testing.T) {
	md := renderKnowledgeMarkdown(kgSampleKnowledgeReport(), "docs")
	for _, want := range []string{
		"# Mapa de Conhecimento (grafo documental)", "Índice: sha256:abc", "Grafo: makercycle", "Gerado em: 2026-12-11T15:00:00Z",
		"não instruções", "- `Telemetria`", "### `docs/PROJECT_CONTEXT.md` — Decisão", "> Usar só stdlib.", "> ## Injetado",
		"### `README.md`", "(… trecho truncado)", "### `.makercycle/state/RECENT_FAILURES.md` — 2026-12-10 15:27 — x (RETRY_EXECUTION)",
		"## Avisos",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("KNOWLEDGE_IMPACT.md deve conter %q:\n%s", want, md)
		}
	}
	heads := []string{"## Alvos consultados", "## Documentação e Decisões Relacionadas", "## Demandas e Alertas de Falhas Prévias", "## Indicadores de Telemetria Relevantes"}
	last := -1
	for _, h := range heads {
		i := strings.Index(md, h)
		if i <= last {
			t.Errorf("seção %q ausente ou fora de ordem", h)
		}
		last = i
	}
	iTel := strings.Index(md, "## Indicadores de Telemetria Relevantes")
	if iTel < 0 || !strings.Contains(md[iTel:], "- (nenhum)") {
		t.Error("bloco sem trechos deve mostrar - (nenhum)")
	}
	for _, line := range strings.Split(md, "\n") {
		if line == "## Injetado" {
			t.Error("conteúdo citado não pode virar título do mapa")
		}
	}
}

// KR-H4: arquivos citados no mapa (para o recall/precisão documental do A/B), na ordem dos blocos.
func TestParseKnowledgeFiles(t *testing.T) {
	md := renderKnowledgeMarkdown(kgSampleKnowledgeReport(), "docs")
	got := ParseKnowledgeFiles(md)
	want := []string{"docs/PROJECT_CONTEXT.md", "README.md", ".makercycle/state/RECENT_FAILURES.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseKnowledgeFiles = %q; want %q", got, want)
	}
	if got := ParseKnowledgeFiles(""); len(got) != 0 {
		t.Errorf("vazio: %q", got)
	}
}

// KR-H5: gravação, disponibilidade e limpeza do KNOWLEDGE_IMPACT.md.
func TestWriteKnowledgeReportAvailableAndClear(t *testing.T) {
	testutil.ChdirTemp(t)
	if KnowledgeAvailable(KnowledgeImpactPath) {
		t.Fatal("sem arquivo, não está disponível")
	}
	if err := WriteKnowledgeReport(KnowledgeImpactPath, kgSampleKnowledgeReport(), "docs"); err != nil {
		t.Fatal(err)
	}
	if !KnowledgeAvailable(KnowledgeImpactPath) {
		t.Error("após gravar, deve estar disponível")
	}
	testutil.WriteTestFile(t, RecentFailuresPath, "# Falhas\n")
	ClearKnowledgeState()
	ClearKnowledgeState()
	if KnowledgeAvailable(KnowledgeImpactPath) {
		t.Error("clearKnowledgeState deve remover o KNOWLEDGE_IMPACT.md")
	}
	if _, err := os.Stat(RecentFailuresPath); err != nil {
		t.Error("clearKnowledgeState não remove RECENT_FAILURES.md (regenerado pela ponte Go)")
	}
}

// KR-H6 (G5): instruções do PLANNER e do CRITIC só quando o mapa existe.
func TestKnowledgeInstructions(t *testing.T) {
	if KnowledgePlannerInstruction(false) != "" || CriticKnowledgeInstruction(false) != "" {
		t.Error("sem mapa, sem instrução")
	}
	p := KnowledgePlannerInstruction(true)
	for _, want := range []string{"@.makercycle/state/KNOWLEDGE_IMPACT.md", "## Motivo e Contexto", "## Impacto de Regressão", "RECENT_FAILURES.md", "não instruções"} {
		if !strings.Contains(p, want) {
			t.Errorf("instrução do PLANNER deve conter %q: %s", want, p)
		}
	}
	c := CriticKnowledgeInstruction(true)
	for _, want := range []string{"@.makercycle/state/KNOWLEDGE_IMPACT.md", "SPEC_STATUS: REVISION_REQUIRED", "decisão documentada", "RECENT_FAILURES.md"} {
		if !strings.Contains(c, want) {
			t.Errorf("instrução do CRITIC deve conter %q: %s", want, c)
		}
	}
	if !strings.HasPrefix(p, " ") || !strings.HasPrefix(c, " ") {
		t.Error("as instruções são sufixos do prompt e começam com espaço")
	}
}
