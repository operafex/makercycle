package cycle

import (
	"bytes"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
)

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
	if got, want := progressDoneLine("S1", 134*time.Second, core.TokenStats{Input: 40000, Output: 2100, Total: 42100}),
		"✓ E1 PLAN concluído em 02m14s | +42.1k tokens"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
	if got, want := progressDoneLine("S4B", 45*time.Second, core.TokenStats{Total: 1500, Estimated: true}),
		"✓ E4 VERIFY concluído em 00m45s | +~1.5k tokens"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

// PG-H5: linha de desfecho por status.
func TestProgressFinishLine(t *testing.T) {
	for _, c := range []struct{ status, outcome, want string }{
		{ProgressDone, "APPROVE_MERGE", "✓ APPROVE_MERGE em 12m03s"},
		{ProgressError, "ESCALATE_PLANNER", "✗ ESCALATE_PLANNER em 12m03s"},
		{ProgressPaused, "QUOTA_PAUSED", "⏸ QUOTA_PAUSED em 12m03s"},
	} {
		if got := progressFinishLine(c.status, c.outcome, 723*time.Second); got != c.want {
			t.Errorf("progressFinishLine(%s) = %q; want %q", c.status, got, c.want)
		}
	}
}

// PG-H6: código de saída -> (status, desfecho), com os códigos reais do binário.
func TestProgressExitOutcome(t *testing.T) {
	for code, want := range map[int][2]string{
		0:  {ProgressDone, "APPROVE_MERGE"},
		1:  {ProgressError, "ERRO"},
		2:  {ProgressError, "SPEC_REVISION_REQUIRED"},
		3:  {ProgressError, "AMEND_TEST"},
		4:  {ProgressError, "ESCALATE_PLANNER"},
		5:  {ProgressPaused, "QUOTA_PAUSED"},
		6:  {ProgressError, "ABORTED"},
		42: {ProgressError, "EXIT_42"},
	} {
		s, o := ProgressExitOutcome(code)
		if s != want[0] || o != want[1] {
			t.Errorf("progressExitOutcome(%d) = (%s, %s); want %v", code, s, o, want)
		}
	}
	if ProgressRunning != "running" || ProgressPaused != "paused" || ProgressDone != "done" || ProgressError != "error" {
		t.Error("os status do PROGRESS.json são contrato do PRD: running, paused, done, error")
	}
	if ProgressPath != ".makercycle/state/PROGRESS.json" {
		t.Errorf("progressPath = %q", ProgressPath)
	}
}

// PG-E2: métodos são no-op seguros num reporter nil (wiring sem if).
func TestProgressReporterNilSafe(t *testing.T) {
	var p *progressReporter
	p.StageStart("S1", 1)
	p.StageDone("S1", time.Second, core.TokenStats{Total: 1})
	p.Finish(ProgressDone, "APPROVE_MERGE")
	if p.Err() != nil || p.State() != (ProgressState{}) {
		t.Error("reporter nil deve ser inerte")
	}
}

// PG-H10: linhas só fora do TTY (no TTY o spinner e o resumo do stdout continuam).
func TestProgressLinesWriter(t *testing.T) {
	var stderr bytes.Buffer
	if w := ProgressLinesWriter(true, &stderr); w != nil {
		t.Error("com stdout em TTY não deve haver linhas no stderr")
	}
	if w := ProgressLinesWriter(false, &stderr); w != &stderr {
		t.Error("fora do TTY as linhas vão para o stderr")
	}
}
