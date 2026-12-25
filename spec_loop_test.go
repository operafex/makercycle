package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// ---------------------------------------------------------------------------
// Task 1 — decideSpecLoop / specRevisionWarning / specAbortNote
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 2 — buildPlannerPrompt / buildCriticPrompt
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 3 — runSpecLoop(cfg, deps)
// ---------------------------------------------------------------------------

const (
	reviewApproved = "SPEC_STATUS: APPROVED\n"
	reviewRevision = "SPEC_STATUS: REVISION_REQUIRED\n- ajuste X\n"
)

// specHarness registra as chamadas feitas pelo loop e devolve respostas roteirizadas.
type specHarness struct {
	plannerReplies []projectsetup.AgentResult
	criticReplies  []projectsetup.AgentResult
	reviews        []string
	reviewErr      error

	plannerCalls []int
	criticCalls  []int
	clearCalls   int
	events       []string // sequência: P<n>, C<n>, clear, read
	out          bytes.Buffer
}

func (h *specHarness) deps() cycle.SpecLoopDeps {
	return cycle.SpecLoopDeps{
		RunPlanner: func(a int) projectsetup.AgentResult {
			h.plannerCalls = append(h.plannerCalls, a)
			h.events = append(h.events, "P")
			i := len(h.plannerCalls) - 1
			if i < len(h.plannerReplies) {
				return h.plannerReplies[i]
			}
			return projectsetup.AgentResult{}
		},
		RunCritic: func(a int) projectsetup.AgentResult {
			h.criticCalls = append(h.criticCalls, a)
			h.events = append(h.events, "C")
			i := len(h.criticCalls) - 1
			if i < len(h.criticReplies) {
				return h.criticReplies[i]
			}
			return projectsetup.AgentResult{}
		},
		ClearReview: func() {
			h.clearCalls++
			h.events = append(h.events, "clear")
		},
		ReadReview: func() (string, error) {
			h.events = append(h.events, "read")
			if h.reviewErr != nil {
				return "", h.reviewErr
			}
			i := len(h.criticCalls) - 1
			if i >= 0 && i < len(h.reviews) {
				return h.reviews[i], nil
			}
			return "", nil
		},
		Out: &h.out,
	}
}

func tok(in, out int) core.TokenStats {
	return core.TokenStats{Input: in, Output: out, Total: in + out}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRunSpecLoopApprovedFirstRound(t *testing.T) {
	h := &specHarness{
		plannerReplies: []projectsetup.AgentResult{{Stats: tok(100, 10)}},
		criticReplies:  []projectsetup.AgentResult{{Stats: tok(20, 2)}},
		reviews:        []string{reviewApproved},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopApproved {
		t.Fatalf("Status = %v, esperava specLoopApproved", got.Status)
	}
	if got.Attempts != 1 {
		t.Errorf("Attempts = %d, esperava 1", got.Attempts)
	}
	if !equalInts(h.plannerCalls, []int{1}) || !equalInts(h.criticCalls, []int{1}) {
		t.Errorf("chamadas planner=%v critic=%v, esperava [1] e [1]", h.plannerCalls, h.criticCalls)
	}
	if got.Tokens != tok(120, 12) {
		t.Errorf("Tokens = %+v, esperava %+v", got.Tokens, tok(120, 12))
	}
	if got.Review != reviewApproved {
		t.Errorf("Review = %q", got.Review)
	}
	if strings.Contains(h.out.String(), "[AVISO]") {
		t.Errorf("aprovação na 1ª rodada não deve emitir aviso: %q", h.out.String())
	}
}

func TestRunSpecLoopRevisionThenApproved(t *testing.T) {
	h := &specHarness{
		plannerReplies: []projectsetup.AgentResult{{Stats: tok(100, 10)}, {Stats: tok(50, 5)}},
		criticReplies:  []projectsetup.AgentResult{{Stats: tok(20, 2)}, {Stats: tok(30, 3)}},
		reviews:        []string{reviewRevision, reviewApproved},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopApproved || got.Attempts != 2 {
		t.Fatalf("Status=%v Attempts=%d, esperava aprovado na tentativa 2", got.Status, got.Attempts)
	}
	if !equalInts(h.plannerCalls, []int{1, 2}) || !equalInts(h.criticCalls, []int{1, 2}) {
		t.Errorf("chamadas planner=%v critic=%v, esperava [1 2] e [1 2]", h.plannerCalls, h.criticCalls)
	}
	if got.Tokens != tok(200, 20) {
		t.Errorf("Tokens = %+v, esperava soma de todas as rodadas %+v", got.Tokens, tok(200, 20))
	}
	wantMsg := "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)...\n"
	if h.out.String() != wantMsg {
		t.Errorf("saída = %q, esperava %q", h.out.String(), wantMsg)
	}
}

func TestRunSpecLoopStartStage2SkipsPlannerOnlyInFirstRound(t *testing.T) {
	h := &specHarness{
		reviews: []string{reviewRevision, reviewApproved},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 2, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopApproved || got.Attempts != 2 {
		t.Fatalf("Status=%v Attempts=%d", got.Status, got.Attempts)
	}
	if !equalInts(h.plannerCalls, []int{2}) {
		t.Errorf("PLANNER deve rodar só a partir da 2ª rodada quando StartStage=2; chamadas=%v", h.plannerCalls)
	}
	if !equalInts(h.criticCalls, []int{1, 2}) {
		t.Errorf("critic=%v, esperava [1 2]", h.criticCalls)
	}
}

func TestRunSpecLoopExhaustsAttempts(t *testing.T) {
	h := &specHarness{
		plannerReplies: []projectsetup.AgentResult{{Stats: tok(1, 1)}, {Stats: tok(1, 1)}, {Stats: tok(1, 1)}},
		criticReplies:  []projectsetup.AgentResult{{Stats: tok(1, 1)}, {Stats: tok(1, 1)}, {Stats: tok(1, 1)}},
		reviews:        []string{reviewRevision, reviewRevision, reviewRevision},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopRejected {
		t.Fatalf("Status = %v, esperava specLoopRejected", got.Status)
	}
	if got.Attempts != 3 {
		t.Errorf("Attempts = %d, esperava 3", got.Attempts)
	}
	if len(h.plannerCalls) != 3 || len(h.criticCalls) != 3 {
		t.Errorf("planner=%v critic=%v, esperava 3 rodadas", h.plannerCalls, h.criticCalls)
	}
	if got.Tokens != tok(6, 6) {
		t.Errorf("Tokens = %+v, esperava %+v", got.Tokens, tok(6, 6))
	}
	want := "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/3)...\n" +
		"[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 3/3)...\n"
	if h.out.String() != want {
		t.Errorf("avisos = %q, esperava %q (sem aviso após a última tentativa)", h.out.String(), want)
	}
	if got.Review != reviewRevision {
		t.Errorf("Review deve ser o último parecer lido: %q", got.Review)
	}
}

func TestRunSpecLoopMaxOneRejectsWithoutWarning(t *testing.T) {
	h := &specHarness{reviews: []string{reviewRevision}}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 1}, h.deps())
	if got.Status != cycle.SpecLoopRejected || got.Attempts != 1 {
		t.Fatalf("Status=%v Attempts=%d, esperava rejeitado na tentativa 1", got.Status, got.Attempts)
	}
	if h.out.Len() != 0 {
		t.Errorf("não deve haver aviso de reexecução: %q", h.out.String())
	}
}

func TestRunSpecLoopNonPositiveMaxAttemptsMeansOneRound(t *testing.T) {
	for _, max := range []int{0, -2} {
		h := &specHarness{reviews: []string{reviewRevision, reviewApproved}}
		got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: max}, h.deps())
		if got.Status != cycle.SpecLoopRejected || got.Attempts != 1 {
			t.Errorf("max=%d: Status=%v Attempts=%d, esperava 1 rodada rejeitada", max, got.Status, got.Attempts)
		}
		if len(h.plannerCalls) != 1 || len(h.criticCalls) != 1 {
			t.Errorf("max=%d: planner=%v critic=%v", max, h.plannerCalls, h.criticCalls)
		}
	}
}

func TestRunSpecLoopClearsReviewBeforeEachCritic(t *testing.T) {
	h := &specHarness{reviews: []string{reviewRevision, reviewApproved}}
	cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	want := []string{"P", "clear", "C", "read", "P", "clear", "C", "read"}
	if strings.Join(h.events, ",") != strings.Join(want, ",") {
		t.Errorf("ordem = %v, esperava %v", h.events, want)
	}
}

func TestRunSpecLoopNilClearReviewIsAllowed(t *testing.T) {
	h := &specHarness{reviews: []string{reviewApproved}}
	d := h.deps()
	d.ClearReview = nil
	if got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, d); got.Status != cycle.SpecLoopApproved {
		t.Errorf("Status = %v com ClearReview nil", got.Status)
	}
}

func TestRunSpecLoopNilOutIsAllowed(t *testing.T) {
	h := &specHarness{reviews: []string{reviewRevision, reviewApproved}}
	d := h.deps()
	d.Out = nil
	if got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, d); got.Status != cycle.SpecLoopApproved {
		t.Errorf("Status = %v com Out nil", got.Status)
	}
}

func TestRunSpecLoopPlannerQuotaStopsLoop(t *testing.T) {
	h := &specHarness{
		plannerReplies: []projectsetup.AgentResult{{Stats: tok(10, 1)}, {Stats: tok(5, 0), Quota: true, HasReset: true}},
		criticReplies:  []projectsetup.AgentResult{{Stats: tok(2, 2)}},
		reviews:        []string{reviewRevision},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopQuota {
		t.Fatalf("Status = %v, esperava specLoopQuota", got.Status)
	}
	if got.Stage != 1 || got.Attempts != 2 {
		t.Errorf("Stage=%d Attempts=%d, esperava Stage 1 / Attempts 2", got.Stage, got.Attempts)
	}
	if !got.Result.Quota || !got.Result.HasReset {
		t.Errorf("Result deve ser o AgentResult da cota: %+v", got.Result)
	}
	if len(h.criticCalls) != 1 {
		t.Errorf("CRITIC não deve rodar após cota no PLANNER: %v", h.criticCalls)
	}
	if got.Tokens != tok(17, 3) {
		t.Errorf("Tokens = %+v, esperava incluir a rodada interrompida %+v", got.Tokens, tok(17, 3))
	}
}

func TestRunSpecLoopCriticQuotaStopsLoop(t *testing.T) {
	h := &specHarness{
		plannerReplies: []projectsetup.AgentResult{{Stats: tok(10, 1)}},
		criticReplies:  []projectsetup.AgentResult{{Stats: tok(3, 0), Quota: true}},
	}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopQuota || got.Stage != 2 || got.Attempts != 1 {
		t.Fatalf("Status=%v Stage=%d Attempts=%d, esperava cota na Etapa 2 / tentativa 1", got.Status, got.Stage, got.Attempts)
	}
	if got.Tokens != tok(13, 1) {
		t.Errorf("Tokens = %+v", got.Tokens)
	}
	for _, e := range h.events {
		if e == "read" {
			t.Errorf("SPEC_REVIEW não deve ser lido após cota do CRITIC: %v", h.events)
		}
	}
}

func TestRunSpecLoopPlannerErrorFails(t *testing.T) {
	boom := errors.New("exit status 1")
	h := &specHarness{plannerReplies: []projectsetup.AgentResult{{Stats: tok(1, 0), Err: boom}}}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopFailed || got.Stage != 1 {
		t.Fatalf("Status=%v Stage=%d, esperava falha na Etapa 1", got.Status, got.Stage)
	}
	if !errors.Is(got.Err, boom) {
		t.Errorf("Err = %v, esperava envolver %v", got.Err, boom)
	}
	if len(h.criticCalls) != 0 {
		t.Errorf("CRITIC não deve rodar após falha do PLANNER")
	}
	if got.Tokens != tok(1, 0) {
		t.Errorf("Tokens = %+v", got.Tokens)
	}
}

func TestRunSpecLoopCriticErrorFails(t *testing.T) {
	boom := errors.New("exit status 2")
	h := &specHarness{criticReplies: []projectsetup.AgentResult{{Err: boom}}}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopFailed || got.Stage != 2 || !errors.Is(got.Err, boom) {
		t.Fatalf("Status=%v Stage=%d Err=%v, esperava falha na Etapa 2", got.Status, got.Stage, got.Err)
	}
}

func TestRunSpecLoopMissingReviewFails(t *testing.T) {
	h := &specHarness{reviewErr: errors.New("no such file")}
	got := cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 3}, h.deps())
	if got.Status != cycle.SpecLoopFailed || got.Stage != 2 {
		t.Fatalf("Status=%v Stage=%d, esperava falha na Etapa 2", got.Status, got.Stage)
	}
	if got.Err == nil || !strings.Contains(got.Err.Error(), "SPEC_REVIEW.md") {
		t.Errorf("Err deve citar SPEC_REVIEW.md: %v", got.Err)
	}
	if len(h.plannerCalls) != 1 {
		t.Errorf("sem parecer não deve haver nova rodada: planner=%v", h.plannerCalls)
	}
}

func TestRunSpecLoopWarningGoesToRunLog(t *testing.T) {
	closeLog := withTestRunLog(t)
	h := &specHarness{reviews: []string{reviewRevision, reviewApproved}}
	cycle.RunSpecLoop(cycle.SpecLoopConfig{StartStage: 1, MaxAttempts: 2}, h.deps())
	logContent := closeLog()
	if !strings.Contains(logContent, "[AVISO] CRITIC solicitou revisão. Reexecutando Etapa 1 (Tentativa 2/2)...") {
		t.Errorf("aviso deve ir para o log de execução:\n%s", logContent)
	}
}
