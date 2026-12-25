package projectsetup

import (
	"strings"
	"testing"
)

// UI-T2-H1: MC_UI_SKILL preenchida entra na lista de instalação do -init.
// (Regressão: o regex ^MC_[A-Z0-9]+_SKILL$ já casa; o teste trava o contrato.)
func TestCollectConfiguredSkillsIncludesUISkill(t *testing.T) {
	env := []string{"MC_PLANNER_SKILL=obra/superpowers", "MC_UI_SKILL=emilkowalski/apple-design"}
	got := strings.Join(InitSkillsToInstall(env), ",")
	if got != "emilkowalski/apple-design,obra/superpowers" {
		t.Errorf("initSkillsToInstall = %q", got)
	}
}
