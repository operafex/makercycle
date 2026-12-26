// Package makercycle reúne a skill oficial embutida no binário. Ela fica na raiz porque o go:embed só
// alcança arquivos sob o diretório do pacote e a skill precisa continuar em skills/makercycle/
// (caminho usado por `npx skills add operafex/makercycle`). Os demais templates estão em internal/assets.
package makercycle

import (
	_ "embed"
)

// AssistantSkill é a skill oficial do makercycle para assistentes de código (PRD 4, A1).
// Fonte única: skills/makercycle/SKILL.md (também usada por `npx skills add operafex/makercycle`).
//
//go:embed skills/makercycle/SKILL.md
var AssistantSkill []byte
