package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Testes de comportamento do progresso em tempo real (PROGRESS.json, linhas no stderr, MC_NOTIFY),
// do -watch e do -init-skills. Usam o harness de ciclo e os helpers de cycle_manual_test.go.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Progresso em tempo real: PROGRESS.json, linhas no stderr, notificações
// ---------------------------------------------------------------------------

// PW-H2a: o PROGRESS.json acompanha o ciclo: cada etapa é marcada ANTES de o agente (ou os comandos
// de verificação) rodar, os tokens das etapas concluídas se acumulam, e o fim registra done/APPROVE_MERGE.
func TestProgressJSONAcompanhaOCiclo(t *testing.T) {
	h := newCycleHarness(t)
	snap := `cp .makercycle/state/PROGRESS.json "$FAKE_STATE/at-$role.json"; default_behavior`
	for _, role := range []string{"planner", "critic", "maker", "auditor", "gatekeeper"} {
		h.Hook(role, snap)
	}
	h.ProjectEnv("MC_TEST_CMD", "cp .makercycle/state/PROGRESS.json $FAKE_STATE/at-checks.json")
	r := h.Run("-task", "demo progresso")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	read := func(name string) cycle.ProgressState {
		b, err := os.ReadFile(filepath.Join(h.Fake, name))
		if err != nil {
			t.Fatalf("snapshot %s ausente: %v", name, err)
		}
		return parseProgressJSON(t, string(b))
	}
	steps := []struct{ file, stage, label string }{
		{"at-planner.json", "S1", "E1 PLAN"},
		{"at-critic.json", "S2", "E2 CHALLENGE"},
		{"at-maker.json", "S3", "E3 MAKE"},
		{"at-checks.json", "S4B", "E4 VERIFY"}, // E4 já marcada antes dos comandos determinísticos
		{"at-auditor.json", "S4B", "E4 VERIFY"},
		{"at-gatekeeper.json", "S5", "E5 GATE"},
	}
	prevTokens := -1
	for _, s := range steps {
		st := read(s.file)
		if st.Stage != s.stage || st.StageLabel != s.label || st.Status != cycle.ProgressRunning || st.Attempt != 1 {
			t.Errorf("%s: etapa %s (%s) %s tentativa %d; want %s (%s) running tentativa 1", s.file, st.Stage, st.StageLabel, st.Status, st.Attempt, s.stage, s.label)
		}
		if st.TokensIn < prevTokens {
			t.Errorf("%s: tokens_in = %d caiu (anterior %d)", s.file, st.TokensIn, prevTokens)
		}
		prevTokens = st.TokensIn
	}
	if first := read("at-planner.json"); first.TokensIn != 0 {
		t.Errorf("antes de qualquer etapa concluir tokens_in deve ser 0, veio %d", first.TokensIn)
	}
	if mid := read("at-critic.json"); mid.TokensIn <= 0 {
		t.Errorf("a E1 concluída deve somar tokens (critic viu %d)", mid.TokensIn)
	}
	if gate := read("at-gatekeeper.json"); gate.TokensIn <= read("at-maker.json").TokensIn {
		t.Errorf("tokens devem acumular até o GATE")
	}

	final := progressOf(t, h)
	if final.Status != cycle.ProgressDone || final.Outcome != "APPROVE_MERGE" || final.Stage != "S5" {
		t.Errorf("estado final = %s/%s na %s; want done/APPROVE_MERGE na S5", final.Status, final.Outcome, final.Stage)
	}
	if final.RunID == "" || final.StartedAt == "" || final.Elapsed == "" || final.MaxAttempts != 3 {
		t.Errorf("metadados incompletos: %+v", final)
	}
	if final.Demand != demandFileOf(t, h) {
		t.Errorf("demand = %q; want %q", final.Demand, demandFileOf(t, h))
	}
	if !strings.HasPrefix(final.LogFile, "docs/logs/") || !projectsetup.IsFile(filepath.Join(h.Proj, final.LogFile)) {
		t.Errorf("log_file = %q não aponta para o log da execução", final.LogFile)
	}
	if final.TokensIn <= read("at-gatekeeper.json").TokensIn {
		t.Errorf("a E5 concluída deve somar tokens: %+v", final)
	}
}

// PW-H2b: fora de um TTY as transições vão para o stderr (uma linha por início e fim de etapa, mais o desfecho)
// e o stdout não as repete.
func TestProgressLinhasNoStderrForaDoTTY(t *testing.T) {
	h := newCycleHarness(t)
	stdout, stderr, code := runSplit(t, h, "-task", "demo stderr")
	if code != 0 {
		t.Fatalf("código = %d; want 0\n%s\n%s", code, stdout, stderr)
	}
	want := []string{
		"[E1/5] PLAN iniciado...", "✓ E1 PLAN concluído em ",
		"[E2/5] CHALLENGE iniciado...", "✓ E2 CHALLENGE concluído em ",
		"[E3/5] MAKE iniciado...", "✓ E3 MAKE concluído em ",
		"[E4/5] VERIFY iniciado...", "✓ E4 VERIFY concluído em ",
		"[E5/5] GATE iniciado...", "✓ E5 GATE concluído em ",
		"✓ APPROVE_MERGE em ",
	}
	var lines []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) != len(want) {
		t.Fatalf("stderr com %d linha(s); want %d:\n%s", len(lines), len(want), stderr)
	}
	for i, w := range want {
		if !strings.HasPrefix(lines[i], w) {
			t.Errorf("stderr linha %d = %q; want prefixo %q", i+1, lines[i], w)
		}
	}
	if strings.Contains(stdout, "[E1/5] PLAN iniciado") || strings.Contains(stdout, "✓ APPROVE_MERGE em ") {
		t.Errorf("as linhas de progresso não devem ir para o stdout")
	}
}

// PW-H2c: todo encerramento fecha o PROGRESS.json pelo código de saída (finish): aprovação, AMEND_TEST,
// ESCALATE_PLANNER, circuit breaker e especificação reprovada.
func TestProgressJSONFechaEmTodoDesfecho(t *testing.T) {
	gate := func(decision string) string {
		return `printf 'ATTEMPT: %s\nDECISION: ` + decision + `\n' "$k" > .makercycle/state/DECISION.md`
	}
	cases := []struct {
		name    string
		role    string
		hook    string
		args    []string
		code    int
		status  string
		outcome string
	}{
		{"amend", "gatekeeper", gate("AMEND_TEST"), nil, 3, cycle.ProgressError, "AMEND_TEST"},
		{"escalate", "gatekeeper", gate("ESCALATE_PLANNER"), nil, 4, cycle.ProgressError, "ESCALATE_PLANNER"},
		{"circuit-breaker", "gatekeeper", gate("RETRY_EXECUTION"), []string{"-max-attempts", "2"}, 1, cycle.ProgressError, "CIRCUIT_BREAKER_TRIPPED"},
		{"spec-rejeitada", "critic", `printf 'SPEC_STATUS: REVISION_REQUIRED\n- x\n' > .makercycle/state/SPEC_REVIEW.md`, []string{"-max-attempts", "2"}, cycle.ExitSpecRejected, cycle.ProgressError, "SPEC_REVISION_REQUIRED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newCycleHarness(t)
			h.Hook(tc.role, tc.hook)
			r := h.Run(append([]string{"-task", "demo desfecho"}, tc.args...)...)
			if r.Code != tc.code {
				t.Fatalf("código = %d; want %d\n%s", r.Code, tc.code, r.Out)
			}
			if p := progressOf(t, h); p.Status != tc.status || p.Outcome != tc.outcome {
				t.Errorf("PROGRESS.json = %s/%s; want %s/%s", p.Status, p.Outcome, tc.status, tc.outcome)
			}
		})
	}
}

// installNotifyFake instala, antes do PATH do sistema, um notificador falso (osascript no macOS,
// notify-send nos demais) que registra seus argumentos em $FAKE_STATE/notify.log.
func installNotifyFake(t *testing.T, h *cycleHarness) string {
	t.Helper()
	name := "notify-send"
	if runtime.GOOS == "darwin" {
		name = "osascript"
	}
	bin := filepath.Join(filepath.Dir(h.Proj), "bin", name)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$FAKE_STATE/notify.log\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(h.Fake, "notify.log")
}

// PW-H2d: MC_NOTIFY=true dispara a notificação do SO a cada etapa concluída (as notificações são assíncronas:
// espera-se o registro do notificador falso); desligado, nada é disparado.
func TestNotifyDisparaNotificacaoPorEtapa(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux", "freebsd", "openbsd", "netbsd":
	default:
		t.Skip("sem notificador nativo neste SO")
	}
	t.Run("ligado", func(t *testing.T) {
		h := newCycleHarness(t)
		logPath := installNotifyFake(t, h)
		h.Setenv("MC_NOTIFY", "true")
		if r := h.Run("-task", "demo notify"); r.Code != 0 {
			t.Fatalf("código = %d\n%s", r.Code, r.Out)
		}
		deadline := time.Now().Add(10 * time.Second)
		var got string
		for time.Now().Before(deadline) {
			b, _ := os.ReadFile(logPath)
			got = string(b)
			if strings.Contains(got, "MakerCycle") && strings.Contains(got, "E1 PLAN concluído") && strings.Contains(got, "E2 CHALLENGE concluído") {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Errorf("notificações esperadas (título MakerCycle, E1 e E2 concluídos) não chegaram; registro:\n%s", got)
	})
	t.Run("desligado", func(t *testing.T) {
		h := newCycleHarness(t) // MC_NOTIFY=false no models.env
		logPath := installNotifyFake(t, h)
		if r := h.Run("-task", "demo sem notify"); r.Code != 0 {
			t.Fatalf("código = %d\n%s", r.Code, r.Out)
		}
		time.Sleep(300 * time.Millisecond)
		if b, err := os.ReadFile(logPath); err == nil {
			t.Errorf("com MC_NOTIFY=false nada deve ser notificado, veio:\n%s", b)
		}
	})
}

// PW-H2e: MC_NOTIFY inválido é recusado na fronteira, antes de qualquer agente.
func TestNotifyInvalidoEhRecusado(t *testing.T) {
	h := newCycleHarness(t)
	h.Setenv("MC_NOTIFY", "talvez")
	r := h.Run("-task", "demo notify invalido")
	if r.Code != 1 || !strings.Contains(r.Out, "MC_NOTIFY") {
		t.Errorf("código %d; want 1 citando MC_NOTIFY\n%s", r.Code, r.Out)
	}
	if len(h.Calls()) != 0 {
		t.Errorf("nenhum agente deve rodar com MC_NOTIFY inválido: %v", h.Roles())
	}
}

// ---------------------------------------------------------------------------
// -watch
// ---------------------------------------------------------------------------

// PW-H3: -watch roda antes de criar .makercycle/ e de exigir autenticação (Go puro, zero LLM).
// (A leitura do PROGRESS.json e os códigos de saída já são provados por TestE2EWatchReadsProgress,
// que roda sem chave de API.)
func TestWatchNaoCriaEstruturaDoProjeto(t *testing.T) {
	bin := buildE2EBinary(t)
	proj := t.TempDir()
	st := sampleProgress(cycle.ProgressDone)
	st.Stage, st.StageLabel, st.Outcome = "S5", "E5 GATE", "APPROVE_MERGE"
	b, _ := json.Marshal(st)
	testutil.WriteTestFile(t, filepath.Join(proj, ".makercycle", "state", "PROGRESS.json"), string(b))
	r := runE2E(t, bin, proj, t.TempDir(), "", "-watch")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	for _, sub := range []string{"agents", "config", "telemetry"} {
		if projectsetup.IsDir(filepath.Join(proj, ".makercycle", sub)) {
			t.Errorf("-watch não deve criar .makercycle/%s (só observa)", sub)
		}
	}
	if projectsetup.IsDir(filepath.Join(proj, "docs")) {
		t.Errorf("-watch não deve criar docs/")
	}
}

// ---------------------------------------------------------------------------
// -init-skills
// ---------------------------------------------------------------------------

// PW-H1b: sem nenhuma pasta de ferramenta (.claude, .gemini, .agents) o -init orienta a provisionar a skill
// (-init-skills ou npx skills add); com uma pasta presente, a skill é provisionada e a dica não aparece.
func TestInitSugereSkillQuandoNaoHaFerramenta(t *testing.T) {
	bin := buildE2EBinary(t)
	proj, home := t.TempDir(), t.TempDir()
	r := runE2E(t, bin, proj, home, "\n", "-init")
	if !strings.Contains(r.Out, "skills add operafex/makercycle") || !strings.Contains(r.Out, "-init -init-skills") {
		t.Errorf("sem pasta de ferramenta o -init deve sugerir -init-skills e npx skills add operafex/makercycle\n%s", r.Out)
	}
	if projectsetup.IsDir(filepath.Join(proj, ".claude")) {
		t.Errorf("sem -init-skills nenhuma pasta de ferramenta deve ser criada")
	}

	proj2 := t.TempDir()
	if err := os.Mkdir(filepath.Join(proj2, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	r = runE2E(t, bin, proj2, home, "\n", "-init")
	if strings.Contains(r.Out, "skills add operafex/makercycle") {
		t.Errorf("com .claude/ presente a skill é provisionada e a dica não faz sentido\n%s", r.Out)
	}
}
