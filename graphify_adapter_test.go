package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/knowledge"
)

// ---------------------------------------------------------------------------
// Task 4: adaptador Graphify → JSON (graphify_adapter.go), usado como MC_KNOWLEDGE_GRAPH_BIN
// via `makercycle -graphify-adapter {{TARGET}}` (a saída nativa do Graphify é texto, sem --json).
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: GA-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G2, G4)
// ---------------------------------------------------------------------------

type kgExitErr struct{ code int }

func (e kgExitErr) Error() string { return fmt.Sprintf("exit status %d", e.code) }
func (e kgExitErr) ExitCode() int { return e.code }

// GA-E1: código 3 (nome ambíguo) e 4 (nenhum nó) do Graphify viram lista vazia, sem erro.
func TestRunGraphifyAdapterNoMatch(t *testing.T) {
	for _, code := range []int{3, 4} {
		run := func(context.Context, string, []string) ([]byte, error) {
			return nil, fmt.Errorf("wrap: %w", kgExitErr{code})
		}
		var out bytes.Buffer
		if err := knowledge.RunGraphifyAdapter(context.Background(), "Nada", func(string) string { return "" }, run, &out); err != nil {
			t.Errorf("código %d: erro inesperado %v", code, err)
		}
		if strings.TrimSpace(out.String()) != `{"documents":[]}` {
			t.Errorf("código %d: stdout = %q", code, out.String())
		}
	}
}
