package projectsetup

import (
	"testing"

	"github.com/operafex/makercycle/internal/manualreview"
)

// MR-T7-E1: no modo manual o prompt do banco não expira (evita goroutine pendente roubando a 1ª pausa).
func TestManualDatabasePromptTimeoutIsLong(t *testing.T) {
	if manualreview.DatabasePromptTimeout < 12*DefaultPromptTimeout {
		t.Errorf("manualDatabasePromptTimeout = %v; deve ser >= 12x defaultPromptTimeout (%v)", manualreview.DatabasePromptTimeout, DefaultPromptTimeout)
	}
}
