package main

import "embed"

// embeddedAgentsDir é o caminho dos contratos dos agentes dentro de embeddedAgentsFS.
const embeddedAgentsDir = ".makercycle/agents"

// embeddedAgentsFS carrega os contratos .makercycle/agents/*.md dentro do binário.
//
//go:embed all:.makercycle/agents
var embeddedAgentsFS embed.FS

// embeddedModelsEnv é o template de .makercycle/config/models.env distribuído no binário.
// Nunca deve conter chaves de provedor (o binário é público).
//
//go:embed all:.makercycle/config/models.env
var embeddedModelsEnv []byte

// embeddedProfilesFS carrega os perfis de esforço do PLANNER (.makercycle/profiles/{low,medium,high}.md).
// Selecionados por MC_PLAN_EFFORT e injetados no prompt da Etapa 1 (a flag -ref fica livre).
//
//go:embed all:.makercycle/profiles
var embeddedProfilesFS embed.FS
