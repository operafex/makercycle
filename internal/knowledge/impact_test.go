package knowledge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"
)

// IM-H3: argumentos do git status que ignoram .makercycle/, o diretório de docs e (PRD 3, G3/critério 4)
// os arquivos .md, que pertencem ao índice do Graphify e não ao do CodeGraph.
func TestGitDirtyArgs(t *testing.T) {
	want := []string{"status", "--porcelain", "--untracked-files=normal", "--", ".", ":(exclude).makercycle", ":(exclude)docs", ":(exclude)*.md"}
	if got := gitDirtyArgs("docs"); !reflect.DeepEqual(got, want) {
		t.Errorf("gitDirtyArgs = %q; want %q", got, want)
	}
}

// IM-H4: HEAD real e detecção de árvore suja num repositório git temporário.
func TestGitHeadAndDirtyInRealRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git indisponível")
	}
	dir := testutil.ChdirTemp(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	testutil.WriteTestFile(t, filepath.Join(dir, "a.go"), "package a\n")
	git("add", ".")
	git("commit", "-q", "-m", "init")

	head, err := GitHeadCommit()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(head) {
		t.Fatalf("gitHeadCommit = %q, %v", head, err)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, ".makercycle", "state", "PLAN.md"), "x")
	testutil.WriteTestFile(t, filepath.Join(dir, "docs", "demands", "d.md"), "x")
	if dirty, err := GitWorkspaceDirty("docs"); err != nil || dirty {
		t.Errorf(".makercycle/ e docs/ não sujam a árvore: dirty=%v err=%v", dirty, err)
	}
	testutil.WriteTestFile(t, filepath.Join(dir, "a.go"), "package a\n// mudou\n")
	if dirty, err := GitWorkspaceDirty("docs"); err != nil || !dirty {
		t.Errorf("código alterado suja a árvore: dirty=%v err=%v", dirty, err)
	}
}

// IM-E6: limpeza do estado do impacto no início de uma nova execução (ausência não é erro).
func TestClearImpactState(t *testing.T) {
	dir := t.TempDir()
	rp, tp := filepath.Join(dir, "IMPACT.md"), filepath.Join(dir, "IMPACT_TARGETS.md")
	testutil.WriteTestFile(t, rp, "velho")
	ClearImpactState(rp, tp)
	if _, err := os.Stat(rp); !os.IsNotExist(err) {
		t.Error("IMPACT.md de execução anterior deve ser removido")
	}
}

// IM-H11/IM-E7: instruções do PLANNER (L5) e do CRITIC (L6); vazias sem IMPACT.md.
func TestImpactInstructions(t *testing.T) {
	if ImpactPlannerInstruction(false) != "" || CriticImpactInstruction(false) != "" {
		t.Error("sem IMPACT.md as instruções devem ser vazias (prompts idênticos aos atuais)")
	}
	p := ImpactPlannerInstruction(true)
	for _, want := range []string{"@.makercycle/state/IMPACT.md", "Arquivos:", "## Impacto de Regressão", "dica estrutural"} {
		if !strings.Contains(p, want) {
			t.Errorf("instrução do PLANNER deve conter %q: %s", want, p)
		}
	}
	c := CriticImpactInstruction(true)
	for _, want := range []string{"@.makercycle/state/IMPACT.md", "SPEC_STATUS: REVISION_REQUIRED", "## Impacto de Regressão", "dependente"} {
		if !strings.Contains(c, want) {
			t.Errorf("instrução do CRITIC deve conter %q: %s", want, c)
		}
	}
	if !strings.HasPrefix(p, " ") || !strings.HasPrefix(c, " ") {
		t.Error("instruções são sufixos de prompt e começam com espaço")
	}
}

// ---------------------------------------------------------------------------
// Tasks 2 e 3: índice ligado ao HEAD, geração do IMPACT.md com degradação graciosa
// e injeção no PLANNER/CRITIC (impact.go)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: IM-*)
// Referência: docs/references/prd-2-makercycle-v2.1.md (L2, L3, L4, L5, L6)
// ---------------------------------------------------------------------------

const testHead = "0123456789abcdef0123456789abcdef01234567"

// stepClock devolve instantes crescentes de 1s a cada chamada (duração determinística).
func stepClock() func() time.Time {
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	n := 0
	return func() time.Time {
		n++
		return t0.Add(time.Duration(n-1) * time.Second)
	}
}

type fakeGraph struct {
	calls   [][]string
	outputs map[string]string // alvo -> JSON
	fail    map[string]bool   // alvo -> erro de execução
	version string
}

func (f *fakeGraph) run(_ context.Context, bin string, args []string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{bin}, args...))
	if len(args) == 1 && args[0] == "--version" {
		if f.version == "" {
			return nil, errors.New("sem versão")
		}
		return []byte(f.version + "\nbuild extra\n"), nil
	}
	target := args[len(args)-1]
	if f.fail[target] {
		return nil, errors.New("exit status 2")
	}
	out, ok := f.outputs[target]
	if !ok {
		return []byte(`{}`), nil
	}
	return []byte(out), nil
}

// baseImpactDeps monta dependências felizes: binário no PATH, HEAD conhecido, árvore limpa.
func baseImpactDeps(g *fakeGraph, existing ...string) ImpactDeps {
	files := map[string]bool{}
	for _, f := range existing {
		files[f] = true
	}
	return ImpactDeps{
		LookPath:   func(string) (string, error) { return "/usr/local/bin/codegraph", nil },
		Run:        g.run,
		Shell:      func(string) (string, error) { return "", nil },
		GitHead:    func() (string, error) { return testHead, nil },
		GitDirty:   func() (bool, error) { return false, nil },
		FileExists: func(p string) bool { return files[p] },
		Now:        stepClock(),
	}
}

func freshGraphConfig(t *testing.T) GraphConfig {
	t.Helper()
	stamp := filepath.Join(t.TempDir(), "GRAPH_INDEX_HEAD")
	if err := os.WriteFile(stamp, []byte(testHead+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return GraphConfig{Enabled: true, Bin: "codegraph", Args: DefaultGraphArgs, StampPath: stamp}
}

// IM-H1: índice fresco = carimbo igual ao HEAD e árvore limpa.
func TestCheckGraphIndex(t *testing.T) {
	if !CheckGraphIndex(testHead+"\n", testHead, false) {
		t.Error("carimbo == HEAD e árvore limpa deve ser fresco")
	}
	if CheckGraphIndex(testHead, testHead, true) {
		t.Error("árvore suja não é sincronizada")
	}
	if CheckGraphIndex("deadbeef", testHead, false) {
		t.Error("carimbo diferente do HEAD é obsoleto")
	}
	if CheckGraphIndex("", "", false) {
		t.Error("HEAD vazio nunca é fresco")
	}
}

// IM-H2/IM-E1: carimbo do índice: leitura tolerante e gravação com o HEAD.
func TestGraphIndexStampRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state", "GRAPH_INDEX_HEAD")
	if got := ReadGraphIndexStamp(p); got != "" {
		t.Errorf("carimbo ausente deve ser vazio: %q", got)
	}
	if err := WriteGraphIndexStamp(p, testHead); err != nil {
		t.Fatalf("writeGraphIndexStamp: %v", err)
	}
	if got := ReadGraphIndexStamp(p); got != testHead {
		t.Errorf("readGraphIndexStamp = %q; want %q", got, testHead)
	}
}

// IM-H5: fluxo completo: índice fresco, alvos determinísticos, consulta por alvo e relatório.
func TestGenerateImpactHappyPath(t *testing.T) {
	g := &fakeGraph{
		version: "codegraph 1.4.0",
		outputs: map[string]string{
			"app/models/issue.rb": `{"callers": ["app/controllers/issues_controller.rb"], "dependents": ["app/models/journal.rb"], "tests": ["test/unit/issue_test.rb"]}`,
			"Issue#visible?":      `{"callers": [{"file": "app/models/query.rb"}], "dependents": ["app/models/journal.rb"]}`,
		},
	}
	cfg := freshGraphConfig(t)
	deps := baseImpactDeps(g, "app/models/issue.rb")
	out, err := GenerateImpact(context.Background(), cfg, "Corrigir `Issue#visible?` em app/models/issue.rb", deps)
	if err != nil {
		t.Fatalf("generateImpact: %v", err)
	}
	if out.Status != ImpactGenerated {
		t.Fatalf("Status = %v; want impactGenerated (avisos: %v)", out.Status, out.Warnings)
	}
	r := out.Report
	if r.Head != testHead || r.GraphBin != "codegraph" || r.GraphVersion != "codegraph 1.4.0" {
		t.Errorf("metadados: head=%q bin=%q version=%q", r.Head, r.GraphBin, r.GraphVersion)
	}
	if want := []string{"Issue#visible?", "app/models/issue.rb"}; !reflect.DeepEqual(r.Targets, want) {
		t.Errorf("Targets = %q; want %q", r.Targets, want)
	}
	if want := []string{"app/models/issue.rb"}; !reflect.DeepEqual(r.Candidates, want) {
		t.Errorf("Candidates = %q; want %q", r.Candidates, want)
	}
	if want := []string{"app/controllers/issues_controller.rb", "app/models/query.rb"}; !reflect.DeepEqual(r.Callers, want) {
		t.Errorf("Callers = %q; want %q", r.Callers, want)
	}
	if want := []string{"app/models/journal.rb"}; !reflect.DeepEqual(r.Dependents, want) {
		t.Errorf("Dependents = %q; want %q", r.Dependents, want)
	}
	if want := []string{"test/unit/issue_test.rb"}; !reflect.DeepEqual(r.Tests, want) {
		t.Errorf("Tests = %q; want %q", r.Tests, want)
	}
	if out.Duration <= 0 {
		t.Errorf("Duration deve ser medida com deps.Now: %v", out.Duration)
	}
	if out.Reindexed {
		t.Error("índice fresco não deve reindexar")
	}
	wantCall := []string{"codegraph", "impact", "--json", "Issue#visible?"}
	if len(g.calls) == 0 || !reflect.DeepEqual(g.calls[0], wantCall) {
		t.Errorf("1ª chamada = %q; want %q", g.calls, wantCall)
	}
}

// IM-H6: -graph desligado não toca em nada (fluxo idêntico ao atual).
func TestGenerateImpactDisabledIsNoop(t *testing.T) {
	g := &fakeGraph{}
	deps := baseImpactDeps(g)
	deps.LookPath = func(string) (string, error) { t.Fatal("LookPath não deve ser chamado"); return "", nil }
	out, err := GenerateImpact(context.Background(), GraphConfig{Enabled: false, Bin: "codegraph"}, "x", deps)
	if err != nil || out.Status != ImpactSkipped || len(out.Warnings) != 0 || len(g.calls) != 0 {
		t.Errorf("desligado: out=%+v err=%v calls=%v", out, err, g.calls)
	}
}

// IM-E2: degradação graciosa: binário não configurado, fora do PATH ou sem repositório git.
func TestGenerateImpactDegradesGracefully(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*GraphConfig, *ImpactDeps)
		want   string
	}{
		{"sem MC_GRAPH_BIN", func(c *GraphConfig, _ *ImpactDeps) { c.Bin = "" }, "MC_GRAPH_BIN"},
		{"fora do PATH", func(_ *GraphConfig, d *ImpactDeps) {
			d.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
		}, "PATH"},
		{"sem HEAD", func(_ *GraphConfig, d *ImpactDeps) {
			d.GitHead = func() (string, error) { return "", errors.New("not a git repository") }
		}, "HEAD"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := &fakeGraph{}
			cfg := freshGraphConfig(t)
			deps := baseImpactDeps(g, "a.go", "b.go")
			c.mutate(&cfg, &deps)
			out, err := GenerateImpact(context.Background(), cfg, "mexer em a.go e b.go", deps)
			if err != nil {
				t.Fatalf("degradação não pode abortar: %v", err)
			}
			if out.Status != ImpactSkipped {
				t.Errorf("Status = %v; want impactSkipped", out.Status)
			}
			joined := strings.Join(out.Warnings, "\n")
			if !strings.Contains(joined, c.want) || !strings.Contains(joined, "IMPACT.md") {
				t.Errorf("aviso deve citar %q e IMPACT.md: %q", c.want, joined)
			}
		})
	}
}

// IM-E3: falha em parte dos alvos vira aviso; falha em todos degrada sem IMPACT.md.
func TestGenerateImpactQueryFailures(t *testing.T) {
	cfg := freshGraphConfig(t)
	g := &fakeGraph{fail: map[string]bool{"a.go": true}, outputs: map[string]string{"b.go": `{"dependents": ["c.go"]}`}}
	out, err := GenerateImpact(context.Background(), cfg, "a.go b.go", baseImpactDeps(g, "a.go", "b.go"))
	if err != nil || out.Status != ImpactGenerated {
		t.Fatalf("falha parcial: status=%v err=%v", out.Status, err)
	}
	if !strings.Contains(strings.Join(out.Report.Warnings, "\n"), "a.go") {
		t.Errorf("aviso do alvo que falhou deve constar no relatório: %q", out.Report.Warnings)
	}
	if !reflect.DeepEqual(out.Report.Dependents, []string{"c.go"}) {
		t.Errorf("Dependents = %q", out.Report.Dependents)
	}

	g2 := &fakeGraph{fail: map[string]bool{"a.go": true}, outputs: map[string]string{"b.go": "não é json"}}
	out2, err := GenerateImpact(context.Background(), cfg, "a.go b.go", baseImpactDeps(g2, "a.go", "b.go"))
	if err != nil || out2.Status != ImpactSkipped || len(out2.Warnings) == 0 {
		t.Errorf("falha total deve degradar com aviso: status=%v warnings=%v err=%v", out2.Status, out2.Warnings, err)
	}
}

// IM-X1: índice obsoleto sem MC_GRAPH_INDEX_CMD aborta com instrução clara.
func TestGenerateImpactStaleIndexWithoutReindexAborts(t *testing.T) {
	cfg := freshGraphConfig(t)
	if err := os.WriteFile(cfg.StampPath, []byte("deadbeef\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &fakeGraph{}
	_, err := GenerateImpact(context.Background(), cfg, "a.go b.go", baseImpactDeps(g, "a.go", "b.go"))
	if !errors.Is(err, ErrGraphIndexStale) {
		t.Fatalf("err = %v; want errGraphIndexStale", err)
	}
	for _, want := range []string{"MC_GRAPH_INDEX_CMD", testHead, cfg.StampPath} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("erro deve citar %q: %v", want, err)
		}
	}
	if len(g.calls) != 0 {
		t.Errorf("não pode consultar um índice obsoleto: %v", g.calls)
	}
}

// IM-H7: índice obsoleto (ou árvore suja) com MC_GRAPH_INDEX_CMD reindexa e grava o carimbo.
func TestGenerateImpactReindexesAndStamps(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stamp string
		dirty bool
	}{{"carimbo antigo", "deadbeef", false}, {"árvore suja", testHead, true}, {"sem carimbo", "", false}} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := freshGraphConfig(t)
			cfg.IndexCmd = "codegraph index ."
			if tc.stamp == "" {
				_ = os.Remove(cfg.StampPath)
			} else if err := os.WriteFile(cfg.StampPath, []byte(tc.stamp), 0o644); err != nil {
				t.Fatal(err)
			}
			g := &fakeGraph{}
			deps := baseImpactDeps(g, "a.go", "b.go")
			deps.GitDirty = func() (bool, error) { return tc.dirty, nil }
			var ran []string
			deps.Shell = func(c string) (string, error) { ran = append(ran, c); return "ok", nil }
			out, err := GenerateImpact(context.Background(), cfg, "a.go b.go", deps)
			if err != nil {
				t.Fatalf("generateImpact: %v", err)
			}
			if !reflect.DeepEqual(ran, []string{"codegraph index ."}) || !out.Reindexed {
				t.Errorf("reindexação: ran=%q reindexed=%v", ran, out.Reindexed)
			}
			if got := ReadGraphIndexStamp(cfg.StampPath); got != testHead {
				t.Errorf("carimbo = %q; want HEAD", got)
			}
		})
	}
}

// IM-X2: falha do MC_GRAPH_INDEX_CMD aborta citando o comando.
func TestGenerateImpactReindexFailureAborts(t *testing.T) {
	cfg := freshGraphConfig(t)
	cfg.IndexCmd = "codegraph index ."
	_ = os.Remove(cfg.StampPath)
	deps := baseImpactDeps(&fakeGraph{}, "a.go", "b.go")
	deps.Shell = func(string) (string, error) { return "boom", errors.New("exit status 1") }
	_, err := GenerateImpact(context.Background(), cfg, "a.go b.go", deps)
	if !errors.Is(err, ErrGraphReindexFailed) || !strings.Contains(err.Error(), "codegraph index .") {
		t.Fatalf("err = %v; want errGraphReindexFailed citando o comando", err)
	}
}

// IM-E4: árvore com git status indisponível é tratada como suja (conservador).
func TestGenerateImpactDirtyErrorIsConservative(t *testing.T) {
	cfg := freshGraphConfig(t)
	deps := baseImpactDeps(&fakeGraph{}, "a.go", "b.go")
	deps.GitDirty = func() (bool, error) { return false, errors.New("git status falhou") }
	if _, err := GenerateImpact(context.Background(), cfg, "a.go b.go", deps); !errors.Is(err, ErrGraphIndexStale) {
		t.Errorf("sem MC_GRAPH_INDEX_CMD e status desconhecido deve abortar: %v", err)
	}
}

// IM-H8/IM-E5: menos de 2 alvos determinísticos aciona o passo inicial do PLANNER; erros viram aviso.
func TestGenerateImpactUsesPlannerTargetStep(t *testing.T) {
	cfg := freshGraphConfig(t)
	g := &fakeGraph{}
	deps := baseImpactDeps(g, "a.go")
	called := 0
	deps.ExtractTargets = func(task string) ([]string, error) {
		called++
		return []string{"a.go", "Billing::Invoice", "c.rb"}, nil
	}
	out, err := GenerateImpact(context.Background(), cfg, "ajustar a.go", deps)
	if err != nil || out.Status != ImpactGenerated {
		t.Fatalf("status=%v err=%v", out.Status, err)
	}
	if called != 1 {
		t.Errorf("ExtractTargets chamado %d vezes; want 1", called)
	}
	if want := []string{"a.go", "Billing::Invoice", "c.rb"}; !reflect.DeepEqual(out.Report.Targets, want) {
		t.Errorf("Targets = %q; want %q (determinísticos primeiro, sem duplicatas)", out.Report.Targets, want)
	}

	deps2 := baseImpactDeps(&fakeGraph{}, "a.go", "b.go")
	deps2.ExtractTargets = func(string) ([]string, error) {
		t.Fatal("com 2+ alvos determinísticos o passo LLM não roda")
		return nil, nil
	}
	if _, err := GenerateImpact(context.Background(), cfg, "a.go b.go", deps2); err != nil {
		t.Fatal(err)
	}

	deps3 := baseImpactDeps(&fakeGraph{})
	deps3.ExtractTargets = func(string) ([]string, error) { return nil, errors.New("cota") }
	out3, err := GenerateImpact(context.Background(), cfg, "melhorar a listagem", deps3)
	if err != nil || out3.Status != ImpactSkipped {
		t.Fatalf("sem alvos deve degradar: status=%v err=%v", out3.Status, err)
	}
	joined := strings.Join(out3.Warnings, "\n")
	if !strings.Contains(joined, "alvos") || !strings.Contains(joined, "nenhum alvo") {
		t.Errorf("avisos devem citar a falha do passo de alvos e a ausência de alvos: %q", joined)
	}
}

// IM-H9: o Markdown traz HEAD, alvos, seções, avisos e o aviso padrão sobre linguagens dinâmicas.
func TestRenderImpactMarkdown(t *testing.T) {
	r := ImpactReport{
		Head: testHead, GraphBin: "codegraph", GraphVersion: "codegraph 1.4.0",
		Targets:     []string{"Issue#visible?", "app/models/issue.rb"},
		Candidates:  []string{"app/models/issue.rb"},
		Callers:     []string{"app/controllers/issues_controller.rb"},
		Dependents:  []string{"app/models/journal.rb"},
		Warnings:    []string{"alvo x falhou"},
		GeneratedAt: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
	}
	md := RenderImpactMarkdown(r)
	for _, want := range []string{
		"# Mapa de Impacto (grafo de código)", "HEAD: " + testHead, "Grafo: codegraph (codegraph 1.4.0)",
		"Gerado em: 2026-12-10T12:00:00Z",
		"## Alvos consultados", "- `Issue#visible?`", "## Arquivos candidatos", "- `app/models/issue.rb`",
		"## Chamadores", "- `app/controllers/issues_controller.rb`", "## Dependentes", "- `app/models/journal.rb`",
		"## Testes relacionados", "- (nenhum)", "## Avisos", "- alvo x falhou",
		"## Limites da análise estática", ImpactStaticAnalysisDisclaimer,
	} {
		if !strings.Contains(md, want) {
			t.Errorf("IMPACT.md deve conter %q:\n%s", want, md)
		}
	}
	order := []string{"## Alvos consultados", "## Arquivos candidatos", "## Chamadores", "## Dependentes", "## Testes relacionados", "## Avisos", "## Limites da análise estática"}
	for i := 1; i < len(order); i++ {
		if strings.Index(md, order[i-1]) > strings.Index(md, order[i]) {
			t.Errorf("seção %q deve vir antes de %q", order[i-1], order[i])
		}
	}
	for _, word := range []string{"dica estrutural", "reflexão", "metaprogramação", "injeção de dependência", "templates"} {
		if !strings.Contains(ImpactStaticAnalysisDisclaimer, word) {
			t.Errorf("aviso padrão deve citar %q", word)
		}
	}
	noWarn := RenderImpactMarkdown(ImpactReport{Head: testHead, GraphBin: "codegraph"})
	if strings.Contains(noWarn, "## Avisos") || !strings.Contains(noWarn, "Grafo: codegraph\n") {
		t.Errorf("sem avisos/versão:\n%s", noWarn)
	}
}

// IM-H10: arquivos do IMPACT.md (para recall/precisão) e gravação atômica.
func TestParseImpactFilesAndWrite(t *testing.T) {
	r := ImpactReport{
		Head: testHead, GraphBin: "codegraph",
		Targets:    []string{"Issue#visible?"},
		Candidates: []string{"app/models/issue.rb"},
		Callers:    []string{"app/controllers/issues_controller.rb", "app/models/issue.rb"},
		Tests:      []string{"test/unit/issue_test.rb"},
	}
	p := filepath.Join(t.TempDir(), "state", "IMPACT.md")
	if err := WriteImpactReport(p, r); err != nil {
		t.Fatalf("writeImpactReport: %v", err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := ParseImpactFiles(string(b))
	want := []string{"app/models/issue.rb", "app/controllers/issues_controller.rb", "test/unit/issue_test.rb"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseImpactFiles = %q; want %q (sem alvos-símbolo, sem duplicatas)", got, want)
	}
	if !ImpactAvailable(p) {
		t.Error("impactAvailable deve ser true para IMPACT.md gravado")
	}
	if ImpactAvailable(filepath.Join(t.TempDir(), "nada.md")) {
		t.Error("impactAvailable deve ser false sem arquivo")
	}
}
