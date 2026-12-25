package projectsetup

import (
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// KW-H2 (G2): project.env versionado declara as chaves do Graphify, opt-in e sem segredos.
func TestRepoProjectEnvDeclaresKnowledgeGraphKeys(t *testing.T) {
	content := testutil.ReadRepoFile(t, ".makercycle/config/project.env")
	env := ParseEnvContent(content)
	for _, key := range []string{"MC_KNOWLEDGE_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_BIN", "MC_KNOWLEDGE_GRAPH_ARGS", "MC_KNOWLEDGE_GRAPH_INDEX_CMD"} {
		if _, ok := env[key]; !ok {
			t.Errorf("project.env deve declarar %s", key)
		}
	}
	if env["MC_KNOWLEDGE_GRAPH_ENABLED"] != "false" {
		t.Errorf("MC_KNOWLEDGE_GRAPH_ENABLED = %q; want false (opt-in)", env["MC_KNOWLEDGE_GRAPH_ENABLED"])
	}
	if keys := APIKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("project.env não pode conter chaves: %v", keys)
	}
}
