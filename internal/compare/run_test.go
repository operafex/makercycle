package compare

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Orquestração com terminal simulado (R1.4, R1.5, R3.5, R5, R6, R7.1). O ciclo é um dublê que grava os artefatos
// no worktree real; o ciclo de verdade é coberto em test/e2e/compare_*_test.go. Ver TEST_CASES.md: OR-*
// ---------------------------------------------------------------------------

type rig struct {
	t        *testing.T
	repo     string
	out      bytes.Buffer
	deps     Deps
	cycles   []CycleRequest
	prompts  []string
	exit     map[string]int // rótulo → código do ciclo ("final" para o ciclo final)
	weights  string
	compare  string
	afterRun func(CycleRequest)
}

const rigCompare = "manutenibilidade | A | 3 | PLAN.md: \"a\"\nrisco | A | 3 | PLAN.md: \"a\"\nmanutenibilidade | B | 5 | PLAN.md: \"b\"\nrisco | B | 5 | PLAN.md: \"b\"\n" +
	"manutenibilidade | C | 1 | PLAN.md: \"c\"\nrisco | C | 1 | PLAN.md: \"c\"\nMOTIVO: B é mais simples.\nVEREDITO: vencedor B\n"

func newRig(t *testing.T, interactive bool, stdin string) *rig {
	t.Helper()
	repo := cycletest.NewRepo(t)
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	if err := os.Remove(filepath.Join(repo, ".makercycle/state/RESUME.env")); err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, repo: repo, exit: map[string]int{}, compare: rigCompare}
	id := 0
	r.deps = Deps{
		MainDir: repo, DocsDir: "docs", Home: t.TempDir(), Interactive: interactive,
		In: bufio.NewReader(strings.NewReader(stdin)), Out: &r.out, Err: &r.out, Now: time.Now,
		Getenv: testutil.FakeGetenv(nil), Environ: func() []string { return []string{"PATH=/usr/bin:/bin"} },
		NewRunID: func() string { id++; return fmt.Sprint(1000 + id) }, // só dígitos, como telemetry.NewRunID
		AgentsFS: fstest.MapFS{"agents/06_COMPARATOR.md": {Data: []byte("# contrato\n")}},
		Stack:    core.StackConfig{Name: "Go", TestCmd: "true"},
		RunCycle: func(_ context.Context, req CycleRequest) (int, error) {
			r.cycles = append(r.cycles, req)
			key := req.Child.Alternative
			if req.Child.Role == RoleFinal {
				key = "final"
			}
			testutil.WriteFiles(t, req.Dir, map[string]string{".makercycle/state/PLAN.md": "plano de " + key + "\n", ".makercycle/state/DECISION.md": "DECISION: x\n",
				".makercycle/state/VERIFY_REPORT.md": "ALL_CHECKS_PASSED: true\n", ".makercycle/state/SECURITY_REPORT.md": "SEC_STATUS: PASS\n"})
			if req.Child.Role == RoleAlt {
				testutil.WriteFiles(t, req.Dir, map[string]string{"entrega.txt": key + "\n"})
			}
			if r.afterRun != nil {
				r.afterRun(req)
			}
			return r.exit[key], nil
		},
		RunComparator: func(p string) Reply {
			r.prompts = append(r.prompts, p)
			if strings.Contains(p, "MODO: pesos") {
				testutil.WriteTestFile(t, filepath.Join(repo, WeightsPath), r.weights)
			} else {
				testutil.WriteTestFile(t, filepath.Join(repo, ComparisonPath), r.compare)
			}
			return Reply{}
		},
	}
	return r
}

func (r *rig) input(mut func(*Input)) Input {
	in := Input{Task: "criar cache", StartStage: 1, MaxAttempts: 3, Flags: Flags{Alts: core.StringList{"A: Redis", "B: LRU em memória", "C: SQLite"}}}
	if mut != nil {
		mut(&in)
	}
	return in
}

func (r *rig) start(mut func(*Input)) Outcome {
	r.t.Helper()
	o, err := Start(context.Background(), r.input(mut), r.deps)
	if err != nil {
		r.t.Fatalf("Start: %v\n%s", err, r.out.String())
	}
	return o
}

func (r *rig) ran() string {
	var s []string
	for _, c := range r.cycles {
		if c.Child.Role == RoleFinal {
			s = append(s, "final:"+c.Child.Alternative)
		} else {
			s = append(s, c.Child.Alternative)
		}
	}
	return strings.Join(s, ",")
}

func (r *rig) state() State {
	r.t.Helper()
	st, err := LoadState(filepath.Join(r.repo, StatePath))
	if err != nil {
		r.t.Fatalf("COMPARE.json: %v\n%s", err, r.out.String())
	}
	return st
}

// alt devolve o estado de uma alternativa ou falha o teste.
func (r *rig) alt(label string) AltState {
	r.t.Helper()
	for _, a := range r.state().Alternatives {
		if a.Label == label {
			return a
		}
	}
	r.t.Fatalf("alternativa %s ausente do COMPARE.json\n%s", label, r.out.String())
	return AltState{}
}

// setIn troca a entrada do terminal entre duas chamadas.
func (r *rig) setIn(s string) { r.deps.In = bufio.NewReader(strings.NewReader(s)) }

func only(alts ...string) func(*Input) {
	return func(in *Input) { in.Flags.Alts = alts }
}

// OR-H1: automático confirma o custo, roda A, B e C e implementa a vencedora (critérios 3, 4 e 14).
func TestStartAutomaticRunsWinner(t *testing.T) {
	r := newRig(t, true, "s\n")
	r.deps.RunCycle = func(f func(context.Context, CycleRequest) (int, error)) func(context.Context, CycleRequest) (int, error) {
		return func(ctx context.Context, req CycleRequest) (int, error) {
			if req.Child.Role == RoleAlt {
				if cycletest.SameDir(t, req.Dir, r.repo) || cycletest.WorktreeCount(t, r.repo) != 2 {
					t.Errorf("%s deveria rodar num worktree próprio, um de cada vez", req.Child.Alternative)
				}
			} else if !cycletest.SameDir(t, req.Dir, r.repo) {
				t.Errorf("o ciclo final roda no workspace principal, não em %s", req.Dir)
			}
			return f(ctx, req)
		}
	}(r.deps.RunCycle)
	o := r.start(nil)
	if !o.Handled || o.Code != 0 || r.ran() != "A,B,C,final:B" {
		t.Fatalf("resultado = %+v, ciclos %s\n%s", o, r.ran(), r.out.String())
	}
	st := r.state()
	if st.Status != StatusDone || st.Winner != "B" || st.DecisionBy != "auto" || st.Mode != "auto" || st.BaseCommit == "" || len(st.FinalRunIDs) != 1 {
		t.Errorf("estado = %+v", st)
	}
	if cycletest.WorktreeCount(t, r.repo) != 1 {
		t.Error("worktrees não removidos")
	}
	if _, err := os.Stat(filepath.Join(r.repo, "entrega.txt")); err == nil {
		t.Error("nenhuma entrega de alternativa pode ser aplicada na main")
	}
	last := r.cycles[3]
	args := strings.Join(last.Args, " ")
	if !containsAll(args, st.Dir+"/RESUMO.md", st.Dir+"/B/PLAN.md", "-demand") {
		t.Errorf("argumentos do ciclo final = %s", args)
	}
	final := testutil.ReadString(t, filepath.Join(r.repo, st.FinalDemand))
	if !containsAll(final, "# Demanda: Implementar a alternativa B", "LRU em memória", "COMPARE_ID: "+st.CompareID) {
		t.Errorf("demanda final:\n%s", final)
	}
	for _, f := range []string{"RESUMO.md", "MATRIZ.md", "MATRIZ.csv", "RELATORIO.md", "COMPARE.json", "A/PLAN.md", "B/alt.patch", "C/DECISION.md", "A/testes-finais.log"} {
		if _, err := os.Stat(filepath.Join(r.repo, st.Dir, f)); err != nil {
			t.Errorf("%s ausente: %v", f, err)
		}
	}
	if p := testutil.ReadString(t, filepath.Join(r.repo, st.Dir, "B/alt.patch")); !strings.Contains(p, "entrega.txt") {
		t.Errorf("alt.patch:\n%s", p)
	}
}

// OR-E1: o patch e as métricas vêm da entrega, não do que os testes finais e as simulações criaram depois.
func TestPatchIsTakenBeforeFinalChecks(t *testing.T) {
	r := newRig(t, false, "")
	r.deps.Stack.TestCmd = "echo lixo > gerado-pelo-teste.txt"
	r.start(func(in *Input) {
		in.Flags.CompareOnly = true
		in.Flags.Sims = core.StringList{"s: echo lixo > gerado-pela-sim.txt"}
	})
	st := r.state()
	if p := testutil.ReadString(t, filepath.Join(r.repo, st.Dir, "A/alt.patch")); strings.Contains(p, "gerado-") || !strings.Contains(p, "entrega.txt") {
		t.Errorf("alt.patch:\n%s", p)
	}
	if a := r.alt("A"); a.Metrics.FilesChanged != 1 || len(a.Simulations) != 1 {
		t.Errorf("métricas = %+v", a)
	}
}

// OR-E9: os artefatos têm nome fixo: os logs do ciclo (dois, se houve retomada) viram ciclo.log, sem chaves, também na reprovada.
func TestAlternativeArtifactNames(t *testing.T) {
	r := newRig(t, false, "")
	r.deps.Getenv = testutil.FakeGetenv(map[string]string{"OPENAI_API_KEY": "sk-sentinela"})
	r.exit["B"] = 3
	r.afterRun = func(req CycleRequest) {
		testutil.WriteFiles(t, req.Dir, map[string]string{
			"docs/logs/2026-12-28_110000-cache.log": "segunda parte\n",
			"docs/logs/2026-12-28_100000-cache.log": "primeira parte sk-sentinela\n",
		})
	}
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	dir := filepath.Join(r.repo, r.state().Dir)
	for _, label := range []string{"A", "B"} {
		c := testutil.ReadString(t, filepath.Join(dir, label, "ciclo.log"))
		first, second := strings.Index(c, "primeira parte"), strings.Index(c, "segunda parte")
		if first < 0 || second < first || strings.Contains(c, "sk-sentinela") {
			t.Errorf("%s/ciclo.log:\n%s", label, c)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "A", "testes-finais.log")); err != nil {
		t.Errorf("A foi aprovada e deveria ter testes finais: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "B", "testes-finais.log")); err == nil {
		t.Error("B foi reprovada e não deveria rodar testes finais")
	}
}

// OR-E2: uma alternativa não enxerga os artefatos nem a demanda da anterior.
func TestAlternativesDoNotSeeEachOther(t *testing.T) {
	r := newRig(t, false, "")
	testutil.WriteFiles(t, r.repo, map[string]string{".makercycle/state/PLAN.md": "plano velho da main\n"})
	base := r.deps.RunCycle
	r.deps.RunCycle = func(ctx context.Context, req CycleRequest) (int, error) {
		if req.Child.Alternative == "B" {
			seen, _ := filepath.Glob(filepath.Join(req.Dir, "docs/comparisons/*/A*"))
			demands, _ := filepath.Glob(filepath.Join(req.Dir, "docs/demands/*--alt-A.md"))
			if _, err := os.Stat(filepath.Join(req.Dir, ".makercycle/state/PLAN.md")); err == nil || len(seen)+len(demands) > 0 {
				t.Errorf("B enxerga %v %v (PLAN.md da main: %v)", seen, demands, err == nil)
			}
		}
		return base(ctx, req)
	}
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	if r.ran() != "A,B,C" {
		t.Errorf("ciclos = %s", r.ran())
	}
}

// OR-H2: recusar o custo não executa nada (critério 3).
func TestStartDeclinedCost(t *testing.T) {
	r := newRig(t, true, "N\n")
	if o := r.start(nil); !o.Handled || r.ran() != "" || len(r.prompts) != 0 || cycletest.WorktreeCount(t, r.repo) != 1 {
		t.Errorf("= %+v, ciclos %q", o, r.ran())
	}
	if !strings.Contains(r.out.String(), "[COMPARAR] 3 alternativas") {
		t.Errorf("sem estimativa:\n%s", r.out.String())
	}
}

func detected(refs ...string) func(*Input) {
	return func(in *Input) { in.Flags.Alts = nil; in.Refs = refs }
}

// OR-H3: alternativas detectadas sem a flag: pergunta antes de qualquer agente (critério 26).
func TestStartDetectionPrompt(t *testing.T) {
	for key, want := range map[string]string{"\n": "A,B,C,final:B", "c\n": "A,B,C,final:B", "2\n": "", "i\n": "", "q\n": "", "x\nq\n": ""} {
		t.Run(strings.TrimSpace(key), func(t *testing.T) {
			r := newRig(t, true, key)
			r.weights = weightsOK
			testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/cache.md": strings.Replace(refABC, "## Objetivo", "## Notas", 1)})
			o := r.start(detected("docs/references/cache.md"))
			if r.ran() != want || !containsAll(r.out.String(), "Encontrei 3 alternativas (A, B, C) em docs/references/cache.md", "[1] A", "[i]") {
				t.Errorf("ciclos = %q; want %q\n%s", r.ran(), want, r.out.String())
			}
			switch key {
			case "2\n":
				if o.Handled || o.Chosen == nil || o.Chosen.Label != "B" {
					t.Errorf("escolher uma segue o ciclo normal só com ela: %+v", o)
				}
			case "i\n":
				if o.Handled || o.Chosen != nil || o.Task != "criar cache" {
					t.Errorf("ignorar segue a demanda como está: %+v", o)
				}
			case "q\n", "x\nq\n":
				if !o.Handled || o.Code != 6 {
					t.Errorf("abortar = %+v", o)
				}
			}
		})
	}
}

// OR-X1: sem terminal, a detecção exige uma flag; -yes compara e -no-compare desliga (critério 26).
func TestStartDetectionWithoutTerminal(t *testing.T) {
	r := newRig(t, false, "")
	testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/cache.md": strings.Replace(refABC, "## Objetivo", "## Notas", 1)})
	ref := detected("docs/references/cache.md")
	_, err := Start(context.Background(), r.input(ref), r.deps)
	if err == nil || !containsAll(err.Error(), "-compare", "-no-compare", "-yes") || r.ran() != "" {
		t.Errorf("erro = %v; ciclos %q", err, r.ran())
	}
	if o := r.start(func(in *Input) { ref(in); in.Flags.NoCompare = true }); o.Handled || r.ran() != "" {
		t.Errorf("-no-compare = %+v, %q", o, r.ran())
	}
	r.deps.Getenv = testutil.FakeGetenv(map[string]string{"MC_COMPARE_DETECT": "false"})
	if o := r.start(ref); o.Handled || r.ran() != "" {
		t.Errorf("MC_COMPARE_DETECT=false = %+v, %q", o, r.ran())
	}
	if o := r.start(func(in *Input) { ref(in); in.StartStage = 3 }); o.Handled || r.ran() != "" {
		t.Errorf("-stage 3 = %+v, %q", o, r.ran())
	}
	r.deps.Getenv = testutil.FakeGetenv(nil)
	if o := r.start(func(in *Input) { ref(in); in.Yes = true }); !o.Handled || r.ran() != "A,B,C,final:B" {
		t.Errorf("-yes = %+v, %q", o, r.ran())
	}
}

// OR-H4: entrada guiada: pede, edita, confirma, salva e oferece simulações (critérios 22 e 35).
func TestStartGuidedEntry(t *testing.T) {
	r := newRig(t, true, "Redis\nLRU\n\ne\nRedis 7\nLRU\n\ns\ns\ns\nfumaca: true\n\ns\n")
	r.start(func(in *Input) { in.Flags = Flags{Compare: true, CompareOnly: true} })
	if r.ran() != "A,B" {
		t.Fatalf("ciclos = %q\n%s", r.ran(), r.out.String())
	}
	st := r.state()
	if r.alt("A").Name != "Redis 7" || len(st.Simulations) != 1 || st.Simulations[0].Name != "fumaca" {
		t.Errorf("estado = %+v", st)
	}
	saved, _ := filepath.Glob(filepath.Join(r.repo, "docs/references/criar-cache*.md"))
	if len(saved) != 1 {
		t.Fatalf("referência salva = %v", saved)
	}
	md := testutil.ReadString(t, saved[0])
	if labelsOf(DetectSection(md, 4)) != "A,B" || !containsAll(md, "## Alternativas", "Redis 7", "## Simulações", "- fumaca: true") {
		t.Errorf("a referência salva deve ser reutilizável:\n%s", md)
	}
}

// OR-X2: sem alternativas e sem terminal (ou com o terminal fechado) é erro de uso com exemplo (critério 22).
func TestStartWithoutAlternativesFails(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		r := newRig(t, interactive, "")
		_, err := Start(context.Background(), r.input(func(in *Input) { in.Flags = Flags{Compare: true} }), r.deps)
		if err == nil || !strings.Contains(err.Error(), "-alt \"") || r.ran() != "" {
			t.Errorf("terminal=%v: erro = %v", interactive, err)
		}
	}
}

const objectiveRef = "## Objetivo\n\nPlataforma de pagamentos.\n\n## Objetivo da comparação\n\nEscolher o cache mais seguro.\n"

// OR-H5: pesos pelo objetivo, antes dos ciclos, com tabela editável (critérios 28, 30 e 36).
func TestObjectiveWeights(t *testing.T) {
	ref := func(in *Input) { in.Refs = []string{"docs/references/o.md"}; in.Flags.CompareOnly = true }
	r := newRig(t, true, "s\ns\n")
	r.weights = weightsOK
	testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/o.md": objectiveRef})
	base := r.deps.RunCycle
	r.deps.RunCycle = func(ctx context.Context, req CycleRequest) (int, error) {
		if len(r.cycles) == 0 && !containsAll(r.out.String(), "dados sensíveis", "Usar estes pesos?") {
			t.Errorf("a tabela de pesos deve aparecer antes do primeiro ciclo:\n%s", r.out.String())
		}
		return base(ctx, req)
	}
	r.start(ref)
	st := r.state()
	if st.WeightsSource != "objective" || weightOf(st.Weights, "seguranca") != 30 || st.ComparisonGoal != "Escolher o cache mais seguro." || !strings.Contains(st.Objective, "pagamentos") {
		t.Errorf("estado = %+v", st)
	}
	if len(r.prompts) != 2 || !containsAll(r.prompts[0], "MODO: pesos", "Plataforma de pagamentos", "Escolher o cache mais seguro.") {
		t.Errorf("prompts = %q", r.prompts)
	}

	r = newRig(t, true, "s\ne\ncorrecao=60,seguranca=0,escopo=0,custo=0,manutenibilidade=40,risco=0\ns\n")
	r.weights = weightsOK
	testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/o.md": objectiveRef})
	r.start(func(in *Input) { ref(in); in.Flags.Goal = "meta da flag" })
	if st := r.state(); weightOf(st.Weights, "correcao") != 60 || st.ComparisonGoal != "meta da flag" {
		t.Errorf("pesos editados = %+v; objetivo %q", st.Weights, st.ComparisonGoal)
	}
}

// OR-E3: pesos explícitos pulam a chamada (o arquivo vence a chave); resposta ruim é corrigida uma vez e depois vira o padrão.
func TestWeightsPrecedenceAndFallback(t *testing.T) {
	r := newRig(t, false, "")
	r.deps.Getenv = testutil.FakeGetenv(map[string]string{"MC_COMPARE_CRITERIA": "correcao=100,seguranca=0,escopo=0,custo=0,manutenibilidade=0,risco=0"})
	testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/o.md": objectiveRef + "\n## Critérios de decisão\n\n- risco: 100\n- correcao: 0\n- seguranca: 0\n- escopo: 0\n- custo: 0\n- manutenibilidade: 0\n"})
	ref := func(in *Input) { in.Refs = []string{"docs/references/o.md"}; in.Flags.CompareOnly = true }
	r.start(ref)
	if st := r.state(); st.WeightsSource != "explicit" || weightOf(st.Weights, "risco") != 100 || len(r.prompts) != 1 {
		t.Errorf("explícitos = %+v, %d chamadas", st.Weights, len(r.prompts))
	}

	r = newRig(t, false, "")
	r.weights = "nada útil"
	testutil.WriteFiles(t, r.repo, map[string]string{"docs/references/o.md": objectiveRef})
	r.start(ref)
	if st := r.state(); st.WeightsSource != "default" || len(r.prompts) != 3 || !strings.Contains(r.out.String(), "[AVISO]") {
		t.Errorf("resposta ruim: origem %q, %d chamadas; want default com 2 tentativas de pesos + 1 comparação", st.WeightsSource, len(r.prompts))
	}

	r = newRig(t, false, "")
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	if st := r.state(); st.WeightsSource != "default" || len(r.prompts) != 1 || !strings.Contains(r.out.String(), "sem objetivo declarado: pesos padrão") {
		t.Errorf("sem objetivo: %q, %d chamadas\n%s", st.WeightsSource, len(r.prompts), r.out.String())
	}
}

// OR-X3: comparação inválida é pedida de novo uma vez; persistindo, erro com o campo (critério 9).
func TestComparisonCorrectionOnce(t *testing.T) {
	r := newRig(t, false, "")
	r.compare = strings.Replace(rigCompare, "risco | B | 5 |", "risco | B | 9 |", 1)
	_, err := Start(context.Background(), r.input(func(in *Input) { in.Flags.CompareOnly = true }), r.deps)
	if err == nil || !containsAll(err.Error(), "risco", "B") || len(r.prompts) != 2 || !strings.Contains(r.prompts[1], "risco") {
		t.Errorf("erro = %v; %d chamadas", err, len(r.prompts))
	}
	if st := r.state(); st.Status != StatusError {
		t.Errorf("status = %q", st.Status)
	}
}
