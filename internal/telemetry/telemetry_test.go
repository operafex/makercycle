package telemetry

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/operafex/makercycle/internal/core"
	"github.com/operafex/makercycle/internal/testutil"
)

func TestRecordRunTelemetryCreatesCSVWithHeaderAndRow(t *testing.T) {
	testutil.ChdirTemp(t)
	RecordRun("123", "Go", "docs/demands/a.md", 3, 2, core.TokenStats{Input: 10, Output: 5, Total: 15}, "APPROVED", "ok")
	RecordRun("456", "Go", "", 3, 3, core.TokenStats{Input: 1, Output: 2, Total: 3}, "CIRCUIT_BREAKER_TRIPPED", "limite")

	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	// [REGRESSÃO JUSTIFICADA] PRD 7 (R4.1, R7.3): três colunas da comparação no fim.
	// PRD 1 v2.2 (P5): as colunas do plano são acrescentadas NO FIM; as 11 legadas mantêm nome e posição.
	wantHeader := "RunID,Timestamp,Stack,DemandFile,MaxAttempts,TotalAttempts,TotalTokensIn,TotalTokensOut,TotalTokens,FinalStatus,Note," +
		"PlanEffort,PlanTasks,PlanTasksOverLimit,SpecRounds,CompareID,Alternative,CompareRole"
	if len(rows) != 3 {
		t.Fatalf("esperava cabeçalho + 2 linhas, got %d: %v", len(rows), rows)
	}
	if got := strings.Join(rows[0], ","); got != wantHeader {
		t.Errorf("cabeçalho = %q; want %q", got, wantHeader)
	}
	want := []string{"123", "", "Go", "docs/demands/a.md", "3", "2", "10", "5", "15", "APPROVED", "ok"}
	for i, w := range want {
		if i == 1 {
			if _, err := time.Parse(time.RFC3339, rows[1][1]); err != nil {
				t.Errorf("Timestamp não é RFC3339: %q", rows[1][1])
			}
			continue
		}
		if rows[1][i] != w {
			t.Errorf("coluna %s = %q; want %q", rows[0][i], rows[1][i], w)
		}
	}
	if rows[2][3] != "(via .makercycle/state/PLAN.md)" {
		t.Errorf("demanda vazia deveria usar o marcador: %q", rows[2][3])
	}
}

func TestRecordEventTelemetryCreatesCSVWithHeaderAndRow(t *testing.T) {
	testutil.ChdirTemp(t)
	RecordEvent("123", "S3", "MAKER", "Gemini 3.8 Flash (High)", 2, core.TokenStats{Input: 7, Output: 3, Total: 10}, 12.3456)
	RecordEvent("123", "S5", "GATEKEEPER", "m", 2, core.TokenStats{}, 0.5)

	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "events.csv"))
	wantHeader := "RunID,Timestamp,Stage,Agent,Model,Attempt,TokensIn,TokensOut,TotalTokens,DurationSeconds"
	if len(rows) != 3 {
		t.Fatalf("esperava cabeçalho + 2 linhas, got %d: %v", len(rows), rows)
	}
	if got := strings.Join(rows[0], ","); got != wantHeader {
		t.Errorf("cabeçalho = %q; want %q", got, wantHeader)
	}
	r := rows[1]
	for i, w := range map[int]string{0: "123", 2: "S3", 3: "MAKER", 4: "Gemini 3.8 Flash (High)", 5: "2", 6: "7", 7: "3", 8: "10", 9: "12.346"} {
		if r[i] != w {
			t.Errorf("coluna %s = %q; want %q", rows[0][i], r[i], w)
		}
	}
	if rows[2][9] != "0.500" {
		t.Errorf("duração = %q; want 0.500", rows[2][9])
	}
}

func TestTelemetryCSVEscapesSpecialCharsAndKeepsSingleHeader(t *testing.T) {
	testutil.ChdirTemp(t)
	note := "nota com, vírgula, \"aspas\" e\nquebra"
	for i := 0; i < 3; i++ {
		RecordRun("1", "Go,Lang", "d.md", 3, 1, core.TokenStats{Total: 1}, "APPROVED", note)
	}
	rows := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	if len(rows) != 4 {
		t.Fatalf("esperava 1 cabeçalho + 3 linhas, got %d", len(rows))
	}
	if rows[1][2] != "Go,Lang" || rows[1][10] != note {
		t.Errorf("round-trip CSV falhou: stack=%q note=%q", rows[1][2], rows[1][10])
	}
	for _, r := range rows[1:] {
		if r[0] == "RunID" {
			t.Error("cabeçalho duplicado")
		}
	}
}

func TestTelemetryCSVAppendsToExistingFileWithoutRewritingHeader(t *testing.T) {
	testutil.ChdirTemp(t)
	if err := os.MkdirAll(filepath.Join(".makercycle", "telemetry"), 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(".makercycle", "telemetry", "events.csv")
	if err := os.WriteFile(path, []byte(strings.Join(EventsCSVHeader, ",")+"\n"+"0,t,F1,A,m,1,1,1,2,0.1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	RecordEvent("9", "S2", "CRITIC", "m", 1, core.TokenStats{Total: 1}, 1)
	rows := testutil.ReadCSV(t, path)
	if len(rows) != 3 || rows[2][0] != "9" {
		t.Errorf("append em arquivo existente falhou: %v", rows)
	}
}

func TestNewRunIDIsNumericAndUnique(t *testing.T) {
	a := NewRunID()
	time.Sleep(time.Microsecond)
	b := NewRunID()
	if !regexp.MustCompile(`^\d+$`).MatchString(a) || a == b {
		t.Errorf("RunID inválido ou repetido: %q %q", a, b)
	}
}

func TestRunAndEventShareRunIDForRelationalJoin(t *testing.T) {
	testutil.ChdirTemp(t)
	id := NewRunID()
	RecordEvent(id, "S1", "PLANNER", "m", 1, core.TokenStats{Total: 1}, 1)
	RecordRun(id, "Go", "d.md", 3, 1, core.TokenStats{Total: 1}, "APPROVED", "ok")
	runs := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "runs.csv"))
	events := testutil.ReadCSV(t, filepath.Join(".makercycle", "telemetry", "events.csv"))
	if runs[1][0] != id || events[1][0] != id {
		t.Errorf("RunID divergente: runs=%q events=%q", runs[1][0], events[1][0])
	}
}
