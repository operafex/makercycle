package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Testes de comportamento do modo -manual, do progresso em tempo real
// (PROGRESS.json, linhas no stderr, MC_NOTIFY), do -watch, do -refine e do
// -init-skills. Rodam o binário real com o harness de ciclo (agentes falsos) e
// observam prompts, ordem das etapas, saída, código de saída e arquivos gerados.
// Substituem os testes de fiação que liam o código-fonte (manual_wiring_test.go
// e prd4_wiring_test.go).
// ---------------------------------------------------------------------------

// hookExtractPrompt coloca em $prompt o valor que segue -p nos argumentos do agente falso.
const hookExtractPrompt = `prompt=""; prev=""; for a in "$@"; do if [ "$prev" = "-p" ]; then prompt="$a"; fi; prev="$a"; done`

// hookRefine faz o agente responder como o entrevistador do -refine (perguntas e especificação)
// e, para qualquer outro prompt, comportar-se como o papel normal.
const hookRefine = hookExtractPrompt + `
case "$prompt" in
  *"Faça no máximo"*) printf 'Q1: Qual o escopo?\nQ2: Quais arquivos?\n'; exit 0 ;;
  *"Transforme a ideia"*) printf '# Ideia refinada\n\n## Objetivo\nx\n\n## Escopo / Arquivos prováveis\nx\n\n## Fora de escopo\nx\n\n## Critérios de aceite\nx\n'; exit 0 ;;
esac
default_behavior`

// stdinLines monta a entrada padrão: uma linha por argumento ("" = só Enter).
func stdinLines(lines ...string) string {
	return strings.Join(lines, "\n") + "\n"
}

// enters devolve n Enters (a escolha padrão "continuar" de cada pausa do -manual).
func enters(n int) string { return strings.Repeat("\n", n) }

// manualStages são as pausas do ciclo (ver manualStageLabel) na ordem em que acontecem.
var manualStages = []string{"E1", "E2", "E3", "E4A", "E4B"}

// manualStdin devolve a entrada que responde "choice" na pausa de "target" e Enter nas demais
// (e um Enter extra na mesma etapa quando a escolha é "r", que repete a pausa).
func manualStdin(target, choice string) string {
	if choice == "r" {
		choice = "r\n" // [r] sem feedback: a linha seguinte (vazia) responde ao pedido de feedback
	}
	var lines []string
	for _, s := range manualStages {
		if s != target {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, choice)
		if strings.HasPrefix(choice, "r") {
			lines = append(lines, "") // a etapa repete e pausa de novo: segue
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// demandFileOf devolve o caminho (relativo ao projeto) da única demanda registrada em docs/demands/.
func demandFileOf(t *testing.T, h *cycleHarness) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "demands", "*.md"))
	var out []string
	for _, f := range files {
		if filepath.Base(f) != "INDEX.md" {
			out = append(out, f)
		}
	}
	if len(out) != 1 {
		t.Fatalf("esperada 1 demanda em docs/demands/, vieram %v", out)
	}
	rel, _ := filepath.Rel(h.Proj, out[0])
	return rel
}

// progressOf lê .makercycle/state/PROGRESS.json do projeto.
func progressOf(t *testing.T, h *cycleHarness) ProgressState {
	t.Helper()
	return parseProgressJSON(t, h.ReadFile(".makercycle/state/PROGRESS.json"))
}

func parseProgressJSON(t *testing.T, raw string) ProgressState {
	t.Helper()
	var st ProgressState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("PROGRESS.json inválido (%v):\n%s", err, raw)
	}
	return st
}

// runSplit é Run com stdout e stderr separados (o harness mistura os dois).
func runSplit(t *testing.T, h *cycleHarness, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	h.Run("-version") // grava models.env/project.env do projeto, sem tocar nos agentes
	cmd := exec.Command(h.Bin, args...)
	cmd.Dir = h.Proj
	cmd.Env = h.env
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(90 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("timeout executando %v", args)
	}
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return o.String(), e.String(), code
}

func indexAll(t *testing.T, s string, needles ...string) {
	t.Helper()
	last := -1
	for _, n := range needles {
		i := strings.Index(s, n)
		if i < 0 {
			t.Errorf("trecho ausente: %q\n%s", n, s)
			return
		}
		if i < last {
			t.Errorf("ordem errada: %q veio antes do esperado\n%s", n, s)
			return
		}
		last = i
	}
}

func joinRoles(r []string) string { return strings.Join(r, ",") }

// ---------------------------------------------------------------------------
// Modo -manual
// ---------------------------------------------------------------------------

// MR-T7-H2: com -manual, cada etapa do ciclo (E1, E2, E3, E4A, E4B) pausa para revisão humana,
// na ordem, e Enter continua até a aprovação. Sem -manual, nenhuma pausa aparece.
func TestManualCicloPausaEmCadaEtapa(t *testing.T) {
	h := newCycleHarness(t)
	r := h.RunWithStdin(enters(5), "-task", "demo manual", "-manual")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := "planner,critic,maker,auditor,gatekeeper"
	if got := joinRoles(h.Roles()); got != want {
		t.Errorf("sequência = %s; want %s", got, want)
	}
	indexAll(t, r.Out,
		"[MANUAL] Etapa E1 PLAN concluída.",
		"[MANUAL] Etapa E2 CHALLENGE concluída.",
		"[MANUAL] Etapa E3 MAKE concluída.",
		"[MANUAL] Etapa E4A VERIFY: CHECK concluída.",
		"[MANUAL] Etapa E4B VERIFY: HARDEN concluída.")
	if n := strings.Count(r.Out, "[MANUAL] Etapa "); n != 5 {
		t.Errorf("pausas = %d; want 5\n%s", n, r.Out)
	}
	if !strings.Contains(r.Out, "Modo: manual") {
		t.Errorf("o banner deve anunciar o modo manual\n%s", r.Out)
	}
}

// MR-T7-H2b: sem -manual o ciclo não pausa nem lê a entrada (mesmo com stdin vazio).
func TestManualDesligadoNaoPausa(t *testing.T) {
	h := newCycleHarness(t)
	r := h.Run("-task", "demo sem manual")
	if r.Code != 0 || strings.Contains(r.Out, "[MANUAL]") {
		t.Fatalf("código %d; sem -manual não deve haver pausas\n%s", r.Code, r.Out)
	}
}

// MR-T7-H2c: [q] em cada pausa aborta logo depois da etapa (sem iniciar a seguinte), sai com 6,
// marca a demanda como ABORTED e fecha o PROGRESS.json com o desfecho ABORTED.
func TestManualAbortarEmCadaEtapa(t *testing.T) {
	cases := []struct {
		stage string
		roles string // agentes chamados até o aborto
	}{
		{"E1", "planner"},
		{"E2", "planner,critic"},
		{"E3", "planner,critic,maker"},
		{"E4A", "planner,critic,maker"}, // a E4A é determinística: não chama agente
		{"E4B", "planner,critic,maker,auditor"},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			h := newCycleHarness(t)
			r := h.RunWithStdin(manualStdin(tc.stage, "q"), "-task", "demo abortar", "-manual")
			if r.Code != exitManualAbort {
				t.Fatalf("código = %d; want %d\n%s", r.Code, exitManualAbort, r.Out)
			}
			if got := joinRoles(h.Roles()); got != tc.roles {
				t.Errorf("agentes chamados = %s; want %s", got, tc.roles)
			}
			if !strings.Contains(h.ReadFile(demandFileOf(t, h)), "ABORTED") {
				t.Errorf("a demanda deve ficar com status ABORTED")
			}
			if p := progressOf(t, h); p.Status != progressError || p.Outcome != "ABORTED" {
				t.Errorf("PROGRESS.json = %s/%s; want %s/ABORTED", p.Status, p.Outcome, progressError)
			}
			if !strings.Contains(r.Out, "MAKERCYCLE ABORTADO") {
				t.Errorf("saída sem o banner de aborto\n%s", r.Out)
			}
		})
	}
}

// MR-T7-H2d: [s] em cada pausa grava o checkpoint (RESUME.env) na etapa certa, com o modo manual
// persistido, sai com 0 e fecha o PROGRESS.json como "paused/CHECKPOINT".
func TestManualSalvarCheckpointEmCadaEtapa(t *testing.T) {
	cases := []struct {
		stage       string
		criticHook  string // "" = CRITIC aprova
		resumeStage string
	}{
		{"E1", "", "2"},
		{"E2", "", "3"}, // parecer APPROVED: retoma no MAKER
		{"E2", `printf 'SPEC_STATUS: REVISION_REQUIRED\n- ajuste\n' > .makercycle/state/SPEC_REVIEW.md`, "1"}, // reprovado: refaz o PLAN
		{"E3", "", "4"},
		{"E4A", "", "4"},
		{"E4B", "", "5"},
	}
	for _, tc := range cases {
		name := tc.stage
		if tc.criticHook != "" {
			name += "-reprovado"
		}
		t.Run(name, func(t *testing.T) {
			h := newCycleHarness(t)
			if tc.criticHook != "" {
				h.Hook("critic", tc.criticHook)
			}
			r := h.RunWithStdin(manualStdin(tc.stage, "s"), "-task", "demo checkpoint", "-manual")
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			resume := h.ReadFile(".makercycle/state/RESUME.env")
			if !strings.Contains(resume, `MC_RESUME_STAGE="`+tc.resumeStage+`"`) || !strings.Contains(resume, `MC_RESUME_MANUAL="true"`) {
				t.Errorf("RESUME.env deve retomar na etapa %s com o modo manual:\n%s", tc.resumeStage, resume)
			}
			if p := progressOf(t, h); p.Status != progressPaused || p.Outcome != "CHECKPOINT" {
				t.Errorf("PROGRESS.json = %s/%s; want %s/CHECKPOINT", p.Status, p.Outcome, progressPaused)
			}
			if h.CallsOf("gatekeeper") != nil {
				t.Errorf("o ciclo não deve seguir depois do [s]")
			}
		})
	}
}

// MR-T6-H3: o -resume retoma a partir do checkpoint do [s] e herda o modo manual salvo;
// -manual=false explícito o desliga.
func TestManualResumeHerdaModoManual(t *testing.T) {
	t.Run("herda", func(t *testing.T) {
		h := newCycleHarness(t)
		if r := h.RunWithStdin(manualStdin("E3", "s"), "-task", "demo resume", "-manual"); r.Code != 0 {
			t.Fatalf("1ª execução: código %d\n%s", r.Code, r.Out)
		}
		r := h.RunWithStdin(enters(2), "-resume") // sem -manual: vem do checkpoint
		if r.Code != 0 {
			t.Fatalf("-resume: código %d\n%s", r.Code, r.Out)
		}
		if got, want := joinRoles(h.Roles()), "planner,critic,maker,auditor,gatekeeper"; got != want {
			t.Errorf("sequência total = %s; want %s (o MAKER não repete)", got, want)
		}
		indexAll(t, r.Out, "[MANUAL] Etapa E4A VERIFY: CHECK concluída.", "[MANUAL] Etapa E4B VERIFY: HARDEN concluída.")
		if strings.Contains(r.Out, "Etapa E3 MAKE") {
			t.Errorf("o -resume não deve refazer a E3\n%s", r.Out)
		}
	})
	t.Run("desligado", func(t *testing.T) {
		h := newCycleHarness(t)
		if r := h.RunWithStdin(manualStdin("E3", "s"), "-task", "demo resume", "-manual"); r.Code != 0 {
			t.Fatalf("1ª execução: código %d\n%s", r.Code, r.Out)
		}
		r := h.Run("-resume", "-manual=false")
		if r.Code != 0 || strings.Contains(r.Out, "[MANUAL]") {
			t.Errorf("-manual=false deve vencer o checkpoint (código %d)\n%s", r.Code, r.Out)
		}
		if got, want := joinRoles(h.Roles()), "planner,critic,maker,auditor,gatekeeper"; got != want {
			t.Errorf("sequência total = %s; want %s", got, want)
		}
	})
}

// MR-T7-H1: -manual é aceito em qualquer posição, inclusive no lugar do valor de -task
// (normalizeManualArgs antes do flag.Parse): "-task -manual 'fazer x'" mantém a demanda "fazer x".
func TestManualFlagEmQualquerPosicao(t *testing.T) {
	for _, args := range [][]string{
		{"-task", "fazer x", "-manual"},
		{"-task", "-manual", "fazer x"},
		{"-manual", "-task", "fazer x"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			h := newCycleHarness(t)
			r := h.RunWithStdin(enters(5), args...)
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			if n := strings.Count(r.Out, "[MANUAL] Etapa "); n != 5 {
				t.Errorf("pausas = %d; want 5\n%s", n, r.Out)
			}
			if d := demandFileOf(t, h); !strings.HasSuffix(d, "-fazer-x.md") {
				t.Errorf("demanda = %s; want terminar em -fazer-x.md (o valor de -task não pode ser engolido)", d)
			}
		})
	}
}

// MR-T7-H2e: [r] refaz a etapa e entrega o feedback do revisor ao agente (E1, E2, E3 e E4B);
// só a nova execução recebe o feedback.
func TestManualRefazerEnviaFeedbackAoAgente(t *testing.T) {
	cases := []struct{ stage, role string }{
		{"E1", "planner"}, {"E2", "critic"}, {"E3", "maker"}, {"E4B", "auditor"},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			h := newCycleHarness(t)
			// "r" na pausa, depois o feedback (a próxima linha), depois Enter na repetição da pausa.
			r := h.RunWithStdin(manualStdin(tc.stage, "r\nrefaça com X-"+tc.stage), "-task", "demo feedback", "-manual")
			if r.Code != 0 {
				t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
			}
			calls := h.CallsOf(tc.role)
			if len(calls) != 2 {
				t.Fatalf("%s chamado %d vez(es); want 2\n%s", tc.role, len(calls), r.Out)
			}
			wantFB := manualFeedbackMarker + " refaça com X-" + tc.stage
			if strings.Contains(calls[0].Prompt, manualFeedbackMarker) {
				t.Errorf("a 1ª execução não pode levar feedback")
			}
			if !strings.Contains(calls[1].Prompt, wantFB) {
				t.Errorf("a 2ª execução deve terminar com %q\n%s", wantFB, calls[1].Prompt)
			}
			for _, c := range h.Calls() {
				if c.Role != tc.role && strings.Contains(c.Prompt, manualFeedbackMarker) {
					t.Errorf("o feedback de %s vazou para o prompt de %s", tc.stage, c.Role)
				}
			}
		})
	}
}

// MR-T7-H2f: [r] na E4A (verificação determinística, sem agente) reexecuta os comandos de verificação.
func TestManualRefazerE4AReexecutaVerificacao(t *testing.T) {
	h := newCycleHarness(t)
	h.ProjectEnv("MC_TEST_CMD", "echo rodou >> $FAKE_STATE/verify.log")
	r := h.RunWithStdin(manualStdin("E4A", "r"), "-task", "demo verify", "-manual")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	b, _ := os.ReadFile(filepath.Join(h.Fake, "verify.log"))
	if n := strings.Count(string(b), "rodou"); n != 2 {
		t.Errorf("verificação executada %d vez(es); want 2\n%s", n, r.Out)
	}
}

// MR-T7-H2g: o relatório da E4A editado pelo humano durante a pausa vale (as pausas "recarregam os artefatos
// editados"): sem ALL_CHECKS_PASSED o ciclo trata como falha de testes, mesmo que os comandos tenham passado.
func TestManualRelatorioEditadoNaE4AValeParaOGate(t *testing.T) {
	h := newCycleHarness(t) // MC_TEST_CMD="true": a verificação determinística passa
	h.Hook("gatekeeper", `if [ "$k" = 1 ]; then printf 'ATTEMPT: 1\nDECISION: RETRY_EXECUTION\n' > .makercycle/state/DECISION.md; else default_behavior; fi`)
	out := runInteractive(t, h, []string{"-task", "demo relatorio", "-manual"}, func(wait func(marker string), send func(string)) {
		send(enters(3)) // E1, E2, E3
		wait("[MANUAL] Etapa E4A VERIFY: CHECK concluída.")
		h.WriteFile(".makercycle/state/VERIFY_REPORT.md", "# Relatório editado pelo humano: reprovado\n")
		send(enters(5)) // E4A e E4B; depois o GATE manda refazer e a 2ª tentativa pausa em E3, E4A e E4B
	})
	if !strings.Contains(out, "Testes falharam na Etapa 4A") {
		t.Errorf("o relatório reprovado pelo humano deve valer no GATE (mensagem da E4A)\n%s", out)
	}
}

// MR-T7-H3: -setup -manual pausa depois do SCOUT (E0); [r] reexecuta o SCOUT com o feedback
// no prompt e [q] aborta com o código 6. Sem -manual o SCOUT roda uma vez, sem feedback.
func TestManualSetupPausaERefazOScout(t *testing.T) {
	scoutHook := `mkdir -p docs; echo "# ctx" > docs/PROJECT_CONTEXT.md`
	// docs, stack (pular), banco (decisão automática), grafos (n), e então a pausa da E0.
	setup := "\n\n\nn\n"

	t.Run("refazer", func(t *testing.T) {
		h := newCycleHarness(t)
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup+stdinLines("r", "mais detalhes", ""), "-setup", "-manual")
		if r.Code != 0 {
			t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
		}
		calls := h.CallsOf("scout")
		if len(calls) != 2 {
			t.Fatalf("SCOUT chamado %d vez(es); want 2\n%s", len(calls), r.Out)
		}
		if strings.Contains(calls[0].Prompt, manualFeedbackMarker) {
			t.Errorf("a 1ª execução do SCOUT não pode levar feedback")
		}
		if !strings.HasSuffix(calls[1].Prompt, manualFeedbackMarker+" mais detalhes") {
			t.Errorf("a 2ª execução deve terminar com o feedback\n%s", calls[1].Prompt)
		}
		if n := strings.Count(r.Out, "[MANUAL] Etapa E0 SCAN concluída."); n != 2 {
			t.Errorf("pausas da E0 = %d; want 2\n%s", n, r.Out)
		}
	})
	t.Run("abortar", func(t *testing.T) {
		h := newCycleHarness(t)
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup+"q\n", "-setup", "-manual")
		if r.Code != exitManualAbort || !strings.Contains(r.Out, "ABORTED") {
			t.Errorf("código %d; want %d com ABORTED\n%s", r.Code, exitManualAbort, r.Out)
		}
	})
	t.Run("sem manual", func(t *testing.T) {
		h := newCycleHarness(t)
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup, "-setup")
		if r.Code != 0 || strings.Contains(r.Out, "[MANUAL]") {
			t.Fatalf("código %d; sem -manual não há pausa\n%s", r.Code, r.Out)
		}
		calls := h.CallsOf("scout")
		if len(calls) != 1 || strings.Contains(calls[0].Prompt, manualFeedbackMarker) {
			t.Errorf("o SCOUT deve rodar 1 vez, sem feedback: %d chamada(s)", len(calls))
		}
	})
}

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
	read := func(name string) ProgressState {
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
		if st.Stage != s.stage || st.StageLabel != s.label || st.Status != progressRunning || st.Attempt != 1 {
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
	if final.Status != progressDone || final.Outcome != "APPROVE_MERGE" || final.Stage != "S5" {
		t.Errorf("estado final = %s/%s na %s; want done/APPROVE_MERGE na S5", final.Status, final.Outcome, final.Stage)
	}
	if final.RunID == "" || final.StartedAt == "" || final.Elapsed == "" || final.MaxAttempts != 3 {
		t.Errorf("metadados incompletos: %+v", final)
	}
	if final.Demand != demandFileOf(t, h) {
		t.Errorf("demand = %q; want %q", final.Demand, demandFileOf(t, h))
	}
	if !strings.HasPrefix(final.LogFile, "docs/logs/") || !isFile(filepath.Join(h.Proj, final.LogFile)) {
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
		{"amend", "gatekeeper", gate("AMEND_TEST"), nil, 3, progressError, "AMEND_TEST"},
		{"escalate", "gatekeeper", gate("ESCALATE_PLANNER"), nil, 4, progressError, "ESCALATE_PLANNER"},
		{"circuit-breaker", "gatekeeper", gate("RETRY_EXECUTION"), []string{"-max-attempts", "2"}, 1, progressError, "CIRCUIT_BREAKER_TRIPPED"},
		{"spec-rejeitada", "critic", `printf 'SPEC_STATUS: REVISION_REQUIRED\n- x\n' > .makercycle/state/SPEC_REVIEW.md`, []string{"-max-attempts", "2"}, exitSpecRejected, progressError, "SPEC_REVISION_REQUIRED"},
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
	st := sampleProgress(progressDone)
	st.Stage, st.StageLabel, st.Outcome = "S5", "E5 GATE", "APPROVE_MERGE"
	b, _ := json.Marshal(st)
	writeTestFile(t, filepath.Join(proj, ".makercycle", "state", "PROGRESS.json"), string(b))
	r := runE2E(t, bin, proj, t.TempDir(), "", "-watch")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	for _, sub := range []string{"agents", "config", "telemetry"} {
		if isDir(filepath.Join(proj, ".makercycle", sub)) {
			t.Errorf("-watch não deve criar .makercycle/%s (só observa)", sub)
		}
	}
	if isDir(filepath.Join(proj, "docs")) {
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
	if isDir(filepath.Join(proj, ".claude")) {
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

// ---------------------------------------------------------------------------
// -refine
// ---------------------------------------------------------------------------

// refineHarness prepara o harness para o -refine: o entrevistador (MC_REFINE_BIN) é o papel "scout",
// para distinguir suas chamadas das do PLANNER do ciclo; ambos respondem com hookRefine.
func refineHarness(t *testing.T) *cycleHarness {
	t.Helper()
	h := newCycleHarness(t)
	h.Hook("scout", hookRefine)
	h.Hook("planner", hookRefine)
	h.Setenv("MC_REFINE_BIN", filepath.Join(filepath.Dir(h.Proj), "bin", "scout"))
	return h
}

// PW-H4a: -refine faz a entrevista (perguntas do agente, respostas do usuário), grava a referência
// em docs/references/ e a injeta como -ref no PLANNER e na demanda; depois roda o ciclo completo.
func TestRefineGeraReferenciaEInjetaNaDemanda(t *testing.T) {
	h := refineHarness(t)
	r := h.RunWithStdin(stdinLines("resposta um", "resposta dois", "s"), "-refine", "-task", "ideia de teste")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	want := "scout,scout,planner,critic,maker,auditor,gatekeeper"
	if got := joinRoles(h.Roles()); got != want {
		t.Errorf("sequência = %s; want %s (MC_REFINE_BIN entrevista; o ciclo roda a seguir)", got, want)
	}
	name := slugify("ideia de teste") + ".md"
	ref := h.ReadFile("docs/references/" + name)
	if !strings.Contains(ref, "## Critérios de aceite") {
		t.Errorf("referência não gravada em docs/references/%s:\n%s", name, ref)
	}
	scout := h.CallsOf("scout")
	if !strings.Contains(scout[0].Prompt, "ideia de teste") || !strings.Contains(scout[0].Prompt, "no máximo 3 perguntas") {
		t.Errorf("1ª chamada deve pedir perguntas sobre a ideia:\n%s", scout[0].Prompt)
	}
	for _, ans := range []string{"Qual o escopo?", "resposta um", "Quais arquivos?", "resposta dois"} {
		if !strings.Contains(scout[1].Prompt, ans) {
			t.Errorf("a especificação deve conter %q (entrevista)\n%s", ans, scout[1].Prompt)
		}
	}
	plannerPrompt := h.CallsOf("planner")[0].Prompt
	if !strings.Contains(plannerPrompt, "@docs/references/"+name) {
		t.Errorf("o PLANNER do ciclo deve receber a referência gerada como -ref (@docs/references/%s):\n%s", name, plannerPrompt)
	}
	if demand := h.ReadFile(demandFileOf(t, h)); !strings.Contains(demand, "**Referências:** `docs/references/"+name+"`") {
		t.Errorf("a demanda deve listar a referência:\n%s", demand)
	}
	// Telemetria: as duas chamadas do refinador entram como S1R.
	if n := strings.Count(h.ReadFile(".makercycle/telemetry/events.csv"), ",S1R,"); n != 2 {
		t.Errorf("eventos S1R = %d; want 2\n%s", n, h.ReadFile(".makercycle/telemetry/events.csv"))
	}
}

// PW-H4b: sem MC_REFINE_BIN o refinador herda o binding do PLANNER; recusar o início grava a referência,
// ensina o comando para depois e sai com 0 sem registrar demanda nem rodar o ciclo.
func TestRefineRecusarInicioNaoRodaOCiclo(t *testing.T) {
	h := newCycleHarness(t)
	h.Hook("planner", hookRefine)
	r := h.RunWithStdin(stdinLines("r1", "r2", "n"), "-refine", "-task", "ideia sem ciclo")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := joinRoles(h.Roles()); got != "planner,planner" {
		t.Errorf("sequência = %s; want planner,planner (binding do PLANNER; sem ciclo)", got)
	}
	name := slugify("ideia sem ciclo") + ".md"
	if h.ReadFile("docs/references/"+name) == "" {
		t.Errorf("a referência deve ser gravada mesmo sem iniciar o ciclo")
	}
	if !strings.Contains(r.Out, `makercycle -task "ideia sem ciclo" -ref `+name) {
		t.Errorf("saída deve ensinar como iniciar depois\n%s", r.Out)
	}
	if files, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "demands", "*-ideia-sem-ciclo.md")); len(files) != 0 {
		t.Errorf("nenhuma demanda deve ser registrada: %v", files)
	}
}

// PW-H4c: sem -task o -refine pergunta a ideia inicial no terminal e a usa na entrevista.
func TestRefinePerguntaAIdeiaSemTask(t *testing.T) {
	h := newCycleHarness(t)
	h.Hook("planner", hookRefine)
	r := h.RunWithStdin(stdinLines("minha ideia solta", "r1", "r2", "n"), "-refine")
	if r.Code != 0 || !strings.Contains(r.Out, "Descreva a ideia inicial para o -refine") {
		t.Fatalf("código %d; deve perguntar a ideia\n%s", r.Code, r.Out)
	}
	if c := h.CallsOf("planner"); len(c) != 2 || !strings.Contains(c[0].Prompt, "minha ideia solta") {
		t.Errorf("a entrevista deve partir da ideia digitada: %v", c)
	}
	if h.ReadFile("docs/references/"+slugify("minha ideia solta")+".md") == "" {
		t.Errorf("referência não gravada a partir da ideia digitada")
	}
}

// PW-H4d: -refine roda depois da autenticação: sem credencial nenhum agente é chamado
// e nenhuma referência é gravada.
func TestRefineExigeAutenticacaoAntesDoAgente(t *testing.T) {
	h := refineHarness(t)
	h.Setenv("ANTHROPIC_API_KEY", "")
	r := h.RunWithStdin(stdinLines("a", "b", "s"), "-refine", "-task", "ideia sem chave")
	if r.Code != 1 {
		t.Errorf("código = %d; want 1\n%s", r.Code, r.Out)
	}
	if len(h.Calls()) != 0 {
		t.Errorf("sem autenticação nenhum agente pode rodar: %v", h.Roles())
	}
	if files, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "references", "*.md")); len(files) != 0 {
		t.Errorf("nenhuma referência deve ser gravada: %v", files)
	}
}

// PW-H4e: -refine não combina com -demand, -resume nem -stage diferente de 1: recusado antes de qualquer agente.
func TestRefineRecusaFlagsIncompativeis(t *testing.T) {
	for _, args := range [][]string{
		{"-refine", "-demand", "2026-01-01-x.md"},
		{"-refine", "-resume"},
		{"-refine", "-task", "x", "-stage", "3"},
	} {
		t.Run(strings.Join(args, "_"), func(t *testing.T) {
			h := refineHarness(t)
			r := h.Run(args...)
			if r.Code != 1 || !strings.Contains(r.Out, "-refine") {
				t.Errorf("código %d; want 1 citando -refine\n%s", r.Code, r.Out)
			}
			if len(h.Calls()) != 0 {
				t.Errorf("nenhum agente deve rodar: %v", h.Roles())
			}
		})
	}
}

// runInteractive executa o binário com a entrada padrão controlada passo a passo: o roteiro pode esperar um
// trecho da saída (wait) antes de enviar mais linhas (send) ou mexer nos arquivos do projeto.
// Devolve a saída combinada; falha se o processo não terminar em 60 s.
func runInteractive(t *testing.T, h *cycleHarness, args []string, script func(wait func(marker string), send func(string))) string {
	t.Helper()
	h.Run("-version") // grava models.env/project.env do projeto
	cmd := exec.Command(h.Bin, args...)
	cmd.Dir = h.Proj
	cmd.Env = h.env
	out := &syncBuffer{}
	cmd.Stdout, cmd.Stderr = out, out
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.Now().Add(60 * time.Second)
	wait := func(marker string) {
		for !strings.Contains(out.String(), marker) {
			if time.Now().After(deadline) {
				_ = cmd.Process.Kill()
				t.Fatalf("timeout esperando %q:\n%s", marker, out.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	send := func(s string) { _, _ = in.Write([]byte(s)) }
	script(wait, send)
	_ = in.Close()
	select {
	case err := <-done:
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() != 0 {
			t.Fatalf("código %d:\n%s", ee.ExitCode(), out.String())
		}
	case <-time.After(time.Until(deadline)):
		_ = cmd.Process.Kill()
		t.Fatalf("timeout aguardando o término:\n%s", out.String())
	}
	return out.String()
}
