package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/knowledge"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 5: leitura dirigida de seções, KNOWLEDGE_IMPACT.md e instruções ao PLANNER/CRITIC
// (knowledge_report.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KR-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G4, G5)
// ---------------------------------------------------------------------------

const kgContextDoc = "# Contexto\n\nIntro.\n\n## Decisão de Arquitetura ##\n\nUsar só stdlib.\n\n### Subdecisão\n\nSem deps.\n\n" +
	"```go\n## não é título\n```\n\n## Telemetria\n\nEventos S1G.\n"

// KR-H1/KR-E1: seção até o próximo título de nível igual ou superior (subseções e blocos de código incluídos).
func TestReadMarkdownSection(t *testing.T) {
	p := filepath.Join(t.TempDir(), "PROJECT_CONTEXT.md")
	testutil.WriteTestFile(t, p, kgContextDoc)

	text, truncated, err := knowledge.ReadMarkdownSection(p, "Decisão de Arquitetura", knowledge.KnowledgeSectionMaxBytes)
	if err != nil || truncated {
		t.Fatalf("readMarkdownSection = %v, %v", truncated, err)
	}
	if !strings.HasPrefix(text, "## Decisão de Arquitetura") || !strings.Contains(text, "### Subdecisão") ||
		!strings.Contains(text, "## não é título") || strings.Contains(text, "Eventos S1G") {
		t.Errorf("seção incorreta:\n%s", text)
	}
	if text, _, err := knowledge.ReadMarkdownSection(p, "telemetria", knowledge.KnowledgeSectionMaxBytes); err != nil || !strings.Contains(text, "Eventos S1G") {
		t.Errorf("título sem diferenciar maiúsculas: %q, %v", text, err)
	}
	if text, _, err := knowledge.ReadMarkdownSection(p, "", knowledge.KnowledgeSectionMaxBytes); err != nil || !strings.HasPrefix(text, "# Contexto") {
		t.Errorf("sem título, lê do início: %q, %v", text, err)
	}
	if _, _, err := knowledge.ReadMarkdownSection(p, "Inexistente", knowledge.KnowledgeSectionMaxBytes); !errors.Is(err, knowledge.ErrKnowledgeSectionNotFound) {
		t.Errorf("título ausente = %v; want errKnowledgeSectionNotFound", err)
	}
	if knowledge.KnowledgeSectionMaxBytes != 4*1024 || knowledge.KnowledgeTotalMaxBytes != 16*1024 {
		t.Errorf("limites: %d/%d; want 4096/16384", knowledge.KnowledgeSectionMaxBytes, knowledge.KnowledgeTotalMaxBytes)
	}
}

// KR-H2/KR-E3/KR-X2: coleta com deduplicação, avisos para trechos inválidos e teto total.
func TestCollectKnowledgeExcerpts(t *testing.T) {
	dir := testutil.ChdirTemp(t)
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "PROJECT_CONTEXT.md"), kgContextDoc)
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "references", "a.md"), "## A\n"+strings.Repeat("a", 70)+"\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "references", "b.md"), "## B\n"+strings.Repeat("b", 70)+"\n")
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "references", "c.md"), "## C\n"+strings.Repeat("c", 70)+"\n")

	docs := []knowledge.KnowledgeDoc{
		{Path: "docs/PROJECT_CONTEXT.md", Sections: []string{"Telemetria", "Telemetria", "Ausente"}},
		{Path: "../fora.md"},
	}
	ex, warns := knowledge.CollectKnowledgeExcerpts(docs, knowledge.KnowledgeSectionMaxBytes, knowledge.KnowledgeTotalMaxBytes)
	if len(ex) != 1 || ex[0].Path != "docs/PROJECT_CONTEXT.md" || ex[0].Section != "Telemetria" || !strings.Contains(ex[0].Text, "Eventos S1G") {
		t.Errorf("excerpts = %+v", ex)
	}
	joined := strings.Join(warns, "\n")
	if !strings.Contains(joined, "Ausente") || !strings.Contains(joined, "../fora.md") {
		t.Errorf("avisos devem citar seção ausente e caminho inseguro: %q", warns)
	}

	docs = []knowledge.KnowledgeDoc{
		{Path: "docs/references/a.md", Sections: []string{"A"}},
		{Path: "docs/references/b.md", Sections: []string{"B"}},
		{Path: "docs/references/c.md", Sections: []string{"C"}},
	}
	ex, warns = knowledge.CollectKnowledgeExcerpts(docs, 4096, 100)
	total := 0
	for _, e := range ex {
		total += len(e.Text)
	}
	if total > 100 || len(ex) != 2 || !ex[1].Truncated {
		t.Errorf("teto total de 100 bytes: total=%d excerpts=%+v", total, ex)
	}
	if !strings.Contains(strings.Join(warns, "\n"), "limite total") {
		t.Errorf("deve avisar que o limite total foi atingido: %q", warns)
	}
}
