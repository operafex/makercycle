package main

import (
	"bufio"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/projectsetup"
	"github.com/operafex/makercycle/internal/setupflow"
	"github.com/operafex/makercycle/internal/testutil"
)

// ---------------------------------------------------------------------------
// Task 8 — SCOUT em projeto novo e contexto MC_DATABASE (init_run.go)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 9 — -setup: presets + banco (setup_run.go)
// ---------------------------------------------------------------------------

func runSetupFlow(t *testing.T, input string) (setupflow.SetupOutcome, string, []string, error) {
	t.Helper()
	closeGlobalRunLog(t)
	t.Setenv("MC_DATABASE", "")
	orig := projectsetup.DefaultPromptTimeout
	projectsetup.DefaultPromptTimeout = 200 * time.Millisecond
	t.Cleanup(func() { projectsetup.DefaultPromptTimeout = orig })
	var detected []string
	runScout := func(_ core.AgentBinding, _, _, detectedName string, _ bool) (core.TokenStats, error) {
		detected = append(detected, detectedName)
		return core.TokenStats{Input: 1, Output: 1, Total: 2}, nil
	}
	now, _ := fakeClock(setupT0)
	var out setupflow.SetupOutcome
	var err error
	stdout := testutil.CaptureStdout(t, func() {
		out, err = setupflow.RunProjectSetupWith(bufio.NewReader(strings.NewReader(input)), setupScout, "docs", false, runScout, now)
	})
	return out, stdout, detected, err
}

// WR-H4: projeto novo — menu de presets, depois menu de banco; tudo gravado em project.env.
func TestRunProjectSetupGreenfieldPresetAndDatabase(t *testing.T) {
	testutil.ChdirTemp(t)
	out, stdout, detected, err := runSetupFlow(t, "\n1\n2\n") // docs padrão; preset Go; SQLite
	if err != nil {
		t.Fatalf("erro inesperado: %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, projectsetup.StackPresetMenuTitle) || !strings.Contains(stdout, projectsetup.DatabaseMenuTitle) {
		t.Errorf("projeto novo deve exibir presets e banco:\n%s", stdout)
	}
	env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath))
	for k, v := range map[string]string{
		"MC_STACK_NAME": "Go", "MC_BUILD_CMD": "go build ./...", "MC_TEST_CMD": "go test -race ./...",
		"MC_LINT_CMD": "go vet ./...", "MC_DATABASE": "SQLite",
	} {
		if env[k] != v {
			t.Errorf("project.env %s = %q, want %q", k, env[k], v)
		}
	}
	if len(detected) != 1 || detected[0] != "Go" || out.Stack != "Go" || out.Status != "SETUP_OK" {
		t.Errorf("SCOUT/telemetria incorretos: detected=%v out=%+v", detected, out)
	}
}

// WR-E2: projeto novo não-interativo (EOF) — sem preset, banco decidido pelo contexto e persistido, sem falhar.
func TestRunProjectSetupGreenfieldNonInteractive(t *testing.T) {
	testutil.ChdirTemp(t)
	out, stdout, _, err := runSetupFlow(t, "\n")
	if err != nil || out.Status != "SETUP_OK" {
		t.Fatalf("o -setup não-interativo não pode falhar: %+v err=%v\n%s", out, err, stdout)
	}
	if !strings.Contains(stdout, "[AVISO]") {
		t.Errorf("fallback do banco deve avisar:\n%s", stdout)
	}
	if env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath)); env["MC_DATABASE"] != "SQLite" {
		t.Errorf("MC_DATABASE = %q, want SQLite (CLI/ferramenta local sem stack)", env["MC_DATABASE"])
	}
}

// WR-H5: projeto existente sem MC_DATABASE — a pergunta de banco aparece após a confirmação da stack.
func TestRunProjectSetupExistingWithoutDatabaseAsks(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	_, stdout, _, err := runSetupFlow(t, "\n\n4\n") // docs; confirma Go; MongoDB
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if !strings.Contains(stdout, projectsetup.DatabaseMenuTitle) {
		t.Errorf("sem MC_DATABASE o -setup deve perguntar o banco:\n%s", stdout)
	}
	if env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath)); env["MC_DATABASE"] != "MongoDB" || env["MC_STACK_NAME"] != "Go" {
		t.Errorf("project.env = %v", env)
	}
}

// WR-E3: projeto existente com MC_DATABASE definido — sem pergunta de banco e valor preservado.
func TestRunProjectSetupExistingWithDatabaseSkips(t *testing.T) {
	testutil.ChdirTemp(t)
	writeGoMod(t)
	testutil.WriteFiles(t, ".", map[string]string{".makercycle/config/project.env": "MC_DATABASE=\"PostgreSQL\"\n"})
	_, stdout, _, err := runSetupFlow(t, "\n\n")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if strings.Contains(stdout, projectsetup.DatabaseMenuTitle) {
		t.Errorf("com MC_DATABASE definido não deve perguntar:\n%s", stdout)
	}
	if env := projectsetup.ParseEnvContent(testutil.ReadString(t, projectsetup.ProjectEnvPath)); env["MC_DATABASE"] != "PostgreSQL" {
		t.Errorf("MC_DATABASE deve ser preservado: %v", env)
	}
}
