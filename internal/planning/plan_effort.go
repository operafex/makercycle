package planning

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"

	planEffortEnvKey    = "MC_PLAN_EFFORT"
	planMaxFilesEnvKey  = "MC_PLAN_MAX_FILES"
	DefaultMaxFiles     = 5
	EmbeddedProfilesDir = ".makercycle/profiles"
	MaxFilesPlaceholder = "{{MC_PLAN_MAX_FILES}}"
)

// parsePlanEffort normaliza (espaços e caixa) e valida o nível; vazio vale low (retrocompatível).
func parsePlanEffort(raw string) (Effort, error) {
	switch Effort(strings.ToLower(strings.TrimSpace(raw))) {
	case "", EffortLow:
		return EffortLow, nil
	case EffortMedium:
		return EffortMedium, nil
	case EffortHigh:
		return EffortHigh, nil
	}
	return "", fmt.Errorf("%s inválido: %q (valores aceitos: low, medium, high)", planEffortEnvKey, raw)
}

// resolvePlanEffort lê MC_PLAN_EFFORT via getenv.
func ResolveEffort(getenv func(string) string) (Effort, error) {
	return parsePlanEffort(getenv(planEffortEnvKey))
}

// resolvePlanMaxFiles devolve o limite de arquivos por Task. Só vale no nível high (padrão 5);
// nos demais devolve 0 (sem limite rígido) e ignora o valor da variável.
func ResolveMaxFiles(getenv func(string) string, effort Effort) (int, error) {
	if effort != EffortHigh {
		return 0, nil
	}
	raw := getenv(planMaxFilesEnvKey)
	v := strings.TrimSpace(raw)
	if v == "" {
		return DefaultMaxFiles, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s inválido: %q (use um inteiro maior que zero)", planMaxFilesEnvKey, raw)
	}
	return n, nil
}

// planEffortProfile lê o perfil do nível em profiles (ex.: embeddedProfilesFS).
func planEffortProfile(profiles fs.FS, effort Effort) (string, error) {
	b, err := fs.ReadFile(profiles, EmbeddedProfilesDir+"/"+string(effort)+".md")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// plannerEffortInstruction devolve o sufixo do prompt do PLANNER ("" no nível low).
func PlannerEffortInstruction(profiles fs.FS, effort Effort, maxFiles int) (string, error) {
	switch effort {
	case EffortMedium:
		profile, err := planEffortProfile(profiles, effort)
		if err != nil {
			return "", err
		}
		return "\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=medium.\n" + profile, nil
	case EffortHigh:
		profile, err := planEffortProfile(profiles, effort)
		if err != nil {
			return "", err
		}
		profile = strings.ReplaceAll(profile, MaxFilesPlaceholder, strconv.Itoa(maxFiles))
		return fmt.Sprintf("\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=%d.\n", maxFiles) + profile, nil
	}
	return "", nil
}

// criticEffortInstruction devolve o sufixo do prompt do CRITIC ("" no nível low).
func CriticEffortInstruction(effort Effort, maxFiles int) string {
	switch effort {
	case EffortMedium:
		return " Nível de esforço do plano: MC_PLAN_EFFORT=medium. Exija PLAN_EFFORT: medium nos metadados do PLAN.md, as seções do nível e a lista Arquivos: em toda Task; emita SPEC_STATUS: REVISION_REQUIRED se alguma Task omitir Arquivos:."
	case EffortHigh:
		return fmt.Sprintf(" Nível de esforço do plano: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=%d. Exija PLAN_EFFORT: high nos metadados do PLAN.md, as seções do nível e a lista Arquivos: em toda Task; emita SPEC_STATUS: REVISION_REQUIRED se alguma Task omitir Arquivos: ou listar mais de %d arquivos.", maxFiles, maxFiles)
	}
	return ""
}

// makerScopeInstruction restringe a escrita do MAKER aos Arquivos: da Task ("" no nível low).
func MakerScopeInstruction(effort Effort) string {
	if effort != EffortMedium && effort != EffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): você pode LER qualquer arquivo do repositório, mas só pode criar ou modificar os arquivos listados em Arquivos: na Task em execução do PLAN.md.", effort)
}

// auditorScopeInstruction pede ao AUDITOR o confronto git diff × Arquivos: ("" no nível low).
func AuditorScopeInstruction(effort Effort) string {
	if effort != EffortMedium && effort != EffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): compare os arquivos alterados no git diff com as listas Arquivos: das Tasks do PLAN.md e registre em SECURITY_REPORT.md, na seção ## Escopo de Escrita, todo arquivo alterado fora delas.", effort)
}

// gatekeeperScopeInstruction pede ao GATEKEEPER o confronto git diff × Arquivos: ("" no nível low).
func GatekeeperScopeInstruction(effort Effort) string {
	if effort != EffortMedium && effort != EffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): confira os arquivos alterados no git diff contra as listas Arquivos: das Tasks do PLAN.md e trate arquivo alterado fora da lista, sem justificativa, como desvio do plano.", effort)
}

// planEffortBannerSuffix é o sufixo do banner da Etapa 1 ("" no nível low).
func EffortBannerSuffix(effort Effort, maxFiles int) string {
	switch effort {
	case EffortMedium:
		return " | Esforço: medium"
	case EffortHigh:
		return fmt.Sprintf(" | Esforço: high (máx. %d arquivos/Task)", maxFiles)
	}
	return ""
}
