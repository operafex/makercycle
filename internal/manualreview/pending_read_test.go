package manualreview

import (
	"bufio"
	"io"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/projectsetup"
)

// ---------------------------------------------------------------------------
// Leitura direta depois de um prompt que expirou, no mesmo bufio.Reader (LP-*). Rode com -race.
// ---------------------------------------------------------------------------

// expiredReader devolve um reader cujo menu de stack expirou `times` vezes, com uma leitura ainda pendente.
func expiredReader(t *testing.T, times int) (*bufio.Reader, *io.PipeWriter) {
	t.Helper()
	orig := projectsetup.DefaultPromptTimeout
	projectsetup.DefaultPromptTimeout = 30 * time.Millisecond
	t.Cleanup(func() { projectsetup.DefaultPromptTimeout = orig })
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close(); _ = r.Close() })
	reader := bufio.NewReader(r)
	for i := 0; i < times; i++ {
		if _, ok, err := projectsetup.SelectStackPreset(reader, io.Discard); ok || err != nil {
			t.Fatalf("sem entrada, o menu deve expirar: ok=%v err=%v", ok, err)
		}
	}
	return reader, w
}

// typeAndClose digita o texto e fecha a entrada: uma linha perdida vira EOF, e o teste falha em vez de travar. A espera
// deixa a leitura pendente terminar antes da leitura direta; o caso simultâneo está em LP-H4.
func typeAndClose(w *io.PipeWriter, text string) {
	if text != "" {
		_, _ = io.WriteString(w, text)
	}
	_ = w.Close()
	time.Sleep(20 * time.Millisecond)
}

// LP-H1 e LP-H2 (critério 2): a linha digitada depois do timeout chega à pausa do -manual, uma vez e na ordem.
func TestPauseForReviewReceivesLineAfterExpiredPrompt(t *testing.T) {
	type step struct{ action, feedback string }
	for name, tc := range map[string]struct {
		expired int
		input   string
		want    []step
	}{
		"uma linha":               {1, "s\n", []step{{ActionSave, ""}}},
		"dois prompts expirados":  {2, "s\n", []step{{ActionSave, ""}}},
		"refazer com feedback":    {1, "r\nmais testes\nc\nq\n", []step{{ActionRedo, "mais testes"}, {ActionContinue, ""}, {ActionAbort, ""}}},
		"inválida e depois q":     {1, "z\nq\n", []step{{ActionAbort, ""}}},
		"última linha sem quebra": {1, "q", []step{{ActionAbort, ""}}},
	} {
		t.Run(name, func(t *testing.T) {
			reader, w := expiredReader(t, tc.expired)
			typeAndClose(w, tc.input)
			for i, want := range tc.want {
				action, feedback, err := PauseForReview("E1", "PLAN", "PLAN.md", reader, io.Discard)
				if err != nil || action != want.action || feedback != want.feedback {
					t.Fatalf("pausa %d = (%q, %q, %v); want %+v", i+1, action, feedback, err, want)
				}
			}
			if action, _, err := PauseForReview("E1", "PLAN", "PLAN.md", reader, io.Discard); err != ErrNonInteractive {
				t.Errorf("nenhuma linha pode chegar duas vezes: ação %q, err=%v", action, err)
			}
		})
	}
}

// LP-X1: se a entrada termina com a leitura pendente, a pausa informa que não há terminal.
func TestPauseForReviewEOFAfterExpiredPrompt(t *testing.T) {
	reader, w := expiredReader(t, 1)
	typeAndClose(w, "")
	if action, _, err := PauseForReview("E1", "PLAN", "PLAN.md", reader, io.Discard); err != ErrNonInteractive {
		t.Errorf("ação %q, err=%v; want ErrNonInteractive", action, err)
	}
}

// LP-E1: depois de uma leitura direta, os prompts com timeout continuam na linha seguinte.
func TestPromptContinuesAfterDirectRead(t *testing.T) {
	reader, w := expiredReader(t, 1)
	typeAndClose(w, "c\n5\n")
	if action, _, err := PauseForReview("E1", "PLAN", "PLAN.md", reader, io.Discard); err != nil || action != ActionContinue {
		t.Fatalf("pausa = %q, %v; want continue", action, err)
	}
	if got, ok := projectsetup.PromptWithTimeoutFrom(reader, io.Discard, "? ", 5*time.Second); !ok || got != "5" {
		t.Errorf("prompt = (%q, %v); want 5", got, ok)
	}
}

// LP-H4: a pausa já está à espera quando a linha é digitada. A leitura pendente e a direta não disputam o reader.
func TestPauseForReviewWaitsOnPendingRead(t *testing.T) {
	reader, w := expiredReader(t, 1)
	type result struct {
		action string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		action, _, err := PauseForReview("E1", "PLAN", "PLAN.md", reader, io.Discard)
		done <- result{action, err}
	}()
	time.Sleep(20 * time.Millisecond)
	if _, err := io.WriteString(w, "s\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || got.action != ActionSave {
			t.Errorf("pausa = %+v; want save", got)
		}
	case <-time.After(2 * time.Second):
		t.Error("a linha digitada foi para a leitura pendente e se perdeu")
	}
}
