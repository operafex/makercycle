package main

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// Perfis de esforço do planejamento (MC_PLAN_EFFORT) e escopo de escrita por Task.
// Referência: docs/references/prd-1-makercycle-v2.2.md (P1–P4)

type planEffort string

const (
	planEffortLow    planEffort = "low"
	planEffortMedium planEffort = "medium"
	planEffortHigh   planEffort = "high"

	planEffortEnvKey        = "MC_PLAN_EFFORT"
	planMaxFilesEnvKey      = "MC_PLAN_MAX_FILES"
	defaultPlanMaxFiles     = 5
	embeddedProfilesDir     = ".makercycle/profiles"
	planMaxFilesPlaceholder = "{{MC_PLAN_MAX_FILES}}"
)

// parsePlanEffort normaliza (espaços e caixa) e valida o nível; vazio vale low (retrocompatível).
func parsePlanEffort(raw string) (planEffort, error) {
	switch planEffort(strings.ToLower(strings.TrimSpace(raw))) {
	case "", planEffortLow:
		return planEffortLow, nil
	case planEffortMedium:
		return planEffortMedium, nil
	case planEffortHigh:
		return planEffortHigh, nil
	}
	return "", fmt.Errorf("%s inválido: %q (valores aceitos: low, medium, high)", planEffortEnvKey, raw)
}

// resolvePlanEffort lê MC_PLAN_EFFORT via getenv.
func resolvePlanEffort(getenv func(string) string) (planEffort, error) {
	return parsePlanEffort(getenv(planEffortEnvKey))
}

// resolvePlanMaxFiles devolve o limite de arquivos por Task. Só vale no nível high (padrão 5);
// nos demais devolve 0 (sem limite rígido) e ignora o valor da variável.
func resolvePlanMaxFiles(getenv func(string) string, effort planEffort) (int, error) {
	if effort != planEffortHigh {
		return 0, nil
	}
	raw := getenv(planMaxFilesEnvKey)
	v := strings.TrimSpace(raw)
	if v == "" {
		return defaultPlanMaxFiles, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s inválido: %q (use um inteiro maior que zero)", planMaxFilesEnvKey, raw)
	}
	return n, nil
}

// planEffortProfile lê o perfil do nível em profiles (ex.: embeddedProfilesFS).
func planEffortProfile(profiles fs.FS, effort planEffort) (string, error) {
	b, err := fs.ReadFile(profiles, embeddedProfilesDir+"/"+string(effort)+".md")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// plannerEffortInstruction devolve o sufixo do prompt do PLANNER ("" no nível low).
func plannerEffortInstruction(profiles fs.FS, effort planEffort, maxFiles int) (string, error) {
	switch effort {
	case planEffortMedium:
		profile, err := planEffortProfile(profiles, effort)
		if err != nil {
			return "", err
		}
		return "\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=medium.\n" + profile, nil
	case planEffortHigh:
		profile, err := planEffortProfile(profiles, effort)
		if err != nil {
			return "", err
		}
		profile = strings.ReplaceAll(profile, planMaxFilesPlaceholder, strconv.Itoa(maxFiles))
		return fmt.Sprintf("\n\nPERFIL DE ESFORÇO DO PLANEJAMENTO: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=%d.\n", maxFiles) + profile, nil
	}
	return "", nil
}

// criticEffortInstruction devolve o sufixo do prompt do CRITIC ("" no nível low).
func criticEffortInstruction(effort planEffort, maxFiles int) string {
	switch effort {
	case planEffortMedium:
		return " Nível de esforço do plano: MC_PLAN_EFFORT=medium. Exija PLAN_EFFORT: medium nos metadados do PLAN.md, as seções do nível e a lista Arquivos: em toda Task; emita SPEC_STATUS: REVISION_REQUIRED se alguma Task omitir Arquivos:."
	case planEffortHigh:
		return fmt.Sprintf(" Nível de esforço do plano: MC_PLAN_EFFORT=high, MC_PLAN_MAX_FILES=%d. Exija PLAN_EFFORT: high nos metadados do PLAN.md, as seções do nível e a lista Arquivos: em toda Task; emita SPEC_STATUS: REVISION_REQUIRED se alguma Task omitir Arquivos: ou listar mais de %d arquivos.", maxFiles, maxFiles)
	}
	return ""
}

// makerScopeInstruction restringe a escrita do MAKER aos Arquivos: da Task ("" no nível low).
func makerScopeInstruction(effort planEffort) string {
	if effort != planEffortMedium && effort != planEffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): você pode LER qualquer arquivo do repositório, mas só pode criar ou modificar os arquivos listados em Arquivos: na Task em execução do PLAN.md.", effort)
}

// auditorScopeInstruction pede ao AUDITOR o confronto git diff × Arquivos: ("" no nível low).
func auditorScopeInstruction(effort planEffort) string {
	if effort != planEffortMedium && effort != planEffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): compare os arquivos alterados no git diff com as listas Arquivos: das Tasks do PLAN.md e registre em SECURITY_REPORT.md, na seção ## Escopo de Escrita, todo arquivo alterado fora delas.", effort)
}

// gatekeeperScopeInstruction pede ao GATEKEEPER o confronto git diff × Arquivos: ("" no nível low).
func gatekeeperScopeInstruction(effort planEffort) string {
	if effort != planEffortMedium && effort != planEffortHigh {
		return ""
	}
	return fmt.Sprintf(" Escopo de escrita (MC_PLAN_EFFORT=%s): confira os arquivos alterados no git diff contra as listas Arquivos: das Tasks do PLAN.md e trate arquivo alterado fora da lista, sem justificativa, como desvio do plano.", effort)
}

// planEffortBannerSuffix é o sufixo do banner da Etapa 1 ("" no nível low).
func planEffortBannerSuffix(effort planEffort, maxFiles int) string {
	switch effort {
	case planEffortMedium:
		return " | Esforço: medium"
	case planEffortHigh:
		return fmt.Sprintf(" | Esforço: high (máx. %d arquivos/Task)", maxFiles)
	}
	return ""
}
