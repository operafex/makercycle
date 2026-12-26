// Package assets embute no binário os templates que o makercycle -init distribui: contratos dos agentes,
// perfis de esforço do PLANNER e o modelo de models.env. É a fonte única desses arquivos; o .makercycle/
// do repositório é só configuração local de quem desenvolve e não os versiona.
// O go:embed só alcança arquivos sob o diretório do pacote que o declara, por isso eles ficam aqui.
package assets

import (
	"embed"
)

// AgentsFS carrega os contratos agents/*.md dentro do binário.
//
//go:embed all:agents
var AgentsFS embed.FS

// ModelsEnv é o template de .makercycle/config/models.env distribuído no binário.
// Nunca deve conter chaves de provedor (o binário é público).
//
//go:embed all:config/models.env
var ModelsEnv []byte

// ProfilesFS carrega os perfis de esforço do PLANNER (profiles/{low,medium,high}.md).
// Selecionados por MC_PLAN_EFFORT e injetados no prompt da Etapa 1 (a flag -ref fica livre).
//
//go:embed all:profiles
var ProfilesFS embed.FS
