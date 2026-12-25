package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/operafex/makercycle/internal/telemetry"
)

// ---------------------------------------------------------------------------
// Task 5 — stageIndex / formatTelemetryDuration
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — readTelemetryRuns(runsPath, eventsPath)
// ---------------------------------------------------------------------------

// execução sem linha em runs.csv: ignorada

// ---------------------------------------------------------------------------
// Task 7 — buildTelemetryMarkdown(runs)
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 8 — renderTelemetryMarkdown / refreshTelemetryMarkdown / recordRunTelemetry
// ---------------------------------------------------------------------------

func TestRefreshTelemetryMarkdownWarnsWithoutPanicking(t *testing.T) {
	closeLog := withTestRunLog(t)
	dir := t.TempDir()
	var out bytes.Buffer
	mdPath := filepath.Join(dir, "TELEMETRY.md")
	telemetry.RefreshMarkdown(&out, filepath.Join(dir, "runs.csv"), filepath.Join(dir, "events.csv"), mdPath)
	logContent := closeLog()
	if !strings.HasPrefix(out.String(), "[AVISO] Falha ao gerar "+mdPath+":") {
		t.Errorf("esperava aviso no terminal, veio %q", out.String())
	}
	if !strings.Contains(logContent, "[AVISO] Falha ao gerar "+mdPath+":") {
		t.Errorf("esperava aviso no log de execução:\n%s", logContent)
	}
	if _, err := os.Stat(mdPath); err == nil {
		t.Errorf("TELEMETRY.md não deve ser criado em caso de erro")
	}
}

// ---------------------------------------------------------------------------
// Task 5 — S0 (SCAN / -setup) nos KPIs sem coluna própria no histórico
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Task 6 — SETUP_OK conta como sucesso na taxa geral dos KPIs
// ---------------------------------------------------------------------------
