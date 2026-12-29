package compare

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle/cycletest"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Decisão, retomada, ciclo final e falhas (R3.6, R5, R6, R7). Usa o rig de run_test.go. Ver TEST_CASES.md: OR-*
// ---------------------------------------------------------------------------

func manual(in *Input) { in.Manual = true; in.ManualSet = true }

// OR-H6: teclas da decisão manual (critério 15).
func TestManualDecisionKeys(t *testing.T) {
	for name, c := range map[string]struct {
		keys, want, status string
		code               int
	}{
		"Enter":                 {"s\n\n", "A,B,C,final:B", StatusDone, 0},
		"c":                     {"s\nc\n", "A,B,C,final:B", StatusDone, 0},
		"número":                {"s\n1\n", "A,B,C,final:A", StatusDone, 0},
		"reprovada, confirma":   {"s\n3\ns\n", "A,B,C,final:C", StatusDone, 0},
		"reprovada, desiste":    {"s\n3\nn\n1\n", "A,B,C,final:A", StatusDone, 0},
		"inválida e depois s":   {"s\nz\nm\ns\n", "A,B,C", StatusAwaiting, 0},
		"aborta":                {"s\nq\n", "A,B,C", StatusError, 6},
		"terminal fecha no fim": {"s\n", "A,B,C", StatusAwaiting, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, true, c.keys)
			r.exit["C"] = 3
			o := r.start(manual)
			st := r.state()
			if o.Code != c.code || r.ran() != c.want || st.Status != c.status {
				t.Fatalf("código %d, ciclos %q, status %q; want %+v\n%s", o.Code, r.ran(), st.Status, c, r.out.String())
			}
			if c.status == StatusDone && st.DecisionBy != "user" {
				t.Errorf("decision_by = %q", st.DecisionBy)
			}
			if i, j := strings.Index(r.out.String(), "situação"), strings.Index(r.out.String(), "[DECISÃO]"); i < 0 || j < i {
				t.Errorf("o resumo vem antes do prompt (%d, %d)", i, j)
			}
		})
	}
}

// OR-H7: [r] refaz só a comparação, com o feedback no prompt (critério 15).
func TestManualRedoRunsOnlyComparator(t *testing.T) {
	r := newRig(t, true, "s\nr\npese mais o risco\n\n")
	r.start(manual)
	if r.ran() != "A,B,C,final:B" || len(r.prompts) != 2 || !strings.Contains(r.prompts[1], "pese mais o risco") {
		t.Errorf("ciclos = %q, prompts = %d", r.ran(), len(r.prompts))
	}
}

// OR-H8: checkpoint [s] e retomada: volta ao prompt, ou decide sem perguntar com -manual=false (critério 15).
func TestResumeAwaitingDecision(t *testing.T) {
	for name, c := range map[string]struct {
		in   Input
		keys string
		want string
	}{
		"volta ao prompt": {Input{}, "1\n", "A,B,C,final:A"},
		"-manual=false":   {Input{ManualSet: true}, "", "A,B,C,final:B"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, true, "s\ns\n")
			r.start(manual)
			r.setIn(c.keys)
			o, err := Resume(context.Background(), c.in, r.deps)
			if err != nil || !o.Handled || o.Code != 0 || r.ran() != c.want {
				t.Errorf("= %+v, %v, ciclos %q; want %q", o, err, r.ran(), c.want)
			}
		})
	}
}

// OR-E4: cota no meio de B pausa tudo; a retomada continua B no mesmo worktree sem repetir A (critério 18).
func TestQuotaPauseAndResume(t *testing.T) {
	r := newRig(t, false, "")
	r.exit["B"] = 5
	o := r.start(func(in *Input) { in.Flags.Sims = core.StringList{"s: true"} })
	if o.Code != 5 || r.ran() != "A,B" || cycletest.WorktreeCount(t, r.repo) != 2 {
		t.Fatalf("pausa = %+v, ciclos %q\n%s", o, r.ran(), r.out.String())
	}
	paused := r.cycles[1].Dir
	r.exit["B"] = 0
	o, err := Resume(context.Background(), Input{}, r.deps)
	if err != nil || o.Code != 0 || r.ran() != "A,B,B,C,final:B" {
		t.Fatalf("retomada = %+v, %v, ciclos %q", o, err, r.ran())
	}
	if r.cycles[2].Dir != paused || !strings.Contains(strings.Join(r.cycles[2].Args, " "), "-resume") {
		t.Errorf("B deveria continuar em %s com -resume: %+v", paused, r.cycles[2])
	}
	if a, b := r.alt("A"), r.alt("B"); len(b.RunIDs) != 2 || len(a.RunIDs) != 1 {
		t.Errorf("run_ids: A %v, B %v", a.RunIDs, b.RunIDs)
	}

	// No ciclo final: só ele é retomado.
	r = newRig(t, false, "")
	r.exit["final"] = 5
	if o := r.start(nil); o.Code != 5 || r.state().Status != StatusFinalCycle {
		t.Fatalf("cota no final = %+v", o)
	}
	r.exit["final"] = 0
	if o, err := Resume(context.Background(), Input{}, r.deps); err != nil || o.Code != 0 || r.ran() != "A,B,C,final:B,final:B" || len(r.prompts) != 1 {
		t.Errorf("retomada do final = %+v, %v, ciclos %q, comparações %d", o, err, r.ran(), len(r.prompts))
	}
}

// OR-E5: cota no COMPARATOR: a retomada refaz só a comparação.
func TestComparatorQuota(t *testing.T) {
	r := newRig(t, false, "")
	ok := r.deps.RunComparator
	r.deps.RunComparator = func(string) Reply { return Reply{Quota: true, ETA: "1h"} }
	if o := r.start(nil); o.Code != 5 || r.ran() != "A,B,C" {
		t.Fatalf("= %+v, %q", o, r.ran())
	}
	r.deps.RunComparator = ok
	if o, err := Resume(context.Background(), Input{}, r.deps); err != nil || o.Code != 0 || r.ran() != "A,B,C,final:B" {
		t.Errorf("retomada = %+v, %v, %q", o, err, r.ran())
	}
}

// OR-E6: sem comparação em curso, -resume é o de sempre; um RESUME.env mais novo que uma decisão pendente também.
func TestResumeLeavesRegularRunsAlone(t *testing.T) {
	r := newRig(t, false, "")
	if o, err := Resume(context.Background(), Input{}, r.deps); err != nil || o.Handled {
		t.Errorf("sem COMPARE.json = %+v, %v", o, err)
	}
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	p := filepath.Join(r.repo, ".makercycle/state/RESUME.env")
	testutil.WriteTestFile(t, p, "MC_RESUME_STAGE=\"3\"\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	if o, err := Resume(context.Background(), Input{}, r.deps); err != nil || o.Handled {
		t.Errorf("RESUME.env mais novo = %+v, %v", o, err)
	}
}

// OR-H9: sem terminal, -manual avisa antes de gastar e termina com a decisão pendente; -decide conclui (critérios 16 e 17).
func TestManualWithoutTerminalThenDecide(t *testing.T) {
	r := newRig(t, false, "")
	base := r.deps.RunCycle
	r.deps.RunCycle = func(ctx context.Context, req CycleRequest) (int, error) {
		if !strings.Contains(r.out.String(), "[AVISO] sem terminal: a comparação roda até o relatório e a decisão fica pendente") {
			t.Error("o aviso deve vir antes do primeiro ciclo")
		}
		return base(ctx, req)
	}
	o := r.start(manual)
	st := r.state()
	lines := strings.Split(strings.TrimSpace(r.out.String()), "\n")
	if o.Code != 0 || r.ran() != "A,B,C" || st.Status != StatusAwaiting || !strings.Contains(lines[len(lines)-1], "makercycle -decide B") {
		t.Fatalf("= %+v, %q, %q; última linha %q", o, r.ran(), st.Status, lines[len(lines)-1])
	}
	decide := func(l string) (Outcome, error) {
		return Decide(context.Background(), Input{Flags: Flags{Decide: l}}, r.deps)
	}
	if _, err := decide("Z"); err == nil || !containsAll(err.Error(), "A", "B", "C") {
		t.Errorf("rótulo inexistente: %v", err)
	}
	if _, err := decide("A+B"); err == nil {
		t.Error("combinação que não foi o veredito deveria falhar")
	}
	if o, err := decide("A"); err != nil || o.Code != 0 || r.ran() != "A,B,C,final:A" || r.state().DecisionBy != "user" {
		t.Errorf("-decide A = %+v, %v, %q", o, err, r.ran())
	}
	if _, err := decide("A"); err == nil {
		t.Error("comparação já decidida deveria falhar")
	}
}

// OR-X4: o ciclo final que falha devolve o próprio código e deixa escolher outra alternativa (R6).
func TestFailedFinalCycleCanBeRedecided(t *testing.T) {
	r := newRig(t, false, "")
	r.exit["final"] = 4
	if o := r.start(nil); o.Code != 4 || r.state().Status != StatusAwaiting {
		t.Fatalf("= %+v, status %q", o, r.state().Status)
	}
	r.exit["final"] = 0
	if o, err := Decide(context.Background(), Input{Flags: Flags{Decide: "A"}}, r.deps); err != nil || o.Code != 0 || r.state().Status != StatusDone {
		t.Errorf("-decide A = %+v, %v", o, err)
	}
}

// OR-X5: -decide numa reprovada exige -yes, porque ela não passou no GATE.
func TestDecideRejectedNeedsYes(t *testing.T) {
	r := newRig(t, false, "")
	r.exit["C"] = 4
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	in := Input{Flags: Flags{Decide: "C"}}
	if _, err := Decide(context.Background(), in, r.deps); err == nil || !containsAll(err.Error(), "GATE", "-yes") {
		t.Errorf("erro = %v", err)
	}
	in.Yes = true
	if o, err := Decide(context.Background(), in, r.deps); err != nil || o.Code != 0 || r.ran() != "A,B,C,final:C" {
		t.Errorf("com -yes = %+v, %v, %q", o, err, r.ran())
	}
}

// OR-X6: nenhuma aprovada: código 8, relatório gravado, sem COMPARATOR e sem ciclo final (critérios 11, 17 e 38).
func TestNoWinner(t *testing.T) {
	r := newRig(t, true, "s\n")
	r.exit["A"], r.exit["B"], r.exit["C"] = 1, 2, 4
	o := r.start(manual)
	st := r.state()
	if o.Code != ExitNoWinner || ExitNoWinner != 8 || r.ran() != "A,B,C" || len(r.prompts) != 0 || st.Status != StatusNoWinner || st.Verdict.Kind != VerdictNone {
		t.Errorf("= %+v, %q, %+v", o, r.ran(), st)
	}
	for _, f := range []string{"RELATORIO.md", "MATRIZ.md", "RESUMO.md"} {
		if _, err := os.Stat(filepath.Join(r.repo, st.Dir, f)); err != nil {
			t.Errorf("%s ausente", f)
		}
	}
	if b := r.alt("B"); b.Reason == "" || b.Status != AltRejected {
		t.Errorf("motivo de B = %+v", b)
	}
}

// OR-H10: veredito de combinação no automático e no manual (critério 37).
func TestCombinationVerdict(t *testing.T) {
	for keys, want := range map[string]string{"": "final:A+B", "s\n\n": "final:A+B", "s\nm\n": "final:A+B", "s\n2\n": "final:B"} {
		r := newRig(t, keys != "", keys)
		r.compare = replaceOnce(rigCompare, "VEREDITO: vencedor B\n", combination)
		r.start(func(in *Input) { in.Manual = keys != "" })
		if !strings.HasSuffix(r.ran(), want) {
			t.Errorf("teclas %q: ciclos %q; want %s", keys, r.ran(), want)
			continue
		}
		st := r.state()
		if st.Winner != "B" || st.Verdict.Kind != VerdictCombination {
			t.Errorf("o ranking não muda com a combinação: %+v", st.Verdict)
		}
		if want == "final:A+B" {
			args := strings.Join(r.cycles[len(r.cycles)-1].Args, " ")
			d := testutil.ReadString(t, filepath.Join(r.repo, st.FinalDemand))
			if !containsAll(args, "/A/PLAN.md", "/B/PLAN.md", "/RESUMO.md") || !containsAll(d, "Implementar a combinação A+B", "o parser", "o cache", "app.go") {
				t.Errorf("ciclo final da combinação: %s\n%s", args, d)
			}
		}
	}
}

// OR-X7: entradas inválidas não chamam agente nem criam worktree (critérios 1 e 35).
func TestStartUsageErrors(t *testing.T) {
	for name, mut := range map[string]func(*Input){
		"uma alternativa":    only("A: x"),
		"acima do limite":    only("A: a", "B: b", "C: c", "D: d", "E: e"),
		"simulação repetida": func(in *Input) { in.Flags.Sims = core.StringList{"s: a", "s: b"} },
		"simulação vazia":    func(in *Input) { in.Flags.Sims = core.StringList{"s: "} },
	} {
		r := newRig(t, false, "")
		if _, err := Start(context.Background(), r.input(mut), r.deps); err == nil || r.ran() != "" || len(r.prompts) != 0 || cycletest.WorktreeCount(t, r.repo) != 1 {
			t.Errorf("%s: erro = %v, ciclos %q", name, err, r.ran())
		}
	}
	r := newRig(t, false, "")
	if err := os.RemoveAll(filepath.Join(r.repo, ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(context.Background(), r.input(nil), r.deps); err == nil || !strings.Contains(err.Error(), "makercycle -init") {
		t.Errorf("sem git: %v", err)
	}
}

// OR-E7: duas comparações da mesma tarefa no mesmo dia não se sobrescrevem.
func TestSecondComparisonSameDay(t *testing.T) {
	r := newRig(t, false, "")
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	first := r.state()
	r.start(func(in *Input) { in.Flags.CompareOnly = true })
	second := r.state()
	if first.CompareID == second.CompareID || first.Dir == second.Dir {
		t.Errorf("ids iguais: %q", first.CompareID)
	}
	if st, err := LoadState(filepath.Join(r.repo, first.Dir, "COMPARE.json")); err != nil || st.CompareID != first.CompareID {
		t.Errorf("a primeira foi sobrescrita: %+v, %v", st.CompareID, err)
	}
}

// OR-E8: cancelar (Ctrl-C) no meio de uma alternativa remove o worktree e devolve 130 (critério 21).
func TestInterruptRemovesWorktree(t *testing.T) {
	r := newRig(t, false, "")
	ctx, cancel := context.WithCancel(context.Background())
	r.afterRun = func(CycleRequest) { cancel() }
	r.exit["A"] = -1
	o, err := Start(ctx, r.input(nil), r.deps)
	if err != nil || o.Code != 130 || r.ran() != "A" || cycletest.WorktreeCount(t, r.repo) != 1 {
		t.Errorf("= %+v, %v, ciclos %q, worktrees %d", o, err, r.ran(), cycletest.WorktreeCount(t, r.repo))
	}
}
