package knowledge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Saída real de `graphify query` (texto), capturada num corpus de Markdown de teste.
const kgGraphifyQueryText = `Graph: graphify-out/graph.json (8 nodes) | Traversal: BFS depth=2 | Start: ['Telemetria'] | 4 nodes found

NODE Telemetria [src=docs/PROJECT_CONTEXT.md loc=L6 community=Contexto]
NODE Contexto [src=docs/PROJECT_CONTEXT.md loc=L1 community=Contexto]
NODE PROJECT_CONTEXT.md [src=docs/PROJECT_CONTEXT.md loc=L1 community=Contexto]
NODE Telemetria do grafo [src=./docs/references/prd.md loc=L6 community=PRD]
NODE Foo [src=graph.go loc=L10 community=Code]
NODE Telemetria [src=docs/PROJECT_CONTEXT.md loc=L6 community=Contexto]
EDGE Contexto --contains [EXTRACTED]--> Telemetria at=docs/PROJECT_CONTEXT.md:L6
`

// GA-H1: linhas NODE viram documentos .md com seções (nó de página e código ficam de fora).
func TestParseGraphifyQueryText(t *testing.T) {
	got := kgDocsString(parseGraphifyQueryText(kgGraphifyQueryText))
	want := "docs/PROJECT_CONTEXT.md[Telemetria|Contexto];docs/references/prd.md[Telemetria do grafo]"
	if got != want {
		t.Errorf("parseGraphifyQueryText = %s\nwant %s", got, want)
	}
	if docs := parseGraphifyQueryText("No nodes matched.\n"); len(docs) != 0 {
		t.Errorf("sem nós: %v", docs)
	}
}

// GA-H2: JSON canônico do adaptador, compatível com parseKnowledgeOutput (ida e volta).
func TestGraphifyAdapterJSONRoundTrip(t *testing.T) {
	empty, err := graphifyAdapterJSON(nil)
	if err != nil || strings.TrimSpace(string(empty)) != `{"documents":[]}` {
		t.Errorf("lista vazia = %s, %v; want {\"documents\":[]}", empty, err)
	}
	docs := parseGraphifyQueryText(kgGraphifyQueryText)
	raw, err := graphifyAdapterJSON(docs)
	if err != nil {
		t.Fatal(err)
	}
	res, err := parseKnowledgeOutput(raw, "docs")
	if err != nil {
		t.Fatalf("o orquestrador deve aceitar o JSON do adaptador: %v\n%s", err, raw)
	}
	if kgDocsString(res.Docs) != kgDocsString(docs) {
		t.Errorf("ida e volta: %s != %s", kgDocsString(res.Docs), kgDocsString(docs))
	}
}

// GA-H3/GA-H4: executa `graphify query <alvo>` (binário configurável por MC_GRAPHIFY_BIN) e imprime JSON.
func TestRunGraphifyAdapter(t *testing.T) {
	var gotBin string
	var gotArgs []string
	run := func(_ context.Context, bin string, args []string) ([]byte, error) {
		gotBin, gotArgs = bin, args
		return []byte(kgGraphifyQueryText), nil
	}
	var out bytes.Buffer
	if err := RunGraphifyAdapter(context.Background(), "Telemetria do grafo", func(string) string { return "" }, run, &out); err != nil {
		t.Fatalf("runGraphifyAdapter: %v", err)
	}
	if gotBin != "graphify" || strings.Join(gotArgs, "|") != "query|Telemetria do grafo" {
		t.Errorf("comando = %s %q; want graphify [query, Telemetria do grafo]", gotBin, gotArgs)
	}
	res, err := parseKnowledgeOutput(out.Bytes(), "docs")
	if err != nil || len(res.Docs) != 2 {
		t.Errorf("stdout deve ser o JSON canônico: %s (%v)", out.String(), err)
	}

	env := func(k string) string {
		if k == "MC_GRAPHIFY_BIN" {
			return " /opt/bin/graphify "
		}
		return ""
	}
	out.Reset()
	if err := RunGraphifyAdapter(context.Background(), "x", env, run, &out); err != nil || gotBin != "/opt/bin/graphify" {
		t.Errorf("MC_GRAPHIFY_BIN deve ser respeitado: %q, %v", gotBin, err)
	}
}

// GA-X1/GA-X2: alvo vazio ou iniciado por "-" é recusado (argument injection); outras falhas propagam erro.
func TestRunGraphifyAdapterErrors(t *testing.T) {
	called := false
	run := func(context.Context, string, []string) ([]byte, error) {
		called = true
		return nil, errors.New("graph.json ausente")
	}
	var out bytes.Buffer
	for _, target := range []string{"", "  ", "-rf", "--graph=/etc/passwd"} {
		if err := RunGraphifyAdapter(context.Background(), target, func(string) string { return "" }, run, &out); err == nil {
			t.Errorf("alvo %q deve ser recusado", target)
		}
	}
	if called {
		t.Error("alvo inválido não pode executar o Graphify")
	}
	if err := RunGraphifyAdapter(context.Background(), "Telemetria", func(string) string { return "" }, run, &out); err == nil ||
		!strings.Contains(err.Error(), "graph.json ausente") {
		t.Errorf("falha do Graphify deve propagar: %v", err)
	}
	if out.Len() != 0 {
		t.Errorf("nada deve ir para o stdout em caso de erro: %q", out.String())
	}
}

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
		if err := RunGraphifyAdapter(context.Background(), "Nada", func(string) string { return "" }, run, &out); err != nil {
			t.Errorf("código %d: erro inesperado %v", code, err)
		}
		if strings.TrimSpace(out.String()) != `{"documents":[]}` {
			t.Errorf("código %d: stdout = %q", code, out.String())
		}
	}
}
