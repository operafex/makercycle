package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Testes de comportamento das zonas proibidas (MC_FORBIDDEN_PATHS). Usam os helpers cg* de cycle_graph_test.go.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Zonas proibidas (MC_FORBIDDEN_PATHS)
// ---------------------------------------------------------------------------

// cgForbiddenRules mapeia cada papel ao trecho (único) da regra específica dele na instrução de caminhos proibidos.
var cgForbiddenRules = []struct{ role, rule string }{
	{"planner", "na lista Arquivos: de nenhuma Task"},
	{"critic", "SPEC_STATUS: REVISION_REQUIRED se alguma Task"},
	{"maker", "PROIBIDO criar, modificar ou apagar"},
	{"auditor", "achado HIGH"},
	{"gatekeeper", "RETRY_EXECUTION imediato"},
}

// FP-H1: MC_FORBIDDEN_PATHS injeta a instrução (com a regra do papel e os caminhos) nos prompts dos CINCO papéis.
func TestForbiddenPathsInstrucaoChegaAosCincoPapeis(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/, config/prod.env")
	cgRequireOK(t, h.Run("-task", cgTask))
	const list = "Caminhos proibidos (MC_FORBIDDEN_PATHS): `secret/`, `config/prod.env`."
	for _, c := range cgForbiddenRules {
		p := cgPrompt(t, h, c.role)
		if !strings.Contains(p, list) {
			t.Errorf("prompt do %s sem a lista de caminhos proibidos %q", c.role, list)
		}
		if !strings.Contains(p, c.rule) {
			t.Errorf("prompt do %s sem a regra do papel %q", c.role, c.rule)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(h.Proj, "docs", "logs", "*.log"))
	if len(logs) != 1 || !strings.Contains(cgReadFile(t, logs[0]), "Caminhos proibidos (MC_FORBIDDEN_PATHS): secret/, config/prod.env") {
		t.Errorf("o log da execução deve registrar os caminhos proibidos ativos (logs: %v)", logs)
	}
}

// FP-H2: sem MC_FORBIDDEN_PATHS nenhum prompt cita caminhos proibidos e o VERIFY_REPORT não ganha a seção.
func TestForbiddenPathsAusenteNaoAlteraPrompts(t *testing.T) {
	h := cgNewHarness(t)
	cgRequireOK(t, h.Run("-task", cgTask))
	for _, role := range []string{"planner", "critic", "maker", "auditor", "gatekeeper"} {
		if strings.Contains(cgPrompt(t, h, role), "Caminhos proibidos") {
			t.Errorf("prompt do %s não deve citar caminhos proibidos", role)
		}
	}
	if strings.Contains(h.ReadFile(".makercycle/state/VERIFY_REPORT.md"), "FORBIDDEN_PATHS_TOUCHED") {
		t.Error("VERIFY_REPORT.md não deve ter a seção de caminhos proibidos sem MC_FORBIDDEN_PATHS")
	}
}

// FP-H3: valores inválidos (absoluto, glob, "..") abortam na fronteira com código 1 e sem rodar agentes.
func TestForbiddenPathsInvalidoAbortaAntesDosAgentes(t *testing.T) {
	for _, bad := range []string{"/etc", "src/*.go", "../fora"} {
		t.Run(bad, func(t *testing.T) {
			h := cgNewHarness(t)
			h.ProjectEnv("MC_FORBIDDEN_PATHS", bad)
			r := h.Run("-task", cgTask)
			if r.Code != 1 || !strings.Contains(r.Out, "MC_FORBIDDEN_PATHS inválido") {
				t.Errorf("código = %d; saída: %s", r.Code, r.Out)
			}
			if got := h.Roles(); len(got) != 0 {
				t.Errorf("nenhum agente deveria rodar; sequência = %v", got)
			}
		})
	}
}

// cgGatekeeperObeysVerify emula o contrato do GATEKEEPER: reprova (RETRY_EXECUTION) quando o VERIFY_REPORT.md
// diz ALL_CHECKS_PASSED: false e guarda uma cópia do relatório de cada tentativa em $FAKE_STATE/verify_<k>.md.
const cgGatekeeperObeysVerify = `cp .makercycle/state/VERIFY_REPORT.md "$FAKE_STATE/verify_$k.md"
if grep -q 'ALL_CHECKS_PASSED: false' .makercycle/state/VERIFY_REPORT.md; then
  printf 'ATTEMPT: %s\nDECISION: RETRY_EXECUTION\n' "$k" > .makercycle/state/DECISION.md
else
  default_behavior
fi`

// FP-H4: uma alteração do MAKER em caminho proibido é detectada na Etapa 4A (VERIFY_REPORT reprova, [BLOQUEIO]);
// a execução só aprova quando o MAKER, na tentativa seguinte, deixa de tocar o caminho.
func TestForbiddenPathsAlteracaoDoMakerEDetectadaNaEtapa4A(t *testing.T) {
	h := cgNewHarness(t)
	h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
	h.Hook("maker", `if [ "$k" = 1 ]; then mkdir -p secret && echo x > secret/key.txt; else rm -rf secret; fi`)
	h.Hook("gatekeeper", cgGatekeeperObeysVerify)
	r := h.Run("-task", cgTask)
	cgRequireOK(t, r)

	if got := h.Roles(); strings.Join(got, ",") != "planner,critic,maker,auditor,gatekeeper,maker,auditor,gatekeeper" {
		t.Errorf("sequência = %v; want uma rodada reprovada e uma aprovada", got)
	}
	first := cgReadFile(t, filepath.Join(h.Fake, "verify_1.md"))
	for _, want := range []string{"ALL_CHECKS_PASSED: false", "FORBIDDEN_PATHS_TOUCHED: true", "`secret/key.txt` (regra: `secret/`)"} {
		if !strings.Contains(first, want) {
			t.Errorf("VERIFY_REPORT.md da tentativa 1 sem %q:\n%s", want, first)
		}
	}
	if !strings.Contains(r.Out, "[BLOQUEIO] Arquivos em MC_FORBIDDEN_PATHS foram alterados") {
		t.Errorf("a saída deve avisar o bloqueio:\n%s", r.Out)
	}
	second := cgReadFile(t, filepath.Join(h.Fake, "verify_2.md"))
	if !strings.Contains(second, "ALL_CHECKS_PASSED: true") || !strings.Contains(second, "FORBIDDEN_PATHS_TOUCHED: false") {
		t.Errorf("VERIFY_REPORT.md da tentativa 2 deveria passar:\n%s", second)
	}
	if !strings.Contains(h.ReadFile(".makercycle/state/DECISION.md"), "APPROVE_MERGE") {
		t.Error("depois de corrigir, a execução deve aprovar")
	}
}

// FP-H5: se o MAKER insiste no caminho proibido, a execução nunca aprova (circuit breaker, código 1);
// alterar um arquivo fora da zona proibida não bloqueia nada (controle).
func TestForbiddenPathsMakerReincidenteNaoAprovaEForaDaZonaPassa(t *testing.T) {
	t.Run("reincidente", func(t *testing.T) {
		h := cgNewHarness(t)
		h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
		h.Hook("maker", `mkdir -p secret && echo x > secret/key.txt`)
		h.Hook("gatekeeper", cgGatekeeperObeysVerify)
		r := h.Run("-task", cgTask, "-max-attempts", "2")
		if r.Code != 1 || !strings.Contains(r.Out, "CIRCUIT BREAKER ACIONADO") {
			t.Errorf("código = %d; want 1 (circuit breaker)\n%s", r.Code, r.Out)
		}
		if n := len(h.CallsOf("maker")); n != 2 {
			t.Errorf("MAKER chamado %d vez(es); want 2", n)
		}
		if strings.Contains(h.ReadFile(".makercycle/state/DECISION.md"), "APPROVE_MERGE") {
			t.Error("nunca deveria aprovar")
		}
	})
	t.Run("fora da zona", func(t *testing.T) {
		h := cgNewHarness(t)
		h.ProjectEnv("MC_FORBIDDEN_PATHS", "secret/")
		h.Hook("maker", `mkdir -p src && echo x > src/ok.go`)
		h.Hook("gatekeeper", cgGatekeeperObeysVerify)
		cgRequireOK(t, h.Run("-task", cgTask))
		if n := len(h.CallsOf("maker")); n != 1 {
			t.Errorf("MAKER chamado %d vez(es); want 1", n)
		}
		v := cgReadFile(t, filepath.Join(h.Fake, "verify_1.md"))
		if !strings.Contains(v, "ALL_CHECKS_PASSED: true") || !strings.Contains(v, "FORBIDDEN_PATHS_TOUCHED: false") {
			t.Errorf("VERIFY_REPORT.md deveria passar:\n%s", v)
		}
	})
}
