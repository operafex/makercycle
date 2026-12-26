package projectsetup

import (
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// GW-H3: project.env versionado declara as chaves opcionais do PRD 2 com padrões seguros.
func TestRepoProjectEnvDeclaresGraphKeys(t *testing.T) {
	content := testutil.ReadRepoFile(t, ".makercycle/config/project.env")
	env := ParseEnvContent(content)
	for _, key := range []string{"MC_GRAPH_ENABLED", "MC_GRAPH_BIN", "MC_GRAPH_ARGS", "MC_GRAPH_INDEX_CMD", "MC_FORBIDDEN_PATHS"} {
		if _, ok := env[key]; !ok {
			t.Errorf("project.env deve declarar %s", key)
		}
	}
	if env["MC_GRAPH_ENABLED"] != "false" {
		t.Errorf("MC_GRAPH_ENABLED = %q; want false (opt-in)", env["MC_GRAPH_ENABLED"])
	}
	if env["MC_FORBIDDEN_PATHS"] != "" {
		t.Errorf("MC_FORBIDDEN_PATHS deve vir vazio neste repositório: %q", env["MC_FORBIDDEN_PATHS"])
	}
	if keys := APIKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("project.env não pode conter chaves: %v", keys)
	}
}
