package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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

// PG-H1: formato curto de tokens.
func TestFormatTokensShort(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1.0k", 42100: "42.1k", 210400: "210.4k", 1500000: "1.5M", -3: "0"} {
		if got := formatTokensShort(n); got != want {
			t.Errorf("formatTokensShort(%d) = %q; want %q", n, got, want)
		}
	}
}

// PG-H2: formato curto de duração (MMmSSs; com hora acima de 60 min; negativo vira zero; trunca frações).
func TestFormatDurationShort(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0:                               "00m00s",
		134 * time.Second:               "02m14s",
		1900 * time.Millisecond:         "00m01s",
		3734 * time.Second:              "1h02m14s",
		-5 * time.Second:                "00m00s",
		59*time.Minute + 59*time.Second: "59m59s",
	} {
		if got := formatDurationShort(d); got != want {
			t.Errorf("formatDurationShort(%v) = %q; want %q", d, got, want)
		}
	}
}

// PG-H3: linha de início de etapa (exemplo do PRD) com tentativa só a partir da 2ª.
func TestProgressStartLine(t *testing.T) {
	cases := []struct {
		id      string
		at, max int
		want    string
	}{
		{"S1", 1, 3, "[E1/5] PLAN iniciado..."},
		{"S2", 1, 3, "[E2/5] CHALLENGE iniciado..."},
		{"S3", 2, 3, "[E3/5] MAKE iniciado (tentativa 2/3)..."},
		{"S4B", 1, 3, "[E4/5] VERIFY iniciado..."},
		{"S5", 3, 3, "[E5/5] GATE iniciado (tentativa 3/3)..."},
	}
	for _, c := range cases {
		if got := progressStartLine(c.id, c.at, c.max); got != c.want {
			t.Errorf("progressStartLine(%s,%d,%d) = %q; want %q", c.id, c.at, c.max, got, c.want)
		}
	}
}

// PG-H4: linha de conclusão (exemplo do PRD); estimativa leva "~".
func TestProgressDoneLine(t *testing.T) {
	if got, want := progressDoneLine("S1", 134*time.Second, TokenStats{Input: 40000, Output: 2100, Total: 42100}),
		"✓ E1 PLAN concluído em 02m14s | +42.1k tokens"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
	if got, want := progressDoneLine("S4B", 45*time.Second, TokenStats{Total: 1500, Estimated: true}),
		"✓ E4 VERIFY concluído em 00m45s | +~1.5k tokens"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

// PG-H5: linha de desfecho por status.
func TestProgressFinishLine(t *testing.T) {
	for _, c := range []struct{ status, outcome, want string }{
		{progressDone, "APPROVE_MERGE", "✓ APPROVE_MERGE em 12m03s"},
		{progressError, "ESCALATE_PLANNER", "✗ ESCALATE_PLANNER em 12m03s"},
		{progressPaused, "QUOTA_PAUSED", "⏸ QUOTA_PAUSED em 12m03s"},
	} {
		if got := progressFinishLine(c.status, c.outcome, 723*time.Second); got != c.want {
			t.Errorf("progressFinishLine(%s) = %q; want %q", c.status, got, c.want)
		}
	}
}

// PG-H6: código de saída -> (status, desfecho), com os códigos reais do binário.
func TestProgressExitOutcome(t *testing.T) {
	for code, want := range map[int][2]string{
		0:  {progressDone, "APPROVE_MERGE"},
		1:  {progressError, "ERRO"},
		2:  {progressError, "SPEC_REVISION_REQUIRED"},
		3:  {progressError, "AMEND_TEST"},
		4:  {progressError, "ESCALATE_PLANNER"},
		5:  {progressPaused, "QUOTA_PAUSED"},
		6:  {progressError, "ABORTED"},
		42: {progressError, "EXIT_42"},
	} {
		s, o := progressExitOutcome(code)
		if s != want[0] || o != want[1] {
			t.Errorf("progressExitOutcome(%d) = (%s, %s); want %v", code, s, o, want)
		}
	}
	if progressRunning != "running" || progressPaused != "paused" || progressDone != "done" || progressError != "error" {
		t.Error("os status do PROGRESS.json são contrato do PRD: running, paused, done, error")
	}
	if progressPath != ".makercycle/state/PROGRESS.json" {
		t.Errorf("progressPath = %q", progressPath)
	}
}

// PG-H7: ciclo completo grava PROGRESS.json atomicamente com os 12 campos do PRD e emite as linhas na ordem.
func TestProgressReporterLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "PROGRESS.json") // a pasta ainda não existe
	clock, advance := testClock()
	var lines bytes.Buffer
	p := newProgressReporter(progressConfig{Path: path, Lines: &lines, Now: clock, RunID: "r1",
		Demand: "docs/demands/2026-12-12-x.md", LogFile: "docs/logs/x.log", MaxAttempts: 3})
	if isFile(path) {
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
		st.Attempt != 1 || st.MaxAttempts != 3 || st.Status != progressRunning || st.StartedAt != progressBase.Format(time.RFC3339) ||
		st.Elapsed != "00m00s" || st.LogFile != "docs/logs/x.log" {
		t.Errorf("estado após StageStart = %+v", st)
	}

	advance(134 * time.Second)
	p.StageDone("S1", 134*time.Second, TokenStats{Input: 40000, Output: 2100, Total: 42100})
	p.StageStart("S2", 1)
	advance(10 * time.Second)
	p.StageDone("S2", 10*time.Second, TokenStats{Input: 1000, Output: 500, Total: 1500})
	var onDisk ProgressState
	if err := json.Unmarshal([]byte(testutil.ReadString(t, path)), &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.TokensIn != 41000 || onDisk.TokensOut != 2600 || onDisk.Elapsed != "02m24s" || onDisk.Stage != "S2" {
		t.Errorf("acumulado em disco = %+v", onDisk)
	}

	p.Finish(progressDone, "APPROVE_MERGE")
	p.Finish(progressError, "ERRO") // idempotente
	st = p.State()
	if st.Status != progressDone || st.Outcome != "APPROVE_MERGE" {
		t.Errorf("desfecho = %s/%s; want done/APPROVE_MERGE", st.Status, st.Outcome)
	}
	if err := json.Unmarshal([]byte(testutil.ReadString(t, path)), &onDisk); err != nil || onDisk.Status != progressDone {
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
	p := newProgressReporter(progressConfig{Path: path, Now: clock, MaxAttempts: 1})
	p.StageStart("S3", 1)
	if p.State().Stage != "S3" || !isFile(path) {
		t.Fatal("PROGRESS.json deve ser gravado mesmo sem linhas")
	}
}

// PG-E2: métodos são no-op seguros num reporter nil (wiring sem if).
func TestProgressReporterNilSafe(t *testing.T) {
	var p *progressReporter
	p.StageStart("S1", 1)
	p.StageDone("S1", time.Second, TokenStats{Total: 1})
	p.Finish(progressDone, "APPROVE_MERGE")
	if p.Err() != nil || p.State() != (ProgressState{}) {
		t.Error("reporter nil deve ser inerte")
	}
}

// PG-X1: falha de gravação não derruba o ciclo: Err() registra e as linhas continuam.
func TestProgressReporterWriteErrorIsReported(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "arquivo")
	testutil.WriteTestFile(t, blocker, "x")
	var lines bytes.Buffer
	clock, _ := testClock()
	p := newProgressReporter(progressConfig{Path: filepath.Join(blocker, "PROGRESS.json"), Lines: &lines, Now: clock, MaxAttempts: 1})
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
	p := newProgressReporter(progressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3,
		Notify: func(title, msg string) { got = append(got, title+"|"+msg) }})
	p.StageStart("S1", 1)
	advance(134 * time.Second)
	p.StageDone("S1", 134*time.Second, TokenStats{Total: 42100})
	p.Finish(progressError, "ESCALATE_PLANNER")
	want := []string{"MakerCycle|E1 PLAN concluído em 02m14s | +42.1k tokens", "MakerCycle|ESCALATE_PLANNER em 02m14s"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("notificações = %q; want %q", got, want)
	}
}

// PG-H9: ciclo nominal (5 etapas + desfecho) custa menos de 100 tokens no stderr (estimativa: runas/4).
func TestProgressCycleLineBudget(t *testing.T) {
	var lines bytes.Buffer
	clock, advance := testClock()
	p := newProgressReporter(progressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Lines: &lines, Now: clock, MaxAttempts: 3})
	stages := []struct {
		id  string
		d   time.Duration
		tok int
	}{{"S1", 134 * time.Second, 42100}, {"S2", 45 * time.Second, 12000}, {"S3", 300 * time.Second, 98000},
		{"S4B", 200 * time.Second, 30000}, {"S5", 60 * time.Second, 15000}}
	for _, s := range stages {
		p.StageStart(s.id, 1)
		advance(s.d)
		p.StageDone(s.id, s.d, TokenStats{Total: s.tok})
	}
	p.Finish(progressDone, "APPROVE_MERGE")
	out := lines.String()
	if n := strings.Count(out, "\n"); n != 11 {
		t.Errorf("linhas = %d; want 11 (início+fim de 5 etapas + desfecho)\n%s", n, out)
	}
	if est := utf8.RuneCountInString(out) / 4; est >= 100 {
		t.Errorf("custo estimado = %d tokens; want < 100\n%s", est, out)
	}
}

// PG-H10: linhas só fora do TTY (no TTY o spinner e o resumo do stdout continuam).
func TestProgressLinesWriter(t *testing.T) {
	var stderr bytes.Buffer
	if w := progressLinesWriter(true, &stderr); w != nil {
		t.Error("com stdout em TTY não deve haver linhas no stderr")
	}
	if w := progressLinesWriter(false, &stderr); w != &stderr {
		t.Error("fora do TTY as linhas vão para o stderr")
	}
}

// PG-H11: finish() roda os ganchos de encerramento na ordem de registro; o do progresso fecha o PROGRESS.json
// pelo código de saída e um Finish explícito anterior (ex.: CHECKPOINT do -manual) prevalece.
func TestExitHooksRunInOrderAndCloseProgress(t *testing.T) {
	old := exitHooks
	t.Cleanup(func() { exitHooks = old })
	exitHooks = nil

	runExitHooks(0) // sem ganchos: sem pânico

	clock, _ := testClock()
	var order []string
	p := newProgressReporter(progressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3})
	p.StageStart("S5", 1)
	onExit(func(code int) { order = append(order, "antes") })
	onExit(func(code int) { p.Finish(progressExitOutcome(code)) })
	onExit(func(code int) { order = append(order, "depois") })
	runExitHooks(4)
	if strings.Join(order, ",") != "antes,depois" {
		t.Errorf("ordem dos ganchos = %v; want antes,depois", order)
	}
	if st := p.State(); st.Status != progressError || st.Outcome != "ESCALATE_PLANNER" {
		t.Errorf("estado = %s/%s; want error/ESCALATE_PLANNER", st.Status, st.Outcome)
	}

	exitHooks = nil
	q := newProgressReporter(progressConfig{Path: filepath.Join(t.TempDir(), "PROGRESS.json"), Now: clock, MaxAttempts: 3})
	q.Finish(progressPaused, "CHECKPOINT")
	onExit(func(code int) { q.Finish(progressExitOutcome(code)) })
	runExitHooks(0)
	if st := q.State(); st.Status != progressPaused || st.Outcome != "CHECKPOINT" {
		t.Errorf("estado = %s/%s; want paused/CHECKPOINT", st.Status, st.Outcome)
	}
}

// PG-H12: o stageTracker repassa a conclusão ao reporter sem mudar o resumo do stdout.
func TestStageTrackerForwardsToProgress(t *testing.T) {
	clock, _ := testClock()
	path := filepath.Join(t.TempDir(), "PROGRESS.json")
	p := newProgressReporter(progressConfig{Path: path, Now: clock, MaxAttempts: 3})
	var out bytes.Buffer
	tr := newStageTrackerWithProgress(&out, p)
	p.StageStart("S3", 1)
	line := tr.Finish("S3", 5*time.Second, TokenStats{Input: 700, Output: 300, Total: 1000})
	if st := p.State(); st.TokensIn != 700 || st.TokensOut != 300 {
		t.Errorf("tokens no PROGRESS = %d/%d; want 700/300", st.TokensIn, st.TokensOut)
	}
	if !strings.Contains(out.String(), line) || !strings.Contains(line, "E3 MAKE concluída") {
		t.Errorf("o resumo do stdout deve continuar igual: %q", out.String())
	}
	if newStageTracker(&out).Total() != (TokenStats{}) {
		t.Error("newStageTracker continua sem reporter")
	}
}

// PG-E3 (guarda de regressão): fora do TTY o spinner não emite frames, \r nem ANSI.
func TestSpinnerNonTTYHasNoFrames(t *testing.T) {
	var buf bytes.Buffer
	withSpinnerTo(&buf, false, "ETAPA 1", func() { time.Sleep(250 * time.Millisecond) })
	out := buf.String()
	if strings.ContainsAny(out, "\r\x1b") {
		t.Errorf("saída não-TTY com \\r/ANSI: %q", out)
	}
	for _, f := range spinnerFrames {
		if strings.Contains(out, f) {
			t.Errorf("saída não-TTY contém frame %q", f)
		}
	}
}
