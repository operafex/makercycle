package main

import (
	"bufio"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/manualreview"
	"github.com/operafex/makercycle/internal/telemetry"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Modo de revisão manual (-manual) — primitivas puras de manual_review.go
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: MR-T1..MR-T4)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 1 — normalizeManualArgs
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 2 — pauseForManualReview
// ---------------------------------------------------------------------------

func runPause(t *testing.T, input string) (string, string, string, error) {
	t.Helper()
	var out strings.Builder
	action, fb, err := manualreview.PauseForReview("E1", "PLAN", ".makercycle/state/PLAN.md", strings.NewReader(input), &out)
	return action, fb, out.String(), err
}

// MR-T2-H1: a pausa mostra etapa, artefato e todas as opções.
func TestPauseForManualReviewShowsStageArtifactAndOptions(t *testing.T) {
	_, _, out, err := runPause(t, "\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"E1", "PLAN", ".makercycle/state/PLAN.md", "[Enter]", "[c]", "[r]", "[s]", "[q]"} {
		if !strings.Contains(out, want) {
			t.Errorf("saída da pausa sem %q:\n%s", want, out)
		}
	}
}

// MR-T2-H2..H6 / E1..E4: mapeamento das teclas para ações.
func TestPauseForManualReviewActions(t *testing.T) {
	cases := []struct {
		name, input, action, feedback string
	}{
		{"H2 Enter continua", "\n", manualreview.ActionContinue, ""},
		{"H3 c continua", "c\n", manualreview.ActionContinue, ""},
		{"H4 r com feedback", "r\n  cubra o caso de erro  \n", manualreview.ActionRedo, "cubra o caso de erro"},
		{"H5 s salva", "s\n", manualreview.ActionSave, ""},
		{"H6 q aborta", "q\n", manualreview.ActionAbort, ""},
		{"E1 maiúscula e espaços", "  C  \n", manualreview.ActionContinue, ""},
		{"E2 c sem quebra de linha antes do EOF", "c", manualreview.ActionContinue, ""},
		{"E3 r com feedback vazio", "r\n\n", manualreview.ActionRedo, ""},
		{"E4 r seguido de EOF", "r\n", manualreview.ActionRedo, ""},
		{"E5 Q maiúsculo", "Q\n", manualreview.ActionAbort, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			action, fb, _, err := runPause(t, c.input)
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if action != c.action || fb != c.feedback {
				t.Errorf("(%q) = (%q, %q); want (%q, %q)", c.input, action, fb, c.action, c.feedback)
			}
		})
	}
}

// MR-T2-E5: opção inválida é recusada com aviso e a pergunta é repetida.
func TestPauseForManualReviewRepromptsOnInvalidOption(t *testing.T) {
	action, _, out, err := runPause(t, "x\nrefazer\ns\n")
	if err != nil {
		t.Fatal(err)
	}
	if action != manualreview.ActionSave {
		t.Errorf("action = %q; want %q", action, manualreview.ActionSave)
	}
	if strings.Count(out, "Opção inválida") != 2 {
		t.Errorf("esperado 2 avisos de opção inválida:\n%s", out)
	}
}

// MR-T2-X1..X3: EOF sem resposta válida => erro claro de terminal não interativo.
func TestPauseForManualReviewEOFIsNonInteractiveError(t *testing.T) {
	for name, input := range map[string]string{"X1 EOF imediato": "", "X2 inválida e EOF": "x\n"} {
		t.Run(name, func(t *testing.T) {
			action, _, _, err := runPause(t, input)
			if err == nil {
				t.Fatalf("esperado erro em EOF, veio action %q", action)
			}
			if !errors.Is(err, manualreview.ErrNonInteractive) {
				t.Errorf("erro deve envolver errManualNonInteractive: %v", err)
			}
			if !strings.Contains(err.Error(), "-manual") || !strings.Contains(err.Error(), "terminal interativo") {
				t.Errorf("mensagem deve citar -manual e terminal interativo: %q", err.Error())
			}
			if action != "" {
				t.Errorf("action em erro deve ser vazia, veio %q", action)
			}
		})
	}
	if _, _, err := manualreview.PauseForReview("E1", "PLAN", "x", nil, nil); !errors.Is(err, manualreview.ErrNonInteractive) {
		t.Errorf("X3 reader nil deve devolver errManualNonInteractive, veio %v", err)
	}
}

// ---------------------------------------------------------------------------
// Task 3 — metadados das etapas, feedback, retomada e precedência do modo
// ---------------------------------------------------------------------------

// MR-T3-H6: constantes de status e código de saída.
func TestManualConstants(t *testing.T) {
	if manualreview.AbortStatus != "ABORTED" {
		t.Errorf("manualAbortStatus = %q; want ABORTED", manualreview.AbortStatus)
	}
	if manualreview.SaveStatus != "MANUAL_PAUSED" {
		t.Errorf("manualSaveStatus = %q; want MANUAL_PAUSED", manualreview.SaveStatus)
	}
	if manualreview.ExitAbort != 6 {
		t.Errorf("exitManualAbort = %d; want 6", manualreview.ExitAbort)
	}
	for _, code := range []int{0, 1, exitSpecRejected, 3, 4, exitQuota} {
		if manualreview.ExitAbort == code {
			t.Errorf("exitManualAbort colide com o código %d", code)
		}
	}
	got := []string{manualreview.ActionContinue, manualreview.ActionRedo, manualreview.ActionSave, manualreview.ActionAbort}
	if !reflect.DeepEqual(got, []string{"continue", "redo", "save", "abort"}) {
		t.Errorf("ações = %q", got)
	}
}

// ---------------------------------------------------------------------------
// Task 4 — manualReviewer.Review (laço executar → pausar → refazer)
// ---------------------------------------------------------------------------

type fakeStage struct {
	feedbacks []string
	results   []bool // resultado de cada execução; ausente => true
}

func (f *fakeStage) run(feedback string) bool {
	f.feedbacks = append(f.feedbacks, feedback)
	if i := len(f.feedbacks) - 1; i < len(f.results) {
		return f.results[i]
	}
	return true
}

func newReviewer(enabled bool, input string, out *strings.Builder) manualreview.Reviewer {
	return manualreview.Reviewer{Enabled: enabled, In: bufio.NewReader(strings.NewReader(input)), Out: out, DocsDir: "docs"}
}

// MR-T4-H1: desligado => executa uma vez sem feedback, não pausa e não lê o stdin.
func TestManualReviewerDisabledRunsOnceWithoutPausing(t *testing.T) {
	var out strings.Builder
	f := &fakeStage{}
	action, err := newReviewer(false, "q\n", &out).Review("E3", f.run)
	if err != nil || action != manualreview.ActionContinue {
		t.Fatalf("Review desligado = (%q, %v)", action, err)
	}
	if !reflect.DeepEqual(f.feedbacks, []string{""}) {
		t.Errorf("execuções = %q; want [\"\"]", f.feedbacks)
	}
	if out.Len() != 0 {
		t.Errorf("modo automático não deve imprimir a pausa:\n%s", out.String())
	}
}

// MR-T4-H2..H4: continue, save e abort são devolvidos ao chamador após uma execução.
func TestManualReviewerReturnsFinalAction(t *testing.T) {
	for input, want := range map[string]string{"c\n": manualreview.ActionContinue, "s\n": manualreview.ActionSave, "q\n": manualreview.ActionAbort} {
		var out strings.Builder
		f := &fakeStage{}
		action, err := newReviewer(true, input, &out).Review("E4B", f.run)
		if err != nil || action != want {
			t.Errorf("entrada %q: (%q, %v); want %q", input, action, err, want)
		}
		if len(f.feedbacks) != 1 {
			t.Errorf("entrada %q: %d execuções; want 1", input, len(f.feedbacks))
		}
		if !strings.Contains(out.String(), "VERIFY: HARDEN") || !strings.Contains(out.String(), ".makercycle/state/SECURITY_REPORT.md") {
			t.Errorf("pausa da E4B sem rótulo/artefato:\n%s", out.String())
		}
	}
}

// MR-T4-H5: [r] reexecuta a etapa com o feedback informado; o feedback de cada rodada substitui o anterior.
func TestManualReviewerRedoRerunsWithFeedback(t *testing.T) {
	var out strings.Builder
	f := &fakeStage{}
	action, err := newReviewer(true, "r\nmais testes\nr\n\nc\n", &out).Review("E1", f.run)
	if err != nil || action != manualreview.ActionContinue {
		t.Fatalf("Review = (%q, %v)", action, err)
	}
	if want := []string{"", "mais testes", ""}; !reflect.DeepEqual(f.feedbacks, want) {
		t.Errorf("feedbacks = %q; want %q", f.feedbacks, want)
	}
}

// MR-T4-E1/E2: falha da etapa (run=false) não pausa — inclusive após um [r].
func TestManualReviewerSkipsPauseWhenStageFails(t *testing.T) {
	var out strings.Builder
	f := &fakeStage{results: []bool{false}}
	if action, err := newReviewer(true, "q\n", &out).Review("E3", f.run); err != nil || action != manualreview.ActionContinue {
		t.Errorf("falha na 1ª execução: (%q, %v); want continue", action, err)
	}
	if out.Len() != 0 {
		t.Errorf("falha não deve abrir a pausa:\n%s", out.String())
	}

	out.Reset()
	f = &fakeStage{results: []bool{true, false}}
	if action, err := newReviewer(true, "r\nx\nq\n", &out).Review("E3", f.run); err != nil || action != manualreview.ActionContinue {
		t.Errorf("falha após redo: (%q, %v); want continue", action, err)
	}
	if len(f.feedbacks) != 2 {
		t.Errorf("execuções = %d; want 2", len(f.feedbacks))
	}
}

// MR-T4-X1/X2: EOF na pausa e código de etapa desconhecido viram erro.
func TestManualReviewerErrors(t *testing.T) {
	var out strings.Builder
	f := &fakeStage{}
	if _, err := newReviewer(true, "", &out).Review("E2", f.run); !errors.Is(err, manualreview.ErrNonInteractive) {
		t.Errorf("EOF: erro = %v; want errManualNonInteractive", err)
	}
	f = &fakeStage{}
	if _, err := newReviewer(true, "c\n", &out).Review("E7", f.run); err == nil {
		t.Errorf("etapa desconhecida deveria falhar")
	}
	if len(f.feedbacks) != 0 {
		t.Errorf("etapa desconhecida não deve executar run")
	}
}

// ---------------------------------------------------------------------------
// Task 5 — E0 SCAN: manualScoutRunner e telemetria ABORTED do -setup
// ---------------------------------------------------------------------------

// garante em tempo de compilação a assinatura do runner com feedback.
var _ manualreview.ScoutFeedbackRunner = runScoutAgentWithFeedback

// MR-T5-H5: -setup abortado com [q] grava FinalStatus ABORTED em runs.csv.
func TestSetupTelemetryFinishAbortedStatus(t *testing.T) {
	testutil.ChdirTemp(t)
	now, _ := fakeClock(setupT0)
	tel := telemetry.NewSetup("opus", now)
	if got := tel.Finish("Go", fmt.Errorf("etapa 0: %w", manualreview.ErrAborted)); got != manualreview.AbortStatus {
		t.Fatalf("Finish(errManualAborted) = %q; want %q", got, manualreview.AbortStatus)
	}
	rows := testutil.ReadCSV(t, runsPathT())
	last := rows[len(rows)-1]
	if last[9] != manualreview.AbortStatus {
		t.Errorf("FinalStatus em runs.csv = %q; want %q", last[9], manualreview.AbortStatus)
	}
}
