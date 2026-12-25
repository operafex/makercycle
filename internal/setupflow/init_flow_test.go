package setupflow

import (
	"fmt"
	"testing"
)

// legacyScoutPrompt replica literalmente o prompt montado hoje em runProjectSetup.
func legacyScoutPrompt(existingDocs, docsDir, detectedName string) string {
	sourceHint := existingDocs
	if sourceHint == "" {
		sourceHint = "Nenhuma documentação prévia informada (criar estrutura inicial em " + docsDir + "/)"
	}
	detectedHint := "(nenhuma)"
	if detectedName != "" {
		detectedHint = detectedName
	}
	return fmt.Sprintf(
		"Siga estritamente as instruções de @.makercycle/agents/00_SCOUT.md. "+
			"Documentação existente informada pelo usuário: '%s'. "+
			"Diretório oficial de saída para documentação: '%s/'. "+
			"Stack pré-detectada pelo CLI: '%s'. Valide ou corrija as chaves MC_STACK_NAME, MC_TEST_CMD, MC_TYPE_CMD e MC_LINT_CMD em .makercycle/config/project.env, preservando as demais chaves. "+
			"Analise a estrutura do código existente, leia a documentação informada e gere %s/PROJECT_CONTEXT.md e %s/demands/INDEX.md.",
		sourceHint, docsDir, detectedHint, docsDir, docsDir,
	)
}

// IF-H7: o prompt do SCOUT extraído para buildScoutPrompt é idêntico ao legado (sem regressão no -setup).
func TestBuildScoutPromptMatchesLegacy(t *testing.T) {
	cases := [][3]string{
		{"", "docs", "Go"},
		{"wiki", "wiki", ""},
		{"README.md", "docs", "Rails"},
	}
	for _, c := range cases {
		if got, want := buildScoutPrompt(c[0], c[1], c[2]), legacyScoutPrompt(c[0], c[1], c[2]); got != want {
			t.Errorf("buildScoutPrompt(%q,%q,%q) =\n%s\nwant\n%s", c[0], c[1], c[2], got, want)
		}
	}
}
