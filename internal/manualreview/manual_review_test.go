package manualreview

import (
	"bufio"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

// MR-T1-H1..H3 / E1..E6: -manual é movido para logo após o nome do programa, em qualquer posição.
func TestNormalizeManualArgs(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"H1 -task valor -manual", []string{"mc", "-task", "fazer x", "-manual"}, []string{"mc", "-manual", "-task", "fazer x"}},
		{"H2 -task -manual valor", []string{"mc", "-task", "-manual", "fazer x"}, []string{"mc", "-manual", "-task", "fazer x"}},
		{"H3 -resume -manual", []string{"mc", "-resume", "-manual"}, []string{"mc", "-manual", "-resume"}},
		{"E1 já na frente", []string{"mc", "-manual", "-task", "x"}, []string{"mc", "-manual", "-task", "x"}},
		{"E2 sem -manual", []string{"mc", "-task", "x", "-ref", "a.md"}, []string{"mc", "-task", "x", "-ref", "a.md"}},
		{"E3 --manual e -manual=false", []string{"mc", "-task", "x", "--manual", "-manual=false"}, []string{"mc", "--manual", "-manual=false", "-task", "x"}},
		{"E4 após -- não é tocado", []string{"mc", "-task", "x", "--", "-manual"}, []string{"mc", "-task", "x", "--", "-manual"}},
		{"E5 -task=-manual é valor", []string{"mc", "-task=-manual"}, []string{"mc", "-task=-manual"}},
		{"E6 só o programa", []string{"mc"}, []string{"mc"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := NormalizeArgs(c.in); !reflect.DeepEqual(got, c.want) {
				t.Errorf("normalizeManualArgs(%q) = %q; want %q", c.in, got, c.want)
			}
		})
	}
}

// MR-T1-E7: entrada vazia/nil não entra em pânico e não altera o slice original.
func TestNormalizeManualArgsDoesNotMutateInput(t *testing.T) {
	if got := NormalizeArgs(nil); len(got) != 0 {
		t.Errorf("nil deve devolver vazio, veio %q", got)
	}
	in := []string{"mc", "-task", "x", "-manual"}
	orig := append([]string(nil), in...)
	_ = NormalizeArgs(in)
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("o slice de entrada foi alterado: %q", in)
	}
}

// MR-T2-E6: um *bufio.Reader compartilhado entre pausas não perde linhas (reuso sem rebuffer).
func TestPauseForManualReviewReusesBufioReader(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("r\nmais testes\nc\nq\n"))
	var out strings.Builder
	steps := []struct{ action, fb string }{
		{ActionRedo, "mais testes"},
		{ActionContinue, ""},
		{ActionAbort, ""},
	}
	for i, want := range steps {
		action, fb, err := PauseForReview("E3", "MAKE", "git diff", r, &out)
		if err != nil || action != want.action || fb != want.fb {
			t.Fatalf("pausa %d = (%q, %q, %v); want (%q, %q, nil)", i+1, action, fb, err, want.action, want.fb)
		}
	}
}

// MR-T2-E7: out nil não entra em pânico.
func TestPauseForManualReviewNilWriter(t *testing.T) {
	if action, _, err := PauseForReview("E1", "PLAN", "x", strings.NewReader("c\n"), nil); err != nil || action != ActionContinue {
		t.Errorf("out nil: (%q, %v)", action, err)
	}
}

// MR-T3-H1/E1: rótulo e artefato de cada etapa.
func TestManualStageLabelAndArtifactHint(t *testing.T) {
	cases := []struct{ code, label, hint string }{
		{"E0", "SCAN", "wiki/PROJECT_CONTEXT.md"},
		{"E1", "PLAN", ".makercycle/state/PLAN.md"},
		{"E2", "CHALLENGE", ".makercycle/state/SPEC_REVIEW.md"},
		{"E3", "MAKE", "git diff"},
		{"E4A", "VERIFY: CHECK", ".makercycle/state/VERIFY_REPORT.md"},
		{"E4B", "VERIFY: HARDEN", ".makercycle/state/SECURITY_REPORT.md"},
		{"E9", "", ""},
	}
	for _, c := range cases {
		if got := manualStageLabel(c.code); got != c.label {
			t.Errorf("manualStageLabel(%q) = %q; want %q", c.code, got, c.label)
		}
		if got := manualArtifactHint(c.code, "wiki"); got != c.hint {
			t.Errorf("manualArtifactHint(%q) = %q; want %q", c.code, got, c.hint)
		}
	}
	if got := manualArtifactHint("E0", ""); got != "docs/PROJECT_CONTEXT.md" {
		t.Errorf("E0 com docsDir vazio = %q; want docs/PROJECT_CONTEXT.md", got)
	}
}

// MR-T3-H2/E2: feedback anexado ao prompt; vazio mantém o prompt intacto.
func TestAppendManualFeedback(t *testing.T) {
	if got := AppendFeedback("PROMPT", "  foco no erro 404 "); got != "PROMPT "+FeedbackMarker+" foco no erro 404" {
		t.Errorf("appendManualFeedback = %q", got)
	}
	if got := AppendFeedback("PROMPT", "   "); got != "PROMPT" {
		t.Errorf("feedback em branco deve manter o prompt, veio %q", got)
	}
	if !strings.Contains(FeedbackMarker, "-manual") {
		t.Errorf("o marcador deve citar o modo -manual: %q", FeedbackMarker)
	}
}

// MR-T3-H3/E3/X1: etapa de retomada após [s].
func TestManualResumeStage(t *testing.T) {
	cases := []struct {
		code     string
		approved bool
		want     int
	}{
		{"E1", false, 2},
		{"E2", true, 3},
		{"E2", false, 1},
		{"E3", false, 4},
		{"E4A", false, 4},
		{"E4B", false, 5},
	}
	for _, c := range cases {
		got, err := ResumeStage(c.code, c.approved)
		if err != nil || got != c.want {
			t.Errorf("manualResumeStage(%q, %v) = (%d, %v); want %d", c.code, c.approved, got, err, c.want)
		}
	}
	for _, code := range []string{"E0", "E5", ""} {
		if _, err := ResumeStage(code, true); err == nil {
			t.Errorf("manualResumeStage(%q) deveria falhar", code)
		}
	}
}

// MR-T3-H4: o -manual explícito sobrepõe o estado salvo; sem flag, vale o salvo.
func TestResolveManualMode(t *testing.T) {
	cases := []struct{ saved, flagValue, flagSet, want bool }{
		{false, false, false, false},
		{true, false, false, true},
		{false, true, true, true},
		{true, false, true, false},
	}
	for _, c := range cases {
		if got := ResolveMode(c.saved, c.flagValue, c.flagSet); got != c.want {
			t.Errorf("resolveManualMode(%v, %v, %v) = %v; want %v", c.saved, c.flagValue, c.flagSet, got, c.want)
		}
	}
}

// MR-T3-H5/E4: após [c] na 4A, o resultado é relido do VERIFY_REPORT.md (edições manuais valem).
func TestVerifyReportPassed(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/VERIFY_REPORT.md"
	if got := VerifyReportPassed(p, true); got != true {
		t.Errorf("arquivo ausente deve devolver o fallback (true)")
	}
	testutil.WriteTestFile(t, p, "# Relatório\nALL_CHECKS_PASSED\n")
	if !VerifyReportPassed(p, false) {
		t.Errorf("relatório com ALL_CHECKS_PASSED deve passar")
	}
	testutil.WriteTestFile(t, p, "# Relatório\nFALHOU\n")
	if VerifyReportPassed(p, true) {
		t.Errorf("relatório sem ALL_CHECKS_PASSED não deve passar")
	}
}

type fakeScoutCall struct{ docsDir, feedback string }

func fakeScoutBase(calls *[]fakeScoutCall, errs ...error) ScoutFeedbackRunner {
	return func(scout core.AgentBinding, docsDir, existingDocs, detectedName string, jsonMetrics bool, feedback string) (core.TokenStats, error) {
		*calls = append(*calls, fakeScoutCall{docsDir, feedback})
		var err error
		if i := len(*calls) - 1; i < len(errs) {
			err = errs[i]
		}
		return core.TokenStats{Input: 10, Output: 5, Total: 15}, err
	}
}

// MR-T5-H1..H4: continue/save devolvem nil; redo soma os tokens; abort devolve errManualAborted.
func TestManualScoutRunner(t *testing.T) {
	cases := []struct {
		name, input string
		calls       int
		abort       bool
	}{
		{"H1 continue", "c\n", 1, false},
		{"H2 save", "s\n", 1, false},
		{"H3 redo", "r\nleia o wiki\nc\n", 2, false},
		{"H4 abort", "q\n", 1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var calls []fakeScoutCall
			var out strings.Builder
			m := Reviewer{Enabled: true, In: bufio.NewReader(strings.NewReader(c.input)), Out: &out}
			run := WrapScout(m, fakeScoutBase(&calls))
			stats, err := run(core.AgentBinding{}, "wiki", "", "Go", true)
			if c.abort != errors.Is(err, ErrAborted) || (!c.abort && err != nil) {
				t.Fatalf("erro = %v (abort esperado: %v)", err, c.abort)
			}
			if len(calls) != c.calls || stats.Total != 15*c.calls {
				t.Errorf("chamadas = %d, tokens = %d; want %d e %d", len(calls), stats.Total, c.calls, 15*c.calls)
			}
			if c.calls == 2 && calls[1].feedback != "leia o wiki" {
				t.Errorf("feedback do redo = %q", calls[1].feedback)
			}
			if !strings.Contains(out.String(), "wiki/PROJECT_CONTEXT.md") {
				t.Errorf("a pausa da E0 deve apontar <docsDir>/PROJECT_CONTEXT.md do argumento:\n%s", out.String())
			}
		})
	}
}

// MR-T5-X1: erro do SCOUT é devolvido sem pausar.
func TestManualScoutRunnerPropagatesScoutError(t *testing.T) {
	var calls []fakeScoutCall
	var out strings.Builder
	boom := errors.New("scout falhou")
	m := Reviewer{Enabled: true, In: bufio.NewReader(strings.NewReader("q\n")), Out: &out}
	_, err := WrapScout(m, fakeScoutBase(&calls, boom))(core.AgentBinding{}, "docs", "", "", true)
	if !errors.Is(err, boom) {
		t.Errorf("erro = %v; want %v", err, boom)
	}
	if out.Len() != 0 {
		t.Errorf("erro do SCOUT não deve abrir a pausa:\n%s", out.String())
	}
}
