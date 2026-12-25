package main

import (
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 5: Humanizer condicional (marcador HUMANIZER no PLAN.md + instrução no GATE)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: HZ-*)
// Referência: docs/references/prd-1-makercycle-v2.2.md (P6)
// ---------------------------------------------------------------------------

// HZ-H8: o .gitignore (que ignora "skills") reinclui .makercycle/skills/ para versionar o SKILL.md.
func TestGitignoreReincludesMakercycleSkills(t *testing.T) {
	lines := strings.Split(testutil.ReadRepoFile(t, ".gitignore"), "\n")
	iSkills, iNeg := -1, -1
	for i, l := range lines {
		switch strings.TrimSpace(l) {
		case "skills":
			iSkills = i
		case "!.makercycle/skills/":
			iNeg = i
		}
	}
	if iNeg < 0 {
		t.Fatal(".gitignore deve conter a linha !.makercycle/skills/")
	}
	if iSkills >= 0 && iNeg < iSkills {
		t.Error("!.makercycle/skills/ deve vir depois da linha skills")
	}
}
