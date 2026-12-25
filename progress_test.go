package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Tasks 3 e 5: PROGRESS.json, linhas de transição no stderr (não-TTY) e fechamento no finish
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: PG-*)
// Referência: docs/references/prd-4-assistant-skill-and-preflight.md (A3; critério 2)
// ---------------------------------------------------------------------------

var progressBase = time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)

// testClock devolve um relógio controlável e a função que o avança.
func testClock() (func() time.Time, func(time.Duration)) {
	now := progressBase
	return func() time.Time { return now }, func(d time.Duration) { now = now.Add(d) }
}

func readProgressMap(t *testing.T, path string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(testutil.ReadString(t, path)), &m); err != nil {
		t.Fatalf("PROGRESS.json inválido: %v", err)
	}
	return m
}

// PG-H7: ciclo completo grava PROGRESS.json atomicamente com os 12 campos do PRD e emite as linhas na ordem.
func TestProgressReporterLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "PROGRESS.json") // a pasta ainda não existe
	clock, advance := testClock()
	var lines bytes.Buffer
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: path, Lines: &lines, Now: clock, RunID: "r1",
		Demand: "docs/demands/2026-12-12-x.md", LogFile: "docs/logs/x.log", MaxAttempts: 3})
	if projectsetup.IsFile(path) {
		t.Fatal("o construtor não deve gravar o arquivo")
	}

	p.StageStart("S1", 1)
	m := readProgressMap(t, path)
	for _, k := range []string{"run_id", "demand", "stage", "stage_label", "attempt", "max_attempts", "status",
		"started_at", "elapsed", "tokens_in", "tokens_out", "log_file"} {
		if _, ok := m[k]; !ok {
			t.Errorf("PROGRESS.json sem o campo %q", k)
		}
	}
	st := p.State()
	if st.RunID != "r1" || st.Demand != "docs/demands/2026-12-12-x.md" || st.Stage != "S1" || st.StageLabel != "E1 PLAN" ||
		st.Attempt != 1 || st.MaxAttempts != 3 || st.Status != cycle.ProgressRunning || st.StartedAt != progressBase.Format(time.RFC3339) ||
		st.Elapsed != "00m00s" || st.LogFile != "docs/logs/x.log" {
		t.Errorf("estado após StageStart = %+v", st)
	}

	advance(134 * time.Second)
	p.StageDone("S1", 134*time.Second, core.TokenStats{Input: 40000, Output: 2100, Total: 42100})
	p.StageStart("S2", 1)
	advance(10 * time.Second)
	p.StageDone("S2", 10*time.Second, core.TokenStats{Input: 1000, Output: 500, Total: 1500})
	var onDisk cycle.ProgressState
	if err := json.Unmarshal([]byte(testutil.ReadString(t, path)), &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.TokensIn != 41000 || onDisk.TokensOut != 2600 || onDisk.Elapsed != "02m24s" || onDisk.Stage != "S2" {
		t.Errorf("acumulado em disco = %+v", onDisk)
	}

	p.Finish(cycle.ProgressDone, "APPROVE_MERGE")
	p.Finish(cycle.ProgressError, "ERRO") // idempotente
	st = p.State()
	if st.Status != cycle.ProgressDone || st.Outcome != "APPROVE_MERGE" {
		t.Errorf("desfecho = %s/%s; want done/APPROVE_MERGE", st.Status, st.Outcome)
	}
	if err := json.Unmarshal([]byte(testutil.ReadString(t, path)), &onDisk); err != nil || onDisk.Status != cycle.ProgressDone {
		t.Errorf("status em disco = %q (%v); want done", onDisk.Status, err)
	}
	want := "[E1/5] PLAN iniciado...\n" +
		"✓ E1 PLAN concluído em 02m14s | +42.1k tokens\n" +
		"[E2/5] CHALLENGE iniciado...\n" +
		"✓ E2 CHALLENGE concluído em 00m10s | +1.5k tokens\n" +
		"✓ APPROVE_MERGE em 02m24s\n"
	if lines.String() != want {
		t.Errorf("linhas =\n%s\nwant\n%s", lines.String(), want)
	}
	if strings.ContainsAny(lines.String(), "\r\x1b") {
		t.Error("as linhas de transição não podem ter \\r nem sequências ANSI")
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, "state", ".makercycle-*.tmp")); len(tmp) != 0 {
		t.Errorf("temporários esquecidos: %v", tmp)
	}
	if p.Err() != nil {
		t.Errorf("Err() = %v", p.Err())
	}
}

// PG-E1: sem writer de linhas (TTY), o arquivo continua sendo atualizado e nada é impresso.
func TestProgressReporterWithoutLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "PROGRESS.json")
	clock, _ := testClock()
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: path, Now: clock, MaxAttempts: 1})
	p.StageStart("S3", 1)
	if p.State().Stage != "S3" || !projectsetup.IsFile(path) {
		t.Fatal("PROGRESS.json deve ser gravado mesmo sem linhas")
	}
}

// PG-X1: falha de gravação não derruba o ciclo: Err() registra e as linhas continuam.
func TestProgressReporterWriteErrorIsReported(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "arquivo")
	testutil.WriteTestFile(t, blocker, "x")
	var lines bytes.Buffer
	clock, _ := testClock()
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: filepath.Join(blocker, "PROGRESS.json"), Lines: &lines, Now: clock, MaxAttempts: 1})
	p.StageStart("S1", 1)
	if p.Err() == nil {
		t.Error("Err() deveria registrar a falha de gravação")
	}
	if !strings.Contains(lines.String(), "[E1/5] PLAN iniciado...") {
		t.Error("a linha de transição deve sair mesmo com falha de gravação")
	}
}

// PG-H8: notificações na conclusão de etapa e no desfecho (não no início), com o texto da linha sem o símbolo.
func TestProgressReporterNotifies(t *testing.T) {
	var got []string
	clock, advance := testClock()
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3,
		Notify: func(title, msg string) { got = append(got, title+"|"+msg) }})
	p.StageStart("S1", 1)
	advance(134 * time.Second)
	p.StageDone("S1", 134*time.Second, core.TokenStats{Total: 42100})
	p.Finish(cycle.ProgressError, "ESCALATE_PLANNER")
	want := []string{"MakerCycle|E1 PLAN concluído em 02m14s | +42.1k tokens", "MakerCycle|ESCALATE_PLANNER em 02m14s"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("notificações = %q; want %q", got, want)
	}
}

// PG-H9: ciclo nominal (5 etapas + desfecho) custa menos de 100 tokens no stderr (estimativa: runas/4).
func TestProgressCycleLineBudget(t *testing.T) {
	var lines bytes.Buffer
	clock, advance := testClock()
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Lines: &lines, Now: clock, MaxAttempts: 3})
	stages := []struct {
		id  string
		d   time.Duration
		tok int
	}{{"S1", 134 * time.Second, 42100}, {"S2", 45 * time.Second, 12000}, {"S3", 300 * time.Second, 98000},
		{"S4B", 200 * time.Second, 30000}, {"S5", 60 * time.Second, 15000}}
	for _, s := range stages {
		p.StageStart(s.id, 1)
		advance(s.d)
		p.StageDone(s.id, s.d, core.TokenStats{Total: s.tok})
	}
	p.Finish(cycle.ProgressDone, "APPROVE_MERGE")
	out := lines.String()
	if n := strings.Count(out, "\n"); n != 11 {
		t.Errorf("linhas = %d; want 11 (início+fim de 5 etapas + desfecho)\n%s", n, out)
	}
	if est := utf8.RuneCountInString(out) / 4; est >= 100 {
		t.Errorf("custo estimado = %d tokens; want < 100\n%s", est, out)
	}
}

// PG-H11: finish() roda os ganchos de encerramento na ordem de registro; o do progresso fecha o PROGRESS.json
// pelo código de saída e um Finish explícito anterior (ex.: CHECKPOINT do -manual) prevalece.
func TestExitHooksRunInOrderAndCloseProgress(t *testing.T) {
	old := runlog.ExitHooks
	t.Cleanup(func() { runlog.ExitHooks = old })
	runlog.ExitHooks = nil

	runlog.RunExitHooks(0) // sem ganchos: sem pânico

	clock, _ := testClock()
	var order []string
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3})
	p.StageStart("S5", 1)
	runlog.OnExit(func(code int) { order = append(order, "antes") })
	runlog.OnExit(func(code int) { p.Finish(cycle.ProgressExitOutcome(code)) })
	runlog.OnExit(func(code int) { order = append(order, "depois") })
	runlog.RunExitHooks(4)
	if strings.Join(order, ",") != "antes,depois" {
		t.Errorf("ordem dos ganchos = %v; want antes,depois", order)
	}
	if st := p.State(); st.Status != cycle.ProgressError || st.Outcome != "ESCALATE_PLANNER" {
		t.Errorf("estado = %s/%s; want error/ESCALATE_PLANNER", st.Status, st.Outcome)
	}

	runlog.ExitHooks = nil
	q := cycle.NewProgressReporter(cycle.ProgressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3})
	q.Finish(cycle.ProgressPaused, "CHECKPOINT")
	runlog.OnExit(func(code int) { q.Finish(cycle.ProgressExitOutcome(code)) })
	runlog.RunExitHooks(0)
	if st := q.State(); st.Status != cycle.ProgressPaused || st.Outcome != "CHECKPOINT" {
		t.Errorf("estado = %s/%s; want paused/CHECKPOINT", st.Status, st.Outcome)
	}
}

// PG-H12: o stageTracker repassa a conclusão ao reporter sem mudar o resumo do stdout.
func TestStageTrackerForwardsToProgress(t *testing.T) {
	clock, _ := testClock()
	path := filepath.Join(t.TempDir(), "PROGRESS.json")
	p := cycle.NewProgressReporter(cycle.ProgressConfig{Path: path, Now: clock, MaxAttempts: 3})
	var out bytes.Buffer
	tr := cycle.NewStageTrackerWithProgress(&out, p)
	p.StageStart("S3", 1)
	line := tr.Finish("S3", 5*time.Second, core.TokenStats{Input: 700, Output: 300, Total: 1000})
	if st := p.State(); st.TokensIn != 700 || st.TokensOut != 300 {
		t.Errorf("tokens no PROGRESS = %d/%d; want 700/300", st.TokensIn, st.TokensOut)
	}
	if !strings.Contains(out.String(), line) || !strings.Contains(line, "E3 MAKE concluída") {
		t.Errorf("o resumo do stdout deve continuar igual: %q", out.String())
	}
	if cycle.NewStageTracker(&out).Total() != (core.TokenStats{}) {
		t.Error("newStageTracker continua sem reporter")
	}
}
