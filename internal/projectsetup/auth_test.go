package projectsetup

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

func TestResolveAuthMode(t *testing.T) {
	cases := []struct {
		id, in, want string
		wantErr      bool
	}{
		{"AM-H1", "api_key", "api_key", false},
		{"AM-H2", "another", "another", false},
		{"AM-E1", "", "api_key", false},
		{"AM-E2", "   ", "api_key", false},
		{"AM-E3", "  API_KEY ", "api_key", false},
		{"AM-E4", "Another", "another", false},
		{"AM-X1", "oauth", "", true},
		{"AM-X2", "apikey", "", true},
		{"AM-X3", "api_key;rm -rf", "", true},
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			got, err := ResolveAuthMode(c.in)
			if c.wantErr {
				if err == nil {
					t.Fatalf("resolveAuthMode(%q) deveria falhar", c.in)
				}
				if !strings.Contains(err.Error(), "MC_AUTH_MODE") {
					t.Fatalf("erro deve citar MC_AUTH_MODE: %v", err)
				}
				if !strings.Contains(err.Error(), strings.TrimSpace(c.in)) {
					t.Fatalf("erro deve citar o valor recebido %q: %v", c.in, err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("resolveAuthMode(%q) = %q, %v; want %q", c.in, got, err, c.want)
			}
		})
	}
}

func TestAuthModeConstants(t *testing.T) {
	if AuthModeAPIKey != "api_key" || authModeAnother != "another" {
		t.Fatalf("constantes divergentes: %q / %q", AuthModeAPIKey, authModeAnother)
	}
}

func TestModelsEnvDeclaresAuthAndOmniRoute(t *testing.T) {
	env := ParseEnvContent(testutil.ReadRepoFile(t, ".makercycle/config/models.env"))
	want := map[string]string{
		"MC_AUTH_MODE":         "api_key",
		"MC_OMNIROUTE_ENABLED": "false",
		"MC_OMNIROUTE_URL":     "http://localhost:20128",
		"MC_OMNIROUTE_API_KEY": "omniroute-local",
		"MC_OMNIROUTE_MODEL":   "claude-sonnet-4-6",
	}
	for k, v := range want {
		if got, ok := env[k]; !ok || got != v {
			t.Fatalf("models.env: %s = %q (presente=%v); want %q", k, got, ok, v)
		}
	}
	// As chaves de API residem exclusivamente em .makercycle/config/project.env (ver multi_llm_test.go).
	if _, ok := env["LLM_API_KEY"]; ok {
		t.Fatal("models.env não pode mais declarar LLM_API_KEY")
	}
}
