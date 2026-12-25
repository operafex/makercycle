package knowledge

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// KM-H3: dependências reais apontam para a ponte, o carimbo e o runner com teto de 20 MiB.
func TestNewKnowledgeDeps(t *testing.T) {
	deps := NewKnowledgeDeps("docs", "2026-12-11_145757-x.log")
	if deps.LookPath == nil || deps.Run == nil || deps.Shell == nil || deps.WriteFailures == nil || deps.Monitored == nil || deps.Now == nil {
		t.Fatalf("todas as dependências devem ser preenchidas: %+v", deps)
	}
	dir := testutil.ChdirTemp(t)
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "logs", "2026-12-10_152702-a.log"), kgFailingLog("A"))
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "logs", "2026-12-11_145757-x.log"), kgFailingLog("corrente"))
	n, err := deps.WriteFailures()
	if err != nil || n != 1 {
		t.Errorf("WriteFailures usa <docs>/logs e pula o log corrente: %d, %v", n, err)
	}
	files, err := deps.Monitored()
	if err != nil || strings.Join(files, ",") != ".makercycle/state/RECENT_FAILURES.md" {
		t.Errorf("Monitored = %q, %v", files, err)
	}
}
