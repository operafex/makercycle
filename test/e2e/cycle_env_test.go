package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/assets"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/telemetry"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Testes de comportamento (binário real + agentes falsos) para o carregamento
// em camadas do ambiente, o aviso de chaves no project.env, a telemetria do
// -setup e o conteúdo embutido no binário. Substituem os antigos testes que
// procuravam strings no código-fonte (makercycle.go, init_run.go, embed.go).
// O -init herdando o secrets.env da home já é coberto por TestE2EInitInheritsGlobalSecretsEnv
// (cli_e2e_test.go): sem a herança ou sem o recarregamento das camadas, o SCAN seria pulado por falta de chave.
// ---------------------------------------------------------------------------

// recordAgentEnv faz o agente falso do papel gravar o ambiente que recebeu em $FAKE_STATE/env.<papel>.
func recordAgentEnv(h *cycleHarness, role string) {
	h.t.Helper()
	h.Hook(role, `env > "$FAKE_STATE/env.$role"
default_behavior`)
}

// receivedEnv devolve o ambiente que o agente do papel recebeu (precisa de recordAgentEnv + Run antes).
func receivedEnv(h *cycleHarness, role string) map[string]string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.Fake, "env."+role))
	if err != nil {
		h.t.Fatalf("agente %s não registrou o ambiente: %v", role, err)
	}
	m := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			m[k] = v
		}
	}
	return m
}

// WR-H1: o main carrega as três camadas (project.env, models.env, secrets.env do projeto) com a
// precedência documentada (project.env -> models.env -> secrets.env; o SO vence todas), e o agente recebe o resultado.
func TestMainLoadsEnvLayersWithPrecedence(t *testing.T) {
	h := newCycleHarness(t)
	recordAgentEnv(h, "planner")

	h.ProjectEnv("MC_PROBE_SO_PROJECT", "do-project")
	h.ProjectEnv("MC_PROBE_PROJECT_MODELS", "do-project")
	h.ModelsEnv("MC_PROBE_PROJECT_MODELS", "do-models")
	h.ModelsEnv("MC_PROBE_MODELS_SECRETS", "do-models")
	h.ProjectEnv("MC_PROBE_TODAS", "do-project")
	h.ModelsEnv("MC_PROBE_TODAS", "do-models")
	h.ModelsEnv("MC_PROBE_SO", "do-models")
	h.WriteFile(".makercycle/config/secrets.env", strings.Join([]string{
		"MC_PROBE_MODELS_SECRETS=do-secrets",
		"MC_PROBE_TODAS=do-secrets",
		"MC_PROBE_SO=do-secrets",
		"MC_PROBE_SO_SECRETS=do-secrets",
		"OPENAI_API_KEY=sk-so-no-secrets-env",
		"",
	}, "\n"))
	h.Setenv("MC_PROBE_SO", "do-sistema")

	r := h.Run("-task", "demo de camadas")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	env := receivedEnv(h, "planner")
	for key, want := range map[string]string{
		"MC_PROBE_SO_PROJECT":     "do-project",           // só no project.env
		"MC_PROBE_SO_SECRETS":     "do-secrets",           // só no secrets.env do projeto
		"MC_PROBE_PROJECT_MODELS": "do-models",            // models.env vence project.env
		"MC_PROBE_MODELS_SECRETS": "do-secrets",           // secrets.env vence models.env
		"MC_PROBE_TODAS":          "do-secrets",           // nas três: vence a mais forte
		"MC_PROBE_SO":             "do-sistema",           // variável exportada no SO vence todas as camadas
		"OPENAI_API_KEY":          "sk-so-no-secrets-env", // a chave de API só existe no secrets.env e chega ao agente
	} {
		if got := env[key]; got != want {
			t.Errorf("agente recebeu %s=%q; want %q", key, got, want)
		}
	}
}

// WR-H2: chave de API no project.env (versionado) gera aviso sem vazar o valor, mas continua valendo como camada.
func TestMainAppliesProjectEnvKeysAndWarns(t *testing.T) {
	h := newCycleHarness(t)
	recordAgentEnv(h, "planner")
	h.ProjectEnv("OPENAI_API_KEY", "sk-no-project-env")

	r := h.Run("-task", "demo de aviso")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := receivedEnv(h, "planner")["OPENAI_API_KEY"]; got != "sk-no-project-env" {
		t.Errorf("a chave do project.env deveria continuar valendo; agente recebeu %q", got)
	}
	if !strings.Contains(r.Out, "[AVISO] Chaves de API encontradas em .makercycle/config/project.env (versionado): OPENAI_API_KEY.") {
		t.Errorf("faltou o aviso de chave de API no project.env:\n%s", r.Out)
	}
	if strings.Contains(r.Out, "sk-no-project-env") {
		t.Error("o aviso (ou a saída) vazou o valor da chave")
	}
}

// WR-X1: sem chaves de API no project.env, não há aviso.
func TestMainDoesNotWarnWithoutKeysInProjectEnv(t *testing.T) {
	h := newCycleHarness(t)
	h.WriteFile(".makercycle/config/secrets.env", "OPENAI_API_KEY=sk-no-lugar-certo\n")
	r := h.Run("-task", "demo sem aviso")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if strings.Contains(r.Out, "Chaves de API encontradas") {
		t.Errorf("não deveria avisar quando a chave está só no secrets.env:\n%s", r.Out)
	}
}

// SR-H1: o -setup rodado pelo binário real registra a telemetria da Etapa 0 (evento S0 do SCOUT em events.csv
// e a execução SETUP_OK em runs.csv) — prova que o main delega o -setup ao fluxo com telemetria.
func TestSetupCommandRecordsS0Telemetry(t *testing.T) {
	h := newCycleHarness(t)
	h.WriteFile("main.go", "package main\n") // com código: em projeto novo o SCOUT não roda (PRD 6, R4.3)
	h.Hook("scout", `mkdir -p docs && printf '# contexto\n' > docs/PROJECT_CONTEXT.md`)

	r := h.RunWithStdin("\n\n\n\n\n", "-setup")
	if r.Code != 0 {
		t.Fatalf("código = %d; want 0\n%s", r.Code, r.Out)
	}
	if got := h.Roles(); strings.Join(got, ",") != "scout" {
		t.Fatalf("sequência de agentes = %v; want [scout]", got)
	}
	events := h.ReadFile(".makercycle/telemetry/events.csv")
	if !strings.Contains(events, ",S0,SCOUT,") {
		t.Errorf("events.csv sem o evento S0/SCOUT:\n%s", events)
	}
	runs := h.ReadFile(".makercycle/telemetry/runs.csv")
	for _, want := range []string{telemetry.SetupRunStatusOK, telemetry.SetupDemandLabel, "SCOUT: " + telemetry.ScoutEventSuccess} {
		if !strings.Contains(runs, want) {
			t.Errorf("runs.csv sem %q:\n%s", want, runs)
		}
	}
}

// SR-X1: se o SCOUT falha, o -setup sai com erro, mas a execução e o evento S0 ficam registrados.
func TestSetupCommandRecordsTelemetryWhenScoutFails(t *testing.T) {
	h := newCycleHarness(t)
	h.WriteFile("main.go", "package main\n")
	h.Hook("scout", `echo "falha simulada" >&2; exit 1`)

	r := h.RunWithStdin("\n\n\n\n\n", "-setup")
	if r.Code == 0 {
		t.Fatalf("código = 0; want != 0\n%s", r.Out)
	}
	if !strings.Contains(h.ReadFile(".makercycle/telemetry/events.csv"), ",S0,SCOUT,") {
		t.Errorf("events.csv sem o evento S0/SCOUT após falha:\n%s", h.ReadFile(".makercycle/telemetry/events.csv"))
	}
	runs := h.ReadFile(".makercycle/telemetry/runs.csv")
	if !strings.Contains(runs, telemetry.SetupRunStatusError) || !strings.Contains(runs, "SCOUT: "+telemetry.ScoutEventError) {
		t.Errorf("runs.csv deveria registrar a falha do SCOUT:\n%s", runs)
	}
}

// EM-H7: o que o binário embute é exatamente o que está no repositório — nenhum arquivo falta nem sobra em
// internal/assets/agents e internal/assets/profiles, e o conteúdo é idêntico byte a byte.
func TestEmbeddedFSMatchesRepoDirectories(t *testing.T) {
	cases := []struct {
		name string
		fsys fs.FS
		dir  string
	}{
		{"agentes", assets.AgentsFS, projectsetup.EmbeddedAgentsDir},
		{"perfis", assets.ProfilesFS, planning.EmbeddedProfilesDir},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var embedded, onDisk []string
			if err := fs.WalkDir(c.fsys, c.dir, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					embedded = append(embedded, p)
				}
				return err
			}); err != nil {
				t.Fatalf("percorrendo o FS embutido %s: %v", c.dir, err)
			}
			root := filepath.Join(testutil.RepoRoot(t), "internal", "assets")
			if err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(c.dir)), func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(root, p)
					onDisk = append(onDisk, filepath.ToSlash(rel))
				}
				return err
			}); err != nil {
				t.Fatalf("percorrendo %s no repositório: %v", c.dir, err)
			}
			sort.Strings(embedded)
			sort.Strings(onDisk)
			if len(onDisk) == 0 {
				t.Fatalf("%s sem arquivos no repositório", c.dir)
			}
			if strings.Join(embedded, "\n") != strings.Join(onDisk, "\n") {
				t.Fatalf("arquivos embutidos != arquivos do repositório\nembutidos: %v\nrepositório: %v", embedded, onDisk)
			}
			for _, p := range embedded {
				b, err := fs.ReadFile(c.fsys, p)
				if err != nil {
					t.Fatal(err)
				}
				if string(b) != testutil.ReadRepoFile(t, "internal/assets/"+p) {
					t.Errorf("%s embutido difere do arquivo do repositório", p)
				}
			}
		})
	}
}
