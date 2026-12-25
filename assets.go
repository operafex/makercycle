// Package makercycle reúne os assets embutidos no binário (contratos dos agentes, templates e skill).
// O go:embed só alcança arquivos sob o diretório do pacote que o declara; por isso os assets ficam na
// raiz do módulo e cmd/makercycle os importa.
package makercycle

import (
	"embed"
)

// AgentsFS carrega os contratos .makercycle/agents/*.md dentro do binário.
//
//go:embed all:.makercycle/agents
var AgentsFS embed.FS

// ModelsEnv é o template de .makercycle/config/models.env distribuído no binário.
// Nunca deve conter chaves de provedor (o binário é público).
//
//go:embed all:.makercycle/config/models.env
var ModelsEnv []byte

// ProfilesFS carrega os perfis de esforço do PLANNER (.makercycle/profiles/{low,medium,high}.md).
// Selecionados por MC_PLAN_EFFORT e injetados no prompt da Etapa 1 (a flag -ref fica livre).
//
//go:embed all:.makercycle/profiles
var ProfilesFS embed.FS

// AssistantSkill é a skill oficial do makercycle para assistentes de código (PRD 4, A1).
// Fonte única: skills/makercycle/SKILL.md (também usada por `npx skills add operafex/makercycle`).
//
//go:embed skills/makercycle/SKILL.md
var AssistantSkill []byte
