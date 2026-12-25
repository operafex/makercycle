package telemetry

import (
	"testing"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/planning"
	"github.com/operafex/makercycle/internal/testutil"
)

// AB-H6 (GW-H2 antigo): recordRunTelemetryPlan dispara o gancho do experimento em TODOS os desfechos, repassando
// status, tokens e plano, e continua gravando o runs.csv (unitário, com um gancho espião).
func TestRecordRunTelemetryPlanCallsExperimentHook(t *testing.T) {
	statuses := []string{"APPROVED", "AMEND_TEST", "ESCALATE_PLANNER", "CIRCUIT_BREAKER_TRIPPED", "QUOTA_PAUSED", "UNKNOWN_VERDICT", "MANUAL_ABORTED"}
	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			testutil.ChdirTemp(t)
			prev := ExperimentHook
			t.Cleanup(func() { ExperimentHook = prev })

			var gotStatus string
			var gotTokens core.TokenStats
			var gotPlan planning.Telemetry
			calls := 0
			ExperimentHook = func(s string, tokens core.TokenStats, plan planning.Telemetry) {
				calls++
				gotStatus, gotTokens, gotPlan = s, tokens, plan
			}
			plan := planning.Telemetry{Effort: planning.EffortHigh, Tasks: 5, TasksOverLimit: 1, SpecRounds: 2}
			RecordRunPlan("run-1", "Go", "docs/demands/x.md", 3, 2, core.TokenStats{Input: 4, Output: 5, Total: 9}, status, "nota", plan)

			if calls != 1 || gotStatus != status || gotTokens.Total != 9 || gotPlan != plan {
				t.Errorf("gancho: chamadas=%d status=%q tokens=%+v plano=%+v", calls, gotStatus, gotTokens, gotPlan)
			}
			rows := testutil.ReadCSV(t, runsCSVPath)
			if len(rows) != 2 || rows[1][9] != status {
				t.Errorf("runs.csv deveria registrar o desfecho %s mesmo com o gancho: %v", status, rows)
			}
		})
	}
}

// AB-H7: sem gancho definido (execução comum), recordRunTelemetryPlan só grava o runs.csv e não entra em pânico.
func TestRecordRunTelemetryPlanWithoutExperimentHook(t *testing.T) {
	testutil.ChdirTemp(t)
	prev := ExperimentHook
	t.Cleanup(func() { ExperimentHook = prev })
	ExperimentHook = nil
	RecordRunPlan("run-2", "Go", "", 3, 1, core.TokenStats{Total: 1}, "APPROVED", "", planning.Telemetry{})
	if rows := testutil.ReadCSV(t, runsCSVPath); len(rows) != 2 {
		t.Errorf("runs.csv deveria ter cabeçalho + 1 linha: %v", rows)
	}
}
