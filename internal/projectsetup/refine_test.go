package projectsetup

import (
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// RF-H9: models.env declara as chaves do binding econômico (vazias = herda o PLANNER).
func TestModelsEnvDeclaresRefineKeys(t *testing.T) {
	env := ParseEnvContent(testutil.ReadRepoFile(t, "internal/assets/config/models.env"))
	for _, k := range []string{"MC_REFINE_BIN", "MC_REFINE_MODEL", "MC_REFINE_ARGS"} {
		if _, ok := env[k]; !ok {
			t.Errorf("models.env deve declarar %s", k)
		}
	}
}
