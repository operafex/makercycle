package cycle

import (
	"reflect"
	"testing"

	"github.com/operafex/makercycle/internal/manualreview"
)

// MR-T3-H6: constantes de status e código de saída.
func TestManualConstants(t *testing.T) {
	if manualreview.AbortStatus != "ABORTED" {
		t.Errorf("manualAbortStatus = %q; want ABORTED", manualreview.AbortStatus)
	}
	if manualreview.SaveStatus != "MANUAL_PAUSED" {
		t.Errorf("manualSaveStatus = %q; want MANUAL_PAUSED", manualreview.SaveStatus)
	}
	if manualreview.ExitAbort != 6 {
		t.Errorf("exitManualAbort = %d; want 6", manualreview.ExitAbort)
	}
	for _, code := range []int{0, 1, ExitSpecRejected, 3, 4, ExitQuota} {
		if manualreview.ExitAbort == code {
			t.Errorf("exitManualAbort colide com o código %d", code)
		}
	}
	got := []string{manualreview.ActionContinue, manualreview.ActionRedo, manualreview.ActionSave, manualreview.ActionAbort}
	if !reflect.DeepEqual(got, []string{"continue", "redo", "save", "abort"}) {
		t.Errorf("ações = %q", got)
	}
}
