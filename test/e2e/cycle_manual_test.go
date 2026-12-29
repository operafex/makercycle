package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/testutil"

	"github.com/operafex/makercycle/internal/cycle"
	"github.com/operafex/makercycle/internal/manualreview"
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
func progressOf(t *testing.T, h *cycleHarness) cycle.ProgressState {
	t.Helper()
	return parseProgressJSON(t, h.ReadFile(".makercycle/state/PROGRESS.json"))
}

func parseProgressJSON(t *testing.T, raw string) cycle.ProgressState {
	t.Helper()
	var st cycle.ProgressState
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
			if r.Code != manualreview.ExitAbort {
				t.Fatalf("código = %d; want %d\n%s", r.Code, manualreview.ExitAbort, r.Out)
			}
			if got := joinRoles(h.Roles()); got != tc.roles {
				t.Errorf("agentes chamados = %s; want %s", got, tc.roles)
			}
			if !strings.Contains(h.ReadFile(demandFileOf(t, h)), "ABORTED") {
				t.Errorf("a demanda deve ficar com status ABORTED")
			}
			if p := progressOf(t, h); p.Status != cycle.ProgressError || p.Outcome != "ABORTED" {
				t.Errorf("PROGRESS.json = %s/%s; want %s/ABORTED", p.Status, p.Outcome, cycle.ProgressError)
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
			if p := progressOf(t, h); p.Status != cycle.ProgressPaused || p.Outcome != "CHECKPOINT" {
				t.Errorf("PROGRESS.json = %s/%s; want %s/CHECKPOINT", p.Status, p.Outcome, cycle.ProgressPaused)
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
			wantFB := manualreview.FeedbackMarker + " refaça com X-" + tc.stage
			if strings.Contains(calls[0].Prompt, manualreview.FeedbackMarker) {
				t.Errorf("a 1ª execução não pode levar feedback")
			}
			if !strings.Contains(calls[1].Prompt, wantFB) {
				t.Errorf("a 2ª execução deve terminar com %q\n%s", wantFB, calls[1].Prompt)
			}
			for _, c := range h.Calls() {
				if c.Role != tc.role && strings.Contains(c.Prompt, manualreview.FeedbackMarker) {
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
	// docs, banco (decisão automática), proposta de execução (n), e então a pausa da E0. A stack já está no project.env.
	setup := "\n\nn\n"

	t.Run("refazer", func(t *testing.T) {
		h := newCycleHarness(t)
		h.WriteFile("main.go", "package main\n") // com código o SCOUT roda
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup+stdinLines("r", "mais detalhes", ""), "-setup", "-manual")
		if r.Code != 0 {
			t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
		}
		calls := h.CallsOf("scout")
		if len(calls) != 2 {
			t.Fatalf("SCOUT chamado %d vez(es); want 2\n%s", len(calls), r.Out)
		}
		if strings.Contains(calls[0].Prompt, manualreview.FeedbackMarker) {
			t.Errorf("a 1ª execução do SCOUT não pode levar feedback")
		}
		if !strings.HasSuffix(calls[1].Prompt, manualreview.FeedbackMarker+" mais detalhes") {
			t.Errorf("a 2ª execução deve terminar com o feedback\n%s", calls[1].Prompt)
		}
		if n := strings.Count(r.Out, "[MANUAL] Etapa E0 SCAN concluída."); n != 2 {
			t.Errorf("pausas da E0 = %d; want 2\n%s", n, r.Out)
		}
	})
	t.Run("abortar", func(t *testing.T) {
		h := newCycleHarness(t)
		h.WriteFile("main.go", "package main\n") // com código o SCOUT roda
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup+"q\n", "-setup", "-manual")
		if r.Code != manualreview.ExitAbort || !strings.Contains(r.Out, "ABORTED") {
			t.Errorf("código %d; want %d com ABORTED\n%s", r.Code, manualreview.ExitAbort, r.Out)
		}
	})
	t.Run("sem manual", func(t *testing.T) {
		h := newCycleHarness(t)
		h.WriteFile("main.go", "package main\n") // com código o SCOUT roda
		h.Hook("scout", scoutHook)
		r := h.RunWithStdin(setup, "-setup")
		if r.Code != 0 || strings.Contains(r.Out, "[MANUAL]") {
			t.Fatalf("código %d; sem -manual não há pausa\n%s", r.Code, r.Out)
		}
		calls := h.CallsOf("scout")
		if len(calls) != 1 || strings.Contains(calls[0].Prompt, manualreview.FeedbackMarker) {
			t.Errorf("o SCOUT deve rodar 1 vez, sem feedback: %d chamada(s)", len(calls))
		}
	})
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
	out := &testutil.SyncBuffer{}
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
