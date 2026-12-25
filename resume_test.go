package main

import (
	"path/filepath"
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/cycle"
)

// ---------------------------------------------------------------------------
// Task 5 — resolveStage aceita 1..5 (ver também TestResolveStage em makercycle_test.go)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 5 — shouldRunStage(stage, startStage, attempt, firstAttempt int) bool
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — ResumeState: writeResumeState / loadResumeState / clearResumeState
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — resumeStack(name, envPath, root string) (StackConfig, error)
// ---------------------------------------------------------------------------

func TestResumeStack(t *testing.T) {
	root := t.TempDir()
	envPath := writeEnv(t, "MC_STACK_NAME=\"NestJS + Jest\"\nMC_TEST_CMD=\"npm run test\"\nMC_LINT_CMD=\"npm run lint\"\n")
	got, err := cycle.ResumeStack("NestJS + Jest", envPath, root)
	if err != nil {
		t.Fatalf("RK-H1: %v", err)
	}
	assertStack(t, got, core.StackConfig{Name: "NestJS + Jest", TestCmd: "npm run test", LintCmd: "npm run lint"})

	got, err = cycle.ResumeStack("Go", envPath, root)
	if err != nil {
		t.Fatalf("RK-H2: %v", err)
	}
	assertStack(t, got, wantGo)

	got, err = cycle.ResumeStack("Go", filepath.Join(root, "ausente.env"), root)
	if err != nil {
		t.Fatalf("RK-E1 (project.env ausente): %v", err)
	}
	assertStack(t, got, wantGo)

	for _, name := range []string{"", "Cobol"} {
		if _, err := cycle.ResumeStack(name, envPath, root); err == nil {
			t.Fatalf("RK-X: stack %q deveria falhar", name)
		}
	}
}

// ---------------------------------------------------------------------------
// Task 7 — resolveDemandFlag(path, docsDir string) (string, error) e demandTitle(path string) (string, error)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 7 — validateRunFlags(task, demand string, resume, stageSet bool) error
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — quotaInterruptionReport(st ResumeState, stageLabel, eta string) string e exitQuota
// ---------------------------------------------------------------------------
