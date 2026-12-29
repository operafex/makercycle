package projectsetup

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// WT6-H1. [REGRESSÃO JUSTIFICADA] PRD 6 R2.1: o models.env vence o project.env (EnvLayerPaths). Com as chaves
// ativas no template, o "sim" gravado pelo setup no project.env nunca teria efeito. O template passa a
// documentá-las em comentário; o padrão continua desligado, porque chave ausente vale false.
func TestModelsEnvDoesNotOverrideExecutionOptions(t *testing.T) {
	content := testutil.ReadRepoFile(t, "internal/assets/config/models.env")
	env := ParseEnvContent(content)
	for _, k := range []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_APPLY_ON_APPROVE", "MC_GRAPH_ENABLED", "MC_KNOWLEDGE_GRAPH_ENABLED", "MC_FORBIDDEN_PATHS"} {
		if v, ok := env[k]; ok {
			t.Errorf("models.env define %s=%q e anularia o project.env", k, v)
		}
	}
	for _, k := range []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_APPLY_ON_APPROVE"} {
		if !strings.Contains(content, k) {
			t.Errorf("models.env deve continuar documentando %s", k)
		}
	}
	if env["MC_WORKTREE_KEEP_ON_FAILURE"] != "false" {
		t.Errorf("MC_WORKTREE_KEEP_ON_FAILURE = %q; want false", env["MC_WORKTREE_KEEP_ON_FAILURE"])
	}
}
