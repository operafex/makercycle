package projectsetup

import (
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// WT6-H1: models.env declara as três chaves, desligadas por padrão.
func TestModelsEnvDeclaresWorktreeKeys(t *testing.T) {
	env := ParseEnvContent(testutil.ReadRepoFile(t, "internal/assets/config/models.env"))
	for _, k := range []string{"MC_ISOLATE_WORKTREE", "MC_WORKTREE_KEEP_ON_FAILURE", "MC_WORKTREE_APPLY_ON_APPROVE"} {
		if v, ok := env[k]; !ok || v != "false" {
			t.Errorf("models.env: %s = %q (presente=%v); want false", k, v, ok)
		}
	}
}
