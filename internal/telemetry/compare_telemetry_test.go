package telemetry

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Telemetria da comparação de alternativas (PRD 7, R7.3). Ver TEST_CASES.md: TC-*
// ---------------------------------------------------------------------------

func withCompareTag(t *testing.T, tag CompareTag) {
	t.Helper()
	old := Compare
	Compare = tag
	t.Cleanup(func() { Compare = old })
}

// TC-H1: as três colunas entram no fim; sem comparação ficam vazias e as linhas antigas são preservadas (critério 20).
func TestRunsCSVCompareColumns(t *testing.T) {
	testutil.ChdirTemp(t)
	testutil.WriteTestFile(t, runsCSVPath, legacyRunsLine+","+planColumnsLine+"\n1,2026-12-01T10:00:00Z,Go,d.md,3,1,1,1,2,APPROVED,nota,low,1,0,1\n")
	RecordRun("2", "Go", "e.md", 3, 1, core.TokenStats{Total: 3}, "APPROVED", "ok")
	withCompareTag(t, CompareTag{ID: "2026-12-28-cache", Alternative: "B", Role: "alt"})
	RecordRunPlan("3", "Go", "f.md", 3, 1, core.TokenStats{Total: 4}, "APPROVED", "ok", planning.Telemetry{Effort: planning.EffortLow})
	rows := testutil.ReadCSV(t, runsCSVPath)
	if len(rows) != 4 || strings.Join(rows[0][15:], ",") != "CompareID,Alternative,CompareRole" {
		t.Fatalf("linhas = %v", rows)
	}
	if rows[1][0] != "1" || rows[1][10] != "nota" || strings.Join(rows[1][15:], ",") != ",," || strings.Join(rows[2][15:], ",") != ",," {
		t.Errorf("linhas sem comparação = %v", rows[1:3])
	}
	if strings.Join(rows[3][15:], ",") != "2026-12-28-cache,B,alt" {
		t.Errorf("linha da alternativa = %v", rows[3])
	}
}

// TC-H2: o TELEMETRY.md ganha uma linha por comparação; a linha "compare" soma tokens, mas não conta como execução.
func TestTelemetryMarkdownComparisons(t *testing.T) {
	testutil.ChdirTemp(t)
	rec := func(id, alt, role, status, note string, tokens int) {
		withCompareTag(t, CompareTag{ID: "2026-12-28-cache", Alternative: alt, Role: role})
		RecordRun(id, "Go", "d.md", 3, 1, core.TokenStats{Input: tokens, Total: tokens}, status, note)
	}
	rec("1", "A", "alt", "APPROVED", "ok", 100)
	rec("2", "B", "alt", "APPROVED", "ok", 200)
	rec("3", "", "compare", "COMPARED", "vencedor=B; margem=9.0; modo=auto", 30)
	rec("4", "B", "final", "APPROVED", "ok", 70)
	md := testutil.ReadString(t, MDPath)
	i := strings.Index(md, "## Comparações")
	if i < 0 {
		t.Fatalf("sem a seção Comparações:\n%s", md)
	}
	found := false
	for _, l := range strings.Split(md[i:], "\n") {
		if strings.Contains(l, "2026-12-28-cache") {
			found = true
			for _, want := range []string{"A, B", "| B |", "9.0", "400", "auto"} {
				if !strings.Contains(l, want) {
					t.Errorf("linha da comparação sem %q: %s", want, l)
				}
			}
		}
	}
	if !found {
		t.Errorf("comparação ausente:\n%s", md[i:])
	}
	if !strings.Contains(md, "| Total de Execuções | 3 |") || !strings.Contains(md, "100.0%") || !strings.Contains(md, "| Total Acumulado de Tokens | 400 ") {
		t.Errorf("KPIs devem ignorar a linha compare na contagem e somar os tokens dela:\n%s", md)
	}
}

// TC-E1: sem comparações, o relatório não ganha seção vazia.
func TestTelemetryMarkdownWithoutComparisons(t *testing.T) {
	testutil.ChdirTemp(t)
	RecordRun("1", "Go", "d.md", 3, 1, core.TokenStats{Total: 1}, "APPROVED", "ok")
	if len(runsCSVHeader) != 18 {
		t.Errorf("runs.csv com %d colunas; want 18", len(runsCSVHeader))
	}
	if md := testutil.ReadString(t, MDPath); strings.Contains(md, "## Comparações") {
		t.Errorf("seção indevida:\n%s", md)
	}
}
