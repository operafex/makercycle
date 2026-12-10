package main

import (
	"os"
	"strings"
)

// Humanizer condicional: marcador HUMANIZER na 2ª linha do PLAN.md e instrução no GATEKEEPER.
// Sem runtime próprio: o GATE aplica as diretrizes do SKILL.md versionado.
// Referência: docs/references/prd-1-makercycle-v2.2.md (P6)

const (
	humanizerRequiredMarker = "HUMANIZER: REQUIRED"
	humanizerNoneMarker     = "HUMANIZER: NONE"
	humanizerSkillPath      = ".makercycle/skills/humanizer/SKILL.md"
	// blader/humanizer v4.0.0, commit b48c832f0f809c1b5658edbb838c2521b72f2413 (MIT)
	humanizerSkillSHA256 = "804a119e924ac30295b298213e0b71b3e38b2667b8ef4fb7b69e9246369b9045"
)

// planRequiresHumanizer informa se a 2ª linha não vazia do PLAN.md é exatamente "HUMANIZER: REQUIRED",
// desde que a 1ª comece com "UI_SKILL:". Plano legado sem a 2ª linha equivale a NONE.
func planRequiresHumanizer(content string) bool {
	content = strings.TrimPrefix(content, "\uFEFF")
	seen := 0
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		seen++
		if seen == 1 {
			if !strings.HasPrefix(line, "UI_SKILL:") {
				return false
			}
			continue
		}
		return line == humanizerRequiredMarker
	}
	return false
}

// isHumanizerRequiredAt lê o PLAN.md em path; qualquer erro de leitura devolve false.
func isHumanizerRequiredAt(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return planRequiresHumanizer(string(data))
}

// isHumanizerRequired consulta o PLAN.md do estado atual.
func isHumanizerRequired() bool {
	return isHumanizerRequiredAt(planFilePath)
}

// humanizerSkillAvailable informa se o SKILL.md versionado existe como arquivo regular.
func humanizerSkillAvailable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// humanizerGateInstruction é o sufixo do prompt do GATEKEEPER ("" quando o Humanizer não é exigido).
func humanizerGateInstruction(required, skillAvailable bool) string {
	if !required {
		return ""
	}
	guia := "as diretrizes do Humanizer"
	if skillAvailable {
		guia = "as diretrizes de @" + humanizerSkillPath
	}
	return " " + humanizerRequiredMarker + " — faça a revisão editorial do diff textual voltado ao usuário final (copy de interface, mensagens, READMEs e documentação) aplicando " + guia +
		": melhore clareza, ritmo e naturalidade em PT-BR sem alterar fatos, números, links, requisitos ou comportamento de código. Registre o resultado na seção ## Revisão Editorial (Humanizer) de .makercycle/state/DECISION.md."
}
