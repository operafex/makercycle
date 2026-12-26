package projectsetup

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// NT-H6: models.env declara MC_NOTIFY="true" (PRD A3).
func TestModelsEnvDeclaresNotify(t *testing.T) {
	c := testutil.ReadRepoFile(t, "internal/assets/config/models.env")
	if !strings.Contains(c, "\nMC_NOTIFY=\"true\"\n") {
		t.Error(`models.env deve conter a linha MC_NOTIFY="true"`)
	}
	if ParseEnvContent(c)["MC_NOTIFY"] != "true" {
		t.Error("MC_NOTIFY deve valer true no template")
	}
}
