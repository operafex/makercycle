package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/runlog"
)

// ---------------------------------------------------------------------------
// Task 3 — detectQuotaError(output string) (isQuota bool, resetDuration time.Duration, hasReset bool)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 3 — formatResetETA(now time.Time, d time.Duration, hasReset bool) string
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 4 — OmniRoute: omniRouteBinding, telemetryModel, omniRouteNotice
// ---------------------------------------------------------------------------

func TestOmniRouteBinding(t *testing.T) {
	// OB-H1: usa o binário claude e o modelo do OmniRoute, preservando identidade/args da etapa.
	in := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "agy",
		Model: "Gemini 3.8 Flash (High)", Skill: "x/y", Args: "--dangerously-skip-permissions"}
	got := projectsetup.OmniRouteBinding(in, testOmni)
	want := in
	want.Bin = "claude"
	want.Model = "claude-sonnet-4-6"
	if got != want {
		t.Fatalf("omniRouteBinding:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestOmniRouteNotice(t *testing.T) {
	got := projectsetup.OmniRouteNotice("ETAPA 3: MAKE", testOmni)
	want := "[AVISO] Limite de cota/tokens atingido na ETAPA 3: MAKE. Entrando no OmniRoute (http://localhost:20128 | modelo: claude-sonnet-4-6)..."
	if got != want {
		t.Fatalf("omniRouteNotice:\n got: %q\nwant: %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Task 4 — runAgentWithFallback(agent, prompt, tryJSON, authMode, omni, base, run, notify) AgentResult
// ---------------------------------------------------------------------------

type fakeCall struct {
	agent core.AgentBinding
	env   []string
}

type fakeReply struct {
	stats core.TokenStats
	out   string
	err   error
}

func fakeRunner(replies []fakeReply, calls *[]fakeCall) projectsetup.AgentRunner {
	return func(agent core.AgentBinding, env []string, prompt string, tryJSON bool) (core.TokenStats, string, error) {
		i := len(*calls)
		*calls = append(*calls, fakeCall{agent: agent, env: env})
		if i >= len(replies) {
			return core.TokenStats{}, "", errors.New("chamada inesperada")
		}
		r := replies[i]
		return r.stats, r.out, r.err
	}
}

var fbAgent = core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "agy", Model: "gem"}

var quotaReply = fakeReply{core.TokenStats{Input: 10, Output: 0, Total: 10}, "RESOURCE_EXHAUSTED. Resets in 45m10s", errors.New("exit status 1")}

func TestRunAgentWithFallbackSuccessNoFallback(t *testing.T) {
	// FB-H1: sucesso primário => uma única chamada, modelo original, sem aviso.
	var calls []fakeCall
	var notify bytes.Buffer
	run := fakeRunner([]fakeReply{{core.TokenStats{Input: 5, Output: 7, Total: 12}, "ok", nil}}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", testOmni, []string{"ANTHROPIC_API_KEY=k"}, run, &notify)
	if res.Err != nil || res.Quota || res.UsedOmniRoute || res.Model != "gem" || res.Stats.Total != 12 || res.Output != "ok" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if len(calls) != 1 || calls[0].agent != fbAgent {
		t.Fatalf("esperada 1 chamada com o binding original: %+v", calls)
	}
	assertEnvSingle(t, calls[0].env, "ANTHROPIC_API_KEY", "k")
	if notify.Len() != 0 {
		t.Fatalf("não deveria avisar: %q", notify.String())
	}
}

func TestRunAgentWithFallbackQuotaWithOmniSuccess(t *testing.T) {
	// FB-H2: cota + OmniRoute ativo => aviso, reexecução via claude com env do OmniRoute.
	var calls []fakeCall
	var notify bytes.Buffer
	run := fakeRunner([]fakeReply{quotaReply, {core.TokenStats{Input: 3, Output: 4, Total: 7}, "done", nil}}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "another", testOmni, []string{"LLM_API_KEY=k"}, run, &notify)
	if res.Err != nil || res.Quota || !res.UsedOmniRoute {
		t.Fatalf("fallback deveria ter sucesso: %+v", res)
	}
	if res.Model != "omniroute:claude-sonnet-4-6" {
		t.Fatalf("Model para telemetria = %q", res.Model)
	}
	if res.Stats.Total != 17 || res.Output != "done" {
		t.Fatalf("stats devem somar as duas chamadas e output deve ser o do OmniRoute: %+v", res)
	}
	if len(calls) != 2 || calls[1].agent.Bin != "claude" || calls[1].agent.Model != "claude-sonnet-4-6" {
		t.Fatalf("segunda chamada deve usar claude + modelo OmniRoute: %+v", calls)
	}
	assertEnvAbsent(t, calls[0].env, "LLM_API_KEY") // modo alternativo na chamada primária
	assertEnvSingle(t, calls[1].env, "ANTHROPIC_BASE_URL", "http://localhost:20128")
	assertEnvSingle(t, calls[1].env, "ANTHROPIC_AUTH_TOKEN", "omniroute-local")
	if !strings.Contains(notify.String(), projectsetup.OmniRouteNotice("ETAPA 3: MAKE", testOmni)) {
		t.Fatalf("aviso ausente: %q", notify.String())
	}
}

func TestRunAgentWithFallbackQuotaOmniDisabled(t *testing.T) {
	// FB-X1: cota + OmniRoute desativado => Quota=true, sem segunda chamada, reset preservado.
	var calls []fakeCall
	var notify bytes.Buffer
	off := testOmni
	off.Enabled = false
	run := fakeRunner([]fakeReply{quotaReply}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", off, nil, run, &notify)
	if !res.Quota || res.Err == nil || res.UsedOmniRoute || len(calls) != 1 {
		t.Fatalf("resultado inesperado: %+v (calls=%d)", res, len(calls))
	}
	if !res.HasReset || res.ResetIn != 45*time.Minute+10*time.Second {
		t.Fatalf("reset não propagado: %+v", res)
	}
	if res.Model != "gem" {
		t.Fatalf("Model = %q; want gem", res.Model)
	}
}

func TestRunAgentWithFallbackOmniAlsoFails(t *testing.T) {
	// FB-X2: OmniRoute também falha => Quota=true, Err do OmniRoute, reset da chamada primária.
	var calls []fakeCall
	var notify bytes.Buffer
	omniErr := errors.New("connection refused")
	run := fakeRunner([]fakeReply{quotaReply, {core.TokenStats{Total: 1}, "dial tcp: connection refused", omniErr}}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", testOmni, nil, run, &notify)
	if !res.Quota || !errors.Is(res.Err, omniErr) || !res.UsedOmniRoute || len(calls) != 2 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if !res.HasReset || res.ResetIn != 45*time.Minute+10*time.Second {
		t.Fatalf("reset da chamada primária deve ser mantido: %+v", res)
	}
	if res.Stats.Total != 11 {
		t.Fatalf("stats devem somar as duas chamadas: %+v", res.Stats)
	}
}

func TestRunAgentWithFallbackNonQuotaError(t *testing.T) {
	// FB-E1: erro comum (não cota) => sem fallback, Quota=false.
	var calls []fakeCall
	var notify bytes.Buffer
	boom := errors.New("exit status 2")
	run := fakeRunner([]fakeReply{{core.TokenStats{}, "segfault", boom}}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", testOmni, nil, run, &notify)
	if res.Quota || res.UsedOmniRoute || !errors.Is(res.Err, boom) || len(calls) != 1 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}

func TestRunAgentWithFallbackQuotaTextOnSuccessIsIgnored(t *testing.T) {
	// FB-E2: saída com marcador de cota mas processo com sucesso => NÃO é cota (evita falso positivo
	// quando o agente apenas discute "429"/RESOURCE_EXHAUSTED no conteúdo).
	var calls []fakeCall
	var notify bytes.Buffer
	run := fakeRunner([]fakeReply{{core.TokenStats{Total: 2}, "trate RESOURCE_EXHAUSTED e code 429", nil}}, &calls)
	res := projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", testOmni, nil, run, &notify)
	if res.Quota || res.UsedOmniRoute || res.Err != nil || len(calls) != 1 {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}

// ---------------------------------------------------------------------------
// Task 4 (revisão SPEC_REVIEW) — ANSI apenas no terminal, nunca no log em disco
// ---------------------------------------------------------------------------

// withTestRunLog ativa um log de execução temporário e devolve uma função que o fecha e retorna o conteúdo.
func withTestRunLog(t *testing.T) func() string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "docs")
	l, err := runlog.InitRunLog(dir, "fallback")
	if err != nil {
		t.Fatal(err)
	}
	prev := runlog.Current
	runlog.Current = l
	return func() string {
		l.Close()
		runlog.Current = prev
		b, _ := os.ReadFile(filepath.Join(dir, "logs", l.Name))
		return string(b)
	}
}

func TestRunAgentWithFallbackNoticeIsPlainTextInNotifyAndLog(t *testing.T) {
	// FB-E3: o aviso escrito em notify e gravado no log é texto puro (a cor é responsabilidade de yellowWriter).
	closeLog := withTestRunLog(t)
	var calls []fakeCall
	var notify bytes.Buffer
	run := fakeRunner([]fakeReply{quotaReply, {core.TokenStats{Total: 1}, "ok", nil}}, &calls)
	_ = projectsetup.RunAgentWithFallback(fbAgent, "p", true, "api_key", testOmni, nil, run, &notify)
	logged := closeLog()
	notice := projectsetup.OmniRouteNotice("ETAPA 3: MAKE", testOmni)
	if notify.String() != notice+"\n" {
		t.Fatalf("notify deve receber exatamente o aviso em texto puro: %q", notify.String())
	}
	if !strings.Contains(logged, notice) {
		t.Fatalf("log sem o aviso do OmniRoute:\n%s", logged)
	}
	if strings.Contains(logged, "\033") {
		t.Fatalf("log em disco não pode conter ANSI:\n%s", logged)
	}
}

func TestRunAgentWithFallbackStageLabelWithoutStage(t *testing.T) {
	// FB-E4: binding sem Stage => rótulo usa apenas Label.
	var calls []fakeCall
	var notify bytes.Buffer
	a := fbAgent
	a.Stage = ""
	run := fakeRunner([]fakeReply{quotaReply, {core.TokenStats{Total: 1}, "ok", nil}}, &calls)
	_ = projectsetup.RunAgentWithFallback(a, "p", true, "api_key", testOmni, nil, run, &notify)
	if !strings.Contains(notify.String(), "atingido na ETAPA 3. Entrando") {
		t.Fatalf("rótulo inesperado: %q", notify.String())
	}
}

// ---------------------------------------------------------------------------
// Task 4 (revisão SPEC_REVIEW) — execCaptureEnv, runAgent retrocompatível e runAgentStep
// ---------------------------------------------------------------------------

func TestRunAgentStepReturnsAgentResultAndLogs(t *testing.T) {
	// RA-H2: runAgentStep executa o binding real, devolve AgentResult e registra prompt/resposta sem ANSI.
	closeLog := withTestRunLog(t)
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "echo", Model: "m1"}
	off := testOmni
	off.Enabled = false
	res := projectsetup.RunAgentStep(a, "PROMPT-STEP-456", false, "api_key", off)
	logged := closeLog()
	if res.Err != nil || res.Quota || res.UsedOmniRoute || res.Stats.Total <= 0 || res.Model != "m1" {
		t.Fatalf("resultado inesperado: %+v", res)
	}
	if !strings.Contains(res.Output, "PROMPT-STEP-456") {
		t.Fatalf("Output deve conter a resposta do agente: %q", res.Output)
	}
	for _, want := range []string{"PROMPT ENVIADO — ETAPA 3: MAKE — MAKER | m1", "RESPOSTA RECEBIDA", "concluído em"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log sem %q:\n%s", want, logged)
		}
	}
	if strings.Contains(logged, "\033") {
		t.Fatal("log com ANSI")
	}
}

func TestRunAgentStepNonQuotaFailure(t *testing.T) {
	// RA-X1: binário que falha sem marcador de cota => Err preenchido, Quota=false, sem OmniRoute.
	closeLog := withTestRunLog(t)
	defer closeLog()
	a := core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: "false", Model: "m1"}
	res := projectsetup.RunAgentStep(a, "p", false, "api_key", testOmni)
	if res.Err == nil || res.Quota || res.UsedOmniRoute {
		t.Fatalf("resultado inesperado: %+v", res)
	}
}
