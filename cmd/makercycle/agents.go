package main

import (
	"flag"

	"github.com/operafex/makercycle/internal/core"
)

// registerAgentFlags declara as flags dos bindings de agente e devolve quem os monta depois do flag.Parse.
// Bindings desacoplados: troque via .makercycle/config/models.env ou flags CLI.
func registerAgentFlags() func() (scout, planner, critic, maker, auditor, gatekeeper core.AgentBinding) {
	onbBin := flag.String("scout-bin", core.GetEnv("MC_SCOUT_BIN", "claude"), "Binário da Etapa 0 (SCOUT)")
	onbModel := flag.String("scout-model", core.GetEnv("MC_SCOUT_MODEL", "opus"), "Modelo da Etapa 0 (SCOUT)")
	onbArgs := flag.String("scout-args", core.GetEnv("MC_SCOUT_ARGS", ""), "Argumentos extras do CLI da Etapa 0 (SCOUT)")

	archBin := flag.String("planner-bin", core.GetEnv("MC_PLANNER_BIN", "claude"), "Binário da Etapa 1 (PLANNER)")
	archModel := flag.String("planner-model", core.GetEnv("MC_PLANNER_MODEL", "opus"), "Modelo da Etapa 1 (PLANNER)")
	archSkill := flag.String("planner-skill", core.GetEnv("MC_PLANNER_SKILL", "obra/superpowers"), "Skill da Etapa 1 (PLANNER)")
	archArgs := flag.String("planner-args", core.GetEnv("MC_PLANNER_ARGS", ""), "Argumentos extras do CLI da Etapa 1 (PLANNER)")

	skepBin := flag.String("critic-bin", core.GetEnv("MC_CRITIC_BIN", "agy"), "Binário da Etapa 2 (CRITIC)")
	skepModel := flag.String("critic-model", core.GetEnv("MC_CRITIC_MODEL", "GPT-OSS 120B (Medium)"), "Modelo da Etapa 2 (CRITIC)")
	skepSkill := flag.String("critic-skill", core.GetEnv("MC_CRITIC_SKILL", "google/elephant-goldfish-model"), "Skill da Etapa 2 (CRITIC)")
	skepArgs := flag.String("critic-args", core.GetEnv("MC_CRITIC_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 2 (CRITIC)")

	buildBin := flag.String("maker-bin", core.GetEnv("MC_MAKER_BIN", "agy"), "Binário da Etapa 3 (MAKER)")
	buildModel := flag.String("maker-model", core.GetEnv("MC_MAKER_MODEL", "Gemini 3.8 Flash (High)"), "Modelo da Etapa 3 (MAKER)")
	buildArgs := flag.String("maker-args", core.GetEnv("MC_MAKER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 3 (MAKER)")
	buildSkill := flag.String("maker-skill", core.GetEnv("MC_MAKER_SKILL", ""), "Skill(s) da Etapa 3 (MAKER), separadas por vírgula")

	sentBin := flag.String("auditor-bin", core.GetEnv("MC_AUDITOR_BIN", "agy"), "Binário da Etapa 4B (AUDITOR)")
	sentModel := flag.String("auditor-model", core.GetEnv("MC_AUDITOR_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 4B (AUDITOR)")
	sentSkill := flag.String("auditor-skill", core.GetEnv("MC_AUDITOR_SKILL", "cloudflare/security-audit-skill"), "Skill da Etapa 4B (AUDITOR)")
	sentArgs := flag.String("auditor-args", core.GetEnv("MC_AUDITOR_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 4B (AUDITOR)")

	arbBin := flag.String("gatekeeper-bin", core.GetEnv("MC_GATEKEEPER_BIN", "agy"), "Binário da Etapa 5 (GATEKEEPER)")
	arbModel := flag.String("gatekeeper-model", core.GetEnv("MC_GATEKEEPER_MODEL", "Claude Sonnet 4.6 (Thinking)"), "Modelo da Etapa 5 (GATEKEEPER)")
	arbArgs := flag.String("gatekeeper-args", core.GetEnv("MC_GATEKEEPER_ARGS", "--dangerously-skip-permissions"), "Argumentos extras do CLI da Etapa 5 (GATEKEEPER)")
	arbSkill := flag.String("gatekeeper-skill", core.GetEnv("MC_GATEKEEPER_SKILL", ""), "Skill(s) da Etapa 5 (GATEKEEPER), separadas por vírgula")

	return func() (scout, planner, critic, maker, auditor, gatekeeper core.AgentBinding) {
		scout = core.AgentBinding{Label: "ETAPA 0", Stage: "SCAN", Alias: "SCOUT", Bin: *onbBin, Model: *onbModel, Args: *onbArgs}
		planner = core.AgentBinding{Label: "ETAPA 1", Stage: "PLAN", Alias: "PLANNER", Bin: *archBin, Model: *archModel, Skill: *archSkill, Args: *archArgs}
		critic = core.AgentBinding{Label: "ETAPA 2", Stage: "CHALLENGE", Alias: "CRITIC", Bin: *skepBin, Model: *skepModel, Skill: *skepSkill, Args: *skepArgs}
		maker = core.AgentBinding{Label: "ETAPA 3", Stage: "MAKE", Alias: "MAKER", Bin: *buildBin, Model: *buildModel, Skill: *buildSkill, Args: *buildArgs}
		auditor = core.AgentBinding{Label: "ETAPA 4B", Stage: "VERIFY: HARDEN", Alias: "AUDITOR", Bin: *sentBin, Model: *sentModel, Skill: *sentSkill, Args: *sentArgs}
		gatekeeper = core.AgentBinding{Label: "ETAPA 5", Stage: "GATE", Alias: "GATEKEEPER", Bin: *arbBin, Model: *arbModel, Skill: *arbSkill, Args: *arbArgs}
		return
	}
}
