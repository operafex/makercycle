package main

import (
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
)

// ---------------------------------------------------------------------------
// init.go — Task 4: orquestração pura do -init (provisionamento, detecção de
// código, skills, binários, rebind de agentes e prompt do SCOUT)
// (ver .makercycle/state/PLAN.md / .makercycle/state/TEST_CASES.md: IF-*)
// ---------------------------------------------------------------------------

// IF-H6: rebind dos agentes a partir do models.env recém-provisionado.
func TestRefreshBindingFromEnv(t *testing.T) {
	a := core.AgentBinding{Alias: "SCOUT", Bin: "claude", Model: "opus", Args: "", Skill: ""}
	env := fakeGetenv(map[string]string{
		"MC_SCOUT_BIN":   "gemini",
		"MC_SCOUT_MODEL": "  ",
		"MC_SCOUT_ARGS":  "--yolo",
		"MC_SCOUT_SKILL": "x/y",
	})
	got := projectsetup.RefreshBindingFromEnv(a, env, map[string]bool{})
	want := core.AgentBinding{Alias: "SCOUT", Bin: "gemini", Model: "opus", Args: "--yolo", Skill: "x/y"}
	if got != want {
		t.Errorf("refreshBindingFromEnv = %+v; want %+v", got, want)
	}
}

// IF-E6: flags explícitas (-scout-bin etc.) prevalecem sobre o models.env.
func TestRefreshBindingFromEnvRespectsExplicitFlags(t *testing.T) {
	a := core.AgentBinding{Alias: "PLANNER", Bin: "meu-claude", Model: "opus", Skill: "obra/superpowers"}
	env := fakeGetenv(map[string]string{"MC_PLANNER_BIN": "agy", "MC_PLANNER_MODEL": "sonnet", "MC_PLANNER_SKILL": "outra/skill"})
	got := projectsetup.RefreshBindingFromEnv(a, env, map[string]bool{"planner-bin": true, "planner-skill": true})
	if got.Bin != "meu-claude" || got.Skill != "obra/superpowers" {
		t.Errorf("flags explícitas sobrescritas: %+v", got)
	}
	if got.Model != "sonnet" {
		t.Errorf("Model = %q; want sonnet (flag não explícita)", got.Model)
	}
}
