package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Helpers compartilhados pelos testes de auth/quota/resume
// ---------------------------------------------------------------------------

// fakeGetenv devolve um getenv injetável baseado em mapa (chave ausente => "").
func fakeGetenv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// envValues devolve todos os valores atribuídos a key em env (formato "K=V").
func envValues(env []string, key string) []string {
	var vals []string
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			vals = append(vals, strings.TrimPrefix(kv, key+"="))
		}
	}
	return vals
}

func assertEnvSingle(t *testing.T, env []string, key, want string) {
	t.Helper()
	vals := envValues(env, key)
	if len(vals) != 1 || vals[0] != want {
		t.Fatalf("%s: esperado exatamente um valor %q, obtido %v (env=%v)", key, want, vals, env)
	}
}

func assertEnvAbsent(t *testing.T, env []string, key string) {
	t.Helper()
	if vals := envValues(env, key); len(vals) != 0 {
		t.Fatalf("%s deveria estar ausente, obtido %v", key, vals)
	}
}

var testOmni = projectsetup.OmniRouteConfig{
	Enabled: true,
	URL:     "http://localhost:20128",
	APIKey:  "omniroute-local",
	Model:   "claude-sonnet-4-6",
}

// ---------------------------------------------------------------------------
// Task 1 — resolveAuthMode(raw string) (string, error)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 2 — loadOmniRouteConfig(getenv func(string) string) OmniRouteConfig
// ---------------------------------------------------------------------------

func TestLoadOmniRouteConfigDefaults(t *testing.T) {
	// OR-H1: sem variáveis => defaults e desativado.
	got := projectsetup.LoadOmniRouteConfig(fakeGetenv(nil))
	want := projectsetup.OmniRouteConfig{Enabled: false, URL: "http://localhost:20128", APIKey: "omniroute-local", Model: "claude-sonnet-4-6"}
	if got != want {
		t.Fatalf("defaults divergentes:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadOmniRouteConfigOverrides(t *testing.T) {
	// OR-H2: valores customizados (com espaços) são respeitados.
	got := projectsetup.LoadOmniRouteConfig(fakeGetenv(map[string]string{
		"MC_OMNIROUTE_ENABLED": " TRUE ",
		"MC_OMNIROUTE_URL":     " http://omni:9000 ",
		"MC_OMNIROUTE_API_KEY": "sk-omni",
		"MC_OMNIROUTE_MODEL":   "claude-opus-4-6",
	}))
	want := projectsetup.OmniRouteConfig{Enabled: true, URL: "http://omni:9000", APIKey: "sk-omni", Model: "claude-opus-4-6"}
	if got != want {
		t.Fatalf("overrides divergentes:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadOmniRouteConfigEnabledOnlyForTrue(t *testing.T) {
	// OR-E1: apenas "true" (case-insensitive) ativa o fallback.
	for _, v := range []string{"false", "1", "yes", "on", "", "truee"} {
		got := projectsetup.LoadOmniRouteConfig(fakeGetenv(map[string]string{"MC_OMNIROUTE_ENABLED": v}))
		if got.Enabled {
			t.Fatalf("MC_OMNIROUTE_ENABLED=%q não deveria ativar o OmniRoute", v)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 1 — validateAuthConfig(authMode string, getenv func(string) string) error
// ---------------------------------------------------------------------------

func TestValidateAuthConfig(t *testing.T) {
	cases := []struct {
		id   string
		mode string
		env  map[string]string
		ok   bool
	}{
		{"VA-H1", "api_key", map[string]string{"ANTHROPIC_API_KEY": "sk-ant"}, true},
		{"VA-H2", "api_key", map[string]string{"MC_API_KEY": "sk-456"}, true},
		{"VA-H3", "another", nil, true},
		{"VA-H4", "api_key", map[string]string{"OPENAI_API_KEY": "sk-oai"}, true},
		{"VA-H5", "api_key", map[string]string{"GEMINI_API_KEY": "gm-1"}, true},
		{"VA-E1", "api_key", map[string]string{"MC_OMNIROUTE_ENABLED": "true"}, true},
		{"VA-E2", "api_key", map[string]string{"MC_OMNIROUTE_ENABLED": "True"}, true},
		{"VA-E3", "api_key", map[string]string{"ANTHROPIC_API_KEY": "   "}, false},
		{"VA-E4", "api_key", map[string]string{"OPENAI_API_KEY": "\"\""}, false},
		{"VA-X1", "api_key", nil, false},
		{"VA-X2", "api_key", map[string]string{"MC_OMNIROUTE_ENABLED": "false"}, false},
		{"VA-X3", "api_key", map[string]string{"LLM_API_KEY": "sk-legacy"}, false},
		{"VA-X4", "bogus", map[string]string{"ANTHROPIC_API_KEY": "sk-123"}, false},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			err := projectsetup.ValidateAuthConfig(c.mode, fakeGetenv(c.env))
			if c.ok && err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if !c.ok && err == nil {
				t.Fatal("esperado erro, obtido nil")
			}
		})
	}
}

func TestValidateAuthConfigMessageGuidesUser(t *testing.T) {
	// VA-X5: mensagem clara instruindo secrets.env e as chaves dos provedores; sem LLM_API_KEY legada.
	// [REGRESSÃO JUSTIFICADA] project.env passou a ser versionado: indicar project.env para chaves vazaria segredos.
	err := projectsetup.ValidateAuthConfig("api_key", fakeGetenv(nil))
	if err == nil {
		t.Fatal("esperado erro sem API key")
	}
	for _, s := range []string{".makercycle/config/secrets.env", "ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY"} {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("mensagem deve citar %q: %v", s, err)
		}
	}
	if strings.Contains(err.Error(), "project.env") {
		t.Fatalf("mensagem não deve mandar chaves para project.env (versionado): %v", err)
	}
	if strings.Contains(err.Error(), "LLM_API_KEY") {
		t.Fatalf("mensagem não deve citar a chave legada LLM_API_KEY: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Task 2 — buildAgentEnv(base []string, authMode string, omni OmniRouteConfig, useOmni bool) []string
// ---------------------------------------------------------------------------

func TestBuildAgentEnvAPIKeyStripsLegacyLLMKey(t *testing.T) {
	// BE-H1: LLM_API_KEY (legada, vinha do models.env versionado) é removida e não vira ANTHROPIC_API_KEY.
	base := []string{"PATH=/bin", "LLM_API_KEY=sk-1"}
	got := projectsetup.BuildAgentEnv(base, "api_key", testOmni, false)
	assertEnvAbsent(t, got, "LLM_API_KEY")
	assertEnvAbsent(t, got, "ANTHROPIC_API_KEY")
	assertEnvSingle(t, got, "PATH", "/bin")
	assertEnvAbsent(t, got, "ANTHROPIC_BASE_URL")
	assertEnvAbsent(t, got, "ANTHROPIC_AUTH_TOKEN")
}

func TestBuildAgentEnvAPIKeyFallsBackToMCKey(t *testing.T) {
	// BE-H2: ANTHROPIC_API_KEY ausente => usa MC_API_KEY; nunca recria LLM_API_KEY.
	got := projectsetup.BuildAgentEnv([]string{"MC_API_KEY=sk-mc"}, "api_key", testOmni, false)
	assertEnvSingle(t, got, "ANTHROPIC_API_KEY", "sk-mc")
	assertEnvAbsent(t, got, "LLM_API_KEY")
}

func TestBuildAgentEnvAPIKeyEmptyLLMUsesMCKey(t *testing.T) {
	// BE-E1: LLM_API_KEY vazia é descartada; MC_API_KEY alimenta ANTHROPIC_API_KEY, sem duplicar.
	got := projectsetup.BuildAgentEnv([]string{"LLM_API_KEY=  ", "MC_API_KEY=sk-mc"}, "api_key", testOmni, false)
	assertEnvAbsent(t, got, "LLM_API_KEY")
	assertEnvSingle(t, got, "ANTHROPIC_API_KEY", "sk-mc")
}

func TestBuildAgentEnvAPIKeyPrefersAnthropicOverMC(t *testing.T) {
	// BE-E2
	got := projectsetup.BuildAgentEnv([]string{"MC_API_KEY=sk-mc", "ANTHROPIC_API_KEY=sk-ant"}, "api_key", testOmni, false)
	assertEnvSingle(t, got, "ANTHROPIC_API_KEY", "sk-ant")
}

func TestBuildAgentEnvAnotherRemovesLLMKey(t *testing.T) {
	// BE-H3: modo alternativo remove LLM_API_KEY (todas as ocorrências).
	got := projectsetup.BuildAgentEnv([]string{"LLM_API_KEY=sk-1", "HOME=/h", "LLM_API_KEY=sk-2"}, "another", testOmni, false)
	assertEnvAbsent(t, got, "LLM_API_KEY")
	assertEnvSingle(t, got, "HOME", "/h")
}

func TestBuildAgentEnvOmniRouteInjectsAnthropicVars(t *testing.T) {
	// BE-H4: fallback ativo => ANTHROPIC_BASE_URL/ANTHROPIC_AUTH_TOKEN substituídos (sem duplicatas).
	base := []string{"ANTHROPIC_BASE_URL=https://old", "PATH=/bin", "LLM_API_KEY=sk-1"}
	for _, mode := range []string{"api_key", "another"} {
		got := projectsetup.BuildAgentEnv(base, mode, testOmni, true)
		assertEnvSingle(t, got, "ANTHROPIC_BASE_URL", "http://localhost:20128")
		assertEnvSingle(t, got, "ANTHROPIC_AUTH_TOKEN", "omniroute-local")
		assertEnvSingle(t, got, "PATH", "/bin")
	}
}

func TestBuildAgentEnvDoesNotMutateBase(t *testing.T) {
	// BE-E3
	base := []string{"LLM_API_KEY=sk-1", "ANTHROPIC_BASE_URL=https://old"}
	snapshot := append([]string{}, base...)
	_ = projectsetup.BuildAgentEnv(base, "another", testOmni, true)
	_ = projectsetup.BuildAgentEnv(base, "another", testOmni, false)
	for i := range base {
		if base[i] != snapshot[i] {
			t.Fatalf("base foi mutado: %v", base)
		}
	}
}

func TestBuildAgentEnvAPIKeyWithoutAnyKey(t *testing.T) {
	// BE-E4: sem nenhuma chave => não inventa LLM_API_KEY vazia.
	got := projectsetup.BuildAgentEnv([]string{"PATH=/bin"}, "api_key", testOmni, false)
	assertEnvAbsent(t, got, "LLM_API_KEY")
}

// ---------------------------------------------------------------------------
// Task 8 — models.env e READMEs (regra estrita de documentação)
// ---------------------------------------------------------------------------

func TestReadmesHaveNoForbiddenAuthTerms(t *testing.T) {
	for _, file := range []string{"README.md", "README.pt-BR.md"} {
		c := strings.ToLower(testutil.ReadRepoFile(t, file))
		for _, term := range []string{"oauth", "another"} {
			if strings.Contains(c, term) {
				t.Fatalf("%s não pode mencionar %q", file, term)
			}
		}
	}
}

func TestReadmesDocumentAPIKeyOmniRouteAndResume(t *testing.T) {
	for _, file := range []string{"README.md", "README.pt-BR.md"} {
		c := testutil.ReadRepoFile(t, file)
		for _, s := range []string{
			"ANTHROPIC_API_KEY", ".makercycle/config/project.env", ".makercycle/config/models.env", "OmniRoute",
			"MC_OMNIROUTE_ENABLED", "MC_OMNIROUTE_URL", "MC_OMNIROUTE_MODEL",
			"-resume", "-demand", "-stage", "RESUME.env",
		} {
			if !strings.Contains(c, s) {
				t.Fatalf("%s deve conter %q", file, s)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// ANTHROPIC_API_KEY chega ao subprocesso `claude` no modo api_key
// ---------------------------------------------------------------------------

func TestBuildAgentEnvInjectsAnthropicAPIKey(t *testing.T) {
	cases := []struct {
		id   string
		base []string
		want string
	}{
		{"AK-H1", []string{"PATH=/bin", "ANTHROPIC_API_KEY=", "MC_API_KEY=sk-mc"}, "sk-mc"},
		{"AK-H2", []string{"PATH=/bin", "MC_API_KEY=sk-mc"}, "sk-mc"},
		{"AK-H3", []string{"LLM_API_KEY=sk-llm", "ANTHROPIC_API_KEY=sk-ant"}, "sk-ant"},
		{"AK-E1", []string{"ANTHROPIC_API_KEY=old", "ANTHROPIC_API_KEY=old2", "MC_API_KEY=sk-mc"}, "old"},
		{"AK-E2", []string{"ANTHROPIC_API_KEY=  ", "MC_API_KEY=  \"sk-quoted\"  "}, "sk-quoted"},
		{"AK-E3", []string{"ANTHROPIC_API_KEY='sk-single'"}, "sk-single"},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			snapshot := append([]string{}, c.base...)
			got := projectsetup.BuildAgentEnv(c.base, "api_key", testOmni, false)
			assertEnvSingle(t, got, "ANTHROPIC_API_KEY", c.want)
			if strings.Join(snapshot, "\x00") != strings.Join(c.base, "\x00") {
				t.Fatalf("buildAgentEnv mutou base: %v -> %v", snapshot, c.base)
			}
		})
	}
}

func TestBuildAgentEnvNoAnthropicKeyWhenNoneConfigured(t *testing.T) {
	got := projectsetup.BuildAgentEnv([]string{"PATH=/bin"}, "api_key", testOmni, false)
	assertEnvAbsent(t, got, "ANTHROPIC_API_KEY")
}

// A chave definida só em models.env (ausente do shell) chega ao cmd.Env do subprocesso.
func TestAgentEnvFromModelsEnvReachesSubprocess(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, "models.env")
	if err := os.WriteFile(envFile, []byte("export MC_API_KEY=\"sk-from-file\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("LLM_API_KEY", "")
	t.Setenv("MC_API_KEY", "")
	t.Setenv("MC_AUTH_MODE", "api_key")
	core.LoadEnvFile(envFile)

	env := projectsetup.AgentEnvFromProcess()
	assertEnvSingle(t, env, "ANTHROPIC_API_KEY", "sk-from-file")

	// Ponta a ponta: execCapture entrega a variável ao processo filho.
	out, err := projectsetup.ExecCapture("sh", []string{"-c", "printf '%s' \"$ANTHROPIC_API_KEY\""})
	if err != nil || out != "sk-from-file" {
		t.Fatalf("execCapture child ANTHROPIC_API_KEY = %q, %v", out, err)
	}
}

func TestAgentEnvFromProcessAnotherModeSkipsAnthropicKey(t *testing.T) {
	t.Setenv("MC_AUTH_MODE", "another")
	t.Setenv("MC_API_KEY", "sk-mc")
	t.Setenv("ANTHROPIC_API_KEY", "")
	assertEnvAbsent(t, projectsetup.AgentEnvFromProcess(), "LLM_API_KEY")
	for _, v := range envValues(projectsetup.AgentEnvFromProcess(), "ANTHROPIC_API_KEY") {
		if v != "" {
			t.Fatalf("modo another não deve injetar ANTHROPIC_API_KEY, obtido %q", v)
		}
	}
}
