package projectsetup

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// PW-H2: models.env (versionado e embutido) declara os padrões retrocompatíveis.
func TestModelsEnvDeclaresPlanEffort(t *testing.T) {
	content := testutil.ReadRepoFile(t, "internal/assets/config/models.env")
	env := ParseEnvContent(content)
	if env["MC_PLAN_EFFORT"] != "low" {
		t.Errorf("MC_PLAN_EFFORT = %q; want low (padrão retrocompatível)", env["MC_PLAN_EFFORT"])
	}
	if env["MC_PLAN_MAX_FILES"] != "5" {
		t.Errorf("MC_PLAN_MAX_FILES = %q; want 5", env["MC_PLAN_MAX_FILES"])
	}
	for _, want := range []string{"low", "medium", "high"} {
		if !strings.Contains(content, want) {
			t.Errorf("models.env deve documentar o nível %q", want)
		}
	}
	if keys := APIKeysInModelsEnv(content); len(keys) != 0 {
		t.Errorf("models.env não pode conter chaves: %v", keys)
	}
}
