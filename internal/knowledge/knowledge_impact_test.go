package knowledge

import (
	"context"
	"errors"
	"os"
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

// ---------------------------------------------------------------------------
// Task 6: geração do KNOWLEDGE_IMPACT.md antes da Etapa 1 (knowledge_impact.go) —
// ponte de falhas, carimbo por escopo, consultas por alvo, leitura dirigida e degradação graciosa.
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: KM-*)
// Referência: docs/references/prd-3-dual-graph-architecture.md (G1, G3, G4; critérios 3, 4 e 5)
// ---------------------------------------------------------------------------

type kgFakeGraph struct {
	out   map[string]string // alvo → stdout
	fail  map[string]error
	calls [][]string
}

func (g *kgFakeGraph) run(_ context.Context, bin string, args []string) ([]byte, error) {
	g.calls = append(g.calls, append([]string{bin}, args...))
	target := args[len(args)-1]
	if err := g.fail[target]; err != nil {
		return nil, err
	}
	if out, ok := g.out[target]; ok {
		return []byte(out), nil
	}
	return []byte(`{"documents":[]}`), nil
}

type kgDepsProbe struct {
	shell         []string
	writeFailures int
}

func kgKnowledgeDeps(g *kgFakeGraph, probe *kgDepsProbe) KnowledgeDeps {
	return KnowledgeDeps{
		LookPath: func(string) (string, error) { return "/usr/local/bin/kg", nil },
		Run:      g.run,
		Shell: func(cmd string) (string, error) {
			probe.shell = append(probe.shell, cmd)
			return "", nil
		},
		WriteFailures: func() (int, error) {
			probe.writeFailures++
			return 2, nil
		},
		Monitored: func() ([]string, error) { return KnowledgeMonitoredFiles("docs") },
		Now:       stepClock(),
	}
}

// kgKnowledgeProject monta docs/ e estado e grava um carimbo fresco (salvo se stale=true).
func kgKnowledgeProject(t *testing.T, stale bool) (string, string) {
	t.Helper()
	dir := testutil.ChdirTemp(t)
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "PROJECT_CONTEXT.md"), kgContextDoc)
	testutil.WriteTestFile(t, filepath.Join(dir, ".makercycle", "telemetry", "TELEMETRY.md"), "# Telemetria\n\n## KPIs\nTaxa de sucesso: 80%\n")
	testutil.WriteTestFile(t, filepath.Join(dir, ".makercycle", "state", "RECENT_FAILURES.md"),
		"# Falhas Recentes do MakerCycle\n\n## 2026-12-10 15:27 — x (RETRY_EXECUTION)\n\n- **Motivo:** Path Traversal no -ref.\n")
	files, err := KnowledgeMonitoredFiles("docs")
	if err != nil {
		t.Fatal(err)
	}
	stamp, err := ComputeKnowledgeStamp(files)
	if err != nil {
		t.Fatal(err)
	}
	if !stale {
		if err := WriteKnowledgeStamp(KnowledgeIndexStampPath, stamp); err != nil {
			t.Fatal(err)
		}
	}
	return dir, stamp
}

func kgEnabledConfig(indexCmd string) KnowledgeConfig {
	return KnowledgeConfig{Enabled: true, Bin: "kg", Args: DefaultKnowledgeArgs, IndexCmd: indexCmd, StampPath: KnowledgeIndexStampPath}
}

func kgHappyGraph() *kgFakeGraph {
	return &kgFakeGraph{out: map[string]string{
		"Telemetria": `{"documents":[{"path":"docs/PROJECT_CONTEXT.md","sections":["Telemetria"]},{"path":".makercycle/telemetry/TELEMETRY.md","sections":["KPIs"]}]}`,
		"Decisão de Arquitetura": `{"documents":[{"path":"docs/PROJECT_CONTEXT.md","sections":["Decisão de Arquitetura"]},` +
			`{"path":".makercycle/state/RECENT_FAILURES.md","sections":["2026-12-10 15:27 — x (RETRY_EXECUTION)"]},{"path":"../../etc/passwd.md"}]}`,
	}}
}

// KM-H1: fluxo completo com índice fresco: ponte de falhas, alvos (demanda + CodeGraph), consultas e trechos.
func TestGenerateKnowledgeImpactHappyPath(t *testing.T) {
	_, stamp := kgKnowledgeProject(t, false)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	task := "Revisar `Telemetria` e a `Decisão de Arquitetura` do projeto"
	out := GenerateKnowledgeImpact(context.Background(), kgEnabledConfig("graphify update ."), task, []string{"graph.go"}, "docs", kgKnowledgeDeps(g, probe))

	if out.Status != ImpactGenerated {
		t.Fatalf("status = %v; warnings = %q", out.Status, out.Warnings)
	}
	if probe.writeFailures != 1 || out.Failures != 2 {
		t.Errorf("a ponte RECENT_FAILURES.md roda uma vez antes da consulta: chamadas=%d falhas=%d", probe.writeFailures, out.Failures)
	}
	if len(probe.shell) != 0 || out.Reindexed {
		t.Errorf("índice fresco não reindexa: %q", probe.shell)
	}
	if got := strings.Join(out.Report.Targets, "|"); got != "Telemetria|Decisão de Arquitetura|graph.go" {
		t.Errorf("alvos = %s", got)
	}
	if len(g.calls) != 3 || g.calls[0][0] != "kg" {
		t.Errorf("uma consulta por alvo: %q", g.calls)
	}
	paths := map[string]bool{}
	for _, e := range out.Report.Excerpts {
		paths[e.Path] = true
	}
	for _, p := range []string{"docs/PROJECT_CONTEXT.md", ".makercycle/telemetry/TELEMETRY.md", ".makercycle/state/RECENT_FAILURES.md"} {
		if !paths[p] {
			t.Errorf("trecho de %s ausente: %+v", p, out.Report.Excerpts)
		}
	}
	if paths["../../etc/passwd.md"] {
		t.Error("caminho inseguro não pode ser lido")
	}
	if out.Report.Stamp != stamp || out.Report.Bin != "kg" || out.Report.GeneratedAt.IsZero() || out.Duration <= 0 {
		t.Errorf("metadados: stamp=%q bin=%q gerado=%v duração=%v", out.Report.Stamp, out.Report.Bin, out.Report.GeneratedAt, out.Duration)
	}
}

// KM-E1: desligado não executa nada (nem a ponte de falhas).
func TestGenerateKnowledgeImpactDisabledIsNoop(t *testing.T) {
	kgKnowledgeProject(t, false)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	cfg := kgEnabledConfig("")
	cfg.Enabled = false
	out := GenerateKnowledgeImpact(context.Background(), cfg, "`Telemetria`", nil, "docs", kgKnowledgeDeps(g, probe))
	if out.Status != ImpactSkipped || len(out.Warnings) != 0 || len(g.calls) != 0 || probe.writeFailures != 0 {
		t.Errorf("desligado deve ser no-op: %+v calls=%d ponte=%d", out, len(g.calls), probe.writeFailures)
	}
}

// KM-H2 (G3): carimbo diferente + MC_KNOWLEDGE_GRAPH_INDEX_CMD → reindexa uma vez e grava o carimbo novo,
// sem tocar no carimbo do CodeGraph.
func TestGenerateKnowledgeImpactReindexesAndStamps(t *testing.T) {
	_, stamp := kgKnowledgeProject(t, true)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	out := GenerateKnowledgeImpact(context.Background(), kgEnabledConfig("graphify update ."), "`Telemetria`", nil, "docs", kgKnowledgeDeps(g, probe))
	if strings.Join(probe.shell, "|") != "graphify update ." || !out.Reindexed {
		t.Errorf("reindexação esperada uma vez: %q reindexed=%v", probe.shell, out.Reindexed)
	}
	if got := ReadKnowledgeStamp(KnowledgeIndexStampPath); got != stamp {
		t.Errorf("carimbo gravado = %q; want %q", got, stamp)
	}
	if _, err := os.Stat(GraphIndexStampPath); !os.IsNotExist(err) {
		t.Error("o grafo de conhecimento não pode gravar o carimbo do CodeGraph (GRAPH_INDEX_HEAD)")
	}
	if out.Status != ImpactGenerated {
		t.Errorf("status = %v (%q)", out.Status, out.Warnings)
	}
}

// KM-E2: carimbo diferente sem comando de reindexação → aviso, mas segue consultando o índice existente.
func TestGenerateKnowledgeImpactStaleWithoutIndexCmdWarns(t *testing.T) {
	kgKnowledgeProject(t, true)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	out := GenerateKnowledgeImpact(context.Background(), kgEnabledConfig(""), "`Telemetria`", nil, "docs", kgKnowledgeDeps(g, probe))
	if out.Status != ImpactGenerated || !strings.Contains(strings.Join(out.Warnings, "\n"), "MC_KNOWLEDGE_GRAPH_INDEX_CMD") {
		t.Errorf("status=%v warnings=%q", out.Status, out.Warnings)
	}
	if ReadKnowledgeStamp(KnowledgeIndexStampPath) != "" {
		t.Error("sem reindexação, o carimbo não pode ser gravado")
	}
}

// KM-X1: falha na reindexação degrada com aviso (não aborta, ao contrário do CodeGraph) e não grava carimbo.
func TestGenerateKnowledgeImpactReindexFailureDegrades(t *testing.T) {
	kgKnowledgeProject(t, true)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	deps := kgKnowledgeDeps(g, probe)
	deps.Shell = func(string) (string, error) { return "", errors.New("graphify: comando não encontrado") }
	out := GenerateKnowledgeImpact(context.Background(), kgEnabledConfig("graphify update ."), "`Telemetria`", nil, "docs", deps)
	if out.Status != ImpactGenerated || out.Reindexed || !strings.Contains(strings.Join(out.Warnings, "\n"), "reindexar") {
		t.Errorf("status=%v reindexed=%v warnings=%q", out.Status, out.Reindexed, out.Warnings)
	}
	if ReadKnowledgeStamp(KnowledgeIndexStampPath) != "" {
		t.Error("reindexação falha não grava carimbo")
	}
}

// KM-X2 (critério 3): binário ausente/não configurado, consultas falhando e nenhum documento → [AVISO] e sem mapa.
func TestGenerateKnowledgeImpactDegradesGracefully(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*KnowledgeConfig, *KnowledgeDeps, *kgFakeGraph)
		want string
	}{
		{"sem binário", func(c *KnowledgeConfig, _ *KnowledgeDeps, _ *kgFakeGraph) { c.Bin = "" }, "MC_KNOWLEDGE_GRAPH_BIN"},
		{"fora do PATH", func(_ *KnowledgeConfig, d *KnowledgeDeps, _ *kgFakeGraph) {
			d.LookPath = func(string) (string, error) { return "", errors.New("not found") }
		}, "não encontrado"},
		{"consultas falham", func(_ *KnowledgeConfig, _ *KnowledgeDeps, g *kgFakeGraph) {
			g.fail = map[string]error{"Telemetria": errors.New("boom")}
		}, "nenhuma consulta"},
		{"saída não JSON", func(_ *KnowledgeConfig, _ *KnowledgeDeps, g *kgFakeGraph) {
			g.out["Telemetria"] = "NODE Telemetria [src=docs/PROJECT_CONTEXT.md]"
		}, "nenhuma consulta"},
		{"nenhum documento", func(_ *KnowledgeConfig, _ *KnowledgeDeps, g *kgFakeGraph) {
			g.out["Telemetria"] = `{"documents":[{"path":"graph.go"}]}`
		}, "nenhum documento"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kgKnowledgeProject(t, false)
			g, probe := kgHappyGraph(), &kgDepsProbe{}
			cfg, deps := kgEnabledConfig(""), kgKnowledgeDeps(g, probe)
			c.mut(&cfg, &deps, g)
			out := GenerateKnowledgeImpact(context.Background(), cfg, "`Telemetria`", nil, "docs", deps)
			joined := strings.Join(out.Warnings, "\n")
			if out.Status != ImpactSkipped || !strings.Contains(joined, c.want) || !strings.Contains(joined, "KNOWLEDGE_IMPACT.md") {
				t.Errorf("status=%v warnings=%q; want aviso com %q", out.Status, out.Warnings, c.want)
			}
		})
	}
}

// KM-E3: falha da ponte de falhas vira aviso e a consulta segue.
func TestGenerateKnowledgeImpactFailuresBridgeErrorWarns(t *testing.T) {
	kgKnowledgeProject(t, false)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	deps := kgKnowledgeDeps(g, probe)
	deps.WriteFailures = func() (int, error) { return 0, errors.New("disco cheio") }
	out := GenerateKnowledgeImpact(context.Background(), kgEnabledConfig(""), "`Telemetria`", nil, "docs", deps)
	if out.Status != ImpactGenerated || !strings.Contains(strings.Join(out.Warnings, "\n"), "RECENT_FAILURES.md") {
		t.Errorf("status=%v warnings=%q", out.Status, out.Warnings)
	}
}

// KM-X3 (critério 5): nenhum argumento derivado de alvo começa com "-" (argument injection).
func TestGenerateKnowledgeImpactNeverPassesDashTargets(t *testing.T) {
	kgKnowledgeProject(t, false)
	g, probe := kgHappyGraph(), &kgDepsProbe{}
	task := "Investigar `--output=/tmp/x` e `-rf` e `Telemetria`"
	GenerateKnowledgeImpact(context.Background(), kgEnabledConfig(""), task, []string{"-x", "--graph"}, "docs", kgKnowledgeDeps(g, probe))
	if len(g.calls) != 1 {
		t.Fatalf("só o alvo seguro é consultado: %q", g.calls)
	}
	for _, call := range g.calls {
		for _, a := range call[1:] {
			if strings.HasPrefix(a, "-") {
				t.Errorf("argumento %q vindo de alvo não pode começar com '-'", a)
			}
		}
	}
}
