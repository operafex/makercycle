package cycle

import (
	"strings"
	"testing"
)

// UI-T6-H6: PLANNER e CRITIC aceitam várias skills (uma skill continua idêntica — ver spec_loop_test.go).
func TestPlannerAndCriticPromptsAcceptMultipleSkills(t *testing.T) {
	p := BuildPlannerPrompt("obra/superpowers, x/y", "docs", "Go", "t", "d.md", nil, 1)
	if !strings.HasPrefix(p, "Siga estritamente as instruções de @.makercycle/agents/01_PLANNER.md aplicando as skills: obra/superpowers, x/y. Diretório de documentação: docs/.") {
		t.Errorf("PLANNER com várias skills: %q", p)
	}
	c := BuildCriticPrompt("google/elephant-goldfish-model,x/y", "docs")
	if !strings.HasPrefix(c, "Siga estritamente as instruções de @.makercycle/agents/02_CRITIC.md aplicando as skills: google/elephant-goldfish-model, x/y. Diretório de documentação: docs/.") {
		t.Errorf("CRITIC com várias skills: %q", c)
	}
	if p := BuildPlannerPrompt("", "docs", "Go", "t", "d.md", nil, 1); !strings.HasPrefix(p, "Siga estritamente as instruções de @.makercycle/agents/01_PLANNER.md. Diretório") {
		t.Errorf("PLANNER sem skill não deve conter \"aplicando a skill .\": %q", p)
	}
}
